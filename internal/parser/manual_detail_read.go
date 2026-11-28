package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"itmap/internal/aiproviders"
)

var ErrDetailMissing = errors.New("candidate or detail batch not found")

type ManualDetailCandidate struct {
	ID           int64   `json:"id"`
	Title        string  `json:"titleRaw"`
	Company      *string `json:"companyName"`
	CompanyRaw   string  `json:"companyNameRaw"`
	URL          *string `json:"vacancyUrl"`
	RawState     *string `json:"rawState"`
	ExtractionID *string `json:"extractionId"`
}

type manualDetailRole struct {
	ID       int64   `json:"roleId"`
	Name     string  `json:"name"`
	Decision *string `json:"decision"`
}

type manualDetailSnapshot struct {
	ID          string   `json:"id"`
	Hash        string   `json:"content_hash"`
	Status      string   `json:"content_status"`
	FetchedAt   string   `json:"fetched_at"`
	Diagnostics string   `json:"diagnostics"`
	Mode        string   `json:"firecrawl_mode"`
	Credits     *float64 `json:"firecrawl_credits"`
	FinalURL    string   `json:"final_url"`
}

type manualDetailExtraction struct {
	ID           string          `json:"id"`
	Provider     string          `json:"provider"`
	Model        *string         `json:"model_id"`
	ProcessedAt  string          `json:"processed_at"`
	Duration     int64           `json:"duration_ms"`
	Cost         *float64        `json:"cost_usd"`
	InputTokens  *int64          `json:"input_tokens"`
	OutputTokens *int64          `json:"output_tokens"`
	Status       string          `json:"status"`
	ErrorCode    *string         `json:"error_code"`
	Diagnostics  string          `json:"diagnostics"`
	Data         *string         `json:"extracted_data"`
	Parsed       json.RawMessage `json:"extractedData,omitempty"`
}

type manualDetailHistory struct {
	Snapshots   []manualDetailSnapshot   `json:"snapshots"`
	Extractions []manualDetailExtraction `json:"extractions"`
}

type ManualDetailView struct {
	Candidate  ManualDetailCandidate   `json:"candidate"`
	Roles      []manualDetailRole      `json:"currentResults"`
	Accepted   bool                    `json:"accepted"`
	Eligible   bool                    `json:"eligible"`
	Ready      bool                    `json:"readyForImport"`
	RawStatus  string                  `json:"rawStatus"`
	LLMStatus  string                  `json:"llmStatus"`
	Markdown   *string                 `json:"markdown"`
	Snapshot   *manualDetailSnapshot   `json:"snapshot"`
	Extraction *manualDetailExtraction `json:"extraction"`
	FetchError map[string]any          `json:"fetchError"`
	LLMError   *manualDetailExtraction `json:"llmError"`
	History    manualDetailHistory     `json:"history"`
}

type ManualDetailDashboard struct {
	Statistics map[string]int          `json:"statistics"`
	Candidates []ManualDetailCandidate `json:"candidates"`
	Jobs       []ManualDetailBatch     `json:"jobs"`
}

const manualDetailProjection = `WITH active AS (
	SELECT r.id AS role_id,r.name,SHA2(p.markdown,256) AS prompt_version
	FROM vacancy_roles r JOIN vacancy_role_classification p ON p.role_id=r.id
	WHERE r.parent_id IS NULL AND p.parsing_enabled=1 AND ` + activeClassificationPromptSQL + `
), items AS (
	SELECT c.id,c.title_raw,COALESCE(i.company_name,a.agency_name) AS company_name,
	c.company_name_raw,c.vacancy_url,
	(SELECT s.id FROM vacancy_raw_snapshots s WHERE s.candidate_id=c.id AND s.source_url=c.vacancy_url ORDER BY s.created_at DESC,s.id DESC LIMIT 1) AS snapshot_id,
	(SELECT f.status FROM vacancy_content_fetches f WHERE f.candidate_id=c.id AND f.source_url=c.vacancy_url ORDER BY f.started_at DESC,f.id DESC LIMIT 1) AS fetch_status
	FROM vacancy_candidates c LEFT JOIN company_identity i ON i.id=c.company_id LEFT JOIN agency_identity a ON a.id=c.agency_id
	WHERE c.main_vacancy_id IS NULL AND EXISTS(SELECT 1 FROM active a WHERE (` + currentTitleDecision + `)='match')
), detail AS (
	SELECT p.*,s.content_status,
	(SELECT e.id FROM vacancy_extractions e WHERE e.candidate_id=p.id AND e.snapshot_id=s.id AND e.config_hash=? AND e.prompt_version=? AND e.schema_version=? AND e.status='success' ORDER BY e.processed_at DESC,e.id DESC LIMIT 1) AS extraction_id,
	(SELECT e.status FROM vacancy_extractions e WHERE e.candidate_id=p.id AND e.snapshot_id=s.id AND e.config_hash=? AND e.prompt_version=? AND e.schema_version=? ORDER BY e.processed_at DESC,e.id DESC LIMIT 1) AS extraction_status
	FROM items p LEFT JOIN vacancy_raw_snapshots s ON s.id=p.snapshot_id
) `

