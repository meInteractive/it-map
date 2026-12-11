package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"time"

	"itmap/internal/auth"
	"itmap/internal/profiles"
	"itmap/internal/catalog"
	"itmap/internal/integrations/googlecalendar"
	"itmap/internal/legacycrypto"
	"itmap/internal/parser"
	"itmap/internal/yandexlogin"
)

// DBChecker is only used to verify the active DB connection; the readiness gate
// remains closed until the entire API and parser have been accepted.
type DBChecker interface{ PingContext(context.Context) error }

// NewHandler returns the migration shell. No legacy business API returns success
// until its handler has been ported and tested against the frozen contract.
func NewHandler(logger *slog.Logger, database ...DBChecker) http.Handler {
	return NewHandlerWithWeb(logger, os.Getenv("WEB_DIST_DIR"), database...)
}

// NewHandlerWithWeb additionally serves built React static assets when configured.
func NewHandlerWithWeb(logger *slog.Logger, webDir string, database ...DBChecker) http.Handler {
	opts := Options{WebDir: webDir}
	if len(database) > 0 {
		opts.DB = database[0]
	}
	return NewHandlerWithOptions(logger, opts)
}

// Options wires auth and DB functionality independently during migration.
type Options struct {
	UserDirectory           userDirectory
	YandexLogin             *yandexlogin.Service
	WebDir                  string
	DB                      DBChecker
	Auth                    *auth.Manager
	Catalog                 CatalogSearcher
	Compact                 CompactCatalog
	Channels                ChannelLister
	ChannelWrites           ChannelWriter
	Contacts                HiringContactStore
	Roles                   RoleReader
	RoleWrites              RoleWriter
	ClassificationSettings  ClassificationSettingsStore
	ManualTitleTest         ManualTitleTester
	ClassificationDashboard ClassificationDashboardReader
	ClassificationJobs      ClassificationJobWriter
	ManualDetails           ManualDetailStore
	HHProfessionalRoles     HHProfessionalRolesReader
	HHRoleSettings          HHRoleSettingsStore
	Vacancies               VacancyLister
	VacancyDetails          VacancyDetailer
	VacancyExports          VacancyExporter
	VacancyImports          VacancyImporter
	CompanyExports          CompanyExporter
	CompanySourceExports    CompanySourceExporter
	CompanyImports          CompanyImporter
	CatalogRatings          CatalogRatingWriter
	VacancyCreates          ManualVacancyCreator
	VacancyDeletes          ManualVacancyDeleter
	VacancyUpdates          ManualVacancyUpdater
	CompanyVacancies        CompanyVacancyLister
	ChannelVacancies        ChannelVacancyLister
	VacancyFlags            VacancyFlagWriter
	Applications            ApplicationReader
	ApplicationCompanies    ApplicationCompanyReader
	ApplicationWrites       ApplicationMutator
	ApplicationCreates      ApplicationCreator
	VacancyApplies          VacancyApplicationCreator
	VacancyCoverLetters     VacancyCoverLetterGenerator
	VacancyRelevance        VacancyRelevanceCalculator
	CompanyFlags            CompanyFlagLister
	CompanyFlagWrites       CompanyFlagWriter
	CompanyCRM              CompanyCRMReader
	CompanyCRMWrites        CompanyCRMWriter
	Tasks                   TaskLister
	TaskCreates             TaskCreator
	TaskCompletion          TaskCompletionWriter
	TaskReschedule          TaskRescheduler
	Calendar                *googlecalendar.Service
	Resumes                 ResumeStore
	ProfileSettings         ProfileSettingsStore
	OpenAISettings          OpenAISettingsService
	HHQuestionModel         hhQuestionModel
	FirecrawlSettingsDB     *sql.DB
	FirecrawlKeyCodec       *legacycrypto.Codec
	ApifySettings           ApifySettingsService
	ApifyAccountCheck       ApifyAccountChecker
	ApifyUsage              ApifyUsageReader
	RouterSettings          RouterSettingsService
	AIConnectionTests       AIConnectionTests
	ProfileModelCatalog     ProfileModelValidator
	BackupExports           BackupExporter
	BackupRestores          BackupRestorer
	SchedulerRunRead        SchedulerRunReader
	ParserImportRead        ParserImportReadStore
	ManualImports           ManualImportStore
	SchedulerCycle          SchedulerCycleRunner
	SchedulerTick           SchedulerTickRunner
	SchedulerProbe          SchedulerProbeRunner
	SchedulerToken          string
	SchedulerQueue          SchedulerQueueReader
	SchedulerJobActions     SchedulerJobActionWriter
	SchedulerSettings       SchedulerSettingsWriter
	SchedulerDashboard      SchedulerDashboardReader
	SchedulerAISpending     SchedulerAISpendingReader
	SchedulerIssues         SchedulerIssuesStore
	SchedulerFunnel         SchedulerFunnelReader
	SchedulerUnitCost       SchedulerUnitCostReader
	SchedulerExpenseRepeats SchedulerExpenseRepeatsReader
	SchedulerHHScanSchedule SchedulerHHScanScheduleReader
	SchedulerHHSearchStatistics SchedulerHHSearchStatisticsReader
}

