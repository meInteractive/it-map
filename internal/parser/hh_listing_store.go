package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	"itmap/internal/apifyruns"
	"itmap/internal/apifysettings"
	"itmap/internal/integrations/apify"
)

type hhListingPlan struct {
	Cursor          hhListingCursor
	ID, CompanyName string
	ActiveRoles     int
}

func (e HHListingExecutor) hhScope(ctx context.Context, tx *sql.Tx, job Job, v apifysettings.OperationVersion) (string, string, []string, error) {
	return e.hhScopeForTransport(ctx, tx, job, v, false)
}

func (e HHListingExecutor) hhScopeForTransport(ctx context.Context, tx *sql.Tx, job Job, v apifysettings.OperationVersion, rss bool) (string, string, []string, error) {
	if e.Owner == "" || job.Type != "scan_source" || job.SourceID == nil || *job.SourceID != "hh" || hhOwnerKey(job) == 0 || job.AgencyID != nil && !rss || job.CandidateID != nil || v.CompanyID != hhOwnerKey(job) || v.Generation != job.Generation {
		return "", "", nil, ErrJobInput
	}
	if rss {
		var source apifysettings.HHSource
		var err error
		if job.AgencyID != nil {
			source, err = agencySource(ctx, tx, job)
		} else {
			source, err = e.Settings.ReadHHSourceTx(ctx, tx, v.CompanyID)
		}
		if err != nil {
			return "", "", nil, err
		}
		if !source.Enabled || !source.UsesRSS() || source.URL != v.SourceURL || source.Revision != v.SourceRevision {
			return "", "", nil, ErrHHListingChanged
		}
	} else if _, err := e.Settings.ResolveOperationTx(ctx, tx, v); err != nil {
		return "", "", nil, err
	}
	row, err := readSettingsRow(ctx, tx, true)
	if err != nil {
		return "", "", nil, ErrSettingsStorage
	}
	view, err := settingsView(ctx, tx, row)
	if err != nil {
		return "", "", nil, ErrSettingsStorage
	}
	var settings Settings
	if json.Unmarshal(view.PublicJSON(), &settings) != nil || !settings.Enabled || settings.OwnerName != e.Owner {
		return "", "", nil, ErrSettingsChanged
	}
	selected := false
	for _, id := range settings.SourceIDs {
		selected = selected || id == "hh"
	}
	if !selected || job.AgencyID != nil && !settings.AgenciesEnabled {
		return "", "", nil, ErrSettingsChanged
	}
	var name string
	if ownerName(ctx, tx, job, &name) != nil {
		return "", "", nil, ErrSettingsStorage
	}
	if row.favorite != 0 {
		var favorite int
		err = tx.QueryRowContext(ctx, "SELECT favorite FROM company_user_state WHERE company_name=? AND user_name=? FOR UPDATE", name, e.Owner).Scan(&favorite)
		if errors.Is(err, sql.ErrNoRows) || err == nil && favorite != 1 {
			return "", "", nil, ErrHHListingChanged
		}
		if err != nil {
			return "", "", nil, ErrSettingsStorage
		}
	}
	rows, err := tx.QueryContext(ctx, "SELECT r.stable_key,c.markdown FROM vacancy_roles r JOIN vacancy_role_classification c ON c.role_id=r.id WHERE r.parent_id IS NULL AND c.parsing_enabled=1 ORDER BY r.sort_order,r.id FOR UPDATE")
	if err != nil {
		return "", "", nil, ErrSettingsStorage
	}
	keys := []string{}
	for rows.Next() {
		var key sql.NullString
		var markdown string
		if err = rows.Scan(&key, &markdown); err != nil {
			break
		}
		if jsStageTrim(markdown) != "" {
			keys = append(keys, key.String)
		}
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return "", "", nil, ErrSettingsStorage
	}
	if direction := hhScanPayload(job).Direction; direction != "" {
		if !slices.Contains(keys, direction) {
			return "", "", nil, ErrHHRoleFilter
		}
		keys = []string{direction}
	}
	return name, stageHash(string(view.PublicJSON())), keys, nil
}
func readHHListingCursor(ctx context.Context, tx *sql.Tx, id, owner string, job Job) (hhListingCursor, bool, error) {
	var cur hhListingCursor
	var user, generation, source, url string
	var company, agency sql.NullInt64
	var sourceRev, settingsRev int64
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT user_name,generation,company_id,agency_id,source_id,source_url,source_revision,settings_revision,result_json FROM vacancy_discovery_runs WHERE id=? FOR UPDATE", id).Scan(&user, &generation, &company, &agency, &source, &url, &sourceRev, &settingsRev, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return cur, false, nil
	}
	if err != nil {
		return cur, false, ErrSettingsStorage
	}
	if json.Unmarshal(raw, &cur) != nil || cur.Version != 1 || !cur.validLineage() || cur.Revision < 1 || user != owner || generation != job.Generation || !matchesOwner(job, company, agency) || source != "hh" || cur.Operation.SourceURL != url || cur.Operation.SourceRevision != sourceRev || cur.Operation.SettingsRevision != settingsRev {
		return cur, false, ErrHHListingChanged
	}
	return cur, true, nil
}
func persistHHListingCursor(ctx context.Context, tx *sql.Tx, id, owner string, job Job, c hhListingCursor, created bool) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return ErrSettingsStorage
	}
	now := time.Now().UnixMilli()
	if created {
		_, err = tx.ExecContext(ctx, "INSERT INTO vacancy_discovery_runs(id,user_name,generation,company_id,agency_id,source_id,source_url,source_revision,settings_revision,result_json,created_at,expires_at) VALUES(?,?,?,?,?,'hh',?,?,?,?,?,?)", id, owner, job.Generation, job.CompanyID, job.AgencyID, c.Operation.SourceURL, c.Operation.SourceRevision, c.Operation.SettingsRevision, string(raw), now, now+3600000)
	} else {
		_, err = tx.ExecContext(ctx, "UPDATE vacancy_discovery_runs SET source_revision=?,settings_revision=?,result_json=?,expires_at=? WHERE id=?", c.Operation.SourceRevision, c.Operation.SettingsRevision, string(raw), now+3600000, id)
	}
	if err != nil {
		return ErrSettingsStorage
	}
	return nil
}
func (e HHListingExecutor) prepareHHListing(ctx context.Context, tx *sql.Tx, job Job, v apifysettings.OperationVersion) (hhListingPlan, error) {
	keyword := hhScanPayload(job).Keyword
	plan := hhListingPlan{ID: "go399:" + job.ID}
	cur, exists, err := readHHListingCursor(ctx, tx, plan.ID, e.Owner, job)
	if err != nil {
		return plan, err
	}
	if exists {
		v.Profile = cur.Profile
	}
	name, hash, keys, err := e.hhScope(ctx, tx, job, v)
	if err != nil {
		return plan, err
	}
	row, readErr := readSettingsRow(ctx, tx, true)
	if readErr != nil {
		return plan, ErrSettingsStorage
	}
	view, readErr := settingsView(ctx, tx, row)
	if readErr != nil {
		return plan, ErrSettingsStorage
	}
	var settings Settings
	if json.Unmarshal(view.PublicJSON(), &settings) != nil {
		return plan, ErrSettingsStorage
	}
	if settings.VacancyAgeDays != 0 && settings.VacancyAgeDays != 3 && settings.VacancyAgeDays != 7 && settings.VacancyAgeDays != 14 {
		return plan, ErrSettingsStorage
	}
	ageDays := settings.VacancyAgeDays
	if keyword != nil {
		ageDays = hhRSSAgeDays
	}
	if exists {
		if !reflect.DeepEqual(cur.Keyword, keyword) || cur.VacancyAgeDays != ageDays {
			return plan, ErrHHListingChanged
		}
		if !e.ResumePrevious && cur.SchedulerHash == hash && cur.Operation.SettingsRevision < v.SettingsRevision {
			previous := cur.Operation
			previous.SettingsRevision = v.SettingsRevision
			if reflect.DeepEqual(previous, v) && cur.Page == 0 && cur.Offset == 0 && !cur.Done &&
				cur.PreviousOperation == nil && cur.RunID == "" && cur.DatasetID == "" && cur.Metadata == nil &&
				cur.Candidates == 0 && len(cur.CandidateIDs) == 0 {
				// Бюджетный отказ мог оставить курсор до первого резерва.
				// Проверяем денежный журнал, даже если Run ID ещё неизвестен.
				key := fmt.Sprintf("listing:%s:%d", plan.ID, cur.Page)
				operation, err := apifyruns.HHOperationIdentity(cur.Operation, key, cur.options())
				if err != nil {
					return plan, err
				}
				var hasReservation bool
				if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM apify_runs WHERE operation_key=?)", operation).Scan(&hasReservation); err != nil {
					return plan, ErrSettingsStorage
				}
				if !hasReservation {
					cur.Operation = v
					cur.Revision++
					if err := persistHHListingCursor(ctx, tx, plan.ID, e.Owner, job, cur, false); err != nil {
						return plan, err
					}
				}
			}
		}
		if !reflect.DeepEqual(cur.Operation, v) || cur.SchedulerHash != hash {
			old := cur.Operation
			filterUnchanged := false
			if keyword != nil {
				filterUnchanged = cur.TitleQuery == nil && cur.ProfessionalRoles == nil
			} else if cur.ProfessionalRoles == nil {
				filterUnchanged = reflect.DeepEqual(cur.TitleQuery, hhTitleQuery(keys))
			} else {
				roles, roleErr := hhCurrentProfessionalRoles(ctx, tx, hhScanPayload(job).Direction)
				filterUnchanged = roleErr == nil && cur.TitleQuery == nil && reflect.DeepEqual(cur.ProfessionalRoles, roles)
			}
			if !e.ResumePrevious || cur.Done || cur.RunID == "" || cur.DatasetID == "" || cur.Metadata == nil || old.Generation != v.Generation || old.CompanyID != v.CompanyID || old.SourceURL != v.SourceURL || old.Profile != v.Profile || old.CandidateID != 0 || v.CandidateID != 0 || old.SourceRevision > v.SourceRevision || old.SettingsRevision > v.SettingsRevision || !filterUnchanged {
				return plan, ErrHHListingChanged
			}
			if cur.PreviousOperation == nil {
				cur.PreviousOperation = &old
			}
			verifier, ok := e.Runtime.(interface {
				VerifyPreviousDatasetTx(context.Context, *sql.Tx, apifysettings.OperationVersion, apifysettings.OperationVersion, string, apify.HHOptions, string, string) error
			})
			if !ok {
				return plan, ErrHHListingChanged
			}
			key := fmt.Sprintf("listing:%s:%d", plan.ID, cur.Page)
			if err = verifier.VerifyPreviousDatasetTx(ctx, tx, *cur.PreviousOperation, v, key, cur.options(), cur.RunID, cur.DatasetID); err != nil {
				return plan, err
			}
			cur.Operation = v
			cur.SchedulerHash = hash
			cur.Revision++
			if err = persistHHListingCursor(ctx, tx, plan.ID, e.Owner, job, cur, false); err != nil {
				return plan, err
			}
		}
	} else {
		if e.ResumePrevious {
			return plan, ErrHHListingChanged
		}
		var roles []string
		now := time.Now()
		from, to := hhDateWindow(now, ageDays)
		if keyword != nil {
			if err := validateHHKeywordCurrent(ctx, tx, keyword); err != nil {
				return plan, err
			}
			from, to = hhKeywordWindow(now)
		} else {
			var roleErr error
			roles, roleErr = hhCurrentProfessionalRoles(ctx, tx, hhScanPayload(job).Direction)
			if roleErr != nil {
				return plan, roleErr
			}
		}
		cur = hhListingCursor{Version: 1, Revision: 1, Operation: v, SchedulerHash: hash, Profile: v.Profile, ProfessionalRoles: roles, Keyword: keyword, DateFrom: from, DateTo: to, DateFilterApplied: true, MoscowFilter: true, VacancyAgeDays: ageDays, LineageVersion: 1}
		cur.setSearchMode()
		if err = persistHHListingCursor(ctx, tx, plan.ID, e.Owner, job, cur, true); err != nil {
			return plan, err
		}
	}
	plan.Cursor, plan.CompanyName, plan.ActiveRoles = cur, name, len(keys)
	return plan, nil
}

