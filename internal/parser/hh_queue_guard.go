package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"itmap/internal/integrations/apify"
)

type hhCandidateKey struct{ company, candidate int64 }

// hhVerifiedLineage принимает только кандидатов из проверенного HH-листинга.
// Сохранённые до появления фильтров списки не становятся подтверждёнными.
func hhVerifiedLineage(raw []byte, generation string, company int64, source string, revision int64) []int64 {
	ids, _ := hhCursorProof(raw, generation, company, source, revision)
	return ids
}

func hhCurrentScanFilter(c hhListingCursor) bool {
	if c.Keyword != nil {
		return c.Keyword.valid() && len(c.ProfessionalRoles) == 0 && c.VacancyAgeDays == hhRSSAgeDays
	}
	return len(c.ProfessionalRoles) > 0
}

func hhCursorProof(raw []byte, generation string, company int64, source string, revision int64) ([]int64, bool) {
	var c hhListingCursor
	if json.Unmarshal(raw, &c) != nil || c.Version != 1 || c.LineageVersion != 1 || !c.validLineage() || !c.MoscowFilter || !c.DateFilterApplied || c.TitleQuery != nil || !hhCurrentScanFilter(c) || c.Operation.Generation != generation || c.Operation.CompanyID != company || c.Operation.SourceURL != source || c.Operation.SourceRevision != revision {
		return nil, false
	}
	if c.VacancyAgeDays != 0 && c.VacancyAgeDays != 3 && c.VacancyAgeDays != 7 && c.VacancyAgeDays != 14 {
		return nil, false
	}
	if c.VacancyAgeDays == 0 && (c.DateFrom != nil || c.DateTo != nil) || c.VacancyAgeDays != 0 && (c.DateFrom == nil || c.DateTo == nil) {
		return nil, false
	}
	if _, err := apify.HHInput(source, c.options()); err != nil {
		return nil, false
	}
	return c.CandidateIDs, true
}

// readVerifiedHHLineage оставляет контракт планировщика прежним.
// Причины отказа доступны только диагностике; выбор задания их не использует.
func readVerifiedHHLineage(ctx context.Context, tx *sql.Tx, generation string) (map[hhCandidateKey]bool, map[string]bool, error) {
	verified, blocked, _, _, _, err := readVerifiedHHLineageReasons(ctx, tx, generation)
	return verified, blocked, err
}

const (
	hhBlockedSourceChanged   = "source_changed"
	hhBlockedLegacyFilters   = "legacy_filters"
	hhBlockedMalformedCursor = "malformed_cursor"
	hhBlockedOtherProof      = "other_proof"
)

// hhLegacyFactors перечисляет пересекающиеся нарушения только для диагностики.
// Не изменяет proof/claim и никогда не разрешает POST к Actor.
type hhLegacyFactors struct {
	Version, Lineage, Moscow, Date, Title, Roles bool
}

func legacyFactors(c hhListingCursor) hhLegacyFactors {
	return hhLegacyFactors{c.Version != 1, c.LineageVersion != 1, !c.MoscowFilter,
		!c.DateFilterApplied, c.TitleQuery != nil, !hhCurrentScanFilter(c)}
}
func (f hhLegacyFactors) any() bool {
	return f.Version || f.Lineage || f.Moscow || f.Date || f.Title || f.Roles
}

// hhLegacyPaidEvidence фиксирует только наличие данных, без самих ID/metadata.
// Совпадение с денежным журналом проверяется отдельно по текущей странице.
type hhLegacyPaidEvidence struct {
	SavedRunID, SavedDatasetID, SavedMetadata bool
}

func savedHHLegacyPaidEvidence(c hhListingCursor) hhLegacyPaidEvidence {
	return hhLegacyPaidEvidence{
		SavedRunID:     c.RunID != "",
		SavedDatasetID: c.DatasetID != "",
		SavedMetadata:  c.Metadata != nil,
	}
}

// Причины классифицируются строго на уже заблокированных курсорах.
// Сначала проверяется текущая версия источника, затем формат курсора.
func hhBlockedLineageReason(raw []byte, current bool) string {
	if !current {
		return hhBlockedSourceChanged
	}
	var cursor hhListingCursor
	if json.Unmarshal(raw, &cursor) != nil {
		return hhBlockedMalformedCursor
	}
	if legacyFactors(cursor).any() {
		return hhBlockedLegacyFilters
	}
	return hhBlockedOtherProof
}

