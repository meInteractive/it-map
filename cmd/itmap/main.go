package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"itmap/internal/aiproviders"
	"itmap/internal/apifyruns"
	"itmap/internal/apifysettings"
	"itmap/internal/applications"
	"itmap/internal/auth"
	"itmap/internal/backup"
	"itmap/internal/catalog"
	"itmap/internal/channels"
	"itmap/internal/classification"
	"itmap/internal/config"
	"itmap/internal/contacts"
	"itmap/internal/coverletters"
	"itmap/internal/crm"
	"itmap/internal/httpapi"
	"itmap/internal/integrations/googlecalendar"
	"itmap/internal/integrations/hhpublic"
	"itmap/internal/legacycrypto"
	"itmap/internal/parser"
	"itmap/internal/profiles"
	"itmap/internal/roles"
	"itmap/internal/storage"
	"itmap/internal/tasks"
	"itmap/internal/vacancies"
	"itmap/internal/yandexlogin"
)

func httpHandler(logger *slog.Logger, db *sql.DB, manager *auth.Manager, yandex *yandexlogin.Service, directory *auth.Directory) http.Handler {
	opts := httpapi.Options{Auth: manager, WebDir: os.Getenv("WEB_DIST_DIR"), HHProfessionalRoles: hhpublic.New()}
	opts.YandexLogin = yandex
	if directory != nil {
		opts.UserDirectory = directory
	}
	if db != nil {
		opts.DB = db
		opts.FirecrawlSettingsDB = db
		opts.FirecrawlKeyCodec, _ = legacycrypto.New(os.Getenv("SESSION_SECRET"), legacycrypto.Firecrawl)
		aiKeys := aiproviders.NewRepository(db, os.Getenv("SESSION_SECRET"), os.Getenv("OPENAI_API_KEY"))
		openAI := aiproviders.NewOpenAIService(aiKeys)
		router := aiproviders.NewRouterService(aiKeys)
		opts.OpenAISettings = openAI
		opts.HHQuestionModel = aiproviders.NewGenerator(openAI, router)
		apifySettings := apifysettings.NewRepository(db, os.Getenv("SESSION_SECRET"))
		opts.ApifySettings = apifySettings
		opts.ApifyAccountCheck = apifysettings.CheckService{Settings: apifySettings}
		opts.ApifyUsage = apifyruns.Repository{DB: db, Settings: apifySettings, TrustFreeProviderLimit: os.Getenv("ITMAP_APIFY_TRUST_FREE_HARD_LIMIT") == "1"}
		opts.ProfileModelCatalog = aiproviders.ModelCatalog{OpenAI: openAI, Router: router}
		opts.RouterSettings = router
		opts.AIConnectionTests = &aiproviders.ManualTests{Keys: aiKeys, Runner: aiproviders.NewGenerator(openAI, router), OpenAI: openAI, Router: router}
		opts.SchedulerSettings = parser.SettingsRepository{DB: db}
		opts.HHRoleSettings = parser.HHRoleSettingsRepository{DB: db}
		opts.SchedulerJobActions = parser.JobActionsRepository{DB: db}
		opts.SchedulerDashboard = parser.DashboardRepository{DB: db}
		opts.SchedulerAISpending = parser.AISpendingDebugRepository{DB: db}
		opts.SchedulerIssues = parser.IssuesRepository{DB: db}
		opts.SchedulerFunnel = parser.FunnelRepository{DB: db}
		opts.SchedulerUnitCost = parser.UnitCostRepository{DB: db}
		opts.SchedulerExpenseRepeats = parser.ExpenseRepeatsRepository{DB: db}
		opts.SchedulerHHScanSchedule = parser.HHScanScheduleRepository{DB: db}
		opts.SchedulerHHSearchStatistics = parser.HHScanScheduleRepository{DB: db}
		opts.SchedulerQueue = parser.QueueRepository{DB: db}
		opts.SchedulerRunRead = parser.RunReadRepository{DB: db}
		opts.ParserImportRead = parser.CandidateImportReader{DB: db}
		opts.ManualImports = parser.ManualImportRepository{DB: db}
		configureScheduler(&opts, db)
		opts.BackupExports = backup.Repository{DB: db}
		opts.BackupRestores = backup.Repository{DB: db}
		opts.Resumes = profiles.Repository{DB: db}
		opts.ProfileSettings = profiles.Repository{DB: db}
		repo := catalog.Repository{DB: db}
		opts.Catalog = repo
		opts.Compact = repo
		opts.Channels = channels.Repository{DB: db}
		opts.ChannelWrites = channels.Repository{DB: db, CatalogSources: backup.StoredCatalogSourceURLs}
		opts.Contacts = contacts.Repository{DB: db, CatalogNames: backup.StoredCatalogNames}
		opts.Roles = roles.Repository{DB: db}
		opts.RoleWrites = roles.Repository{DB: db}
		opts.ClassificationSettings = classification.Repository{DB: db}
		opts.ManualTitleTest = parser.ManualTitleService{DB: db, Classifier: router}
		opts.ClassificationDashboard = parser.ClassificationDashboardRepository{DB: db}
		opts.ClassificationJobs = parser.ClassificationDashboardRepository{DB: db}
		opts.ManualDetails = parser.ManualDetailRepository{DB: db}
		opts.Vacancies = vacancies.Repository{DB: db}
		opts.VacancyDetails = vacancies.Repository{DB: db}
		opts.VacancyExports = vacancies.Repository{DB: db}
		opts.VacancyImports = vacancies.Repository{DB: db}
		opts.CompanyExports = catalog.Repository{DB: db}
		opts.CompanySourceExports = catalog.Repository{DB: db}
		opts.CompanyImports = catalog.Repository{DB: db}
		opts.CatalogRatings = catalog.Repository{DB: db}
		opts.VacancyRelevance = parser.ManualRelevanceService{DB: db, Generator: aiproviders.NewGenerator(openAI, router), Factors: router}
		opts.VacancyCoverLetters = coverletters.Service{Repository: coverletters.Repository{DB: db}, Generator: aiproviders.NewGenerator(openAI, router)}
		opts.VacancyCreates = vacancies.Repository{DB: db}
		opts.VacancyDeletes = vacancies.Repository{DB: db}
		opts.VacancyUpdates = vacancies.Repository{DB: db}
		opts.CompanyVacancies = vacancies.Repository{DB: db}
		opts.ChannelVacancies = vacancies.Repository{DB: db}
		opts.VacancyFlags = vacancies.Repository{DB: db}
		opts.Calendar = &googlecalendar.Service{
			DB:     db,
			Secret: os.Getenv("SESSION_SECRET"),
			OAuth: googlecalendar.Config{
				ClientID:     os.Getenv("GOOGLE_CALENDAR_CLIENT_ID"),
				ClientSecret: os.Getenv("GOOGLE_CALENDAR_CLIENT_SECRET"),
				RedirectURI:  os.Getenv("GOOGLE_CALENDAR_REDIRECT_URI"),
				StateSecret:  os.Getenv("SESSION_SECRET"),
			},
		}
		opts.Tasks = tasks.Repository{DB: db}
		opts.TaskCreates = tasks.Repository{DB: db}
		opts.Applications = applications.Repository{DB: db, CreationSecret: []byte(os.Getenv("SESSION_SECRET"))}
		opts.ApplicationCompanies = applications.Repository{DB: db, CreationSecret: []byte(os.Getenv("SESSION_SECRET"))}
		opts.ApplicationWrites = applications.Repository{DB: db, CreationSecret: []byte(os.Getenv("SESSION_SECRET"))}
		opts.ApplicationCreates = applications.Repository{DB: db, CreationSecret: []byte(os.Getenv("SESSION_SECRET"))}
		opts.VacancyApplies = applications.Repository{DB: db, CreationSecret: []byte(os.Getenv("SESSION_SECRET"))}
		opts.CompanyFlags = crm.Repository{DB: db}
		opts.CompanyFlagWrites = crm.Repository{DB: db}
		opts.CompanyCRM = crm.Repository{DB: db}
		opts.CompanyCRMWrites = crm.Repository{DB: db}
		opts.TaskCompletion = tasks.Repository{DB: db}
		opts.TaskReschedule = tasks.Repository{DB: db}
	}
	return httpapi.NewHandlerWithOptions(logger, opts)
}

