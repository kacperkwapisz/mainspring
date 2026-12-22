package app

import (
	"net/http"
	"testing"
	"time"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/proxy"
)

// meterEvent records one request at ts for the meter tests.
func meterEvent(t *testing.T, b *Booted, ts time.Time, ev domain.UsageEvent) {
	t.Helper()
	ev.TS = ts.UnixMilli()
	if ev.Provider == "" {
		ev.Provider = domain.ProviderClaude
	}
	if ev.Model == "" {
		ev.Model = "m1"
	}
	if ev.Inbound == "" {
		ev.Inbound = domain.InboundClaudeMessages
	}
	if ev.Status == "" {
		ev.Status = "ok"
	}
	if err := b.Hub.Usage.Record(ev); err != nil {
		t.Fatal(err)
	}
}

func getMeter(t *testing.T, b *Booted, query string) map[string]any {
	t.Helper()
	code, out := apiCall(t, b, http.MethodGet, "/api/meter"+query, nil)
	if code != 200 {
		t.Fatalf("%s: %d %v", query, code, out)
	}
	return out
}

func num(v any) float64 { return v.(float64) }

// groupRow finds a row in one of the response's groups.
func groupRow(t *testing.T, m map[string]any, dim, id string) map[string]any {
	t.Helper()
	for _, raw := range m["groups"].(map[string]any)[dim].([]any) {
		if row := raw.(map[string]any); row["id"] == id {
			return row
		}
	}
	return nil
}

func ids(m map[string]any, dim string) []string {
	out := []string{}
	for _, raw := range m["groups"].(map[string]any)[dim].([]any) {
		out = append(out, raw.(map[string]any)["id"].(string))
	}
	return out
}

func setZone(t *testing.T, b *Booted, name string) *time.Location {
	t.Helper()
	if err := b.Hub.Settings.Set(proxy.SettingTimezone, name); err != nil {
		t.Fatal(err)
	}
	return proxy.Zone(b.Hub)
}

func TestMeterRanges(t *testing.T) {
	b := bootAPI(t)
	loc := setZone(t, b, "Europe/Berlin")
	now := time.Now().In(loc)
	today := midnight(now)
	meterEvent(t, b, now, domain.UsageEvent{PromptTokens: 10, CacheReadTokens: 30, CacheWriteTokens: 5, CompletionTokens: 7, USD: 1, LatencyMs: 100})
	meterEvent(t, b, today.AddDate(0, 0, -10).Add(12*time.Hour), domain.UsageEvent{PromptTokens: 1, USD: 2, LatencyMs: 300})

	for _, c := range []struct {
		rng    string
		days   int
		bucket string
		reqs   float64
	}{
		{"today", 1, "hour", 1}, {"", 1, "hour", 1}, {"7d", 7, "day", 1}, {"30d", 30, "day", 2}, {"90d", 90, "day", 2},
	} {
		m := getMeter(t, b, "?range="+c.rng)
		from := today.AddDate(0, 0, -(c.days - 1)).Format(dayLayout)
		if m["from"] != from || m["to"] != today.Format(dayLayout) || m["today"] != today.Format(dayLayout) || m["bucket"] != c.bucket {
			t.Fatalf("%q: from %v to %v bucket %v", c.rng, m["from"], m["to"], m["bucket"])
		}
		want := c.days
		if c.bucket == "hour" {
			want = 24
		}
		if n := len(m["series"].([]any)); n != want {
			t.Fatalf("%q: %d buckets, want %d", c.rng, n, want)
		}
		if got := num(m["totals"].(map[string]any)["requests"]); got != c.reqs {
			t.Fatalf("%q: %v requests, want %v", c.rng, got, c.reqs)
		}
	}

	// Today's hours: start and label name the local hour.
	m := getMeter(t, b, "?range=today")
	if m["range"] != "today" {
		t.Fatalf("range %v", m["range"])
	}
	hour := m["series"].([]any)[now.Hour()].(map[string]any)
	if hour["start"] != today.Format(dayLayout)+"T"+now.Format("15") || hour["label"] != now.Format("15")+":00" || num(hour["totals"].(map[string]any)["requests"]) != 1 {
		t.Fatalf("hour bucket %v", hour)
	}
	tot := m["totals"].(map[string]any)
	if num(tot["input"]) != 45 || num(tot["uncached"]) != 10 || num(tot["tokens"]) != 52 || num(tot["avg_latency_ms"]) != 100 {
		t.Fatalf("totals %v", tot)
	}

	// Custom days override range.
	from, to := today.AddDate(0, 0, -12), today.AddDate(0, 0, -9)
	m = getMeter(t, b, "?range=7d&from="+from.Format(dayLayout)+"&to="+to.Format(dayLayout))
	if m["range"] != "custom" || m["from"] != from.Format(dayLayout) || len(m["series"].([]any)) != 4 || num(m["totals"].(map[string]any)["requests"]) != 1 {
		t.Fatalf("custom %v %v %v", m["range"], m["from"], m["totals"])
	}
}

