package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"itmap/internal/apifysettings"
)

func vacancySearchOpen(now int64) bool {
	hour := time.UnixMilli(now).In(moscow).Hour()
	return hour >= 8 || hour < 1
}

func hhSearchInterval(transport, direction string, keyword bool) time.Duration {
	if direction == "root-journalist" {
		if keyword {
			return 14 * time.Hour
		}
		return 11 * time.Hour
	}
	if transport == "rss" {
		if keyword {
			return 150 * time.Minute
		}
		return 2 * time.Hour
	}
	if keyword {
		return 13 * time.Hour
	}
	return 12 * time.Hour
}

type hhStream struct {
	company, revision    int64
	transport, direction string
	keyword              bool
}

func queueHHStreams(ctx context.Context, tx *sql.Tx, generation string, settings Settings, row settingsRow, now int64) error {
	links, err := syncCatalogScheduleSources(ctx, tx, settings, row.favorite, "hh")
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT s.company_id,s.revision,s.source_url,s.config_json FROM vacancy_source_parsing s JOIN company_identity c ON c.id=s.company_id
 JOIN `+catalogScheduleLinksTable+` l ON BINARY l.name=BINARY c.company_name AND BINARY l.url=BINARY s.source_url
 WHERE s.source_id='hh' AND s.enabled=1 AND (?=0 OR EXISTS(SELECT 1 FROM company_user_state u
 WHERE u.company_name=c.company_name AND u.user_name=? AND u.favorite=1)) ORDER BY s.company_id FOR UPDATE`, links, row.favorite, settings.OwnerName)
	if err != nil {
		return err
	}
	var sources []apifysettings.HHSource
	for rows.Next() {
		var source apifysettings.HHSource
		if err = rows.Scan(&source.CompanyID, &source.Revision, &source.URL, &source.Config); err != nil {
			break
		}
		sources = append(sources, source)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return err
	}

	agencies, err := agencyStreams(ctx, tx, settings, row.favorite != 0)
	if err != nil {
		return err
	}
	sources = append(sources, agencies...)
	selections, err := readHHKeywordSelections(row.raw)
	if err != nil {
		return err
	}
	roles, err := tx.QueryContext(ctx, `SELECT r.id,r.stable_key FROM vacancy_roles r
 JOIN vacancy_role_classification c ON c.role_id=r.id
 WHERE r.parent_id IS NULL AND r.stable_key IN ('root-it-manager','root-journalist')
 AND c.parsing_enabled=1 AND CHAR_LENGTH(TRIM(c.markdown))>0 ORDER BY r.id`)
	if err != nil {
		return err
	}
	type directionConfig struct {
		key        string
		roleSearch bool
	}
	var directions []directionConfig
	for roles.Next() {
		var id int64
		var key string
		if err = roles.Scan(&id, &key); err != nil {
			break
		}
		_, roleErr := hhProfessionalRoleUnion(row.raw, []int64{id})
		directions = append(directions, directionConfig{key, roleErr == nil})
	}
	if err == nil {
		err = roles.Err()
	}
	roles.Close()
	if err != nil {
		return err
	}

	if err := retireStaleHHScans(ctx, tx, generation, sources, now); err != nil {
		return err
	}

	// Убираем только нетронутые отложенные задания старой схемы.
	if _, err := tx.ExecContext(ctx, `UPDATE scheduler_jobs j SET j.status='cancelled',j.updated_at=?,
		j.completed_at=?,j.reason_code='schedule_replaced' WHERE j.generation=? AND j.type='scan_source'
		AND j.source_id='hh' AND j.status='pending' AND j.attempts=0
		AND JSON_UNQUOTE(JSON_EXTRACT(j.payload,'$.manual'))='false'
		AND JSON_TYPE(JSON_EXTRACT(j.payload,'$.hhKeyword'))='OBJECT'
		AND JSON_EXTRACT(j.payload,'$.hhDirection') IS NULL
		AND j.locked_until=0 AND j.locked_by=''
		AND NOT EXISTS(SELECT 1 FROM vacancy_discovery_runs d WHERE d.id=CONCAT('go399:',j.id))
		AND NOT EXISTS(SELECT 1 FROM scheduler_attempts a WHERE a.job_id=j.id)`, now, now, generation); err != nil {
		return err
	}
	_, blocked, err := readVerifiedHHLineage(ctx, tx, generation)
	if err != nil {
		return err
	}
	rows, err = tx.QueryContext(ctx, `SELECT j.id,COALESCE(j.company_id,-j.agency_id),j.payload,j.status,j.run_after,
 COALESCE((SELECT MIN(a.started_at) FROM scheduler_attempts a WHERE a.job_id=j.id),j.updated_at)
 FROM scheduler_jobs j WHERE j.generation=? AND j.type='scan_source' AND j.source_id='hh'
 AND (j.company_id IS NOT NULL OR j.agency_id IS NOT NULL) AND (j.status IN ('pending','running') OR j.updated_at>=?)`, generation, now-(14*time.Hour).Milliseconds())
	if err != nil {
		return err
	}
	active := map[hhStream]bool{}
	legacyActive := map[int64]bool{}
	last := map[hhStream]int64{}
	eligibleAgencies := map[int64]bool{}
	for _, s := range agencies {
		eligibleAgencies[s.CompanyID] = true
	}
	pending := 0
	for rows.Next() {
		var company, at, runAfter int64
		var raw []byte
		var id, status string
		if err = rows.Scan(&id, &company, &raw, &status, &runAfter, &at); err != nil {
			break
		}
		if company < 0 && !eligibleAgencies[company] {
			continue
		}
		p := hhScanPayload(Job{Payload: raw})
		running := status == "pending" || status == "running"
		if running && blocked[id] {
			continue
		}
		if running && (status == "running" || runAfter <= now) {
			pending++
		}
		direction := p.Direction
		if p.Keyword != nil {
			direction = p.Keyword.Direction
		}
		if direction == "" || p.Manual == nil || *p.Manual {
			if running {
				legacyActive[company] = true
			}
			continue
		}
		key := hhStream{company, p.SourceRevision, p.Transport, direction, p.Keyword != nil}
		if running {
			active[key] = true
			continue
		}
		if at > last[key] {
			last[key] = at
		}
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil || pending >= 5 {
		return err
	}

	type dueSearch struct {
		key    hhStream
		source apifysettings.HHSource
		due    int64
	}
	var due []dueSearch
	for _, source := range sources {
		company := source.CompanyID
		if legacyActive[company] || apifysettings.HHRSSSourceEmployer(source.URL) == "" {
			continue
		}
		transport := ""
		if source.UsesRSS() {
			transport = "rss"
		}
		for _, direction := range directions {
			for _, keyword := range []bool{false, true} {
				if keyword && len(selections[direction.key].Phrases) == 0 || !keyword && !direction.roleSearch {
					continue
				}
				key := hhStream{company, source.Revision, transport, direction.key, keyword}
				next := last[key] + hhSearchInterval(transport, direction.key, keyword).Milliseconds()
				if !active[key] && next <= now {
					due = append(due, dueSearch{key, source, next})
				}
			}
		}
	}
	sort.SliceStable(due, func(i, j int) bool { return due[i].due < due[j].due })
	priority, ok := settings.Priorities["scan_source"]
	if !ok || priority < 0 || priority > 100 {
		return ErrSettingsStorage
	}
	manual := false
	for _, entry := range due[:min(len(due), 5-pending)] {
		key := entry.key
		p := hhScheduledScan{hhRSSPayload: hhRSSPayload{Transport: key.transport, SourceRevision: key.revision, SourceURL: entry.source.URL}, Direction: key.direction, Manual: &manual}
		if key.keyword {
			selection := selections[key.direction]
			p.Keyword = &hhKeywordScan{Direction: key.direction, Revision: selection.Revision, Phrases: selection.Phrases}
		}
		payload, err := json.Marshal(p)
		if err != nil {
			return err
		}
		id, err := stageToken()
		if err != nil {
			return err
		}
		slot := entry.due
		// После долгой паузы старый запуск может выпасть из окна истории.
		// Для такого прохода используем время постановки, чтобы не повторять
		// ключ первого запуска. Активные задания всё равно блокируют дубль.
		if last[key] == 0 {
			slot = now
		}
		var companyID, agencyID any = key.company, nil
		if key.company < 0 {
			companyID, agencyID = nil, -key.company
		}
		dedupe := stageHash(fmt.Sprintf("hh-stream:%d:%d:%s:%s:%t:%d", key.company, key.revision, key.transport, key.direction, key.keyword, slot))
		if _, err = tx.ExecContext(ctx, `INSERT INTO scheduler_jobs
   (id,generation,dedupe_key,type,company_id,agency_id,source_id,payload,priority,run_after,max_attempts,created_at,updated_at)
   VALUES(?,?,?,'scan_source',?,?,'hh',?,?,?,4,?,?) ON DUPLICATE KEY UPDATE id=id`,
			id, generation, dedupe, companyID, agencyID, string(payload), priority, now, now, now); err != nil {
			return err
		}
	}
	return nil
}