func (r ManualDetailRepository) ReadDetails(ctx context.Context) (ManualDetailDashboard, error) {
	out := ManualDetailDashboard{Statistics: map[string]int{}, Candidates: []ManualDetailCandidate{}, Jobs: []ManualDetailBatch{}}
	if r.DB == nil {
		return out, ErrSettingsStorage
	}
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	config, err := readExtractionSettings(ctx, tx, extractionSnapshot{}, false)
	if err != nil {
		return out, err
	}
	args := []any{aiproviders.JEVModelID, config.ConfigHash, config.PromptHash, ExtractionSchemaVersion, config.ConfigHash, config.PromptHash, ExtractionSchemaVersion}
	var accepted, pendingFetch, loaded, pendingLLM, extracted, fetchErrors, llmErrors int
	err = tx.QueryRowContext(ctx, manualDetailProjection+`SELECT COUNT(*),
	COALESCE(SUM(content_status IS NULL OR content_status<>'valid'),0),COALESCE(SUM(content_status='valid'),0),
	COALESCE(SUM(content_status='valid' AND extraction_id IS NULL),0),COALESCE(SUM(content_status='valid' AND extraction_id IS NOT NULL),0),
	COALESCE(SUM(fetch_status='error'),0),COALESCE(SUM(extraction_status='error'),0) FROM detail`, args...).Scan(
		&accepted, &pendingFetch, &loaded, &pendingLLM, &extracted, &fetchErrors, &llmErrors)
	if err != nil {
		return out, err
	}
	out.Statistics = map[string]int{"accepted": accepted, "pendingFetch": pendingFetch, "textLoaded": loaded, "pendingLLM": pendingLLM, "extracted": extracted, "ready": extracted, "fetchErrors": fetchErrors, "llmErrors": llmErrors}
	rows, err := tx.QueryContext(ctx, manualDetailProjection+`SELECT id,title_raw,company_name,company_name_raw,vacancy_url,content_status,extraction_id FROM detail ORDER BY id DESC LIMIT 50`, args...)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var item ManualDetailCandidate
		if err = rows.Scan(&item.ID, &item.Title, &item.Company, &item.CompanyRaw, &item.URL, &item.RawState, &item.ExtractionID); err != nil {
			break
		}
		out.Candidates = append(out.Candidates, item)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return out, err
	}
	out.Jobs, err = readDetailBatches(ctx, tx, "")
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (r ManualDetailRepository) ReadDetail(ctx context.Context, id int64) (ManualDetailView, error) {
	var out ManualDetailView
	out.Roles = []manualDetailRole{}
	out.History = manualDetailHistory{Snapshots: []manualDetailSnapshot{}, Extractions: []manualDetailExtraction{}}
	out.RawStatus, out.LLMStatus = "missing", "pending"
	if r.DB == nil {
		return out, ErrSettingsStorage
	}
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var linked, companyID *int64
	var source string
	err = tx.QueryRowContext(ctx, `SELECT c.id,c.title_raw,COALESCE(i.company_name,a.agency_name),c.company_name_raw,c.vacancy_url,
	c.main_vacancy_id,c.company_id,COALESCE(c.source_id,'')
	FROM vacancy_candidates c LEFT JOIN company_identity i ON i.id=c.company_id LEFT JOIN agency_identity a ON a.id=c.agency_id WHERE c.id=?`, id).
		Scan(&out.Candidate.ID, &out.Candidate.Title, &out.Candidate.Company, &out.Candidate.CompanyRaw, &out.Candidate.URL, &linked, &companyID, &source)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrDetailMissing
	}
	if err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, `WITH active AS (
		SELECT r.id role_id,r.name,SHA2(p.markdown,256) prompt_version FROM vacancy_roles r
		JOIN vacancy_role_classification p ON p.role_id=r.id WHERE r.parent_id IS NULL AND p.parsing_enabled=1 AND `+activeClassificationPromptSQL+`
	) SELECT a.role_id,a.name,(`+currentTitleDecision+`) FROM vacancy_candidates c CROSS JOIN active a WHERE c.id=? ORDER BY a.role_id`, aiproviders.JEVModelID, id)
	if err != nil {
		return out, err
	}
	complete := true
	for rows.Next() {
		var role manualDetailRole
		if err = rows.Scan(&role.ID, &role.Name, &role.Decision); err != nil {
			break
		}
		complete = complete && role.Decision != nil
		out.Accepted = out.Accepted || (role.Decision != nil && *role.Decision == "match")
		out.Roles = append(out.Roles, role)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return out, err
	}
	if out.Candidate.URL != nil && source != "" {
		out.Eligible = out.Accepted && complete && linked == nil && companyID != nil && validExtractionURL(*out.Candidate.URL) && (source == "hh" || isFirecrawlSource(source))
		if err = loadManualDetailHistory(ctx, tx, id, *out.Candidate.URL, source, &out); err != nil {
			return out, err
		}
	}
	return out, tx.Commit()
}

