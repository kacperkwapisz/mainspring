package store

import (
	"fmt"
	"testing"
	"time"

	"github.com/kacperkwapisz/mainspring/internal/db"
	"github.com/kacperkwapisz/mainspring/internal/domain"
)

func TestUsageAndPrices(t *testing.T) {
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	prices, err := NewPriceStore(d)
	if err != nil {
		t.Fatal(err)
	}
	usage := NewUsageStore(d)
	usd := prices.Estimate("anthropic", "claude-opus-4-7", PriceUsage{Input: 1_000_000, Output: 0, CacheRead: 0, CacheWrite: 0})
	if usd != 5 {
		t.Fatalf("usd %v", usd)
	}
	if err := usage.Record(domain.UsageEvent{
		TS:           nowMs(),
		KeyID:        "k1",
		Provider:     domain.ProviderClaude,
		Model:        "claude-opus-4-7",
		Inbound:      domain.InboundOpenAIChat,
		PromptTokens: 1_000_000,
		LatencyMs:    12,
		Status:       "ok",
		USD:          usd,
	}); err != nil {
		t.Fatal(err)
	}
	today, err := usage.Since(24 * 60 * 60 * 1000)
	if err != nil {
		t.Fatal(err)
	}
	if today.Requests != 1 || today.PromptTokens != 1_000_000 || today.USD != 5 {
		t.Fatalf("%+v", today)
	}
}

func TestUsageDailyFillsGaps(t *testing.T) {
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	usage := NewUsageStore(d)
	now := time.Now().UTC()
	noon := func(daysAgo int) int64 {
		day := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, time.UTC).AddDate(0, 0, -daysAgo)
		return day.UnixMilli()
	}
	for _, ev := range []domain.UsageEvent{
		{TS: noon(20), Provider: domain.ProviderClaude, Model: "old", Inbound: domain.InboundOpenAIChat, Status: "ok", USD: 4, PromptTokens: 40},
		{TS: noon(3), Provider: domain.ProviderClaude, Model: "mid", Inbound: domain.InboundOpenAIChat, Status: "ok", USD: 1.25, PromptTokens: 5, CompletionTokens: 1},
		{TS: noon(-1), Provider: domain.ProviderClaude, Model: "future", Inbound: domain.InboundOpenAIChat, Status: "ok", USD: 9, PromptTokens: 99},
	} {
		if err := usage.Record(ev); err != nil {
			t.Fatal(err)
		}
	}
	points, err := usage.Daily(7, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 7 {
		t.Fatalf("len %d", len(points))
	}
	wantDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -3).Format("2006-01-02")
	var hits int
	var sum float64
	for _, p := range points {
		if p.Day == "" {
			t.Fatal("empty day")
		}
		if p.USD > 0 {
			hits++
			sum += p.USD
		}
	}
	if hits != 1 || sum != 1.25 {
		t.Fatalf("hits %d sum %v points %+v", hits, sum, points)
	}
	if points[3].Day != wantDay || points[3].PromptTokens != 5 {
		t.Fatalf("3d ago %+v want %s", points[3], wantDay)
	}
}