func TestMeterAllStartsAtFirstDay(t *testing.T) {
	b := bootAPI(t)
	loc := setZone(t, b, "Europe/Berlin")
	now := time.Now().In(loc)
	today := midnight(now)

	m := getMeter(t, b, "?range=all")
	if m["from"] != today.Format(dayLayout) || m["first_day"] != today.Format(dayLayout) || m["previous"] != nil {
		t.Fatalf("no data: all is just today: %v %v %v", m["from"], m["first_day"], m["previous"])
	}

	first := today.AddDate(0, 0, -40).Add(9 * time.Hour)
	meterEvent(t, b, first, domain.UsageEvent{})
	meterEvent(t, b, now, domain.UsageEvent{})
	m = getMeter(t, b, "?range=all")
	if m["from"] != first.Format(dayLayout) || m["first_day"] != first.Format(dayLayout) || m["bucket"] != "day" {
		t.Fatalf("all: from %v first %v bucket %v", m["from"], m["first_day"], m["bucket"])
	}
	if len(m["series"].([]any)) != 41 || num(m["totals"].(map[string]any)["requests"]) != 2 {
		t.Fatalf("all: %d buckets, %v", len(m["series"].([]any)), m["totals"])
	}
	// Nothing before the first day to compare with.
	if m["previous"] != nil {
		t.Fatalf("previous before first_day must be null: %v", m["previous"])
	}
	if row := groupRow(t, m, "model", "m1"); row["previous"] != nil {
		t.Fatalf("row previous must be null too: %v", row["previous"])
	}
	// 7 days back is after the first day, so it compares.
	m = getMeter(t, b, "?range=7d")
	prev, _ := m["previous"].(map[string]any)
	if prev == nil || prev["from"] != today.AddDate(0, 0, -13).Format(dayLayout) || prev["to"] != today.AddDate(0, 0, -7).Format(dayLayout) {
		t.Fatalf("previous %v", m["previous"])
	}
	if row := groupRow(t, m, "model", "m1"); row["previous"] == nil || num(row["previous"].(map[string]any)["requests"]) != 0 {
		t.Fatalf("a row with nothing before compares with zero: %v", row["previous"])
	}
}