func loadManualDetailHistory(ctx context.Context, tx *sql.Tx, id int64, url, source string, out *ManualDetailView) error {
	rows, err := tx.QueryContext(ctx, `SELECT id,content_hash,content_status,fetched_at,diagnostics,firecrawl_mode,firecrawl_credits,final_url
	FROM vacancy_raw_snapshots WHERE candidate_id=? ORDER BY created_at DESC,id DESC LIMIT 100`, id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var s manualDetailSnapshot
		if err = rows.Scan(&s.ID, &s.Hash, &s.Status, &s.FetchedAt, &s.Diagnostics, &s.Mode, &s.Credits, &s.FinalURL); err != nil {
			break
		}
		out.History.Snapshots = append(out.History.Snapshots, s)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return err
	}
	snapshot, err := readRawSnapshot(ctx, tx, id, url, source, false)
	if err == nil {
		out.Markdown = &snapshot.Markdown
		out.RawStatus = "loaded"
		for _, s := range out.History.Snapshots {
			if s.ID == snapshot.ID {
				out.Snapshot = &s
				break
			}
		}
	} else if !errors.Is(err, ErrSnapshotMissing) && !errors.Is(err, ErrSnapshotInvalid) && !errors.Is(err, ErrSnapshotAmbiguous) {
		return err
	}
	var fetchStatus, message string
	var fetchCode *string
	err = tx.QueryRowContext(ctx, `SELECT status,error_code,message FROM vacancy_content_fetches WHERE candidate_id=? AND source_url=? ORDER BY started_at DESC,id DESC LIMIT 1`, id, url).
		Scan(&fetchStatus, &fetchCode, &message)
	if err == nil && fetchStatus == "error" {
		out.FetchError = map[string]any{"message": message, "error_code": fetchCode}
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	config, err := readExtractionSettings(ctx, tx, extractionSnapshot{}, false)
	if err != nil {
		return err
	}
	rows, err = tx.QueryContext(ctx, `SELECT id,provider,model_id,processed_at,duration_ms,cost_usd,input_tokens,output_tokens,status,error_code,diagnostics,extracted_data,
	(snapshot_id=? AND config_hash=? AND prompt_version=? AND schema_version=?) FROM vacancy_extractions WHERE candidate_id=? ORDER BY processed_at DESC,id DESC LIMIT 100`,
		snapshot.ID, config.ConfigHash, config.PromptHash, ExtractionSchemaVersion, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var e manualDetailExtraction
		var current bool
		if err := rows.Scan(&e.ID, &e.Provider, &e.Model, &e.ProcessedAt, &e.Duration, &e.Cost, &e.InputTokens, &e.OutputTokens, &e.Status, &e.ErrorCode, &e.Diagnostics, &e.Data, &current); err != nil {
			return err
		}
		out.History.Extractions = append(out.History.Extractions, e)
		if !current || out.Extraction != nil {
			continue
		}
		if e.Status == "success" && e.Data != nil && json.Valid([]byte(*e.Data)) {
			normalized, err := NormalizeExtraction(*e.Data, snapshot.Markdown)
			if err == nil && len(normalized.Corrections) == 0 {
				e.Parsed = json.RawMessage(*e.Data)
				out.Extraction = &e
				out.LLMStatus, out.Ready = "extracted", out.Eligible
				out.LLMError = nil
			}
		} else if e.Status == "error" && out.LLMError == nil {
			out.LLMError = &e
		}
	}
	return rows.Err()
}

type ManualDetailBatchItem struct {
	manualDetailItem
	Outcome  string          `json:"outcome"`
	Attempts int64           `json:"attempts"`
	Error    json.RawMessage `json:"error"`
}
type ManualDetailBatch struct {
	ID        string                  `json:"id"`
	State     string                  `json:"state"`
	Reason    string                  `json:"reason"`
	CreatedAt time.Time               `json:"createdAt"`
	Duration  int64                   `json:"durationMs"`
	Selected  int                     `json:"selected"`
	Completed int                     `json:"completed"`
	CanResume bool                    `json:"canResume"`
	Items     []ManualDetailBatchItem `json:"items"`
}

const detailFirecrawlEventID = `CONCAT('go-scrape:',SHA2(CONCAT(j.generation,CHAR(0),j.id,CHAR(0),'company-detail-v1'),256))`

const retryableDetailJob = `(` + retryableClassificationJob + `)
	AND NOT EXISTS(SELECT 1 FROM firecrawl_usage_events f WHERE f.id=` + detailFirecrawlEventID + `)
	AND j.reason_code NOT IN ('current_paid_unknown','historical_paid_unknown','firecrawl_reserved')`

func (r ManualDetailRepository) ReadDetailBatch(ctx context.Context, id string) (ManualDetailBatch, error) {
	if r.DB == nil {
		return ManualDetailBatch{}, ErrSettingsStorage
	}
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return ManualDetailBatch{}, err
	}
	defer tx.Rollback()
	batches, err := readDetailBatches(ctx, tx, id)
	if err != nil {
		return ManualDetailBatch{}, err
	}
	if len(batches) == 0 {
		return ManualDetailBatch{}, ErrDetailMissing
	}
	return batches[0], tx.Commit()
}