const hhLineageColumns = `SELECT d.id,COALESCE(d.company_id,-d.agency_id),d.source_url,d.source_revision,d.result_json,COALESCE(s.enabled=1 AND s.revision=d.source_revision AND s.source_url=d.source_url,0)`
const hhLineageSource = ` LEFT JOIN vacancy_source_parsing s ON s.company_id<=>d.company_id AND s.agency_id<=>d.agency_id AND s.source_id='hh' AND (d.agency_id IS NULL OR JSON_VALUE(s.config_json,'$.hhTransport')='rss')`
const hhLineageFilter = `d.generation=? AND d.source_id='hh' AND (d.company_id IS NOT NULL OR d.agency_id IS NOT NULL)`

// Для планирования и допуска сканов нужны только курсоры незавершённых заданий.
func readActiveHHScanBlocks(ctx context.Context, tx *sql.Tx, generation string) (map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, hhLineageColumns+`
 FROM scheduler_jobs j STRAIGHT_JOIN vacancy_discovery_runs d ON d.id=CONCAT('go399:',j.id) AND d.generation=j.generation
`+hhLineageSource+` WHERE j.generation=? AND j.type='scan_source' AND j.status IN ('pending','running')
 AND d.source_id='hh' AND (d.company_id IS NOT NULL OR d.agency_id IS NOT NULL)`, generation)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	blocked := map[string]bool{}
	for rows.Next() {
		var id, source string
		var owner, revision int64
		var raw []byte
		var current bool
		if err := rows.Scan(&id, &owner, &source, &revision, &raw, &current); err != nil {
			return nil, err
		}
		_, valid := hhCursorProof(raw, generation, owner, source, revision)
		if !current || !valid {
			blocked[strings.TrimPrefix(id, "go399:")] = true
		}
	}
	return blocked, rows.Err()
}

// readVerifiedHHLineageReasons читает те же записи и использует тот же
// proof, что планировщик, но отдельно помечает причины отказа для GET-only.
func readVerifiedHHLineageReasons(ctx context.Context, tx *sql.Tx, generation string) (map[hhCandidateKey]bool, map[string]bool, map[string]string, map[string]hhLegacyFactors, map[string]hhLegacyPaidEvidence, error) {
	out := map[hhCandidateKey]bool{}
	blockedScans := map[string]bool{}
	blockedReasons := map[string]string{}
	legacy := map[string]hhLegacyFactors{}
	paidEvidence := map[string]hhLegacyPaidEvidence{}
	rows, err := tx.QueryContext(ctx, hhLineageColumns+" FROM vacancy_discovery_runs d"+hhLineageSource+" WHERE "+hhLineageFilter, generation)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var company, revision int64
		var id, source string
		var raw []byte
		var current bool
		if err = rows.Scan(&id, &company, &source, &revision, &raw, &current); err != nil {
			return nil, nil, nil, nil, nil, err
		}
		candidates, valid := hhCursorProof(raw, generation, company, source, revision)
		if !current || !valid {
			if strings.HasPrefix(id, "go399:") {
				scanID := strings.TrimPrefix(id, "go399:")
				blockedScans[scanID] = true
				blockedReasons[scanID] = hhBlockedLineageReason(raw, current)
				if blockedReasons[scanID] == hhBlockedLegacyFilters {
					var cursor hhListingCursor
					if json.Unmarshal(raw, &cursor) == nil {
						legacy[scanID] = legacyFactors(cursor)
						paidEvidence[scanID] = savedHHLegacyPaidEvidence(cursor)
					}
				}
			}
			continue
		}
		for _, candidate := range candidates {
			out[hhCandidateKey{company, candidate}] = true
		}
	}
	if err = rows.Err(); err != nil {
		return nil, nil, nil, nil, nil, err
	}
	// Импорт отклика получает снимок напрямую, без курсора поиска.
	rows, err = tx.QueryContext(ctx, `SELECT DISTINCT COALESCE(c.company_id,-c.agency_id),c.id FROM scheduler_jobs j
 JOIN vacancy_candidates c ON c.id=j.candidate_id AND c.company_id<=>j.company_id AND c.agency_id<=>j.agency_id
 JOIN vacancy_raw_snapshots s ON s.candidate_id=c.id AND s.source_url=c.vacancy_url
 JOIN company_vacancies v ON v.url=c.vacancy_url AND v.company_name=c.company_name_raw
 JOIN company_applications a ON a.vacancy_id=v.id
 WHERE j.generation=? AND j.status='pending' AND j.source_id='hh' AND c.source_id='hh'
 AND (c.company_id IS NOT NULL OR c.agency_id IS NOT NULL) AND JSON_VALUE(s.diagnostics,'$.provider')='hh_response'`, generation)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var owner, candidate int64
		if err = rows.Scan(&owner, &candidate); err != nil {
			return nil, nil, nil, nil, nil, err
		}
		out[hhCandidateKey{owner, candidate}] = true
	}
	return out, blockedScans, blockedReasons, legacy, paidEvidence, rows.Err()
}
