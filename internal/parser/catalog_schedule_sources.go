package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"itmap/internal/backup"
	"itmap/internal/integrations/apify"
)

type catalogScheduleLink struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Source string `json:"source"`
}

const catalogScheduleLinksTable = `JSON_TABLE(?,'$[*]' COLUMNS(
	name VARCHAR(2048) PATH '$.name',
	url VARCHAR(4096) PATH '$.url',
	source VARCHAR(32) PATH '$.source'
))`

func catalogScheduleLinks(data []byte, sources []string) ([]catalogScheduleLink, error) {
	out := []catalogScheduleLink{}
	for _, source := range sources {
		links, err := backup.CatalogCompanySourceURLs(data, source)
		if err != nil {
			return nil, err
		}
		for name, url := range links {
			if name == "" || url == "" || utf16Length(name) > 2048 || utf16Length(url) > 4096 {
				continue
			}
			if source == "hh" {
				if _, err := apify.HHInput(url, apify.HHOptions{}); err != nil {
					continue
				}
			} else if _, ok := firecrawlListingHost(source, url, "{}"); !ok || !validExtractionURL(url) {
				continue
			}
			out = append(out, catalogScheduleLink{Name: name, URL: url, Source: source})
		}
	}
	return out, nil
}

// Ссылки каталога определяют допуск, а строки источников хранят расписание и историю.
func syncCatalogScheduleSources(ctx context.Context, tx *sql.Tx, settings Settings, favorite int64, sources ...string) (string, error) {
	selected := []string{}
	for _, source := range sources {
		if slices.Contains(settings.SourceIDs, source) {
			selected = append(selected, source)
		}
	}
	var data []byte
	if err := tx.QueryRowContext(ctx, "SELECT data_json FROM app_catalog WHERE id=1 FOR UPDATE").Scan(&data); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if len(data) == 0 {
		return "[]", nil
	}
	// Временный каталог из комплекта приложения не используется для платного отбора.
	var stored struct {
		Companies []struct {
			Name string `json:"name"`
		} `json:"companies"`
	}
	if json.Unmarshal(data, &stored) != nil || stored.Companies == nil {
		return "", ErrSettingsStorage
	}
	for _, company := range stored.Companies {
		if jsStageTrim(company.Name) == "" {
			return "", ErrSettingsStorage
		}
	}
	links, err := catalogScheduleLinks(data, selected)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(links)
	if err != nil {
		return "", err
	}
	if len(links) == 0 {
		return string(raw), nil
	}
	const scope = `(?=0 OR EXISTS(SELECT 1 FROM company_user_state u
		WHERE BINARY u.company_name=BINARY l.name AND u.user_name=? AND u.favorite=1))`
	_, err = tx.ExecContext(ctx, `INSERT INTO company_identity(company_name)
		SELECT DISTINCT BINARY l.name FROM `+catalogScheduleLinksTable+` l
		WHERE `+scope+` AND NOT EXISTS(SELECT 1 FROM company_identity c WHERE BINARY c.company_name=BINARY l.name)
		ORDER BY BINARY l.name ON DUPLICATE KEY UPDATE company_name=VALUES(company_name)`, string(raw), favorite, settings.OwnerName)
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO vacancy_source_parsing(company_id,source_id,source_url,enabled,auto_enabled)
		SELECT c.id,l.source,l.url,1,1 FROM `+catalogScheduleLinksTable+` l
		JOIN company_identity c ON BINARY c.company_name=BINARY l.name
		WHERE `+scope+` AND NOT EXISTS(SELECT 1 FROM vacancy_source_parsing s
			WHERE s.company_id=c.id AND s.source_id=l.source AND s.enabled=1 AND s.auto_enabled=1 AND BINARY s.source_url=BINARY l.url)
		ORDER BY c.id,l.source
		ON DUPLICATE KEY UPDATE
			revision=revision+IF(BINARY source_url<>BINARY VALUES(source_url),1,0),
			config_json=IF(BINARY source_url<>BINARY VALUES(source_url),'{}',config_json),
			next_run_at=IF(BINARY source_url<>BINARY VALUES(source_url),NULL,next_run_at),
			source_url=VALUES(source_url),enabled=1,auto_enabled=1`, string(raw), favorite, settings.OwnerName)
	return string(raw), err
}

func checkScheduledCatalogSource(ctx context.Context, tx *sql.Tx, source, name, address string) error {
	var data []byte
	if err := tx.QueryRowContext(ctx, "SELECT data_json FROM app_catalog WHERE id=1 FOR UPDATE").Scan(&data); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	links, err := backup.CatalogCompanySourceURLs(data, source)
	if err != nil {
		return err
	}
	if links[name] != address {
		return ErrCandidateChanged
	}
	return nil
}
