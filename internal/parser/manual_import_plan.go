package parser

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"itmap/internal/apifysettings"
)

type ImportResolution struct {
	ExistingVacancyID *int64 `json:"existingVacancyId,omitempty"`
	CreateNew         bool   `json:"createNew,omitempty"`
}

type ImportDuplicate struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

type possibleImportDuplicates struct{ matches []ImportDuplicate }

func (*possibleImportDuplicates) Error() string { return "possible candidate import duplicates" }

func resolveManualImportTarget(ctx context.Context, tx *sql.Tx, target int64, company, url, title, body string, resolution ImportResolution) (int64, error) {
	if target != 0 {
		if resolution.CreateNew || resolution.ExistingVacancyID != nil && *resolution.ExistingVacancyID != target {
			return 0, ErrImportIdentityConflict
		}
		return target, nil
	}
	if resolution.ExistingVacancyID != nil {
		// Подготовка ниже проверяет владельца выбранной карточки под блокировкой.
		return *resolution.ExistingVacancyID, nil
	}
	if resolution.CreateNew {
		return 0, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,title,url,description_md FROM company_vacancies
		WHERE company_name=? AND entity_type='company' ORDER BY id FOR UPDATE`, company)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	matches := []ImportDuplicate{}
	for rows.Next() {
		var d ImportDuplicate
		var description string
		if err := rows.Scan(&d.ID, &d.Title, &d.URL, &description); err != nil {
			return 0, err
		}
		if (strings.ToLower(jsStageTrim(d.Title)) == strings.ToLower(jsStageTrim(title)) ||
			importSameContent(d.URL, d.Title, description, url, title, body)) && len(matches) < 50 {
			matches = append(matches, d)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(matches) > 0 {
		return 0, &possibleImportDuplicates{matches}
	}
	return 0, nil
}

type ImportChange struct {
	Field  string `json:"field"`
	Before any    `json:"before"`
	After  any    `json:"after"`
	Action string `json:"action"`
	Reason string `json:"reason"`
}

type ManualImportPlan struct {
	CandidateID        int64             `json:"candidateId"`
	Status             string            `json:"status"`
	Code               string            `json:"code,omitempty"`
	Reason             string            `json:"reason,omitempty"`
	TargetID           *int64            `json:"targetId"`
	CompanyName        string            `json:"companyName,omitempty"`
	Changes            []ImportChange    `json:"changes"`
	RolePaths          []string          `json:"rolePaths"`
	PossibleDuplicates []ImportDuplicate `json:"possibleDuplicates"`
	SourceURLs         []string          `json:"sourceUrls,omitempty"`
	UnmappedMetadata   map[string]any    `json:"unmappedMetadata,omitempty"`
}

type manualImportPrepared struct {
	plan                        ManualImportPlan
	job                         Job
	url, canonical, fingerprint string
	namespace, external         sql.NullString
	snapshot                    leafSnapshot
	leaf                        *leafCache
	mutation                    importMutation
}

func emptyManualImportPlan(id int64) ManualImportPlan {
	return ManualImportPlan{CandidateID: id, Status: "blocked", Changes: []ImportChange{}, RolePaths: []string{}, PossibleDuplicates: []ImportDuplicate{}}
}

var errManualRolesPending = errors.New("candidate leaf roles missing")
var errManualRolesUnresolved = errors.New("candidate leaf roles empty")

func manualImportError(err error) (string, string) {
	var duplicates *possibleImportDuplicates
	switch {
	case errors.As(err, &duplicates):
		return "possible_duplicate", "Найдены вакансии с таким же заголовком или близким описанием. Выберите карточку или явно создайте отдельную."
	case errors.Is(err, errManualRolesPending):
		return "roles_pending", "Сначала определите конечные роли по сохранённому тексту."
	case errors.Is(err, errManualRolesUnresolved):
		return "roles_unresolved", "Модель не выбрала конечные роли. Проверьте промт и справочник."
	case errors.Is(err, ErrSnapshotMissing), errors.Is(err, ErrExtractionMissing):
		return "text_pending", "Сначала загрузите и структурируйте полный текст."
	case errors.Is(err, ErrImportIdentityConflict):
		return "identity_conflict", "Существующие связи или владелец выбранной карточки противоречат импорту."
	case errors.Is(err, ErrImportBlocked):
		return "import_blocked", "Проверьте перенос старых вакансий компании и допустимое число ролей."
	case errors.Is(err, ErrCandidateChanged), errors.Is(err, apifysettings.ErrDisabled), errors.Is(err, sql.ErrNoRows):
		return "candidate_changed", "Кандидат, источник или настройки недоступны для ручного импорта."
	case errors.Is(err, ErrSnapshotInvalid), errors.Is(err, ErrLeafCacheAmbiguous), errors.Is(err, ErrExtractionCacheAmbiguous), errors.Is(err, ErrSnapshotAmbiguous):
		return "invalid_data", "Снимок или результаты обработки неоднозначны. Проверьте кандидата."
	default:
		return "", ""
	}
}

func readManualImportCandidate(ctx context.Context, tx *sql.Tx, generation string, id int64, settings Settings) (manualImportPrepared, error) {
	p := manualImportPrepared{plan: emptyManualImportPlan(id)}
	var company, agency sql.NullInt64
	var source, url, canonical, listing sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT company_id,agency_id,source_id,vacancy_url,canonical_url,source_url,source_namespace,external_job_id
		FROM vacancy_candidates WHERE id=? FOR UPDATE`, id).Scan(&company, &agency, &source, &url, &canonical, &listing, &p.namespace, &p.external); err != nil {
		return p, err
	}
	if !company.Valid || agency.Valid || !source.Valid || !url.Valid || !canonical.Valid || !slices.Contains([]string{"hh", "companySite", "getmatch"}, source.String) {
		return p, ErrCandidateChanged
	}
	p.job = Job{Generation: generation, Type: "assign_roles", CandidateID: &id, CompanyID: &company.Int64, SourceID: &source.String}
	p.url, p.canonical = url.String, canonical.String
	expected, err := importSourceURL(ctx, tx, p.job, settings)
	if err != nil {
		return p, err
	}
	if listing.String != expected || canonical.String != url.String || !validImportURL(url.String, expected, source.String) {
		return p, ErrCandidateChanged
	}
	if err := tx.QueryRowContext(ctx, "SELECT company_name FROM company_identity WHERE id=? FOR UPDATE", company.Int64).Scan(&p.plan.CompanyName); err != nil {
		return p, err
	}
	p.plan.SourceURLs = []string{p.url}
	full, err := ReadCandidateFullTextInput(ctx, tx, p.job, settings.OwnerName)
	if err != nil {
		return p, err
	}
	if full.Snapshot == nil {
		return p, ErrSnapshotMissing
	}
	refresh, err := candidateTextRefresh(CandidateStageInput(full))
	if err != nil {
		return p, err
	}
	if refresh {
		return p, ErrSnapshotMissing
	}
	p.snapshot, err = (LeafStageStore{Owner: settings.OwnerName}).read(ctx, tx, p.job)
	return p, err
}

