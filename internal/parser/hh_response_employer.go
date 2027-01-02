package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"itmap/internal/backup"
)

// Вызывать только после блокировки app_catalog и проверки номера работодателя.
// Не объединяем одноимённые организации и не меняем чужие ссылки.
func addResponseEmployer(ctx context.Context, tx *sql.Tx, data []byte, in HHResponse) (string, string, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 255 || strings.IndexFunc(name, unicode.IsControl) >= 0 || strings.HasPrefix(name, "__") || !hhResponseID.MatchString(in.Employer) {
		return "", "", ErrJobInput
	}
	var root map[string]json.RawMessage
	var companies []json.RawMessage
	if json.Unmarshal(data, &root) != nil || json.Unmarshal(root["companies"], &companies) != nil || companies == nil {
		return "", "", ErrSettingsStorage
	}
	for _, key := range []string{"companies", "agencies"} {
		var records []struct {
			Name string `json:"name"`
		}
		if raw := root[key]; len(raw) > 0 && json.Unmarshal(raw, &records) != nil {
			return "", "", ErrSettingsStorage
		}
		for _, r := range records {
			if strings.EqualFold(strings.Join(strings.Fields(r.Name), " "), strings.Join(strings.Fields(name), " ")) {
				return "", "", ErrImportIdentityConflict
			}
		}
	}
	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM company_identity WHERE company_name=?) OR EXISTS(SELECT 1 FROM company_crm WHERE company_name=?)", name, name).Scan(&exists); err != nil {
		return "", "", err
	}
	if exists {
		return "", "", ErrImportIdentityConflict
	}
	link := "https://hh.ru/employer/" + in.Employer
	company, err := json.Marshal(map[string]any{"name": name, "offices": []any{}, "jobs": []any{}, "ratingFormulaVersion": 5, "vacancySources": map[string]string{"hh": link}})
	if err != nil {
		return "", "", err
	}
	root["companies"], err = json.Marshal(append(companies, company))
	if err != nil {
		return "", "", err
	}
	root["updated"], _ = json.Marshal(time.Now().UTC().Format("2006-01-02"))
	updated, err := json.Marshal(root)
	if err != nil {
		return "", "", err
	}
	links, err := backup.CatalogCompanySourceURLs(updated, "hh")
	if err != nil || links[name] != link {
		return "", "", ErrImportIdentityConflict
	}
	if _, err = tx.ExecContext(ctx, "UPDATE app_catalog SET data_json=?,updated_at=CURRENT_TIMESTAMP WHERE id=1", string(updated)); err != nil {
		return "", "", err
	}
	return name, link, nil
}