// configureScheduler не запускает фоновые операции; выполнение по умолчанию выключено.
func configureScheduler(opts *httpapi.Options, db *sql.DB) {
	if opts == nil || db == nil || os.Getenv("ITMAP_PARSER_EXECUTION_ENABLED") != "1" {
		return
	}
	control := parser.NewCycleControl(db, os.Getenv("SESSION_SECRET"), os.Getenv("OPENAI_API_KEY"))
	control.TrustFreeProviderLimit = os.Getenv("ITMAP_APIFY_TRUST_FREE_HARD_LIMIT") == "1"
	opts.SchedulerCycle = control
	opts.SchedulerProbe = control
	if token := os.Getenv("SCHEDULER_TOKEN"); token != "" {
		opts.SchedulerTick = control
		opts.SchedulerToken = token
	}
}

func main() {
	if len(os.Args) > 1 {
		if os.Args[1] == "schema-init" {
			os.Exit(schemaInitCommand(context.Background(), os.Args[2:], os.Getenv("DB_PASSWORD"), os.Stdout, os.Stderr))
		}
		fmt.Fprintln(os.Stderr, "unknown command; use schema-init --help or run without arguments for HTTP")
		os.Exit(2)
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.Load()
	if err != nil {
		logger.Error("invalid configuration", "error", err)
		os.Exit(1)
	}
	var database *sql.DB
	if cfg.DBEnabled {
		bootCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		database, err = storage.Open(bootCtx, storage.Settings{
			Host: cfg.DBHost, Port: cfg.DBPort, Database: cfg.DBName, User: cfg.DBUser,
		}, os.Getenv("DB_PASSWORD"))
		if err != nil {
			logger.Error("database not ready", "error", err)
			os.Exit(1)
		}
		defer database.Close()
		logger.Info("MariaDB baseline verified; business API migration still incomplete")
	}
	var manager *auth.Manager
	if cfg.AuthEnabled {
		manager, err = auth.NewManager(os.Getenv("SESSION_SECRET"), map[string]string{
			"eugene": os.Getenv("SITE_PASSWORD"), "nastya": os.Getenv("NASTYA_PASSWORD"), "demo": os.Getenv("DEMO_PASSWORD"),
		})
		if err != nil {
			logger.Error("authentication unavailable", "error", err)
			os.Exit(1)
		}
	}
	var directory *auth.Directory
	switch os.Getenv("ITMAP_USER_DIRECTORY_ENABLED") {
	case "true":
		bootCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		directory, err = manager.EnableDirectory(bootCtx, database)
		cancel()
		if err != nil {
			logger.Error("user directory unavailable; check the migrations")
			os.Exit(1)
		}
	case "", "false":
	default:
		logger.Error("ITMAP_USER_DIRECTORY_ENABLED must be true or false")
		os.Exit(1)
	}
	var yandex *yandexlogin.Service
	clientID, clientSecret, callback := os.Getenv("ITMAP_YANDEX_CLIENT_ID"), os.Getenv("ITMAP_YANDEX_CLIENT_SECRET"), os.Getenv("ITMAP_YANDEX_CALLBACK_URL")
	if clientID != "" || clientSecret != "" || callback != "" {
		oauth, configErr := yandexlogin.NewOAuth(clientID, clientSecret, callback)
		if configErr != nil || manager == nil || database == nil {
			logger.Error("invalid Yandex ID login configuration")
			os.Exit(1)
		}
		yandex = &yandexlogin.Service{DB: database, Provider: oauth}
		manager.SetExternalSessions(yandexlogin.SessionPrefix, yandex)
	}
	addr := cfg.HTTPAddr
	server := &http.Server{
		Addr: addr, Handler: httpHandler(logger, database, manager, yandex, directory),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			logger.Error("graceful shutdown failed", "error", err)
		}
	}()
	logger.Info("starting migration shell; not production ready", "addr", addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("http server failed", "error", err)
		os.Exit(1)
	}
}
