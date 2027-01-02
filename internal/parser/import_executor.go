package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"itmap/internal/apifysettings"
)

var ErrImportReceiptConflict = errors.New("vacancy import receipt conflict")

type HHImportResult struct {
	CandidateID, VacancyID int64
	Action                 string
	Reused                 bool
}
type HHImportExecutor struct {
	Settings apifysettings.Repository
	Owner    string
}
type importReceipt struct {
	Generation      string   `json:"generation"`
	DedupeKey       string   `json:"dedupeKey"`
	LeafInputHash   string   `json:"roleInputHash"`
	SnapshotID      string   `json:"snapshotId"`
	ExtractionID    string   `json:"extractionId"`
	RoleResultID    string   `json:"roleResultId"`
	Fields          []string `json:"fields"`
	ProtectedFields []string `json:"protectedFields"`
	RoleIDs         []int64  `json:"roleIds"`
}

// Execute сохраняет результат только внутри принадлежащей заданию транзакции.
func (e HHImportExecutor) Execute(ctx context.Context, lease *JobLease) (result HHImportResult, err error) {
	if lease == nil || e.Settings.DB == nil || e.Settings.DB != lease.repo.DB || e.Owner == "" {
		return result, ErrJobInput
	}
	job := lease.Job()
	if job.Type != "import_vacancy" || job.CandidateID == nil || hhOwnerKey(job) == 0 || job.SourceID == nil || (*job.SourceID != "hh" && !isFirecrawlSource(*job.SourceID)) {
		return result, ErrJobInput
	}
	companySite := isFirecrawlSource(*job.SourceID)
	if companySite {
		var origin companyScanPayload
		if json.Unmarshal(job.Payload, &origin) != nil || origin.Version != 1 {
			return result, ErrJobInput
		}
	}
	err = lease.WithinOwned(ctx, func(tx *sql.Tx) error {
		token, err := acquireImportGlobal(ctx, tx, job)
		if err != nil {
			return err
		}
		settingsRow, err := readSettingsRow(ctx, tx, true)
		if err != nil {
			return ErrSettingsStorage
		}
		settingsView, err := settingsView(ctx, tx, settingsRow)
		if err != nil {
			return ErrSettingsStorage
		}
		var settings Settings
		if json.Unmarshal(settingsView.PublicJSON(), &settings) != nil || !settings.Enabled || settings.OwnerName != e.Owner {
			return ErrCandidateChanged
		}
		sourceURLExpected, err := importSourceURL(ctx, tx, job, settings)
		if err != nil {
			return err
		}
		var url, canonical, sourceURL, company string
		var namespace, external sql.NullString
		if err = tx.QueryRowContext(ctx, "SELECT vacancy_url,canonical_url,source_url,source_namespace,external_job_id FROM vacancy_candidates WHERE id=? FOR UPDATE", job.CandidateID).Scan(&url, &canonical, &sourceURL, &namespace, &external); err != nil {
			return ErrCandidateChanged
		}
		if sourceURL != sourceURLExpected || canonical != url || !validImportURL(url, sourceURLExpected, *job.SourceID) {
			return ErrCandidateChanged
		}
		if err = ownerName(ctx, tx, job, &company); err != nil || company == "" {
			return ErrCandidateChanged
		}
		var receiptID, receiptStatus, receiptAction, receiptData, receiptHash string
		var receiptCandidate, receiptVacancy sql.NullInt64
		err = tx.QueryRowContext(ctx, "SELECT id,candidate_id,vacancy_id,status,action,changes_json,COALESCE(input_hash,'') FROM vacancy_import_operations WHERE id=? FOR UPDATE", job.ID).Scan(&receiptID, &receiptCandidate, &receiptVacancy, &receiptStatus, &receiptAction, &receiptData, &receiptHash)
		exists := err == nil
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return ErrSettingsStorage
		}
		var receipt importReceipt
		if exists && (receiptStatus != "success" || (receiptAction != "create" && receiptAction != "update" && receiptAction != "unchanged") || !receiptCandidate.Valid || receiptCandidate.Int64 != *job.CandidateID || !receiptVacancy.Valid || receiptVacancy.Int64 <= 0 || json.Unmarshal([]byte(receiptData), &receipt) != nil || receipt.Generation != job.Generation || receipt.DedupeKey != job.DedupeKey || receipt.LeafInputHash != receiptHash) {
			return ErrImportReceiptConflict
		}
		snapshot, leaf, err := readImportStageSnapshot(ctx, tx, job, e.Owner, exists)
		if err != nil {
			return err
		}
		if exists {
			if receipt.LeafInputHash != snapshot.InputHash || receipt.SnapshotID != snapshot.Extraction.Snapshot.ID || receipt.ExtractionID != snapshot.ExtractCache.ID || receipt.RoleResultID != leaf.ID {
				return ErrImportReceiptConflict
			}
			var linked sql.NullInt64
			if tx.QueryRowContext(ctx, "SELECT main_vacancy_id FROM vacancy_candidates WHERE id=? FOR UPDATE", job.CandidateID).Scan(&linked) != nil || !linked.Valid || linked.Int64 != receiptVacancy.Int64 {
				return ErrImportReceiptConflict
			}
			var count int
			if tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM vacancy_publication_sources WHERE candidate_id=? AND vacancy_id=? AND extraction_id=?", job.CandidateID, receiptVacancy.Int64, receipt.ExtractionID).Scan(&count) != nil || count != 1 {
				return ErrImportReceiptConflict
			}
			result = HHImportResult{*job.CandidateID, receiptVacancy.Int64, receiptAction, true}
		} else {
			result, err = writeVacancyImport(ctx, tx, job, company, url, canonical, namespace, external, snapshot, leaf)
			if err != nil {
				return err
			}
		}
		if err = enqueueVacancyRelevance(ctx, tx, job, e.Owner); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM vacancy_detail_leases WHERE lease_key='import:global' AND generation=? AND owner_token=?", job.Generation, token); err != nil {
			return ErrSettingsStorage
		}
		return nil
	})
	if err != nil {
		return HHImportResult{}, err
	}
	return result, nil
}

