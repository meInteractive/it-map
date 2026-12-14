package parser

import (
	"context"
	"database/sql"
	"encoding/json"
	"itmap/internal/apifysettings"
)

type hhCatalogEntry struct {
	Name           string
	VacancySources struct{ HH string }
}
type hhCatalog struct{ Companies, Agencies []hhCatalogEntry }

func responseEmployer(data []byte, id string) (name, link, entity string, err error) {
	var cat hhCatalog
	if json.Unmarshal(data, &cat) != nil || cat.Companies == nil {
		return "", "", "", ErrCandidateChanged
	}
	entity = "company"
	for _, group := range []struct {
		kind    string
		entries []hhCatalogEntry
	}{{"company", cat.Companies}, {"agency", cat.Agencies}} {
		for _, entry := range group.entries {
			if hhEmployerID(entry.VacancySources.HH) != id {
				continue
			}
			if name != "" || entry.Name == "" {
				return "", "", "", ErrImportIdentityConflict
			}
			name, link, entity = entry.Name, entry.VacancySources.HH, group.kind
		}
	}
	return
}

// Ключ потока и курсора. В БД владельцы хранятся в отдельных колонках с положительными ID.
func hhOwnerKey(j Job) int64 {
	if j.CompanyID != nil && j.AgencyID == nil && *j.CompanyID > 0 {
		return *j.CompanyID
	}
	if j.AgencyID != nil && j.CompanyID == nil && *j.AgencyID > 0 && j.SourceID != nil && *j.SourceID == "hh" {
		return -*j.AgencyID
	}
	return 0
}
func matchesOwner(j Job, c, a sql.NullInt64) bool {
	return c.Valid == (j.CompanyID != nil) && a.Valid == (j.AgencyID != nil) && (!c.Valid || c.Int64 == *j.CompanyID) && (!a.Valid || a.Int64 == *j.AgencyID)
}
func ownerEntity(j Job) string {
	if j.AgencyID != nil {
		return "agency"
	}
	return "company"
}
func ownerName(ctx context.Context, tx *sql.Tx, j Job, name *string) error {
	if j.AgencyID != nil {
		return tx.QueryRowContext(ctx, "SELECT agency_name FROM agency_identity WHERE id=? FOR UPDATE", j.AgencyID).Scan(name)
	}
	return tx.QueryRowContext(ctx, "SELECT company_name FROM company_identity WHERE id=? FOR UPDATE", j.CompanyID).Scan(name)
}

func agencyCatalog(ctx context.Context, tx *sql.Tx) ([]hhCatalogEntry, error) {
	var data []byte
	var cat struct{ Agencies []hhCatalogEntry }
	if err := tx.QueryRowContext(ctx, "SELECT data_json FROM app_catalog WHERE id=1 FOR UPDATE").Scan(&data); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &cat); err != nil {
		return nil, err
	}
	return cat.Agencies, nil
}
func agencyURL(ctx context.Context, tx *sql.Tx, j Job) (string, error) {
	var name string
	if err := ownerName(ctx, tx, j, &name); err != nil {
		return "", err
	}
	entries, err := agencyCatalog(ctx, tx)
	if err != nil {
		return "", err
	}
	for _, a := range entries {
		if a.Name == name && hhEmployerID(a.VacancySources.HH) != "" {
			return a.VacancySources.HH, nil
		}
	}
	return "", ErrCandidateChanged
}
func agencySource(ctx context.Context, tx *sql.Tx, j Job) (apifysettings.HHSource, error) {
	var s apifysettings.HHSource
	url, err := agencyURL(ctx, tx, j)
	if err != nil {
		return s, err
	}
	s.CompanyID = hhOwnerKey(j)
	err = tx.QueryRowContext(ctx, "SELECT source_url,revision,config_json FROM vacancy_source_parsing WHERE agency_id=? AND source_id='hh' AND enabled=1 FOR UPDATE", j.AgencyID).Scan(&s.URL, &s.Revision, &s.Config)
	if err != nil || s.URL != url || !s.UsesRSS() {
		return s, ErrHHListingChanged
	}
	s.Enabled = true
	s.Supported = true
	return s, nil
}
