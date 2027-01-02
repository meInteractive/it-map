package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"

	"itmap/internal/aiproviders"
	"itmap/internal/backup"
	"itmap/internal/profiles"
)

var ErrRelevanceChanged = errors.New("vacancy relevance dependencies changed")

// RelevanceStageStore записывает персональную оценку только для владельца цикла.
type RelevanceStageStore struct{ Owner string }

func (s RelevanceStageStore) Prepare(ctx context.Context, tx *sql.Tx, j Job) (AIStagePlan, error) {
	if j.Type != "score_relevance" {
		return AIStagePlan{}, ErrJobInput
	}
	x, err := readRelevanceSnapshot(ctx, tx, j, s.Owner)
	if err != nil {
		return AIStagePlan{}, err
	}
	plan := AIStagePlan{Request: aiproviders.GenerationRequest{Task: "relevance"}, Config: x.Config, provenance: x}
	if stageHash(x.BaseKey) != j.DedupeKey {
		return AIStagePlan{}, ErrRelevanceChanged
	}
	if x.Score.Valid {
		var raw []byte
		err = tx.QueryRowContext(ctx, "SELECT result_json FROM scheduler_attempts WHERE job_id=? AND status='completed' ORDER BY finished_at DESC,id DESC LIMIT 1 FOR UPDATE", j.ID).Scan(&raw)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return AIStagePlan{}, ErrSettingsStorage
		}
		if errors.Is(err, sql.ErrNoRows) && x.Signals != nil {
			return AIStagePlan{}, ErrRelevanceChanged
		}
		if err == nil {
			var receipt struct {
				BaseHash  string `json:"relevanceInputHash"`
				RolesHash string `json:"relevanceRolesHash"`
				Formula   *int64 `json:"relevanceFormulaRevision"`
			}
			if json.Unmarshal(raw, &receipt) != nil {
				return AIStagePlan{}, ErrRelevanceChanged
			}
			if receipt.Formula != nil && (x.Rules == nil || x.Rules.Revision != *receipt.Formula) {
				return AIStagePlan{}, ErrRelevanceChanged
			}
			if (x.Signals != nil || receipt.BaseHash != "") && (receipt.BaseHash != x.BaseHash || receipt.RolesHash != x.RolesHash) {
				return AIStagePlan{}, ErrRelevanceChanged
			}
		}
		content, _ := json.Marshal(map[string]int64{"relevance": x.Score.Int64})
		plan.Cached = &AIStageOutput{Generation: aiproviders.AIResult{Model: "cached", Message: aiproviders.Message{Content: string(content)}}}
		return plan, nil
	}
	if !x.Eligible {
		return AIStagePlan{}, ErrRelevanceChanged
	}
	plan.Request, err = prepareRelevanceRequest(x.Prompt, x.Resume, x.Title, x.Markdown, x.SalaryFrom, x.SalaryTo, x.Signals)
	if err != nil {
		return AIStagePlan{}, err
	}
	if x.Rules != nil {
		plan.Request.RelevanceFormula = &aiproviders.RelevanceFormulaRequest{
			Input: relevanceFactorsInput(x.Resume, x.Title, x.Markdown, x.Signals, x.SalaryFrom, x.SalaryTo),
			Rules: x.Rules.Rules,
		}
	}
	return plan, nil
}
func (s RelevanceStageStore) Revalidate(ctx context.Context, tx *sql.Tx, j Job, plan AIStagePlan) error {
	old, ok := plan.provenance.(relevanceSnapshot)
	if !ok {
		return ErrJobInput
	}
	current, err := readRelevanceSnapshot(ctx, tx, j, s.Owner)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(current, old) {
		return ErrRelevanceChanged
	}
	if stageHash(current.BaseKey) != j.DedupeKey || !current.Score.Valid && !current.Eligible {
		return ErrRelevanceChanged
	}
	return nil
}
func (s RelevanceStageStore) Save(ctx context.Context, tx *sql.Tx, j Job, plan AIStagePlan, out AIStageOutput) error {
	x, ok := plan.provenance.(relevanceSnapshot)
	if !ok || x.Score.Valid || out.Generation.Model == "" {
		return ErrJobInput
	}
	score, valid := parseRelevanceAnswer(out.Generation.Message.Content)
	if !valid {
		return ErrSnapshotInvalid
	}
	_, _, err := profiles.SaveResumeScore(ctx, tx, x.Owner, x.VacancyID, x.Item, score)
	return err
}

// Abort проверяет принадлежность плана: Prepare не создаёт отдельные leases.
func (s RelevanceStageStore) Abort(_ context.Context, _ *sql.Tx, _ Job, plan AIStagePlan) error {
	if _, ok := plan.provenance.(relevanceSnapshot); !ok {
		return ErrJobInput
	}
	return nil
}