func importSourceURL(ctx context.Context, tx *sql.Tx, job Job, settings Settings) (string, error) {
	if *job.SourceID == "hh" {
		if job.AgencyID != nil {
			if !settings.AgenciesEnabled {
				return "", ErrCandidateChanged
			}
			applied, err := hasHHResponse(ctx, tx, job)
			if err != nil {
				return "", err
			}
			if applied {
				return agencyURL(ctx, tx, job)
			}
			s, err := agencySource(ctx, tx, job)
			return s.URL, err
		}
		source, err := (apifysettings.Repository{}).ReadHHSourceTx(ctx, tx, *job.CompanyID)
		if err != nil {
			return "", err
		}
		if source.Supported && !source.Enabled {
			applied, err := hasHHResponse(ctx, tx, job)
			if err != nil {
				return "", err
			}
			if applied {
				return source.URL, nil
			}
		}
		if !source.Enabled || !source.Supported {
			return "", apifysettings.ErrDisabled
		}
		return source.URL, nil
	}
	if !slices.Contains(settings.SourceIDs, *job.SourceID) {
		return "", ErrCandidateChanged
	}
	var source string
	err := tx.QueryRowContext(ctx, `SELECT source_url FROM vacancy_source_parsing
		WHERE company_id=? AND source_id=? AND enabled=1 FOR UPDATE`, job.CompanyID, *job.SourceID).Scan(&source)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrCandidateChanged
	}
	if err != nil {
		return "", storageError(ctx)
	}
	return source, nil
}

func validImportURL(raw, source, sourceID string) bool {
	if sourceID == "hh" {
		return importHHIdentity(raw) != ""
	}
	target, err := url.Parse(raw)
	listing, sourceErr := url.Parse(source)
	return err == nil && sourceErr == nil && target.User == nil && target.Port() == "" && target.Fragment == "" &&
		(target.Scheme == "https" || target.Scheme == "http") && target.Hostname() != "" &&
		strings.EqualFold(target.Hostname(), listing.Hostname()) &&
		strings.TrimRight(target.Path, "/") != strings.TrimRight(listing.Path, "/") &&
		firecrawlVacancyPath(sourceID, target.Hostname(), target.Path)
}

func acquireImportGlobal(ctx context.Context, tx *sql.Tx, job Job) (string, error) {
	token, err := stageToken()
	if err != nil {
		return "", err
	}
	now, err := runClock(ctx, tx)
	if err != nil {
		return "", ErrSettingsStorage
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO vacancy_detail_leases(lease_key,generation,owner_token,expires_at) VALUES('import:global',?,?,?) ON DUPLICATE KEY UPDATE owner_token=IF(generation<>VALUES(generation) OR expires_at<=?,VALUES(owner_token),owner_token),generation=IF(owner_token=VALUES(owner_token),VALUES(generation),generation),expires_at=IF(owner_token=VALUES(owner_token),VALUES(expires_at),expires_at)`, job.Generation, token, now+int64((150*time.Second)/time.Millisecond), now)
	if err != nil {
		return "", ErrSettingsStorage
	}
	var actual string
	if tx.QueryRowContext(ctx, "SELECT owner_token FROM vacancy_detail_leases WHERE lease_key='import:global' FOR UPDATE").Scan(&actual) != nil {
		return "", ErrSettingsStorage
	}
	if actual != token {
		return "", ErrDetailBusy
	}
	return token, nil
}
