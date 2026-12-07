package parser

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"time"

	"itmap/internal/apifysettings"
	"itmap/internal/integrations/apify"
)

const hhRSSAgeDays = 3
const hhRSSLimit = 200
const hhRSSRoleVolumeThreshold = 180
const hhRSSMaxBytes = 2 << 20

var errHHRSS = errors.New("не удалось получить RSS HH")

type hhRSSPayload struct {
	Transport      string `json:"hhTransport"`
	SourceRevision int64  `json:"sourceRevision"`
	SourceURL      string `json:"sourceUrl"`
}

func isHHRSSJob(job Job) bool {
	var payload hhRSSPayload
	return job.Type == "scan_source" && job.SourceID != nil && *job.SourceID == "hh" &&
		json.Unmarshal(job.Payload, &payload) == nil && payload.Transport == "rss"
}

type hhRSSItem struct {
	Title     string `xml:"title"`
	Link      string `xml:"link"`
	Published string `xml:"pubDate"`
}

func hhRSSURL(employer string, roles []string, keywordText string) string {
	params := url.Values{
		"employer_id":       {employer},
		"area":              {"1"},
		"search_period":     {strconv.Itoa(hhRSSAgeDays)},
		"limit":             {strconv.Itoa(hhRSSLimit)},
		"professional_role": roles,
	}
	if keywordText != "" {
		params.Set("text", keywordText)
	}
	return "https://hh.ru/search/vacancy/rss?" + params.Encode()
}

func (e HHListingExecutor) readHHRSS(ctx context.Context, employer string, roles []string, keywordText string) ([]hhRSSItem, error) {
	client := http.Client{Timeout: hhRSSRequestTimeout, Transport: &http.Transport{DisableKeepAlives: true}}
	if e.RSSClient != nil {
		client = *e.RSSClient
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, hhRSSURL(employer, roles, keywordText), nil)
	if err != nil {
		return nil, errHHRSS
	}
	req.Header.Set("Accept", "application/rss+xml, application/xml")
	req.Header.Set("User-Agent", "ITMap-RSS/1.0")
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errHHRSS
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errHHRSS
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, hhRSSMaxBytes+1))
	if err != nil || len(raw) > hhRSSMaxBytes {
		return nil, errHHRSS
	}
	var feed struct {
		XMLName xml.Name `xml:"rss"`
		Channel *struct {
			Items []hhRSSItem `xml:"item"`
		} `xml:"channel"`
	}
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	if decoder.Decode(&feed) != nil || feed.Channel == nil || len(feed.Channel.Items) > hhRSSLimit {
		return nil, errHHRSS
	}
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		space, ok := token.(xml.CharData)
		if err != nil || !ok || len(bytes.TrimSpace(space)) > 0 {
			return nil, errHHRSS
		}
	}
	return feed.Channel.Items, nil
}

func (e HHListingExecutor) hhRSSScope(ctx context.Context, tx *sql.Tx, job Job, operation apifysettings.OperationVersion) (string, string, []string, error) {
	name, hash, keys, err := e.hhScopeForTransport(ctx, tx, job, operation, true)
	if err != nil {
		return "", "", nil, err
	}
	if keyword := hhScanPayload(job).Keyword; keyword != nil {
		return name, hash, nil, validateHHKeywordCurrent(ctx, tx, keyword)
	}
	roots := make([]int64, 0, 2)
	for _, key := range []string{"root-it-manager", "root-journalist"} {
		if !slices.Contains(keys, key) {
			continue
		}
		var root int64
		if err := tx.QueryRowContext(ctx, "SELECT id FROM vacancy_roles WHERE stable_key=? AND parent_id IS NULL", key).Scan(&root); err != nil {
			return "", "", nil, ErrHHRoleFilter
		}
		roots = append(roots, root)
	}
	row, err := readSettingsRow(ctx, tx, true)
	if err != nil {
		return "", "", nil, ErrSettingsStorage
	}
	roles, err := hhProfessionalRoleUnion(row.raw, roots)
	if err != nil || len(roles) < 2 {
		return "", "", nil, ErrHHRoleFilter
	}
	return name, hash, roles, nil
}