func TestCursorAutoHasNoListPrice(t *testing.T) {
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	prices, err := NewPriceStore(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, model := range []string{"cursor-auto", "auto", "default"} {
		if usd := prices.Estimate("cursor", model, PriceUsage{Input: 1_000_000, Output: 1_000_000, CacheRead: 1_000_000, CacheWrite: 0}); usd != 0 {
			t.Fatalf("%s usd %v", model, usd)
		}
	}
	if prices.Estimate("cursor", "composer-2.5", PriceUsage{Input: 1_000_000, Output: 0, CacheRead: 0, CacheWrite: 0}) != 0.5 {
		t.Fatalf("composer usd %v", prices.Estimate("cursor", "composer-2.5", PriceUsage{Input: 1_000_000, Output: 0, CacheRead: 0, CacheWrite: 0}))
	}
}

func TestCursorOverlaySeedsExistingCatalog(t *testing.T) {
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.SQL.Exec(`INSERT INTO prices(provider, model, input, output, cache_read, cache_write, fetched_at) VALUES ('anthropic', 'claude-opus-4-7', 5, 25, 0.5, 6.25, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SQL.Exec(`INSERT INTO prices(provider, model, input, output, cache_read, cache_write, fetched_at) VALUES ('cursor', 'cursor-auto', 0.5, 2.5, 0.2, NULL, 1)`); err != nil {
		t.Fatal(err)
	}
	prices, err := NewPriceStore(d)
	if err != nil {
		t.Fatal(err)
	}
	if prices.Estimate("cursor", "composer-2.5", PriceUsage{Input: 1_000_000, Output: 0, CacheRead: 0, CacheWrite: 0}) != 0.5 {
		t.Fatalf("overlay missing: %v", prices.Estimate("cursor", "composer-2.5", PriceUsage{Input: 1_000_000, Output: 0, CacheRead: 0, CacheWrite: 0}))
	}
	if prices.Estimate("cursor", "cursor-auto", PriceUsage{Input: 1_000_000, Output: 0, CacheRead: 0, CacheWrite: 0}) != 0 {
		t.Fatalf("auto leftover priced: %v", prices.Estimate("cursor", "cursor-auto", PriceUsage{Input: 1_000_000, Output: 0, CacheRead: 0, CacheWrite: 0}))
	}
}

// An event late in the UTC evening is already the next day in Warsaw (UTC+1/+2).
func TestDailyCountsDaysInTheViewersZone(t *testing.T) {
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	usage := NewUsageStore(d)
	waw, err := time.LoadLocation("Europe/Warsaw")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(waw)
	// 00:30 Warsaw time, three days ago: still the previous day in UTC.
	ts := time.Date(now.Year(), now.Month(), now.Day()-3, 0, 30, 0, 0, waw)
	if err := usage.Record(domain.UsageEvent{TS: ts.UnixMilli(), Provider: domain.ProviderClaude, Model: "m", Inbound: domain.InboundOpenAIChat, Status: "ok", USD: 2}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		loc  *time.Location
		want string
	}{{waw, ts.Format("2006-01-02")}, {time.UTC, ts.UTC().Format("2006-01-02")}} {
		points, err := usage.Daily(7, c.loc)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range points {
			if (p.USD > 0) != (p.Day == c.want) {
				t.Fatalf("%s: %+v, want the event on %s", c.loc, points, c.want)
			}
		}
	}
}

// A key's daily cap counts from midnight in the given zone.
func TestTodayTokensForKeyCountsFromMidnightInZone(t *testing.T) {
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	usage := NewUsageStore(d)
	// A zone 14 hours ahead and one 11 hours behind: an event 13 hours ago is
	// before midnight in one of them whatever the time now.
	east, _ := time.LoadLocation("Pacific/Kiritimati")
	west, _ := time.LoadLocation("Pacific/Pago_Pago")
	ts := time.Now().Add(-13 * time.Hour)
	if err := usage.Record(domain.UsageEvent{TS: ts.UnixMilli(), KeyID: "k", Provider: domain.ProviderClaude, Model: "m", Inbound: domain.InboundOpenAIChat, Status: "ok", PromptTokens: 7}); err != nil {
		t.Fatal(err)
	}
	for _, loc := range []*time.Location{east, west, time.UTC} {
		n := time.Now().In(loc)
		midnight := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, loc)
		want := int64(0)
		if !ts.Before(midnight) {
			want = 7
		}
		got, err := usage.TodayTokensForKey("k", loc)
		if err != nil || got != want {
			t.Fatalf("%s: got %d want %d (%v)", loc, got, want, err)
		}
	}
}

func TestUsagePurgeKeepsEverythingAtZero(t *testing.T) {
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	usage := NewUsageStore(d)
	day := int64(24 * 60 * 60 * 1000)
	for _, age := range []int64{1, 31, 400} {
		if err := usage.Record(domain.UsageEvent{TS: nowMs() - age*day, Provider: domain.ProviderClaude, Model: "m", Inbound: domain.InboundOpenAIChat, Status: "ok"}); err != nil {
			t.Fatal(err)
		}
	}
	count := func() int64 {
		var n int64
		_ = d.SQL.QueryRow(`SELECT COUNT(*) FROM usage_events`).Scan(&n)
		return n
	}
	if n, err := usage.Purge(0); err != nil || n != 0 || count() != 3 {
		t.Fatalf("0 days must keep everything: deleted %d, left %d, %v", n, count(), err)
	}
	if n, err := usage.Purge(30); err != nil || n != 2 || count() != 1 {
		t.Fatalf("30 days: deleted %d, left %d, %v", n, count(), err)
	}
}

func openUsage(t *testing.T) (*db.DB, *UsageStore) {
	t.Helper()
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d, NewUsageStore(d)
}

func TestRecordUpdatesQuarterRollup(t *testing.T) {
	d, usage := openUsage(t)
	base := (nowMs() / quarterMs) * quarterMs // the start of this quarter
	for _, ev := range []domain.UsageEvent{
		{TS: base + 1000, KeyID: "k1", CredentialID: "c1", Provider: domain.ProviderClaude, Model: "m", Inbound: domain.InboundClaudeMessages,
			PromptTokens: 10, CompletionTokens: 5, CacheReadTokens: 100, CacheWriteTokens: 7, LatencyMs: 200, Status: "ok", USD: 0.5},
		{TS: base + 60_000, KeyID: "k1", CredentialID: "c1", Provider: domain.ProviderClaude, Model: "m", Inbound: domain.InboundClaudeMessages,
			PromptTokens: 1, CompletionTokens: 2, CacheReadTokens: 3, CacheWriteTokens: 4, LatencyMs: 300, Status: "error", USD: 0.25},
		// No key or account: stored as empty strings, its own row.
		{TS: base + 2000, Provider: domain.ProviderClaude, Model: "m", Inbound: domain.InboundClaudeMessages, Status: "ok"},
	} {
		if err := usage.Record(ev); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	_ = d.SQL.QueryRow(`SELECT COUNT(*) FROM usage_quarters`).Scan(&n)
	if n != 2 {
		t.Fatalf("want 2 quarter rows, got %d", n)
	}
	rows, err := usage.Quarters(base, base+quarterMs)
	if err != nil || len(rows) != 2 {
		t.Fatalf("%v %+v", err, rows)
	}
	var r QuarterRow
	for _, x := range rows {
		if x.KeyID == "k1" {
			r = x
		} else if x.KeyID != "" || x.CredentialID != "" || x.Requests != 1 {
			t.Fatalf("keyless row %+v", x)
		}
	}
	want := QuarterRow{Q: base / quarterMs, Provider: "claude", Model: "m", CredentialID: "c1", KeyID: "k1", Inbound: "claude.messages",
		Requests: 2, PromptTokens: 11, CompletionTokens: 7, CacheReadTokens: 103, CacheWriteTokens: 11, USD: 0.75, Errors: 1, LatencyMs: 500}
	if r != want {
		t.Fatalf("rollup\n got %+v\nwant %+v", r, want)
	}
}

// insertRawEvents writes requests straight into usage_events, as a version
// from before the rollup did.
func insertRawEvents(t *testing.T, d *db.DB, base int64) {
	t.Helper()
	for i, ts := range []int64{base - quarterMs + 5, base + 5, base + 10} {
		status := "ok"
		if i == 2 {
			status = "error"
		}
		if _, err := d.SQL.Exec(`INSERT INTO usage_events(ts, key_id, provider, model, inbound, prompt_tokens, completion_tokens, latency_ms, status, usd)
			VALUES (?, NULL, 'claude', 'm', 'openai.chat', 10, 1, 100, ?, 0.1)`, ts, status); err != nil {
			t.Fatal(err)
		}
	}
}

func quartersBuilt(d *db.DB) string {
	var v string
	_ = d.SQL.QueryRow(`SELECT value FROM settings WHERE key = ?`, settingQuartersBuilt).Scan(&v)
	return v
}

func TestQuarterBackfillFillsFromEvents(t *testing.T) {
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	base := (nowMs() / quarterMs) * quarterMs
	insertRawEvents(t, d, base)
	if quartersBuilt(d) != "" {
		t.Fatal("flag set before the store opened")
	}
	usage := NewUsageStore(d)
	rows, err := usage.Quarters(0, base+quarterMs)
	if err != nil || len(rows) != 2 {
		t.Fatalf("%v %+v", err, rows)
	}
	if r := rows[1]; r.Q != base/quarterMs || r.Requests != 2 || r.PromptTokens != 20 || r.Errors != 1 || r.LatencyMs != 200 || r.KeyID != "" {
		t.Fatalf("backfilled %+v", r)
	}
	if q, ok := usage.FirstQuarter(); !ok || q != base/quarterMs-1 {
		t.Fatalf("first quarter %d %v", q, ok)
	}
	if quartersBuilt(d) != "1" {
		t.Fatal("flag not set after the build")
	}
	// Opening again doesn't add the rows twice.
	usage = NewUsageStore(d)
	if rows, _ := usage.Quarters(0, base+quarterMs); len(rows) != 2 || rows[1].Requests != 2 {
		t.Fatalf("second open %+v", rows)
	}
}

func TestQuarterBackfillSkippedOnceBuilt(t *testing.T) {
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	base := (nowMs() / quarterMs) * quarterMs
	insertRawEvents(t, d, base)
	if _, err := d.SQL.Exec(`INSERT INTO settings(key, value) VALUES (?, '1')`, settingQuartersBuilt); err != nil {
		t.Fatal(err)
	}
	usage := NewUsageStore(d)
	if rows, _ := usage.Quarters(0, base+quarterMs); len(rows) != 0 {
		t.Fatalf("built flag set, nothing should be rebuilt: %+v", rows)
	}
}

func TestQuarterBackfillReplacesEarlierRows(t *testing.T) {
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	base := (nowMs() / quarterMs) * quarterMs
	insertRawEvents(t, d, base)
	// A quarter row written before the build, by a version that recorded into
	// the rollup but never built it from the older requests.
	if _, err := d.SQL.Exec(`INSERT INTO usage_quarters(q, provider, model, inbound, requests, prompt_tokens)
		VALUES (?, 'claude', 'm', 'openai.chat', 1, 10)`, base/quarterMs); err != nil {
		t.Fatal(err)
	}
	usage := NewUsageStore(d)
	rows, err := usage.Quarters(0, base+quarterMs)
	if err != nil || len(rows) != 2 {
		t.Fatalf("%v %+v", err, rows)
	}
	if r := rows[0]; r.Q != base/quarterMs-1 || r.Requests != 1 {
		t.Fatalf("missing older quarter %+v", r)
	}
	if r := rows[1]; r.Q != base/quarterMs || r.Requests != 2 || r.PromptTokens != 20 || r.Errors != 1 {
		t.Fatalf("rebuilt %+v", r)
	}
	if quartersBuilt(d) != "1" {
		t.Fatal("flag not set after the build")
	}
}

func TestPurgeRemovesOldQuarters(t *testing.T) {
	d, usage := openUsage(t)
	day := int64(24 * 60 * 60 * 1000)
	for _, age := range []int64{1, 31, 400} {
		if err := usage.Record(domain.UsageEvent{TS: nowMs() - age*day, Provider: domain.ProviderClaude, Model: "m", Inbound: domain.InboundOpenAIChat, Status: "ok"}); err != nil {
			t.Fatal(err)
		}
	}
	quarters := func() (n int) {
		_ = d.SQL.QueryRow(`SELECT COUNT(*) FROM usage_quarters`).Scan(&n)
		return n
	}
	if _, err := usage.Purge(0); err != nil || quarters() != 3 {
		t.Fatalf("0 days keeps every quarter: %d, %v", quarters(), err)
	}
	if _, err := usage.Purge(30); err != nil || quarters() != 1 {
		t.Fatalf("30 days leaves 1 quarter: %d, %v", quarters(), err)
	}
}

func TestQuartersRangeBounds(t *testing.T) {
	_, usage := openUsage(t)
	base := (nowMs()/quarterMs - 10) * quarterMs
	for i := int64(0); i < 4; i++ {
		if err := usage.Record(domain.UsageEvent{TS: base + i*quarterMs, Provider: domain.ProviderClaude, Model: "m", Inbound: domain.InboundOpenAIChat, Status: "ok"}); err != nil {
			t.Fatal(err)
		}
	}
	qs := func(from, to int64) (out []int64) {
		rows, err := usage.Quarters(from, to)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			out = append(out, r.Q-base/quarterMs)
		}
		return out
	}
	for _, c := range []struct {
		from, to int64
		want     string
	}{
		{base, base + 2*quarterMs, "[0 1]"},           // to is exclusive at a quarter boundary
		{base + 1, base + 2*quarterMs + 1, "[0 1 2]"}, // from rounds down, to rounds up
		{base + quarterMs, base + 4*quarterMs, "[1 2 3]"},
		{base + 4*quarterMs, base + 9*quarterMs, "[]"},
	} {
		if got := fmt.Sprint(qs(c.from, c.to)); got != c.want {
			t.Fatalf("Quarters(%d, %d) = %s, want %s", c.from-base, c.to-base, got, c.want)
		}
	}
}

func TestPurgeDeletesInBatchesUpToAQuarter(t *testing.T) {
	d, usage := openUsage(t)
	day := int64(24 * 60 * 60 * 1000)
	old := nowMs() - 400*day
	// More rows than one batch deletes.
	if _, err := d.SQL.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO usage_events(ts, provider, model, inbound, prompt_tokens, completion_tokens, latency_ms, status, usd)
		SELECT ?, 'claude', 'm', 'openai.chat', 1, 1, 1, 'ok', 0 FROM n`, 2*purgeBatch+1, old); err != nil {
		t.Fatal(err)
	}
	// Older than 30 days, but in the quarter the cutoff falls in: it stays,
	// like that quarter's row.
	cutoffQuarter := (nowMs() - 30*day) / quarterMs * quarterMs
	if err := usage.Record(domain.UsageEvent{TS: cutoffQuarter + 1, Provider: domain.ProviderClaude, Model: "m", Inbound: domain.InboundOpenAIChat, Status: "ok"}); err != nil {
		t.Fatal(err)
	}
	n, err := usage.Purge(30)
	if err != nil || n != 2*purgeBatch+1 {
		t.Fatalf("deleted %d, %v", n, err)
	}
	var events, quarters int
	_ = d.SQL.QueryRow(`SELECT COUNT(*) FROM usage_events`).Scan(&events)
	_ = d.SQL.QueryRow(`SELECT COUNT(*) FROM usage_quarters`).Scan(&quarters)
	if events != 1 || quarters != 1 {
		t.Fatalf("left %d events and %d quarters, want 1 and 1", events, quarters)
	}
}