// enqueueVacancyRelevance вызывается после импорта в той же транзакции.
func enqueueVacancyRelevance(ctx context.Context, tx *sql.Tx, j Job, owner string) error {
	list, err := profiles.ReadResumeCollection(ctx, tx, owner)
	if err != nil {
		return ErrSettingsStorage
	}
	for _, item := range list.Items {
		if jsStageTrim(item.Markdown) == "" {
			continue
		}
		target := j
		target.Type = "score_relevance"
		target.Payload, _ = json.Marshal(map[string]int{"resumeId": item.ID})
		if err := enqueueResumeRelevance(ctx, tx, target, owner); err != nil {
			return err
		}
	}
	return nil
}
func enqueueResumeRelevance(ctx context.Context, tx *sql.Tx, j Job, owner string) error {
	x, err := readRelevanceSnapshot(ctx, tx, j, owner)
	if err != nil {
		return err
	}
	if !x.Eligible {
		return nil
	}
	row, err := readSettingsRow(ctx, tx, true)
	if err != nil {
		return ErrSettingsStorage
	}
	view, err := settingsView(ctx, tx, row)
	if err != nil {
		return ErrSettingsStorage
	}
	var settings Settings
	if json.Unmarshal(view.PublicJSON(), &settings) != nil || !settings.Enabled || settings.OwnerName != owner {
		return ErrCandidateChanged
	}
	priority, ok := settings.Priorities["score_relevance"]
	if !ok || priority < 0 || priority > 100 {
		return ErrSettingsStorage
	}
	fields := map[string]any{"vacancyId": x.VacancyID, "ownerName": owner}
	if x.Item.ID > 1 {
		fields["resumeId"] = x.Item.ID
	}
	if isFirecrawlSource(*j.SourceID) {
		fields["firecrawlVersion"] = 1
	}
	payload, err := json.Marshal(fields)
	if err != nil {
		return ErrJobInput
	}
	payload, err = backup.StringifyParsedJSON(payload)
	if err != nil {
		return ErrJobInput
	}
	id, err := stageToken()
	if err != nil {
		return err
	}
	now, err := runClock(ctx, tx)
	if err != nil {
		return ErrSettingsStorage
	}
	dedupe := stageHash(x.Key)
	_, err = tx.ExecContext(ctx, `INSERT INTO scheduler_jobs(id,generation,dedupe_key,type,company_id,agency_id,candidate_id,source_id,payload,priority,run_after,max_attempts,created_at,updated_at) VALUES(?,?,?,'score_relevance',?,?,?,?,?,?,?,4,?,?) ON DUPLICATE KEY UPDATE id=id`, id, j.Generation, dedupe, j.CompanyID, j.AgencyID, j.CandidateID, *j.SourceID, string(payload), priority, now, now, now)
	if err != nil {
		return ErrSettingsStorage
	}
	var kind, source string
	var company, candidate sql.NullInt64
	var agency sql.NullInt64
	var stored []byte
	err = tx.QueryRowContext(ctx, "SELECT type,company_id,agency_id,candidate_id,source_id,payload FROM scheduler_jobs WHERE generation=? AND dedupe_key=? FOR UPDATE", j.Generation, dedupe).Scan(&kind, &company, &agency, &candidate, &source, &stored)
	if err != nil {
		return ErrSettingsStorage
	}
	// One vacancy may be linked by both providers. Existing scoring for the
	// same vacancy and owner can satisfy the other publication's handoff.
	if source != *j.SourceID && (source == "hh" || isFirecrawlSource(source)) &&
		kind == "score_relevance" && matchesOwner(j, company, agency) && candidate.Valid {
		var existing struct {
			VacancyID int64  `json:"vacancyId"`
			Owner     string `json:"ownerName"`
		}
		var linked bool
		if json.Unmarshal(stored, &existing) == nil && existing.VacancyID == x.VacancyID && existing.Owner == owner {
			err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM vacancy_candidates WHERE id=? AND company_id<=>? AND agency_id<=>? AND source_id=? AND main_vacancy_id=?)",
				candidate.Int64, j.CompanyID, j.AgencyID, source, x.VacancyID).Scan(&linked)
			if err != nil {
				return ErrSettingsStorage
			}
			if linked {
				return nil
			}
		}
	}
	stored, err = backup.StringifyParsedJSON(stored)
	if err != nil || kind != "score_relevance" || !matchesOwner(j, company, agency) || !candidate.Valid || candidate.Int64 != x.CandidateID || source != *j.SourceID || string(stored) != string(payload) {
		return ErrRelevanceChanged
	}
	return nil
}