func (e HHListingExecutor) executeHHRSS(ctx context.Context, lease *JobLease, source apifysettings.HHSource) (HHListingProgress, error) {
	job := lease.Job()
	var payload hhRSSPayload
	if json.Unmarshal(job.Payload, &payload) != nil || payload.SourceRevision != source.Revision || payload.SourceURL != source.URL {
		return HHListingProgress{}, ErrHHListingChanged
	}
	operation := apifysettings.OperationVersion{Generation: job.Generation, CompanyID: *job.CompanyID, SourceURL: source.URL, SourceRevision: source.Revision}
	cursorID := "go399:" + job.ID
	employer := apifysettings.HHRSSSourceEmployer(source.URL)
	if employer == "" {
		return HHListingProgress{}, ErrHHListingChanged
	}
	keyword := hhScanPayload(job).Keyword
	var keywordText string
	if keyword != nil {
		var ok bool
		keywordText, ok = apify.HHKeywordText(keyword.Phrases)
		if !ok {
			return HHListingProgress{}, ErrHHListingChanged
		}
	}
	var cursor hhListingCursor
	var roles []string
	var hash, requestToken string
	var requestDeadline time.Time
	err := lease.WithinOwned(ctx, func(tx *sql.Tx) error {
		var err error
		_, hash, roles, err = e.hhRSSScope(ctx, tx, job, operation)
		if err != nil {
			return err
		}
		cursor, _, err = readHHListingCursor(ctx, tx, cursorID, e.Owner, job)
		if err != nil {
			return err
		}
		if cursor.Version != 0 && !reflect.DeepEqual(cursor.Operation, operation) {
			return ErrHHListingChanged
		}
		if cursor.Done {
			return nil
		}
		requestDeadline = time.Now().Add(hhRSSRequestTimeout)
		requestToken, err = acquireHHRSSRequest(ctx, tx, job.Generation)
		if err != nil {
			return err
		}
		if cursor.Version != 0 {
			return nil
		}
		from, to := hhKeywordWindow(time.Now())
		cursor = hhListingCursor{
			Version: 1, Revision: 1, LineageVersion: 1, Profile: "rss", Operation: operation,
			SchedulerHash: hash, ProfessionalRoles: roles, Keyword: keyword, VacancyAgeDays: hhRSSAgeDays,
			MoscowFilter: true, DateFilterApplied: true, DateFrom: from, DateTo: to,
		}
		cursor.setSearchMode()
		if err := scheduleHHKeywordsOwned(ctx, tx, job, cursor); err != nil {
			return err
		}
		return persistHHListingCursor(ctx, tx, cursorID, e.Owner, job, cursor, true)
	})
	if err != nil || cursor.Done {
		return hhListingProgress(cursor), err
	}
	requestCtx, stopRequest := context.WithDeadline(ctx, requestDeadline)
	items, err := e.readHHRSS(requestCtx, employer, roles, keywordText)
	stopRequest()
	releaseHHRSSRequest(ctx, lease.repo.DB, requestToken)
	if err != nil {
		return HHListingProgress{}, err
	}
	err = lease.WithinOwned(ctx, func(tx *sql.Tx) error {
		name, currentHash, currentRoles, err := e.hhRSSScope(ctx, tx, job, operation)
		if err != nil {
			return err
		}
		if currentHash != hash || !reflect.DeepEqual(currentRoles, roles) {
			return ErrHHListingChanged
		}
		saved, exists, err := readHHListingCursor(ctx, tx, cursorID, e.Owner, job)
		if err != nil {
			return err
		}
		if !exists || !reflect.DeepEqual(saved.Operation, operation) || saved.Revision != cursor.Revision || saved.Done {
			return ErrHHListingChanged
		}
		cursor = saved
		now, err := runClock(ctx, tx)
		if err != nil {
			return err
		}
		clock := time.UnixMilli(now)
		from := clock.Add(-hhRSSAgeDays * 24 * time.Hour)
		fromText, toText := from.UTC().Format(time.RFC3339), clock.UTC().Format(time.RFC3339)
		cursor.DateFrom, cursor.DateTo = &fromText, &toText
		cursor.SchedulerHash, cursor.ProfessionalRoles = hash, roles
		cursor.Done = true
		itemCount := len(items)
		cursor.RSSItemCount = &itemCount
		cursor.Revision++
		if len(items) == hhRSSLimit {
			cursor.PartialCode = "hh_rss_limit"
		}
		handoff := e.Handoff
		if handoff == nil {
			handoff = &CandidateHandoff{Planner: SQLCandidateHandoffPlanner{Owner: e.Owner}}
		}
		seen := map[string]bool{}
		for _, row := range items {
			published, err := time.Parse(time.RFC3339Nano, row.Published)
			if err != nil || published.After(clock) {
				cursor.Quarantined++
				cursor.PartialCode = "hh_rss_invalid_items"
				continue
			}
			if published.Before(from) {
				cursor.OutsideDateWindow++
				continue
			}
			// Employer and area are supplied by the validated HH feed query.
			// RSS items have neither field, so do not read them from descriptions.
			raw, err := json.Marshal(map[string]string{"title": row.Title, "url": row.Link, "employer_id": employer})
			if err != nil {
				return err
			}
			item, err := parseHHListingVacancy(raw, operation.SourceURL)
			if err != nil {
				cursor.Quarantined++
				cursor.PartialCode = "hh_rss_invalid_items"
				continue
			}
			if seen[item.ExternalID] {
				continue
			}
			seen[item.ExternalID] = true
			id, created, imported, err := saveHHListingCandidate(ctx, tx, job, name, operation.SourceURL, item, "http")
			var conflict hhIdentityConflict
			if errors.As(err, &conflict) {
				cursor.Quarantined++
				cursor.PartialCode = "hh_rss_invalid_items"
				continue
			}
			if err != nil {
				return err
			}
			if err := cursor.rememberCandidate(id); err != nil {
				return err
			}
			cursor.observeSearchResult(item.ExternalID, id, now, created)
			cursor.Candidates++
			if created {
				cursor.Created++
			}
			if !imported {
				shadow := job
				shadow.CandidateID, shadow.hhPublishedAt = &id, published.UnixMilli()
				if err := handoff.Enqueue(ctx, tx, shadow); err != nil {
					return err
				}
			}
		}
		return persistHHListingCursor(ctx, tx, cursorID, e.Owner, job, cursor, false)
	})
	if err == nil && cursor.SearchMode == "roles" && len(items) > hhRSSRoleVolumeThreshold {
		slog.WarnContext(ctx, "hh rss role volume above threshold", "job_id", job.ID,
			"company_id", operation.CompanyID, "items", len(items), "threshold", hhRSSRoleVolumeThreshold,
			"response_limit", hhRSSLimit)
	}
	return hhListingProgress(cursor), err
}
