package parser

import (
	"context"
	"database/sql"
	"strings"

	"itmap/internal/aiproviders"
	"itmap/internal/relevance"
)

type RelevanceFactorEvaluator interface {
	EvaluateRelevanceFactors(context.Context, aiproviders.RelevanceFactorInput, aiproviders.Billing, func(context.Context) error) (aiproviders.RelevanceFactors, error)
}

type ManualRelevancePreview struct {
	VacancyID    int64  `json:"vacancyId"`
	Model        string `json:"model"`
	ResumeWeight int    `json:"resumeWeight"`
	relevance.Preview
}

func (s ManualRelevanceService) Preview(ctx context.Context, user string, id int64) (ManualRelevancePreview, error) {
	out := ManualRelevancePreview{}
	if s.DB == nil || s.Factors == nil || user == "" || id < 1 {
		return out, ErrJobInput
	}
	input, err := readManualRelevance(ctx, s.DB, user, id)
	if err != nil {
		return out, err
	}
	if input.rules == nil ||
		strings.TrimSpace(input.resume) == "" || strings.TrimSpace(input.title) == "" || strings.TrimSpace(input.body) == "" {
		return out, ErrJobInput
	}
	const task = "manual_relevance_preview"
	rules := input.rules
	check := input.check(user, id)
	fingerprint, err := input.fingerprint(user, id)
	if err != nil {
		return out, err
	}
	billing := &manualAIBilling{db: s.DB, task: task, check: func(ctx context.Context, tx *sql.Tx) error { return check(ctx, tx) }, fingerprint: fingerprint}
	factors, err := s.Factors.EvaluateRelevanceFactors(ctx, relevanceFactorsInput(input.resume, input.title, input.body, input.signals, nullableInt(input.from), nullableInt(input.to)),
		billing, func(ctx context.Context) error { return check(ctx, s.DB) })
	if err != nil {
		return out, err
	}
	if billing.receipt == 0 || factors.Model == "" {
		return out, ErrSnapshotInvalid
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err := lockManualRelevance(ctx, tx, check); err != nil {
		return out, err
	}
	result, err := tx.ExecContext(ctx, "UPDATE openrouter_ai_logs SET success=1,actual_model=?,error_code=NULL WHERE id=? AND task=? AND error_code=?", factors.Model, billing.receipt, task, billing.fingerprint)
	if err != nil {
		return out, err
	}
	if count, err := result.RowsAffected(); err != nil || count != 1 {
		return out, ErrSnapshotInvalid
	}
	if err = tx.Commit(); err != nil {
		return out, err
	}
	out.VacancyID, out.Model, out.ResumeWeight = id, factors.Model, rules.ResumeWeight
	out.Preview = factors.Apply(rules.Rules)
	return out, nil
}