// NewHandlerWithOptions constructs only explicitly implemented routes.
func NewHandlerWithOptions(logger *slog.Logger, opts Options) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health/live", func(w http.ResponseWriter, _ *http.Request) {
		jsonReply(w, http.StatusOK, map[string]any{"status": "alive"})
	})
	mux.HandleFunc("GET /health/ready", func(w http.ResponseWriter, r *http.Request) {
		reason := "mariadb_not_connected"
		if opts.DB != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if err := opts.DB.PingContext(ctx); err != nil {
				reason = "mariadb_unavailable"
			} else {
				reason = "business_api_not_migrated"
			}
		}
		jsonReply(w, http.StatusServiceUnavailable, map[string]any{"status": "not_ready", "reason": reason})
	})
	mux.HandleFunc("POST /api/internal/scheduler/tick", SchedulerTickHandler(opts.SchedulerTick, opts.SchedulerToken, opts.SchedulerIssues))
	unmigrated := func(w http.ResponseWriter, _ *http.Request) {
		jsonReply(w, http.StatusServiceUnavailable, map[string]any{"error": "backend_not_migrated"})
	}
	protected := unmigrated
	if opts.Auth != nil {
		mux.HandleFunc("POST /auth", loginHandler(opts.Auth, opts.WebDir))
		mux.HandleFunc("GET /logout", logoutHandler(opts.Auth))
		yandex := yandexLoginHandler(opts.Auth, opts.YandexLogin)
		mux.HandleFunc("GET "+yandexPath, yandex)
		mux.HandleFunc("POST "+yandexPath, yandex)
		callback := yandexCallbackHandler(opts.Auth, opts.YandexLogin)
		mux.HandleFunc("GET "+yandexlogin.CallbackPath, callback)
		mux.HandleFunc("POST "+yandexlogin.CallbackPath, callback)
		mux.HandleFunc("/api/session/users", userDirectoryHandler(opts.Auth, opts.UserDirectory))
		mux.HandleFunc("GET /api/session", SessionHandler(opts.Auth))
		mux.HandleFunc("/api/classification/settings", ClassificationSettingsHandler(opts.Auth, opts.ClassificationSettings, "settings"))
		mux.HandleFunc("/api/classification/test", manualTitleTestHandler(opts.Auth, opts.ManualTitleTest))
		mux.HandleFunc("GET /api/classification/jobs", classificationDashboardHandler(opts.Auth, opts.ClassificationDashboard, false))
		mux.HandleFunc("POST /api/classification/jobs", classificationJobWriteHandler(opts.Auth, opts.ClassificationJobs, false))
		mux.HandleFunc("POST /api/classification/jobs/{id}/resume", classificationJobWriteHandler(opts.Auth, opts.ClassificationJobs, true))
		mux.HandleFunc("GET /api/vacancy-details", manualDetailHandler(opts.Auth, opts.ManualDetails, "dashboard"))
		mux.HandleFunc("GET /api/vacancy-details/{id}", manualDetailHandler(opts.Auth, opts.ManualDetails, "candidate"))
		mux.HandleFunc("GET /api/vacancy-details/jobs/{id}", manualDetailHandler(opts.Auth, opts.ManualDetails, "batch"))
		mux.HandleFunc("POST /api/vacancy-details/jobs", manualDetailHandler(opts.Auth, opts.ManualDetails, "submit"))
		mux.HandleFunc("POST /api/vacancy-details/jobs/{id}/run", manualDetailHandler(opts.Auth, opts.ManualDetails, "resume"))
		mux.HandleFunc("POST /api/vacancy-details/jobs/{id}/resume", manualDetailHandler(opts.Auth, opts.ManualDetails, "resume"))
		mux.HandleFunc("GET /api/classification/jobs/{id}", classificationDashboardHandler(opts.Auth, opts.ClassificationDashboard, true))
		mux.HandleFunc("GET /api/vacancy-import", parserImportReadHandler(opts.Auth, opts.ParserImportRead, false))
		mux.HandleFunc("GET /api/vacancy-import/history/{id}", parserImportReadHandler(opts.Auth, opts.ParserImportRead, true))
		mux.HandleFunc("POST /api/vacancy-import/preview", manualImportHandler(opts.Auth, opts.ManualImports, "preview"))
		mux.HandleFunc("POST /api/vacancy-import/roles/{id}", manualImportHandler(opts.Auth, opts.ManualImports, "roles"))
		mux.HandleFunc("GET /api/vacancy-import/batches/{id}", manualImportHandler(opts.Auth, opts.ManualImports, "batch"))
		mux.HandleFunc("POST /api/vacancy-import/batches/{id}/confirm", manualImportHandler(opts.Auth, opts.ManualImports, "confirm"))
		mux.HandleFunc("POST /api/vacancy-import/batches/{id}/run", manualImportHandler(opts.Auth, opts.ManualImports, "run"))
		mux.HandleFunc("/api/classification/roles/", ClassificationSettingsHandler(opts.Auth, opts.ClassificationSettings, "roles"))
		mux.HandleFunc("/api/classification/prompts/", ClassificationSettingsHandler(opts.Auth, opts.ClassificationSettings, "prompts"))
		mux.HandleFunc("GET /api/hh/professional-roles", HHProfessionalRolesHandler(opts.Auth, opts.HHProfessionalRoles))
		mux.HandleFunc("/api/hh/role-settings", HHRoleSettingsHandler(opts.Auth, opts.HHRoleSettings, opts.HHProfessionalRoles))
		mux.HandleFunc("/api/hh/keyword-settings", hhKeywordSettingsHandler(opts.Auth, parser.SettingsRepository{DB: opts.FirecrawlSettingsDB}))
		mux.HandleFunc("/api/openai", OpenAISettingsHandler(opts.Auth, opts.OpenAISettings, opts.AIConnectionTests))
		mux.HandleFunc("/api/openai/", OpenAISettingsHandler(opts.Auth, opts.OpenAISettings, opts.AIConnectionTests))
		mux.HandleFunc("/api/apify/", ApifySettingsHandler(opts.Auth, opts.ApifySettings, opts.ApifyAccountCheck, opts.ApifyUsage))
		mux.HandleFunc("GET /api/firecrawl/settings", firecrawlSettingsRead(opts.Auth, opts.FirecrawlSettingsDB, opts.FirecrawlKeyCodec != nil))
		mux.HandleFunc("PUT /api/firecrawl/key", firecrawlKeyWrite(opts.Auth, opts.FirecrawlSettingsDB, opts.FirecrawlKeyCodec))
		firecrawlAccount := firecrawlAccountHandler(opts.Auth, firecrawlAccountService{db: opts.FirecrawlSettingsDB, codec: opts.FirecrawlKeyCodec})
		mux.HandleFunc("POST /api/firecrawl/check", firecrawlAccount)
		mux.HandleFunc("GET /api/firecrawl/usage", firecrawlAccount)
		mux.HandleFunc("POST /api/firecrawl/usage/refresh", firecrawlAccount)
		mux.HandleFunc("PUT /api/firecrawl/mode", firecrawlAccount)
		mux.HandleFunc("/api/firecrawl/sources/", ApifySettingsHandler(opts.Auth, opts.ApifySettings, opts.ApifyAccountCheck, opts.ApifyUsage))
		mux.HandleFunc("/api/openrouter", RouterSettingsHandler(opts.Auth, opts.RouterSettings, opts.AIConnectionTests))
		mux.HandleFunc("/api/openrouter/", RouterSettingsHandler(opts.Auth, opts.RouterSettings, opts.AIConnectionTests))
		mux.HandleFunc("GET /api/scheduler/run", SchedulerRunReadHandler(opts.Auth, opts.SchedulerRunRead))
		mux.HandleFunc("POST /api/scheduler/run", SchedulerCycleHandler(opts.Auth, opts.SchedulerCycle))
		resume, _ := opts.SchedulerCycle.(SchedulerResumeRunner)
		mux.HandleFunc("GET /api/scheduler/resume", SchedulerResumeAvailabilityHandler(opts.Auth, resume))
		mux.HandleFunc("POST /api/scheduler/resume", SchedulerResumeHandler(opts.Auth, resume))
		target, _ := opts.SchedulerCycle.(SchedulerTargetRunner)
		mux.HandleFunc("POST /api/scheduler/target-hh", SchedulerTargetHandler(opts.Auth, target))
		stage, _ := opts.SchedulerCycle.(SchedulerCandidateStageRunner)
		mux.HandleFunc("POST /api/scheduler/target-hh/stage", SchedulerCandidateStageHandler(opts.Auth, stage))
		continuation, _ := opts.SchedulerCycle.(SchedulerTargetContinuationRunner)
		mux.HandleFunc("POST /api/scheduler/target-hh/continue", SchedulerTargetContinuationHandler(opts.Auth, continuation))
		mux.HandleFunc("POST /api/scheduler/probe", SchedulerProbeHandler(opts.Auth, opts.SchedulerProbe))
		mux.HandleFunc("/api/scheduler/queue", SchedulerQueueHandler(opts.Auth, opts.SchedulerQueue))
		// GET-only диагностический срез не расширяет обычный JSON очереди.
		debugQueue, _ := opts.SchedulerQueue.(SchedulerQueueDebugReader)
		mux.HandleFunc("/api/scheduler/queue/debug", SchedulerQueueDebugHandler(opts.Auth, debugQueue))
		mux.HandleFunc("/api/scheduler/jobs/", SchedulerJobActionsHandler(opts.Auth, opts.SchedulerJobActions))
		mux.HandleFunc("/api/scheduler/settings", SchedulerSettingsHandler(opts.Auth, opts.SchedulerSettings))
		mux.HandleFunc("/api/scheduler/ai-spending/debug", SchedulerAISpendingDebugHandler(opts.Auth, opts.SchedulerAISpending))
		mux.HandleFunc("/api/scheduler", SchedulerDashboardHandler(opts.Auth, opts.SchedulerDashboard))
		mux.HandleFunc("/api/scheduler/issues", SchedulerIssuesHandler(opts.Auth, opts.SchedulerIssues))
		mux.HandleFunc("/api/scheduler/funnel", SchedulerFunnelHandler(opts.Auth, opts.SchedulerFunnel))
		mux.HandleFunc("/api/scheduler/unit-cost", SchedulerUnitCostHandler(opts.Auth, opts.SchedulerUnitCost))
		mux.HandleFunc("/api/scheduler/expense-repeats", SchedulerExpenseRepeatsHandler(opts.Auth, opts.SchedulerExpenseRepeats))
		mux.HandleFunc("/api/scheduler/hh-search-statistics", SchedulerHHSearchStatisticsHandler(opts.Auth, opts.SchedulerHHSearchStatistics))
		mux.HandleFunc("/api/scheduler/hh-schedule", SchedulerHHScanScheduleHandler(opts.Auth, opts.SchedulerHHScanSchedule))
		download := BackupDownloadHandler(opts.Auth, opts.BackupExports)
		restore := BackupRestoreHandler(opts.Auth, opts.BackupRestores, false)
		mux.HandleFunc("/api/backup", func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "POST" {
				restore(w, r)
			} else {
				download(w, r)
			}
		})
		mux.HandleFunc("/api/backup/validate", BackupRestoreHandler(opts.Auth, opts.BackupRestores, true))
		for _, entry := range []struct{ path, surface string }{{"/api/profile/prompts", "prompts"}, {"/api/profile/prompt-models", "models"}} {
			handler := ProfileSettingsHandler(opts.Auth, opts.ProfileSettings, opts.ProfileModelCatalog, entry.surface)
			mux.HandleFunc(entry.path, handler)
			mux.HandleFunc(entry.path+"/", handler)
		}
		rules, _ := opts.ProfileSettings.(relevanceRulesStore)
		mux.HandleFunc("/api/profile/prompts/relevance-weights", relevanceRulesHandler(opts.Auth, rules))
		mux.HandleFunc("/api/profile/resume", ProfileResumeHandler(opts.Auth, opts.Resumes))
		direction, _ := opts.Resumes.(vacancyDirectionStore)
		mux.HandleFunc("/api/profile/vacancy-direction", vacancyDirectionHandler(opts.Auth, direction))
		preferences, _ := opts.Resumes.(vacancyPreferenceStore)
		mux.HandleFunc("/api/profile/vacancy-preferences", vacancyPreferencesHandler(opts.Auth, preferences, false))
		mux.HandleFunc("/api/profile/vacancy-preferences/history", vacancyPreferencesHandler(opts.Auth, preferences, true))
		namedResumes, _ := opts.Resumes.(namedResumeStore)
		mux.HandleFunc("/api/profile/resumes", profileResumesHandler(opts.Auth, namedResumes))
		portfolio, _ := opts.Resumes.(PortfolioStore)
		mux.HandleFunc("/api/profile/portfolio", profilePortfolioHandler(opts.Auth, portfolio))
		faq, _ := opts.Resumes.(faqStore)
		mux.HandleFunc("/api/profile/faq", profileFAQHandler(opts.Auth, faq))
		hhProfileDB, _ := opts.DB.(*sql.DB)
		mux.HandleFunc("POST /api/hh/question-drafts", hhQuestionsHandler(opts.Auth, profiles.Repository{DB: hhProfileDB}, opts.HHQuestionModel))
		if opts.Catalog != nil {
			mux.HandleFunc("/api/companies/search", RequireSession(opts.Auth, CompanySearchHandler(opts.Catalog)))
			// v316 agencies/search is an alias to the company name search.
			mux.HandleFunc("/api/agencies/search", RequireSession(opts.Auth, CompanySearchHandler(opts.Catalog)))
		}
		if opts.Compact != nil {
			for _, entry := range []struct {
				prefix string
				kind   catalog.EntityType
			}{
				{"companies", catalog.CompanyType}, {"agencies", catalog.AgencyType},
			} {
				path := "/api/" + entry.prefix
				mux.HandleFunc(path+"/list", compactListHandler(opts.Auth, opts.Compact, entry.kind, catalog.ListView))
				mux.HandleFunc(path+"/map", compactListHandler(opts.Auth, opts.Compact, entry.kind, catalog.MapView))
				mux.HandleFunc(path+"/detail", compactDetailHandler(opts.Auth, opts.Compact, entry.kind, false))
				mux.HandleFunc(path+"/{id}", compactDetailHandler(opts.Auth, opts.Compact, entry.kind, true))
			}
		}
		mux.HandleFunc("/api/hiring-contacts", ContactCollectionHandler(opts.Auth, opts.Contacts))
		mux.HandleFunc("/api/hiring-contacts/{id}", ContactItemHandler(opts.Auth, opts.Contacts))
		mux.HandleFunc("/api/channels", ChannelCollectionHandler(opts.Auth, opts.Channels, opts.ChannelWrites))
		mux.HandleFunc("/api/channels/{id}", ChannelItemHandler(opts.Auth, opts.ChannelWrites))
		if opts.Calendar != nil {
			mux.HandleFunc("GET /api/google-calendar/status", GoogleCalendarStatusHandler(opts.Auth, opts.Calendar))
			mux.HandleFunc("GET /api/google-calendar/connect", GoogleCalendarConnectHandler(opts.Auth, opts.Calendar))
			mux.HandleFunc("GET /api/google-calendar/callback", GoogleCalendarCallbackHandler(opts.Calendar))
			mux.HandleFunc("POST /api/google-calendar/sync", GoogleCalendarActionHandler(opts.Auth, opts.Calendar, "sync"))
			mux.HandleFunc("POST /api/google-calendar/disconnect", GoogleCalendarActionHandler(opts.Auth, opts.Calendar, "disconnect"))
		}
		if opts.Tasks != nil {
			mux.HandleFunc("GET /api/tasks", TaskListHandler(opts.Auth, opts.Tasks))
		}
		if opts.TaskCreates != nil {
			mux.HandleFunc("POST /api/tasks", TaskCreateHandler(opts.Auth, opts.TaskCreates))
		}
		if opts.CompanyCRM != nil {
			mux.HandleFunc("GET /api/crm", CompanyCRMHandler(opts.Auth, opts.CompanyCRM))
		}
		if opts.CompanyCRMWrites != nil {
			mux.HandleFunc("PUT /api/crm", CompanyCRMWriteHandler(opts.Auth, opts.CompanyCRMWrites))
		}
		if opts.CompanyFlagWrites != nil {
			mux.HandleFunc("PUT /api/crm/favorite", CompanyFlagWriteHandler(opts.Auth, opts.CompanyFlagWrites, "favorite"))
			mux.HandleFunc("PUT /api/crm/hidden-company", CompanyFlagWriteHandler(opts.Auth, opts.CompanyFlagWrites, "hidden"))
		}
		if opts.CompanyFlags != nil {
			mux.HandleFunc("GET /api/crm/favorites", CompanyFlagListHandler(opts.Auth, opts.CompanyFlags, "favorite"))
			mux.HandleFunc("GET /api/crm/hidden-companies", CompanyFlagListHandler(opts.Auth, opts.CompanyFlags, "hidden"))
		}
		if opts.Applications != nil {
			mux.HandleFunc("GET /api/crm/applications", ApplicationsCRMHandler(opts.Auth, opts.Applications))
			if exporter, ok := opts.Applications.(applicationExporter); ok {
				mux.HandleFunc("GET /api/applications/export", applicationsExportHandler(opts.Auth, exporter))
			}
			mux.HandleFunc("GET /api/applications/{id}", ApplicationDetailHandler(opts.Auth, opts.Applications))
		}
		if opts.ApplicationCreates != nil {
			mux.HandleFunc("GET /api/applications/create-context", ApplicationCreateContextHandler(opts.Auth, opts.ApplicationCreates))
			mux.HandleFunc("POST /api/applications/create", ApplicationCreateHandler(opts.Auth, opts.ApplicationCreates))
			mux.HandleFunc("POST /api/applications", ApplicationCreateHandler(opts.Auth, opts.ApplicationCreates))
		}
		if opts.ApplicationCompanies != nil {
			mux.HandleFunc("GET /api/applications", CompanyApplicationsHandler(opts.Auth, opts.ApplicationCompanies))
			if opts.ApplicationWrites != nil {
				mux.HandleFunc("PUT /api/applications/{id}", ApplicationMutationHandler(opts.Auth, opts.ApplicationWrites, opts.ApplicationCompanies))
				mux.HandleFunc("DELETE /api/applications/{id}", ApplicationMutationHandler(opts.Auth, opts.ApplicationWrites, opts.ApplicationCompanies))
			}
		}
		if opts.VacancyApplies != nil {
			mux.HandleFunc("POST /api/vacancies/{id}/apply", VacancyApplyHandler(opts.Auth, opts.VacancyApplies))
			mux.HandleFunc("POST /api/vacancies/{id}/apply/create", VacancyApplyHandler(opts.Auth, opts.VacancyApplies))
		}
		if opts.TaskReschedule != nil {
			mux.HandleFunc("PUT /api/tasks/{id}", TaskMutationHandler(opts.Auth, opts.TaskCompletion, opts.TaskReschedule))
		} else if opts.TaskCompletion != nil {
			mux.HandleFunc("PUT /api/tasks/{id}", TaskCompletionHandler(opts.Auth, opts.TaskCompletion))
		}
		hhCommandDB, _ := opts.DB.(*sql.DB)
		mux.HandleFunc("POST /api/vacancies/{id}/hh-command", hhApplicationCommandHandler(opts.Auth, hhCommandDB))
		mux.HandleFunc("POST /api/vacancies/{id}/hh-queue", hhApplicationQueueHandler(opts.Auth, hhCommandDB))
		mux.HandleFunc("GET /api/hh-application-queue/schedule", hhApplicationQueueScheduleHandler(opts.Auth, hhCommandDB))
		mux.HandleFunc("POST /api/hh-application-commands/{commandID}/claim", hhApplicationActionHandler(opts.Auth, hhCommandDB, false))
		mux.HandleFunc("POST /api/hh-application-commands/{commandID}/trace", hhApplicationTraceHandler(opts.Auth, hhCommandDB))
		mux.HandleFunc("POST /api/hh-application-commands/{commandID}/browser-result", hhApplicationActionHandler(opts.Auth, hhCommandDB, true))
		mux.HandleFunc("POST /api/vacancies/{id}/relevance", vacancyRelevanceHandler(opts.Auth, opts.VacancyRelevance))
		mux.HandleFunc("POST /api/vacancies/{id}/cover-letter", VacancyCoverLetterHandler(opts.Auth, opts.VacancyCoverLetters, false))
		mux.HandleFunc("POST /api/vacancies/{id}/cover-letter/regenerate", VacancyCoverLetterHandler(opts.Auth, opts.VacancyCoverLetters, true))
		if opts.CompanyVacancies != nil || opts.ChannelVacancies != nil {
			mux.HandleFunc("GET /api/vacancies", companyVacanciesHandler(opts.Auth, opts.CompanyVacancies, opts.ChannelVacancies, unmigrated))
		}
		mux.HandleFunc("GET /api/vacancies/list", VacancyListHandler(opts.Auth, opts.Vacancies, time.Now))
		mux.HandleFunc("/api/companies/import", companyImportHandler(opts.Auth, opts.CompanyImports))
		mux.HandleFunc("/api/companies/recalculate-rating", catalogRatingHandler(opts.Auth, opts.CatalogRatings))
		mux.HandleFunc("/api/exports/vacancies", vacancyExportHandler(opts.Auth, opts.VacancyExports))
		mux.HandleFunc("POST /api/vacancies/import", vacancyImportHandler(opts.Auth, opts.VacancyImports))
		mux.HandleFunc("/api/exports/companies", companyExportHandler(opts.Auth, opts.CompanyExports))
		mux.HandleFunc("/api/exports/companies-vacancies", companyVacancySourcesExportHandler(opts.Auth, opts.CompanySourceExports))
		mux.HandleFunc("/api/exports/companies-reviews", companyReviewSourcesExportHandler(opts.Auth, opts.CompanySourceExports))
		if opts.VacancyCreates != nil {
			mux.HandleFunc("POST /api/vacancies", ManualVacancyCreateHandler(opts.Auth, opts.VacancyCreates))
		}
		if opts.VacancyDeletes != nil {
			mux.HandleFunc("DELETE /api/vacancies/{id}", ManualVacancyDeleteHandler(opts.Auth, opts.VacancyDeletes))
		}
		if opts.VacancyUpdates != nil {
			mux.HandleFunc("PUT /api/vacancies/{id}", ManualVacancyUpdateHandler(opts.Auth, opts.VacancyUpdates))
		}
		if opts.VacancyFlags != nil {
			mux.HandleFunc("PUT /api/vacancies/{id}/state", VacancyStateHandler(opts.Auth, opts.VacancyFlags))
		}
		if opts.VacancyDetails != nil {
			mux.HandleFunc("GET /api/vacancies/{id}", VacancyDetailHandler(opts.Auth, opts.VacancyDetails))
		}
		mux.HandleFunc("GET /api/vacancy-roles", VacancyRoleHandler(opts.Auth, opts.Roles, "all"))
		mux.HandleFunc("POST /api/vacancy-roles", vacancyRoleWriteHandler(opts.Auth, opts.RoleWrites))
		mux.HandleFunc("PUT /api/vacancy-roles/{id}", vacancyRoleWriteHandler(opts.Auth, opts.RoleWrites))
		mux.HandleFunc("DELETE /api/vacancy-roles/{id}", vacancyRoleWriteHandler(opts.Auth, opts.RoleWrites))
		mux.HandleFunc("GET /api/vacancy-roles/roots", VacancyRoleHandler(opts.Auth, opts.Roles, "roots"))
		mux.HandleFunc("GET /api/vacancy-roles/leaves", VacancyRoleHandler(opts.Auth, opts.Roles, "leaves"))
		mux.HandleFunc("GET /api/vacancy-roles/{id}/descendants", VacancyRoleHandler(opts.Auth, opts.Roles, "descendants"))
		docs := documentationHandler(opts.Auth)
		mux.HandleFunc("/api/docs", docs)
		mux.HandleFunc("/api/docs/", docs)
		protected = RequireSession(opts.Auth, unmigrated)
	}
	mux.HandleFunc("/api/", protected)
	mux.HandleFunc("/api", protected)
	mux.HandleFunc("/mcp", unmigrated)
	mux.HandleFunc("/mcp/", unmigrated)
	mux.HandleFunc("/auth/", unmigrated)
	mux.HandleFunc("/logout/", unmigrated)
	if opts.Auth == nil {
		mux.HandleFunc("/auth", unmigrated)
		mux.HandleFunc("/logout", unmigrated)
	}
	if opts.WebDir != "" {
		mux.Handle("/", StaticHandler(opts.WebDir))
	} else {
		mux.HandleFunc("/", unmigrated)
	}
	return recoverMiddleware(logger, safeHeaders(mux))
}

func jsonReply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func safeHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https://*.openfreemap.org; connect-src 'self' https://*.openfreemap.org; worker-src 'self' blob:; font-src 'self' data: https://*.openfreemap.org; object-src 'none'; base-uri 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func recoverMiddleware(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if p := recover(); p != nil {
				logger.Error("http request panic", "method", r.Method, "path", r.URL.Path)
				jsonReply(w, http.StatusInternalServerError, map[string]any{"error": "internal_error"})
			}
		}()
		next.ServeHTTP(w, r)
	})
}
