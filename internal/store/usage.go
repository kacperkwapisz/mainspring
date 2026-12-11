package store

import (
	"database/sql"
	"time"

	"github.com/kacperkwapisz/mainspring/internal/db"
	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/httpx"
	"github.com/kacperkwapisz/mainspring/internal/live"
)

// SettingUsageRetainDays is how many days of usage history to keep. Unset or
// "0" keeps all of it.
const SettingUsageRetainDays = "usage.retainDays"

// UsageRetainChoices are the retention periods the panel offers, in days.
// 0 keeps everything.
var UsageRetainChoices = []int{0, 30, 90, 180, 365}

type UsageTotals struct {
	Requests         int64   `json:"requests"`
	PromptTokens     int64   `json:"promptTokens"`
	CompletionTokens int64   `json:"completionTokens"`
	CacheReadTokens  int64   `json:"cacheReadTokens"`
	CacheWriteTokens int64   `json:"cacheWriteTokens"`
	USD              float64 `json:"usd"`
	Errors           int64   `json:"errors"`
}

type UsageBreakdown struct {
	Key string `json:"key"`
	UsageTotals
}

type UsagePoint struct {
	Day string `json:"day"`
	UsageTotals
}

type UsageStore struct {
	Live *live.Bus // told when a request is recorded
	db   *db.DB
}

func NewUsageStore(d *db.DB) *UsageStore {
	ensureColumn(d, "usage_events", "credential_id", "TEXT")
	ensureColumn(d, "usage_events", "error_status", "INTEGER")
	ensureColumn(d, "usage_events", "error_message", "TEXT")
	if err := buildQuarters(d); err != nil {
		httpx.Logf("usage: couldn't build the meter's quarter-hour sums, trying again on the next start: %v", err)
	}
	return &UsageStore{db: d}
}

// quarterMs is the length of one usage_quarters bucket.
const quarterMs = 15 * 60 * 1000

// settingQuartersBuilt is "1" once usage_quarters holds the sums of every
// row in usage_events. Record keeps the two in step from then on. A data
// migration that rewrites usage_events deletes it so the next start
// rebuilds the sums.
const settingQuartersBuilt = "usage.quartersBuilt"

