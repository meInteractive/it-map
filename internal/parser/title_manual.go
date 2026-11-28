package parser

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"itmap/internal/aiproviders"
)

type ManualTitleClassifier interface {
	ClassifyTitles(context.Context, string, []aiproviders.TitleRole, aiproviders.Billing, func(context.Context) error) (aiproviders.TitleResult, error)
}

type ManualTitleService struct {
	DB         *sql.DB
	Classifier ManualTitleClassifier
}

type ManualTitleDecision struct {
	aiproviders.TitleDecision
	PromptVersion string `json:"promptVersion"`
}

type ManualTitleResult struct {
	Title             string                    `json:"title"`
	CheckedRoleIDs    []int64                   `json:"checkedRoleIds"`
	Model             *string                   `json:"model"`
	RequestedModel    string                    `json:"requestedModel,omitempty"`
	Results           []ManualTitleDecision     `json:"results"`
	Accepted          *bool                     `json:"accepted"`
	Status            string                    `json:"status"`
	DurationMS        int64                     `json:"durationMs"`
	RequestDurationMS *int64                    `json:"requestDurationMs"`
	CostUSD           *float64                  `json:"costUsd"`
	CostRUB           *float64                  `json:"costRub"`
	RUBPerUSD         int                       `json:"rubPerUsd"`
	Error             *aiproviders.ServiceError `json:"error,omitempty"`
}

func ValidateManualTitle(title string) (string, error) {
	if !utf8.ValidString(title) || strings.ContainsRune(title, 0) || utf8.RuneCountInString(title) > 500 || jsStageTrim(title) == "" {
		return "", ErrJobInput
	}
	return jsStageTrim(title), nil
}

type titleSettingsQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func readManualTitleRoles(ctx context.Context, q titleSettingsQuery) (string, []aiproviders.TitleRole, error) {
	rows, err := q.QueryContext(ctx, `SELECT g.generation,r.id,r.name,c.markdown,c.revision FROM app_runtime_generation g
		LEFT JOIN (vacancy_roles r JOIN vacancy_role_classification c ON c.role_id=r.id AND c.parsing_enabled=1)
		ON r.parent_id IS NULL WHERE g.id=1 ORDER BY r.sort_order,r.id`)
	if err != nil {
		return "", nil, err
	}
	defer rows.Close()
	var generation string
	var roles []aiproviders.TitleRole
	for rows.Next() {
		var id, revision sql.NullInt64
		var name, markdown sql.NullString
		if err := rows.Scan(&generation, &id, &name, &markdown, &revision); err != nil {
			return "", nil, err
		}
		if id.Valid && jsStageTrim(markdown.String) != "" {
			roles = append(roles, aiproviders.TitleRole{RoleID: id.Int64, Name: name.String, Markdown: markdown.String, Revision: revision.Int64})
		}
	}
	if err := rows.Err(); err != nil {
		return "", nil, err
	}
	if generation == "" {
		return "", nil, ErrSettingsStorage
	}
	return generation, roles, nil
}

func (s ManualTitleService) TestTitle(ctx context.Context, title string) (ManualTitleResult, error) {
	started := time.Now()
	title, err := ValidateManualTitle(title)
	if err != nil {
		return ManualTitleResult{}, err
	}
	if s.DB == nil || s.Classifier == nil {
		return ManualTitleResult{}, ErrSettingsStorage
	}
	generation, roles, err := readManualTitleRoles(ctx, s.DB)
	if err != nil {
		return ManualTitleResult{}, err
	}
	result := ManualTitleResult{Title: title, Status: "no_active_roles", CheckedRoleIDs: []int64{}, Results: []ManualTitleDecision{}, RUBPerUSD: 85}
	for _, role := range roles {
		result.CheckedRoleIDs = append(result.CheckedRoleIDs, role.RoleID)
	}
	if len(roles) == 0 {
		result.DurationMS = time.Since(started).Milliseconds()
		return result, nil
	}
	check := func(ctx context.Context, q titleSettingsQuery) error {
		g, current, err := readManualTitleRoles(ctx, q)
		if err != nil {
			return err
		}
		if generation != g {
			return aiproviders.ErrGeneration
		}
		if !reflect.DeepEqual(roles, current) {
			return ErrCandidateChanged
		}
		return nil
	}
	hash, err := canonicalHash([]any{generation, title, roles})
	if err != nil {
		return ManualTitleResult{}, err
	}
	billing := &manualAIBilling{db: s.DB, task: "manual_title", fingerprint: "inflight:" + hash,
		check: func(ctx context.Context, tx *sql.Tx) error { return check(ctx, tx) }}
	requestStarted := time.Now()
	out, failure := s.Classifier.ClassifyTitles(ctx, title, roles, billing, func(ctx context.Context) error { return check(ctx, s.DB) })
	if ctx.Err() != nil {
		return ManualTitleResult{}, ctx.Err()
	}
	if errors.Is(failure, aiproviders.ErrGeneration) {
		return ManualTitleResult{}, failure
	}
	if out.Model != "" {
		result.Model = &out.Model
		elapsed := time.Since(requestStarted).Milliseconds()
		result.RequestDurationMS = &elapsed
	}
	result.CostUSD = out.CostUSD
	if out.CostUSD != nil {
		rub := *out.CostUSD * float64(result.RUBPerUSD)
		result.CostRUB = &rub
	}
	if failure == nil && billing.receipt != 0 {
		if _, err := s.DB.ExecContext(ctx, "UPDATE openrouter_ai_logs SET success=1,actual_model=?,error_code=NULL WHERE id=? AND task=? AND error_code=?", out.Model, billing.receipt, billing.task, billing.fingerprint); err != nil {
			return ManualTitleResult{}, err
		}
	}
	result.applyTitleDecisions(roles, out.Results, failure)
	result.DurationMS = time.Since(started).Milliseconds()
	return result, nil
}

func (r *ManualTitleResult) applyTitleDecisions(roles []aiproviders.TitleRole, decisions []aiproviders.TitleDecision, failure error) {
	byID := make(map[int64]aiproviders.TitleDecision, len(decisions))
	for _, decision := range decisions {
		byID[decision.RoleID] = decision
	}
	if failure != nil {
		r.RequestedModel = aiproviders.JEVModelID
		if !errors.As(failure, &r.Error) {
			r.Error = &aiproviders.ServiceError{Code: "internal", Message: "Не удалось выполнить классификацию."}
			if errors.Is(failure, ErrCandidateChanged) {
				r.Error = &aiproviders.ServiceError{Code: "changed", Message: "Промты или направления изменились. Повторите проверку."}
			}
		}
	}
	complete, matched := true, false
	for _, role := range roles {
		decision, ok := byID[role.RoleID]
		if failure != nil || !ok {
			technical := r.Error
			if technical == nil {
				technical = &aiproviders.ServiceError{Code: "invalid_output", Message: "Решение для роли не получено."}
			}
			decision = aiproviders.TitleDecision{RoleID: role.RoleID, Name: role.Name, PromptRevision: role.Revision, Error: technical}
		}
		complete = complete && decision.Error == nil && decision.Decision != nil
		matched = matched || (decision.Error == nil && decision.Decision != nil && *decision.Decision == "match")
		r.Results = append(r.Results, ManualTitleDecision{decision, stageHash(role.Markdown)})
	}
	r.Status = "incomplete"
	if complete {
		r.Status = "complete"
	}
	if complete || matched {
		r.Accepted = &matched
	}
}
