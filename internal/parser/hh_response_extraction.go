package parser

import (
	"context"
	"database/sql"
	"regexp"
	"strings"
)

// Старые расширения передают textContent без границ style и script.
// Удаляем только распознанные блоки оформления из входа модели.
// Исходный снимок и его контрольная сумма остаются неизменными.
var hhStyleStart = regexp.MustCompile(`(?is)^(?:/\*.*?\*/\s*|@charset\s+[^;]+;\s*)*(?:\.tmpl_hh_|\.hht-vacancy|\.swiper-|picture\s*\{)`)
var hhStyleRule = regexp.MustCompile(`(?s)^(?:/\*.*?\*/\s*|@charset\s+[^;]+;\s*)*[^{}\p{Cyrillic}]{1,1000}\{`)
var hhTemplateScript = regexp.MustCompile(`(?m)^[ \t]*window\.jqueryMigrateLTROnLoad\s*=\s*function\s*\((?s:.*?)\}\s*catch\s*\(e\)\s*\{console\.error\(e\);\}\};`)
var hhSVGStyle = regexp.MustCompile(`(?m)^[ \t]*\.st[0-9]+\s*\{[^{}]*\}\s*`)

func hhResponsePromptText(raw string) string {
	text := strings.TrimSpace(raw)
	if !hhStyleStart.MatchString(text) {
		return raw
	}
	text = hhTemplateScript.ReplaceAllString(text, "\n")
	for {
		rule := hhStyleRule.FindStringIndex(text)
		if rule == nil {
			break
		}
		depth := 1
		end := rule[1]
		for end < len(text) && depth > 0 {
			switch text[end] {
			case '{':
				depth++
			case '}':
				depth--
			}
			end++
		}
		if depth != 0 {
			break
		}
		text = strings.TrimSpace(text[end:])
	}
	text = strings.TrimSpace(hhSVGStyle.ReplaceAllString(text, "\n"))
	if text == "" {
		return raw
	}
	return text
}

// Публикуем проверенный Markdown до подбора ролей. Более ранние версии
// записывали исходный снимок в карточку. Заменять его можно только при
// точном совпадении и отсутствии правок пользователя.
func publishHHResponseDescription(ctx context.Context, tx *sql.Tx, x extractionSnapshot, description string) error {
	if !x.Title.Applied || strings.TrimSpace(description) == "" {
		return nil
	}
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT v.id FROM company_vacancies v
 JOIN vacancy_candidates c ON c.vacancy_url=v.url AND c.company_name_raw=v.company_name
 JOIN vacancy_raw_snapshots s ON s.candidate_id=c.id AND s.source_url=v.url
 WHERE c.id=? AND s.id=? AND JSON_VALUE(s.diagnostics,'$.provider')='hh_response'
 AND (v.description_md='' OR SHA2(v.description_md,256)=s.content_hash)
 AND EXISTS(SELECT 1 FROM company_applications a WHERE a.vacancy_id=v.id)
 AND NOT EXISTS(SELECT 1 FROM vacancy_parser_fields f WHERE f.vacancy_id=v.id AND f.field='description_md') FOR UPDATE`, x.Title.CandidateID, x.Snapshot.ID).Scan(&id)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return ErrSettingsStorage
	}
	_, err = tx.ExecContext(ctx, `UPDATE company_vacancies SET description_md=?,updated_at=CURRENT_TIMESTAMP WHERE id=?`, description, id)
	if err != nil {
		return ErrSettingsStorage
	}
	return nil
}