// buildQuarters fills usage_quarters from usage_events unless the settings
// row says that's done. It runs here rather than in dataMigrations because
// those run before ensureColumn has added credential_id to old databases.
//
// It replaces whatever the table holds, so rows written before the build
// (or a build that failed half way) can't leave history missing or counted
// twice. The delete, the new rows and the settings row share one
// transaction: a failure changes nothing and the next start tries again.
//
// The sums are made in Go: a year of heavy use is millions of requests but
// only tens of thousands of quarter rows, and SQLite's GROUP BY sorts every
// request first (about 30 s for 3.3 million rows, against a few seconds for
// one pass with a map).
func buildQuarters(d *db.DB) error {
	var built string
	err := d.SQL.QueryRow(`SELECT value FROM settings WHERE key = ?`, settingQuartersBuilt).Scan(&built)
	if err == nil && built == "1" {
		return nil
	}
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	tx, err := d.SQL.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	sums, err := sumQuarters(tx)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM usage_quarters`); err != nil {
		return err
	}
	if err := insertQuarters(tx, sums); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO settings(key, value) VALUES (?, '1')
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, settingQuartersBuilt); err != nil {
		return err
	}
	return tx.Commit()
}

type quarterKey struct {
	q                                         int64
	provider, model, credential, key, inbound string
}

// sumQuarters reads every request once and adds it to its quarter row.
func sumQuarters(tx *sql.Tx) (map[quarterKey]*QuarterRow, error) {
	rows, err := tx.Query(`SELECT ts, provider, model, COALESCE(credential_id, ''), COALESCE(key_id, ''), COALESCE(inbound, ''),
		       prompt_tokens, completion_tokens, cache_read_tokens, cache_write_tokens, usd, status = 'error', latency_ms
		FROM usage_events`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sums := map[quarterKey]*QuarterRow{}
	for rows.Next() {
		var k quarterKey
		var ts, prompt, completion, cacheRead, cacheWrite, failed, latency int64
		var usd float64
		if err := rows.Scan(&ts, &k.provider, &k.model, &k.credential, &k.key, &k.inbound,
			&prompt, &completion, &cacheRead, &cacheWrite, &usd, &failed, &latency); err != nil {
			return nil, err
		}
		k.q = ts / quarterMs
		r := sums[k]
		if r == nil {
			r = &QuarterRow{Q: k.q, Provider: k.provider, Model: k.model, CredentialID: k.credential, KeyID: k.key, Inbound: k.inbound}
			sums[k] = r
		}
		r.Requests++
		r.PromptTokens += prompt
		r.CompletionTokens += completion
		r.CacheReadTokens += cacheRead
		r.CacheWriteTokens += cacheWrite
		r.USD += usd
		r.Errors += failed
		r.LatencyMs += latency
	}
	return sums, rows.Err()
}

func insertQuarters(tx *sql.Tx, sums map[quarterKey]*QuarterRow) error {
	stmt, err := tx.Prepare(`INSERT INTO usage_quarters(q, provider, model, credential_id, key_id, inbound, requests,
		  prompt_tokens, completion_tokens, cache_read_tokens, cache_write_tokens, usd, errors, latency_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, r := range sums {
		if _, err := stmt.Exec(r.Q, r.Provider, r.Model, r.CredentialID, r.KeyID, r.Inbound, r.Requests,
			r.PromptTokens, r.CompletionTokens, r.CacheReadTokens, r.CacheWriteTokens, r.USD, r.Errors, r.LatencyMs); err != nil {
			return err
		}
	}
	return nil
}

// ensureColumn adds a column to an existing table once. SQLite has no
// ADD COLUMN IF NOT EXISTS, so check table_info first.
func ensureColumn(d *db.DB, table, column, typ string) {
	rows, err := d.SQL.Query("SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		return
	}
	for rows.Next() {
		var name string
		if rows.Scan(&name) == nil && name == column {
			rows.Close()
			return
		}
	}
	rows.Close()
	_, _ = d.SQL.Exec("ALTER TABLE " + table + " ADD COLUMN " + column + " " + typ)
}

func (s *UsageStore) Record(event domain.UsageEvent) error {
	var keyID, credID any
	if event.KeyID != "" {
		keyID = event.KeyID
	}
	if event.CredentialID != "" {
		credID = event.CredentialID
	}
	// The event and its quarter row change together, so the rollup never
	// drifts from the requests it sums.
	tx, err := s.db.SQL.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(
		`INSERT INTO usage_events(ts, key_id, credential_id, provider, model, inbound, prompt_tokens, completion_tokens, cache_read_tokens, cache_write_tokens, latency_ms, status, usd, error_status, error_message)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		event.TS, keyID, credID, string(event.Provider), event.Model, string(event.Inbound),
		event.PromptTokens, event.CompletionTokens, event.CacheReadTokens, event.CacheWriteTokens,
		event.LatencyMs, event.Status, event.USD, nullInt(event.ErrorStatus), nullStr(event.ErrorMessage),
	); err != nil {
		return err
	}
	var failed int64
	if event.Status == "error" {
		failed = 1
	}
	if _, err := tx.Exec(
		`INSERT INTO usage_quarters(q, provider, model, credential_id, key_id, inbound, requests,
		   prompt_tokens, completion_tokens, cache_read_tokens, cache_write_tokens, usd, errors, latency_ms)
		 VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(q, provider, model, credential_id, key_id, inbound) DO UPDATE SET
		   requests = requests + 1,
		   prompt_tokens = prompt_tokens + excluded.prompt_tokens,
		   completion_tokens = completion_tokens + excluded.completion_tokens,
		   cache_read_tokens = cache_read_tokens + excluded.cache_read_tokens,
		   cache_write_tokens = cache_write_tokens + excluded.cache_write_tokens,
		   usd = usd + excluded.usd,
		   errors = errors + excluded.errors,
		   latency_ms = latency_ms + excluded.latency_ms`,
		event.TS/quarterMs, string(event.Provider), event.Model, event.CredentialID, event.KeyID, string(event.Inbound),
		event.PromptTokens, event.CompletionTokens, event.CacheReadTokens, event.CacheWriteTokens,
		event.USD, failed, event.LatencyMs,
	); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.Live.Publish(live.Meter, live.Pool, live.Keys, live.Sessions)
	return nil
}

// QuarterRow is usage summed over one quarter hour for one combination of
// provider, model, account, key and inbound API. Empty strings stand for no
// account, no key or no inbound.
type QuarterRow struct {
	Q                int64 // unix ms / 900000
	Provider         string
	Model            string
	CredentialID     string
	KeyID            string
	Inbound          string
	Requests         int64
	PromptTokens     int64 // uncached input
	CompletionTokens int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	USD              float64
	Errors           int64
	LatencyMs        int64 // summed; divide by Requests for the average
}

// Quarters returns the rollup rows for quarters that start at or after
// fromMs's quarter and before toMs, oldest first.
func (s *UsageStore) Quarters(fromMs, toMs int64) ([]QuarterRow, error) {
	lo := fromMs / quarterMs
	hi := (toMs + quarterMs - 1) / quarterMs // ceil, so a partial last quarter counts
	rows, err := s.db.SQL.Query(
		`SELECT q, provider, model, credential_id, key_id, inbound, requests, prompt_tokens, completion_tokens,
		        cache_read_tokens, cache_write_tokens, usd, errors, latency_ms
		 FROM usage_quarters WHERE q >= ? AND q < ? ORDER BY q`, lo, hi)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []QuarterRow{}
	for rows.Next() {
		var r QuarterRow
		if err := rows.Scan(&r.Q, &r.Provider, &r.Model, &r.CredentialID, &r.KeyID, &r.Inbound, &r.Requests, &r.PromptTokens,
			&r.CompletionTokens, &r.CacheReadTokens, &r.CacheWriteTokens, &r.USD, &r.Errors, &r.LatencyMs); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// FirstQuarter returns the oldest quarter with usage, and false when there's
// none.
func (s *UsageStore) FirstQuarter() (int64, bool) {
	var q *int64
	if s.db.SQL.QueryRow(`SELECT MIN(q) FROM usage_quarters`).Scan(&q) != nil || q == nil {
		return 0, false
	}
	return *q, true
}

// purgeBatch is how many requests one Purge statement deletes. Each batch
// is its own statement, so Record waits for one batch at most instead of the
// whole purge (a first purge after months of keeping everything can be
// millions of rows).
const purgeBatch = 5000

// Purge deletes usage recorded more than days ago and returns how many
// requests it deleted. With days 0 or less it deletes nothing.
func (s *UsageStore) Purge(days int) (int64, error) {
	if days <= 0 {
		return 0, nil
	}
	// The cutoff starts a quarter, so the requests and their quarter rows go
	// together and the Meter's sums match what's left.
	cutoff := nowMs() - int64(days)*24*60*60*1000
	cutoff -= cutoff % quarterMs
	var deleted int64
	for {
		res, err := s.db.SQL.Exec(`DELETE FROM usage_events WHERE id IN (SELECT id FROM usage_events WHERE ts < ? LIMIT ?)`, cutoff, purgeBatch)
		if err != nil {
			return deleted, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return deleted, err
		}
		deleted += n
		if n == 0 {
			break
		}
	}
	if _, err := s.db.SQL.Exec(`DELETE FROM usage_quarters WHERE q < ?`, cutoff/quarterMs); err != nil {
		return deleted, err
	}
	return deleted, nil
}

func (s *UsageStore) Since(msAgo int64) (UsageTotals, error) {
	from := nowMs() - msAgo
	row := s.db.SQL.QueryRow(
		`SELECT COUNT(*) AS requests,
		        COALESCE(SUM(prompt_tokens),0) AS prompt,
		        COALESCE(SUM(completion_tokens),0) AS completion,
		        COALESCE(SUM(cache_read_tokens),0) AS cache_read,
		        COALESCE(SUM(cache_write_tokens),0) AS cache_write,
		        COALESCE(SUM(usd),0) AS usd,
		        COALESCE(SUM(CASE WHEN status = 'error' THEN 1 ELSE 0 END),0) AS errors
		 FROM usage_events WHERE ts >= ?`, from)
	return scanTotals(row)
}

func (s *UsageStore) GroupBy(msAgo int64, field string) ([]UsageBreakdown, error) {
	from := nowMs() - msAgo
	col := field
	if field == "key_id" {
		col = "COALESCE(key_id, 'unknown')"
	}
	rows, err := s.db.SQL.Query(
		`SELECT `+col+` AS key,
		        COUNT(*) AS requests,
		        COALESCE(SUM(prompt_tokens),0) AS prompt,
		        COALESCE(SUM(completion_tokens),0) AS completion,
		        COALESCE(SUM(cache_read_tokens),0) AS cache_read,
		        COALESCE(SUM(cache_write_tokens),0) AS cache_write,
		        COALESCE(SUM(usd),0) AS usd,
		        COALESCE(SUM(CASE WHEN status = 'error' THEN 1 ELSE 0 END),0) AS errors
		 FROM usage_events WHERE ts >= ?
		 GROUP BY `+col+`
		 ORDER BY usd DESC, requests DESC`, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UsageBreakdown
	for rows.Next() {
		var b UsageBreakdown
		if err := rows.Scan(&b.Key, &b.Requests, &b.PromptTokens, &b.CompletionTokens, &b.CacheReadTokens, &b.CacheWriteTokens, &b.USD, &b.Errors); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// Daily totals for the last days calendar days in loc, oldest first.
func (s *UsageStore) Daily(days int, loc *time.Location) ([]UsagePoint, error) {
	if days < 1 {
		days = 7
	}
	if days > 90 {
		days = 90
	}
	if loc == nil {
		loc = time.UTC
	}
	now := time.Now().In(loc)
	start := time.Date(now.Year(), now.Month(), now.Day()-(days-1), 0, 0, 0, 0, loc)
	until := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, loc)
	// Sum per quarter hour in SQL, then put each quarter on its day in loc: every
	// UTC offset is a multiple of 15 minutes, so no quarter spans two days.
	const quarter = 15 * 60 * 1000
	rows, err := s.db.SQL.Query(
		`SELECT ts / ? AS q,
		        COUNT(*) AS requests,
		        COALESCE(SUM(prompt_tokens),0) AS prompt,
		        COALESCE(SUM(completion_tokens),0) AS completion,
		        COALESCE(SUM(cache_read_tokens),0) AS cache_read,
		        COALESCE(SUM(cache_write_tokens),0) AS cache_write,
		        COALESCE(SUM(usd),0) AS usd,
		        COALESCE(SUM(CASE WHEN status = 'error' THEN 1 ELSE 0 END),0) AS errors
		 FROM usage_events WHERE ts >= ? AND ts < ?
		 GROUP BY q`, quarter, start.UnixMilli(), until.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byDay := map[string]UsageTotals{}
	for rows.Next() {
		var q int64
		var t UsageTotals
		if err := rows.Scan(&q, &t.Requests, &t.PromptTokens, &t.CompletionTokens, &t.CacheReadTokens, &t.CacheWriteTokens, &t.USD, &t.Errors); err != nil {
			return nil, err
		}
		day := time.UnixMilli(q * quarter).In(loc).Format("2006-01-02")
		d := byDay[day]
		d.Requests += t.Requests
		d.PromptTokens += t.PromptTokens
		d.CompletionTokens += t.CompletionTokens
		d.CacheReadTokens += t.CacheReadTokens
		d.CacheWriteTokens += t.CacheWriteTokens
		d.USD += t.USD
		d.Errors += t.Errors
		byDay[day] = d
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]UsagePoint, 0, days)
	for i := 0; i < days; i++ {
		day := start.AddDate(0, 0, i).Format("2006-01-02")
		out = append(out, UsagePoint{Day: day, UsageTotals: byDay[day]})
	}
	return out, nil
}

// TodayTokensForKey counts a key's tokens since midnight in loc, for its daily
// cap. Cached input isn't counted: prompt_tokens holds the uncached input for
// every provider, with cache reads and writes in their own columns.
func (s *UsageStore) TodayTokensForKey(keyID string, loc *time.Location) (int64, error) {
	if loc == nil {
		loc = time.UTC
	}
	now := time.Now().In(loc)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc).UnixMilli()
	var n int64
	err := s.db.SQL.QueryRow(
		`SELECT COALESCE(SUM(prompt_tokens + completion_tokens),0) FROM usage_events WHERE key_id = ? AND ts >= ?`,
		keyID, start,
	).Scan(&n)
	return n, err
}

func scanTotals(row rowScanner) (UsageTotals, error) {
	var t UsageTotals
	err := row.Scan(&t.Requests, &t.PromptTokens, &t.CompletionTokens, &t.CacheReadTokens, &t.CacheWriteTokens, &t.USD, &t.Errors)
	return t, err
}

var groupColumns = map[string]string{
	"provider":         "provider",
	"model":            "model",
	"key_id":           "COALESCE(key_id, '')",
	"credential_id":    "COALESCE(credential_id, '')",
	"provider_model":   "provider || '|' || model",
	"inbound_provider": "COALESCE(inbound, '') || '|' || provider",
}

// GroupFrom groups usage since a unix-ms timestamp by an allowed field.
func (s *UsageStore) GroupFrom(from int64, field string) ([]UsageBreakdown, error) {
	col, ok := groupColumns[field]
	if !ok {
		return nil, nil
	}
	rows, err := s.db.SQL.Query(
		`SELECT `+col+` AS key,
		        COUNT(*), COALESCE(SUM(prompt_tokens),0), COALESCE(SUM(completion_tokens),0),
		        COALESCE(SUM(cache_read_tokens),0), COALESCE(SUM(cache_write_tokens),0),
		        COALESCE(SUM(usd),0), COALESCE(SUM(CASE WHEN status = 'error' THEN 1 ELSE 0 END),0)
		 FROM usage_events WHERE ts >= ? GROUP BY key ORDER BY 7 DESC, 2 DESC`, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UsageBreakdown{}
	for rows.Next() {
		var b UsageBreakdown
		if err := rows.Scan(&b.Key, &b.Requests, &b.PromptTokens, &b.CompletionTokens, &b.CacheReadTokens, &b.CacheWriteTokens, &b.USD, &b.Errors); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// TotalsFrom sums usage since a unix-ms timestamp.
func (s *UsageStore) TotalsFrom(from int64) (UsageTotals, error) {
	row := s.db.SQL.QueryRow(
		`SELECT COUNT(*), COALESCE(SUM(prompt_tokens),0), COALESCE(SUM(completion_tokens),0),
		        COALESCE(SUM(cache_read_tokens),0), COALESCE(SUM(cache_write_tokens),0),
		        COALESCE(SUM(usd),0), COALESCE(SUM(CASE WHEN status = 'error' THEN 1 ELSE 0 END),0)
		 FROM usage_events WHERE ts >= ?`, from)
	return scanTotals(row)
}

// LastUsed returns the newest request time per LocalKey id.
func (s *UsageStore) LastUsed() (map[string]int64, error) {
	rows, err := s.db.SQL.Query(`SELECT key_id, MAX(ts) FROM usage_events WHERE key_id IS NOT NULL GROUP BY key_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var k string
		var ts int64
		if rows.Scan(&k, &ts) == nil {
			out[k] = ts
		}
	}
	return out, rows.Err()
}

// FirstEvent returns the oldest recorded request time, or 0.
func (s *UsageStore) FirstEvent() int64 {
	var ts int64
	_ = s.db.SQL.QueryRow(`SELECT COALESCE(MIN(ts),0) FROM usage_events`).Scan(&ts)
	return ts
}

func nullInt(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Failure is one request that failed, as the Meter's error list shows it.
type Failure struct {
	TS           int64  `json:"ts"`
	KeyID        string `json:"key_id,omitempty"`
	CredentialID string `json:"credential_id,omitempty"`
	Provider     string `json:"provider"`
	Model        string `json:"model"`
	Inbound      string `json:"inbound"`
	LatencyMs    int64  `json:"latency_ms"`
	Status       int    `json:"status,omitempty"`  // HTTP status the client got; 0 when a stream broke off
	Message      string `json:"message,omitempty"` // what the client was told; empty for rows from before 1.5
}

// Failures lists failed requests since from, newest first.
func (s *UsageStore) Failures(from int64, limit int) ([]Failure, error) {
	if limit < 1 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.SQL.Query(
		`SELECT ts, COALESCE(key_id,''), COALESCE(credential_id,''), provider, model, inbound, latency_ms,
		        COALESCE(error_status,0), COALESCE(error_message,'')
		 FROM usage_events WHERE status = 'error' AND ts >= ? ORDER BY ts DESC LIMIT ?`, from, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Failure{}
	for rows.Next() {
		var f Failure
		if err := rows.Scan(&f.TS, &f.KeyID, &f.CredentialID, &f.Provider, &f.Model, &f.Inbound, &f.LatencyMs, &f.Status, &f.Message); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
