package profiles

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"itmap/internal/dbretry"
	"itmap/internal/relevance"
)

// Зарезервированная запись настроек входит в существующий экспорт v39.
const relevanceRulesKey = "config:vacancy-relevance"

type RelevanceRules struct {
	relevance.Rules
	Revision            int64 `json:"revision"`
	preserveHardPenalty bool
}

func ReadRelevanceRules(ctx context.Context, q profileRowQueryer) (RelevanceRules, error) {
	row, err := readResumeRow(ctx, q, relevanceRulesKey)
	if errors.Is(err, sql.ErrNoRows) {
		return RelevanceRules{Rules: relevance.DefaultRules()}, nil
	}
	if err != nil {
		return RelevanceRules{}, err
	}
	rules := relevance.DefaultRules()
	if err := json.Unmarshal([]byte(row.ResumeMD), &rules); err != nil || !rules.Valid() {
		return RelevanceRules{}, ErrUnavailable
	}
	return RelevanceRules{Rules: rules, Revision: row.Revision}, nil
}

func (r Repository) RelevanceRules(ctx context.Context) (RelevanceRules, error) {
	if r.DB == nil {
		return RelevanceRules{}, ErrUnavailable
	}
	return ReadRelevanceRules(ctx, r.DB)
}

func ParseRelevanceRules(raw []byte, length int64) (RelevanceRules, error) {
	const message = "Укажите долю резюме от 0 до 100 и штрафы от 0 до 20 целыми числами."
	fields, err := decodeObject(raw, length, 4096, []string{"resumeWeight", "softPenalty", "skillPenalty", "hardPenalty", "revision"}, message)
	if err != nil {
		return RelevanceRules{}, err
	}
	var resume, soft, skill, hard *int
	rawHard, hasHard := fields["hardPenalty"]
	revision, ok := revisionField(fields)
	if !ok || revision >= MaxSafeRevision ||
		json.Unmarshal(fields["resumeWeight"], &resume) != nil || resume == nil ||
		json.Unmarshal(fields["softPenalty"], &soft) != nil || soft == nil ||
		json.Unmarshal(fields["skillPenalty"], &skill) != nil || skill == nil ||
		(hasHard && (json.Unmarshal(rawHard, &hard) != nil || hard == nil)) {
		return RelevanceRules{}, invalid(400, message)
	}
	rules := relevance.Rules{ResumeWeight: *resume, SoftPenalty: *soft, SkillPenalty: *skill}
	if hasHard {
		rules.HardPenalty = *hard
	}
	if !rules.Valid() {
		return RelevanceRules{}, invalid(400, message)
	}
	return RelevanceRules{Rules: rules, Revision: revision, preserveHardPenalty: !hasHard}, nil
}

func (r Repository) SaveRelevanceRules(ctx context.Context, generation string, input RelevanceRules) (RelevanceRules, error) {
	if r.DB == nil || len(generation) != 36 {
		return RelevanceRules{}, ErrUnavailable
	}
	if !input.Rules.Valid() || input.Revision < 0 || input.Revision >= MaxSafeRevision {
		return RelevanceRules{}, invalid(400, "Недопустимые параметры формулы или версия настроек.")
	}
	if input.preserveHardPenalty {
		current, err := r.RelevanceRules(ctx)
		if err != nil {
			return RelevanceRules{}, err
		}
		if current.Revision != input.Revision {
			return RelevanceRules{}, ErrConflict
		}
		input.HardPenalty = current.HardPenalty
	}
	body, err := json.Marshal(input.Rules)
	if err != nil {
		return RelevanceRules{}, err
	}
	row, err := dbretry.Run(ctx, func() (Resume, error) {
		return r.saveResumeOnce(ctx, relevanceRulesKey, TextInput{Text: string(body), Revision: input.Revision}, nil, generation)
	})
	if err != nil {
		return RelevanceRules{}, err
	}
	return RelevanceRules{Rules: input.Rules, Revision: row.Revision}, nil
}