func prepareManualImport(ctx context.Context, tx *sql.Tx, generation string, id int64, settings Settings, resolution ImportResolution) (manualImportPrepared, error) {
	p, err := readManualImportCandidate(ctx, tx, generation, id, settings)
	if err != nil {
		return p, err
	}
	p.leaf, err = readLeafCache(ctx, tx, p.snapshot)
	if err != nil {
		return p, err
	}
	if p.leaf == nil {
		return p, errManualRolesPending
	}
	if len(p.leaf.IDs) == 0 {
		return p, errManualRolesUnresolved
	}
	p.job.Type = "import_vacancy"
	m, err := prepareImportMutation(ctx, tx, p.job, p.plan.CompanyName, p.url, p.canonical, p.snapshot, p.leaf, &resolution)
	if err != nil {
		return p, err
	}
	p.mutation = m
	p.plan.UnmappedMetadata = importUnmappedMetadata(m.metadata, m.input.Level)
	rolePlan, err := prepareImportRoles(ctx, tx, m.target, p.leaf.IDs)
	if err != nil {
		return p, err
	}
	for _, id := range sortedImportRoleIDs(rolePlan.Result) {
		p.plan.RolePaths = append(p.plan.RolePaths, rolePlan.Paths[id])
	}
	p.plan.Status = "create"
	if m.target != 0 {
		p.plan.TargetID = &m.target
		p.plan.Status = "update"
	}
	for i, field := range importFields {
		f := m.plans[i]
		change := ImportChange{Field: field, Before: m.current[i], After: f.Value, Action: "unchanged"}
		if f.Changed {
			change.Action = "update"
		} else if !f.Managed && !importEmpty(m.incoming[i]) && m.incoming[i] != m.current[i] {
			change.Action, change.Reason = "protected", "Сохранено текущее значение."
		}
		p.plan.Changes = append(p.plan.Changes, change)
	}
	var linkedTarget *int64
	var linkedExtraction *string
	err = tx.QueryRowContext(ctx, "SELECT vacancy_id,extraction_id FROM vacancy_publication_sources WHERE candidate_id=? FOR UPDATE", id).Scan(&linkedTarget, &linkedExtraction)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return p, err
	}
	if linkedTarget != nil && *linkedTarget != m.target {
		return p, ErrImportIdentityConflict
	}
	if m.target != 0 && linkedExtraction != nil && *linkedExtraction == p.snapshot.ExtractCache.ID && !rolePlan.Changed {
		changed := false
		for _, field := range m.plans {
			changed = changed || field.Changed
		}
		for _, key := range m.keys {
			var existing int64
			err := tx.QueryRowContext(ctx, "SELECT vacancy_id FROM vacancy_publication_keys WHERE identity_key=? FOR UPDATE", key).Scan(&existing)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return p, err
			}
			changed = changed || existing != m.target
		}
		if !changed {
			p.plan.Status = "unchanged"
		}
	}
	p.fingerprint, err = canonicalHash([]any{generation, p.plan, p.snapshot.InputHash, p.snapshot.ExtractCache.ID,
		p.snapshot.Extraction.Snapshot.ID, p.leaf.ID, m.keys, m.plans, rolePlan, linkedTarget, linkedExtraction, resolution, p.namespace, p.external, p.canonical})
	return p, err
}

func sortedImportRoleIDs(roles map[int64]bool) []int64 {
	ids := make([]int64, 0, len(roles))
	for id := range roles {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}
