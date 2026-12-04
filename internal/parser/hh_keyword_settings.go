package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	"itmap/internal/integrations/apify"
)

type HHKeywordSelection struct {
	Revision int64    `json:"revision"`
	Phrases  []string `json:"phrases"`
}

type HHKeywordSettingsView struct {
	Generation string                        `json:"generation"`
	Directions map[string]HHKeywordSelection `json:"directions"`
}

func normalizeHHKeywords(phrases []string) ([]string, error) {
	if phrases == nil || len(phrases) > apify.HHKeywordLimit {
		return nil, ErrSettingsInput
	}
	out := make([]string, 0, len(phrases))
	for _, phrase := range phrases {
		phrase = strings.TrimSpace(phrase)
		if phrase == "" || !utf8.ValidString(phrase) || utf8.RuneCountInString(phrase) > 120 || strings.IndexFunc(phrase, unicode.IsControl) >= 0 {
			return nil, ErrSettingsInput
		}
		for _, previous := range out {
			if strings.EqualFold(phrase, previous) {
				return nil, ErrSettingsInput
			}
		}
		out = append(out, phrase)
	}
	return out, nil
}

func readHHKeywordSelections(raw []byte) (map[string]HHKeywordSelection, error) {
	var saved struct {
		Directions map[string]HHKeywordSelection `json:"hhKeywordSearch"`
	}
	if json.Unmarshal(raw, &saved) != nil {
		return nil, ErrSettingsStorage
	}
	result := map[string]HHKeywordSelection{}
	for _, direction := range []string{"root-it-manager", "root-journalist"} {
		value, ok := saved.Directions[direction]
		if !ok {
			result[direction] = HHKeywordSelection{Phrases: []string{}}
			continue
		}
		phrases, err := normalizeHHKeywords(value.Phrases)
		if err != nil || value.Revision < 1 || value.Revision > maxSafeInteger {
			return nil, ErrSettingsStorage
		}
		value.Phrases = phrases
		result[direction] = value
	}
	return result, nil
}

func (r SettingsRepository) ReadHHKeywords(ctx context.Context) (HHKeywordSettingsView, error) {
	var result HHKeywordSettingsView
	if r.DB == nil {
		return result, ErrSettingsStorage
	}
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return result, ErrSettingsStorage
	}
	defer tx.Rollback()
	if tx.QueryRowContext(ctx, "SELECT generation FROM app_runtime_generation WHERE id=1").Scan(&result.Generation) != nil {
		return result, ErrSettingsStorage
	}
	row, err := readSettingsRow(ctx, tx, false)
	if err != nil {
		return result, ErrSettingsStorage
	}
	result.Directions, err = readHHKeywordSelections(row.raw)
	if err != nil || tx.Commit() != nil {
		return HHKeywordSettingsView{}, ErrSettingsStorage
	}
	return result, nil
}

func (r SettingsRepository) SaveHHKeywords(ctx context.Context, generation, direction string, revision int64, phrases []string) (HHKeywordSelection, error) {
	var result HHKeywordSelection
	normalized, err := normalizeHHKeywords(phrases)
	if err != nil || !generationPattern.MatchString(generation) || revision < 0 || revision >= maxSafeInteger ||
		(direction != "root-it-manager" && direction != "root-journalist") {
		return result, ErrSettingsInput
	}
	if r.DB == nil {
		return result, ErrSettingsStorage
	}
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return result, ErrSettingsStorage
	}
	defer tx.Rollback()
	var current string
	if tx.QueryRowContext(ctx, "SELECT generation FROM app_runtime_generation WHERE id=1 FOR UPDATE").Scan(&current) != nil {
		return result, ErrSettingsStorage
	}
	if current != generation {
		return result, ErrSettingsGeneration
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO firecrawl_settings(id,scheduler_json) VALUES(1,'{"revision":0}') ON DUPLICATE KEY UPDATE id=VALUES(id)`); err != nil {
		return result, ErrSettingsStorage
	}
	row, err := readSettingsRow(ctx, tx, true)
	if err != nil {
		return result, ErrSettingsStorage
	}
	directions, err := readHHKeywordSelections(row.raw)
	if err != nil {
		return result, err
	}
	if directions[direction].Revision != revision {
		return result, ErrSettingsChanged
	}
	result = HHKeywordSelection{Revision: revision + 1, Phrases: normalized}
	directions[direction] = result
	for key, selection := range directions {
		if selection.Revision == 0 {
			delete(directions, key)
		}
	}
	raw, err := json.Marshal(directions)
	if err != nil {
		return HHKeywordSelection{}, ErrSettingsStorage
	}
	if _, err = tx.ExecContext(ctx, "UPDATE firecrawl_settings SET scheduler_json=JSON_SET(scheduler_json,'$.hhKeywordSearch',JSON_EXTRACT(?,'$')) WHERE id=1", string(raw)); err != nil || tx.Commit() != nil {
		return HHKeywordSelection{}, ErrSettingsStorage
	}
	return result, nil
}