func readDetailBatches(ctx context.Context, tx *sql.Tx, id string) ([]ManualDetailBatch, error) {
	query := `SELECT j.id,j.state,j.reason,j.created_at,j.duration_ms,j.items_json FROM vacancy_detail_jobs j
	JOIN app_runtime_generation g ON g.id=1 AND g.generation=j.generation`
	var args []any
	if id != "" {
		query += " WHERE j.id=?"
		args = append(args, id)
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY j.created_at DESC,j.id DESC LIMIT 20", args...)
	if err != nil {
		return nil, err
	}
	batches := []ManualDetailBatch{}
	for rows.Next() {
		var b ManualDetailBatch
		var created int64
		var raw []byte
		if err = rows.Scan(&b.ID, &b.State, &b.Reason, &created, &b.Duration, &raw); err != nil {
			break
		}
		b.CreatedAt = time.UnixMilli(created).UTC()
		if err = json.Unmarshal(raw, &b.Items); err != nil {
			break
		}
		b.Selected = len(b.Items)
		for _, item := range b.Items {
			if item.Outcome == "complete" {
				b.Completed++
			}
		}
		batches = append(batches, b)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return nil, err
	}
	for i := range batches {
		if err := batches[i].loadSchedulerDetails(ctx, tx); err != nil {
			return nil, err
		}
	}
	return batches, nil
}

func (b *ManualDetailBatch) loadSchedulerDetails(ctx context.Context, tx *sql.Tx) error {
	if len(b.Items) == 0 || b.Items[0].JobID == "" {
		return nil
	}
	ids := []string{}
	for _, item := range b.Items {
		ids = append(ids, item.JobID)
		if item.NextID != "" {
			ids = append(ids, item.NextID)
		}
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT j.id,j.status,j.reason_code,j.attempts,(`+retryableDetailJob+`),
	COALESCE((SELECT SUM(GREATEST(0,COALESCE(a.finished_at,a.started_at)-a.started_at)) FROM scheduler_attempts a WHERE a.job_id=j.id),0)
	FROM JSON_TABLE(?,'$[*]' COLUMNS(job_id VARCHAR(36) PATH '$')) i JOIN scheduler_jobs j ON BINARY j.id=BINARY i.job_id
	JOIN app_runtime_generation g ON g.id=1 AND g.generation=j.generation
	WHERE JSON_UNQUOTE(JSON_EXTRACT(j.payload,'$.detailBatchId'))=?`, string(raw), b.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	type jobState struct {
		status, code       string
		attempts, duration int64
		retryable          bool
	}
	states := map[string]jobState{}
	b.State, b.Reason = "queued", ""
	for rows.Next() {
		var id string
		var x jobState
		if err := rows.Scan(&id, &x.status, &x.code, &x.attempts, &x.retryable, &x.duration); err != nil {
			return err
		}
		states[id] = x
		b.Duration += x.duration
	}
	if err := rows.Err(); err != nil {
		return err
	}
	var running, pending bool
	for i := range b.Items {
		item := &b.Items[i]
		first := states[item.JobID]
		last := first
		item.Attempts = first.attempts
		if first.status == "completed" && item.NextID != "" {
			last = states[item.NextID]
			item.Attempts += last.attempts
		}
		switch last.status {
		case "running":
			item.Outcome = "running"
			running = true
		case "pending":
			item.Outcome = "queued"
			pending = true
		case "completed":
			item.Outcome = "complete"
			b.Completed++
		default:
			item.Outcome = "error"
			b.CanResume = b.CanResume || last.retryable
			item.Error, _ = json.Marshal(map[string]string{"code": last.code, "message": "Не удалось завершить этап обработки."})
		}
	}
	switch {
	case running:
		b.State = "running"
	case pending:
		b.State = "queued"
	case b.Completed == b.Selected:
		b.State = "completed"
	default:
		b.State = "paused"
	}
	return nil
}