func TestMeterDSTWeek(t *testing.T) {
	b := bootAPI(t)
	loc := setZone(t, b, "Europe/Berlin")
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	// Clocks go back at 03:00 on Sunday 25 October 2026, so that day has 25 hours.
	for _, s := range []string{"2026-10-24 23:50", "2026-10-25 00:10", "2026-10-25 23:50", "2026-10-26 00:10"} {
		meterEvent(t, b, at(s), domain.UsageEvent{})
	}
	// 02:30 happens twice: first in summer time (00:30 UTC), then in winter time (01:30 UTC).
	meterEvent(t, b, time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC), domain.UsageEvent{})
	meterEvent(t, b, time.Date(2026, 10, 25, 1, 30, 0, 0, time.UTC), domain.UsageEvent{})
	m := getMeter(t, b, "?from=2026-10-19&to=2026-10-26")
	want := []float64{0, 0, 0, 0, 0, 1, 4, 1}
	for i, raw := range m["series"].([]any) {
		bk := raw.(map[string]any)
		if got := num(bk["totals"].(map[string]any)["requests"]); got != want[i] {
			t.Fatalf("day %s: %v requests, want %v", bk["start"], got, want[i])
		}
	}
	m = getMeter(t, b, "?from=2026-10-25&to=2026-10-25")
	series := m["series"].([]any)
	if m["bucket"] != "hour" || len(series) != 24 {
		t.Fatalf("one day is hours: %v %d", m["bucket"], len(series))
	}
	if got := num(series[2].(map[string]any)["totals"].(map[string]any)["requests"]); got != 2 {
		t.Fatalf("both 02:00 hours land in one bucket: %v", got)
	}
	// Day rows come newest first; the 24th compares with the 23rd.
	days := m["groups"].(map[string]any)["day"].([]any)
	if len(days) != 24 || days[0].(map[string]any)["id"] != "2026-10-25T23" {
		t.Fatalf("day rows %v", days[0])
	}
	m = getMeter(t, b, "?from=2026-10-19&to=2026-10-26")
	day := groupRow(t, m, "day", "2026-10-26")
	if day["label"] != "Mon 26 Oct" || num(day["previous"].(map[string]any)["requests"]) != 4 {
		t.Fatalf("day row %v", day)
	}
}

func TestMeterWeekBuckets(t *testing.T) {
	b := bootAPI(t)
	loc := setZone(t, b, "Europe/Berlin")
	meterEvent(t, b, time.Date(2026, 1, 1, 12, 0, 0, 0, loc), domain.UsageEvent{})
	meterEvent(t, b, time.Date(2026, 1, 5, 12, 0, 0, 0, loc), domain.UsageEvent{})
	m := getMeter(t, b, "?from=2026-01-01&to=2026-06-30")
	series := m["series"].([]any)
	first := series[0].(map[string]any)
	// 1 January 2026 is a Thursday; its week starts on Monday 29 December.
	if m["bucket"] != "week" || first["start"] != "2025-12-29" || num(first["totals"].(map[string]any)["requests"]) != 1 {
		t.Fatalf("week buckets: %v %v", m["bucket"], first)
	}
	if second := series[1].(map[string]any); second["start"] != "2026-01-05" || num(second["totals"].(map[string]any)["requests"]) != 1 {
		t.Fatalf("second week %v", second)
	}
	if last := series[len(series)-1].(map[string]any); last["start"] != "2026-06-29" {
		t.Fatalf("last week %v", last)
	}
	if row := groupRow(t, m, "day", "2025-12-29"); row["label"] != "1 Jan to 4 Jan" {
		t.Fatalf("a partial week is labelled by its days in the span: %v", row["label"])
	}
	if got := getMeter(t, b, "?from=2026-01-01&to=2026-04-02")["bucket"]; got != "day" {
		t.Fatalf("92 days are still days: %v", got)
	}
}