type hhIdentityConflict string

const (
	hhIdentityKeyMismatch        hhIdentityConflict = "identity_key_mismatch"
	hhIdentityOwnerMismatch      hhIdentityConflict = "identity_owner_mismatch"
	hhIdentityExternalIDMismatch hhIdentityConflict = "identity_external_id_mismatch"
)

func (e hhIdentityConflict) Error() string { return string(e) }

func saveHHListingCandidate(ctx context.Context, tx *sql.Tx, job Job, name, sourceURL string, item hhListingVacancy, parser string) (int64, bool, bool, error) {
	key := hhOwnerKey(job)
	if key < 0 {
		key = -key
	}
	namespace := fmt.Sprintf("%s:%d:hh:https://hh.ru", ownerEntity(job), key)
	external, err := canonicalHash([]string{namespace, item.ExternalID})
	if err != nil {
		return 0, false, false, err
	}
	keys := []string{"external:" + external, "url:" + stageHash(item.URL)}
	rows, err := tx.QueryContext(ctx, "SELECT candidate_id FROM vacancy_candidate_identities WHERE identity_key IN (?,?) FOR UPDATE", keys[0], keys[1])
	if err != nil {
		return 0, false, false, ErrSettingsStorage
	}
	var id int64
	for rows.Next() {
		var found int64
		if err = rows.Scan(&found); err != nil {
			break
		}
		if id != 0 && id != found {
			err = hhIdentityKeyMismatch
			break
		}
		id = found
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return 0, false, false, err
	}
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	hash := stageHash(item.Title)
	created := id == 0
	imported := false
	if created {
		token, err := stageToken()
		if err != nil {
			return 0, false, false, err
		}
		result, err := tx.ExecContext(ctx, "INSERT INTO vacancy_candidates(creation_token,company_id,agency_id,company_name_raw,title_raw,title_hash,vacancy_url,canonical_url,source_url,source_id,source_namespace,external_job_id,acquisition_method,first_seen_at,last_seen_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,'hh',?,?,'site',?,?,?,?)", token, job.CompanyID, job.AgencyID, name, item.Title, hash, item.URL, item.URL, sourceURL, namespace, item.ExternalID, now, now, now, now)
		if err != nil {
			return 0, false, false, ErrSettingsStorage
		}
		id, err = result.LastInsertId()
		if err != nil {
			return 0, false, false, ErrSettingsStorage
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO parser_candidate_intakes(candidate_token,parser,source_id,received_at) VALUES(?,?,'hh',?)", token, parser, now); err != nil {
			return 0, false, false, ErrSettingsStorage
		}
	} else {
		var company, agency, main sql.NullInt64
		var oldNamespace, oldExternal sql.NullString
		if err = tx.QueryRowContext(ctx, "SELECT company_id,agency_id,main_vacancy_id,source_namespace,external_job_id FROM vacancy_candidates WHERE id=? FOR UPDATE", id).Scan(&company, &agency, &main, &oldNamespace, &oldExternal); err != nil {
			return 0, false, false, ErrSettingsStorage
		}
		if (agency.Valid || company.Valid) && !matchesOwner(job, company, agency) {
			return 0, false, false, hhIdentityOwnerMismatch
		}
		if oldNamespace.Valid && oldNamespace.String == namespace && oldExternal.Valid && oldExternal.String != item.ExternalID {
			return 0, false, false, hhIdentityExternalIDMismatch
		}
		imported = main.Valid
		_, err = tx.ExecContext(ctx, "UPDATE vacancy_candidates SET title_updated_at=CASE WHEN title_raw<>? THEN ? ELSE title_updated_at END,title_revision=title_revision+CASE WHEN title_hash<>? THEN 1 ELSE 0 END,title_raw=?,title_hash=?,company_id=?,agency_id=?,company_name_raw=?,vacancy_url=?,canonical_url=?,source_url=?,source_id='hh',source_namespace=?,external_job_id=?,acquisition_method='site',last_seen_at=GREATEST(last_seen_at,?),updated_at=? WHERE id=?", item.Title, now, hash, item.Title, hash, job.CompanyID, job.AgencyID, name, item.URL, item.URL, sourceURL, namespace, item.ExternalID, now, now, id)
		if err != nil {
			return 0, false, false, ErrSettingsStorage
		}
	}
	for _, key := range keys {
		if _, err = tx.ExecContext(ctx, "INSERT INTO vacancy_candidate_identities(identity_key,candidate_id) VALUES(?,?) ON DUPLICATE KEY UPDATE candidate_id=candidate_id", key, id); err != nil {
			return 0, false, false, ErrSettingsStorage
		}
	}
	for _, key := range keys {
		var target int64
		if tx.QueryRowContext(ctx, "SELECT candidate_id FROM vacancy_candidate_identities WHERE identity_key=? FOR UPDATE", key).Scan(&target) != nil || target != id {
			return 0, false, false, ErrSettingsStorage
		}
	}
	return id, created, imported, nil
}