func TestMeterFiltersIgnoreTheirOwnDimension(t *testing.T) {
	b := bootAPI(t)
	setZone(t, b, "UTC")
	a := saveCred(t, b, domain.ProviderClaude, "a@x.pl")
	c := saveCred(t, b, domain.ProviderClaude, "c@x.pl")
	now := time.Now()
	meterEvent(t, b, now, domain.UsageEvent{CredentialID: a.ID, Model: "m1", USD: 3})
	meterEvent(t, b, now, domain.UsageEvent{CredentialID: a.ID, Model: "m2", USD: 1, Status: "error"})
	meterEvent(t, b, now, domain.UsageEvent{CredentialID: c.ID, Model: "m3", USD: 5})
	meterEvent(t, b, now, domain.UsageEvent{CredentialID: c.ID, Model: "m1", USD: 0.5, Inbound: "mcp.web_search"})

	m := getMeter(t, b, "?range=7d&account="+a.ID)
	if tot := m["totals"].(map[string]any); num(tot["requests"]) != 2 || num(tot["usd"]) != 4 || num(tot["errors"]) != 1 {
		t.Fatalf("totals for account a: %v", tot)
	}
	if got := ids(m, "account"); len(got) != 2 || got[0] != c.ID {
		t.Fatalf("the account group keeps every account, costliest first: %v", got)
	}
	if got := ids(m, "model"); len(got) != 2 || got[0] != "m1" || got[1] != "m2" {
		t.Fatalf("the model group follows the account filter: %v", got)
	}
	if f := m["filters"].([]any); len(f) != 1 || f[0].(map[string]any)["label"] != "a@x.pl" || f[0].(map[string]any)["dim"] != "account" {
		t.Fatalf("filters %v", f)
	}
	if got := m["chart_models"].([]any); len(got) != 2 {
		t.Fatalf("chart models follow every filter: %v", got)
	}

	m = getMeter(t, b, "?range=7d&account="+a.ID+"&model=m1")
	if num(m["totals"].(map[string]any)["requests"]) != 1 {
		t.Fatalf("two filters: %v", m["totals"])
	}
	if got := ids(m, "model"); len(got) != 2 {
		t.Fatalf("models of account a, with m1 highlighted by the panel: %v", got)
	}
	if got := ids(m, "account"); len(got) != 2 {
		t.Fatalf("accounts that used m1: %v", got)
	}
	if got := ids(m, "app"); len(got) != 1 || got[0] != "claude.messages" {
		t.Fatalf("apps for account a and m1: %v", got)
	}

	m = getMeter(t, b, "?range=7d&app=mcp.web_search")
	if row := groupRow(t, m, "app", "mcp.web_search"); row == nil || row["label"] != "Web search" || num(m["totals"].(map[string]any)["requests"]) != 1 {
		t.Fatalf("app filter %v %v", row, m["totals"])
	}
	if row := groupRow(t, m, "provider", "claude"); row == nil || row["label"] != "Claude" {
		t.Fatalf("provider row %v", row)
	}
}

func TestMeterChartModels(t *testing.T) {
	b := bootAPI(t)
	setZone(t, b, "UTC")
	now := time.Now().UTC()
	for i, model := range []string{"a", "b", "c", "d", "e", "f"} {
		meterEvent(t, b, now, domain.UsageEvent{Model: model, USD: float64(10 - i), CompletionTokens: 1})
	}
	m := getMeter(t, b, "?range=today")
	got := m["chart_models"].([]any)
	if len(got) != 5 || got[0] != "a" || got[3] != "d" || got[4] != "other" {
		t.Fatalf("chart models %v", got)
	}
	bk := m["series"].([]any)[now.Hour()].(map[string]any)["models"].(map[string]any)
	if len(bk) != 5 || num(bk["other"].(map[string]any)["usd"]) != 11 || num(bk["other"].(map[string]any)["requests"]) != 2 {
		t.Fatalf("bucket models %v", bk)
	}
}

func TestMeterLabels(t *testing.T) {
	b := bootAPI(t)
	setZone(t, b, "UTC")
	a := saveCred(t, b, domain.ProviderCodex, "a@x.pl")
	key, err := b.Hub.Keys.Create("laptop", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	meterEvent(t, b, now, domain.UsageEvent{CredentialID: a.ID, KeyID: key.Key.ID, Provider: domain.ProviderCodex})
	meterEvent(t, b, now, domain.UsageEvent{CredentialID: "gone", KeyID: "gone-key"})
	meterEvent(t, b, now, domain.UsageEvent{})
	m := getMeter(t, b, "?range=today")
	for _, c := range []struct{ dim, id, label, detail string }{
		{"account", a.ID, "a@x.pl", "Codex"},
		{"account", "gone", "Removed account", "Claude"},
		{"account", "none", "No account", ""},
		{"key", key.Key.ID, "laptop", ""},
		{"key", "gone-key", "Removed key", ""},
		{"key", "none", "No key", ""},
		{"app", "claude.messages", "Anthropic Messages", ""},
	} {
		row := groupRow(t, m, c.dim, c.id)
		if row == nil || row["label"] != c.label || row["detail"] != c.detail {
			t.Fatalf("%s %s: %v", c.dim, c.id, row)
		}
	}
	if row := groupRow(t, m, "model", "m1"); row["provider"] != "claude" {
		t.Fatalf("model provider %v", row["provider"])
	}
	m = getMeter(t, b, "?range=today&account=none&key=none")
	if num(m["totals"].(map[string]any)["requests"]) != 1 {
		t.Fatalf("none filters %v", m["totals"])
	}
	f := m["filters"].([]any)
	if len(f) != 2 || f[0].(map[string]any)["id"] != "none" || f[0].(map[string]any)["label"] != "No account" {
		t.Fatalf("filters %v", f)
	}
}

func TestMeterRejectsBadQueries(t *testing.T) {
	b := bootAPI(t)
	for _, q := range []string{
		"?from=2026-13-01&to=2026-12-01",
		"?from=yesterday&to=2026-12-01",
		"?from=2026-12-01&to=12/02/2026",
		"?from=2026-12-02&to=2026-12-01",
		"?from=2000-01-01&to=2026-12-01",
	} {
		code, out := apiCall(t, b, http.MethodGet, "/api/meter"+q, nil)
		if code != 400 || out["error"].(map[string]any)["code"] != "meter_query_invalid" {
			t.Fatalf("%s: %d %v", q, code, out)
		}
	}
	if code, _ := apiCall(t, b, http.MethodGet, "/api/meter?from=2017-01-01&to=2026-12-31", nil); code != 200 {
		t.Fatalf("3652 days are allowed: %d", code)
	}
}

// fixMeterNow makes the Meter read at a fixed time for one test.
func fixMeterNow(t *testing.T, now time.Time) {
	t.Helper()
	meterNow = func() time.Time { return now }
	t.Cleanup(func() { meterNow = time.Now })
}

func requests(v any) float64 { return num(v.(map[string]any)["requests"]) }

func TestMeterComparesUpToTheSameTime(t *testing.T) {
	b := bootAPI(t)
	setZone(t, b, "UTC")
	at := func(s string) time.Time {
		v, err := time.Parse("2006-01-02 15:04", s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	fixMeterNow(t, at("2026-06-10 12:20"))
	for _, s := range []string{
		"2026-06-10 10:00", "2026-06-10 12:05", "2026-06-10 11:10", "2026-06-10 11:40", // today
		"2026-06-09 10:00", "2026-06-09 10:00", "2026-06-09 12:10", // yesterday before 12:20 (12:10's quarter starts at 12:00)
		"2026-06-09 12:30", "2026-06-09 20:00", "2026-06-09 20:00", // yesterday after 12:20
		"2026-06-02 09:00", "2026-06-02 15:00", "2026-06-04 10:00", "2026-05-27 01:00", // earlier weeks
	} {
		meterEvent(t, b, at(s), domain.UsageEvent{})
	}

	m := getMeter(t, b, "?range=today")
	if got := requests(m["totals"]); got != 4 {
		t.Fatalf("today %v", got)
	}
	if got := requests(m["previous"].(map[string]any)["totals"]); got != 3 {
		t.Fatalf("yesterday up to 12:20 has 3 requests, got %v", got)
	}
	// The current hour compares with 11:00 to 11:20; earlier hours with the whole hour before.
	if row := groupRow(t, m, "day", "2026-06-10T12"); row == nil || requests(row["previous"]) != 1 {
		t.Fatalf("this hour %v", row)
	}
	if row := groupRow(t, m, "day", "2026-06-10T11"); requests(row["previous"]) != 1 || requests(row["totals"]) != 2 {
		t.Fatalf("the hour before %v", row)
	}

	m = getMeter(t, b, "?range=7d")
	if got := requests(m["previous"].(map[string]any)["totals"]); got != 2 {
		t.Fatalf("the previous 7 days end at 12:20 on 2 June: %v", got)
	}
	if row := groupRow(t, m, "day", "2026-06-10"); requests(row["previous"]) != 3 {
		t.Fatalf("today compares with yesterday up to 12:20: %v", row["previous"])
	}
	if row := groupRow(t, m, "day", "2026-06-09"); requests(row["previous"]) != 0 || requests(row["totals"]) != 6 {
		t.Fatalf("yesterday compares with all of the day before: %v", row)
	}

	// Weeks: Wednesday 10 June's week compares with Monday 1 June to Wednesday 3 June 12:20.
	m = getMeter(t, b, "?from=2026-01-05&to=2026-06-10")
	if m["bucket"] != "week" {
		t.Fatalf("bucket %v", m["bucket"])
	}
	if row := groupRow(t, m, "day", "2026-06-08"); row == nil || requests(row["previous"]) != 2 {
		t.Fatalf("this week %v", row)
	}
	if row := groupRow(t, m, "day", "2026-06-01"); requests(row["totals"]) != 3 {
		t.Fatalf("last week %v", row)
	}
}

func TestMeterDayRowsStopAtNow(t *testing.T) {
	b := bootAPI(t)
	setZone(t, b, "UTC")
	now := time.Date(2026, 6, 10, 12, 20, 0, 0, time.UTC)
	fixMeterNow(t, now)
	meterEvent(t, b, now.AddDate(0, 0, -3), domain.UsageEvent{})
	meterEvent(t, b, now.Add(-time.Hour), domain.UsageEvent{})

	m := getMeter(t, b, "?range=today")
	got := ids(m, "day")
	if len(got) != 13 || got[0] != "2026-06-10T12" || got[12] != "2026-06-10T00" {
		t.Fatalf("hours up to now, newest first: %v", got)
	}
	if n := len(m["series"].([]any)); n != 24 {
		t.Fatalf("the chart keeps every hour: %d", n)
	}
	m = getMeter(t, b, "?from=2026-06-09&to=2026-06-12")
	if got := ids(m, "day"); len(got) != 2 || got[0] != "2026-06-10" {
		t.Fatalf("days that haven't happened aren't rows: %v", got)
	}
	if got := ids(getMeter(t, b, "?from=2026-06-11&to=2026-06-12"), "day"); len(got) != 0 {
		t.Fatalf("a span in the future has no rows: %v", got)
	}
}

func TestMeterKeepsRowsOnlyInThePreviousSpan(t *testing.T) {
	b := bootAPI(t)
	setZone(t, b, "UTC")
	now := time.Date(2026, 6, 10, 12, 20, 0, 0, time.UTC)
	fixMeterNow(t, now)
	a := saveCred(t, b, domain.ProviderClaude, "a@x.pl")
	// The 7 days before this week start on 28 May.
	meterEvent(t, b, time.Date(2026, 5, 28, 9, 0, 0, 0, time.UTC), domain.UsageEvent{CredentialID: "gone", Model: "old", USD: 2})
	meterEvent(t, b, now.AddDate(0, 0, -9), domain.UsageEvent{CredentialID: "gone", Model: "old", USD: 2})
	meterEvent(t, b, now.AddDate(0, 0, -1), domain.UsageEvent{CredentialID: a.ID, USD: 1})

	m := getMeter(t, b, "?range=7d")
	row := groupRow(t, m, "account", "gone")
	if row == nil || requests(row["totals"]) != 0 || requests(row["previous"]) != 2 || row["label"] != "Removed account" {
		t.Fatalf("an account used only before stays, at zero: %v", row)
	}
	if got := ids(m, "account"); len(got) != 2 || got[0] != a.ID {
		t.Fatalf("rows used now come first: %v", got)
	}
	if got := m["chart_models"].([]any); len(got) != 1 || got[0] != "m1" {
		t.Fatalf("the chart only has models used in the span: %v", got)
	}
	// 30 days hold both requests, with nothing on record before to compare.
	m = getMeter(t, b, "?range=30d")
	if row := groupRow(t, m, "account", "gone"); row == nil || requests(row["totals"]) != 2 || m["previous"] != nil {
		t.Fatalf("30 days: %v", row)
	}
	if m = getMeter(t, b, "?range=today"); groupRow(t, m, "account", "gone") != nil {
		t.Fatal("rows from before the previous span don't show")
	}
}

func TestMeterQueryMessages(t *testing.T) {
	b := bootAPI(t)
	setZone(t, b, "UTC")
	for q, want := range map[string]string{
		"?range=week":                         "range must be today, 7d, 30d, 90d or all",
		"?range=custom":                       "range must be today, 7d, 30d, 90d or all",
		"?from=2026-02-01":                    "send both from and to, or neither",
		"?to=2026-02-01":                      "send both from and to, or neither",
		"?from=2026-02-30&to=2026-03-01":      "from is 2026-02-30, and that date doesn't exist",
		"?from=2026-02-01&to=2026-02-1":       "write to as YYYY-MM-DD",
		"?range=all&from=2026-01-01&to=2026-": "write to as YYYY-MM-DD",
		"?range=30d&bucket=week":              "bucket must be day, or left out",
	} {
		code, out := apiCall(t, b, http.MethodGet, "/api/meter"+q, nil)
		if code != 400 || out["error"].(map[string]any)["message"] != want {
			t.Fatalf("%s: %d %v, want %q", q, code, out, want)
		}
	}
	if code, _ := apiCall(t, b, http.MethodGet, "/api/meter?range=custom&from=2026-02-01&to=2026-02-03", nil); code != 200 {
		t.Fatalf("custom with its days is what the response says: %d", code)
	}
}

func TestMeterDailyBuckets(t *testing.T) {
	b := bootAPI(t)
	setZone(t, b, "UTC")
	now := time.Date(2026, 6, 10, 12, 20, 0, 0, time.UTC)
	fixMeterNow(t, now)
	meterEvent(t, b, now.AddDate(0, 0, -364), domain.UsageEvent{USD: 1})
	meterEvent(t, b, now, domain.UsageEvent{USD: 1})

	const year = "?from=2025-06-11&to=2026-06-10"
	if m := getMeter(t, b, year); m["bucket"] != "week" {
		t.Fatalf("a year is in weeks unless asked otherwise: %v", m["bucket"])
	}
	m := getMeter(t, b, year+"&bucket=day")
	series := m["series"].([]any)
	if m["bucket"] != "day" || len(series) != 365 {
		t.Fatalf("bucket %v, %d buckets", m["bucket"], len(series))
	}
	first, last := series[0].(map[string]any), series[364].(map[string]any)
	if first["start"] != "2025-06-11" || requests(first["totals"]) != 1 || last["start"] != "2026-06-10" || requests(last["totals"]) != 1 {
		t.Fatalf("first %v, last %v", first, last)
	}
	if m = getMeter(t, b, "?range=today&bucket=day"); len(m["series"].([]any)) != 1 {
		t.Fatalf("one day is one bucket: %v", m["series"])
	}
}

func TestMeterAllIsCapped(t *testing.T) {
	b := bootAPI(t)
	setZone(t, b, "UTC")
	now := time.Date(2026, 6, 10, 12, 20, 0, 0, time.UTC)
	fixMeterNow(t, now)
	meterEvent(t, b, now.AddDate(0, 0, -4000), domain.UsageEvent{})
	meterEvent(t, b, now, domain.UsageEvent{})
	m := getMeter(t, b, "?range=all")
	if want := now.AddDate(0, 0, -(meterMaxDays - 1)).Format(dayLayout); m["from"] != want || m["first_day"] != now.AddDate(0, 0, -4000).Format(dayLayout) {
		t.Fatalf("all starts %v (first day %v), want %s", m["from"], m["first_day"], want)
	}
	if requests(m["totals"]) != 1 || m["previous"] != nil {
		t.Fatalf("all %v %v", m["totals"], m["previous"])
	}
}
