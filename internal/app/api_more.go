package app

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	fcrypto "github.com/kacperkwapisz/mainspring/internal/crypto"
	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/httpx"
	"github.com/kacperkwapisz/mainspring/internal/proxy"
	"github.com/kacperkwapisz/mainspring/internal/store"
)

const dayMillis = 24 * 60 * 60 * 1000

// ---- Meter ----

// meterRanges are the spans the Meter offers, in days ending today. "all"
// starts at the first day with usage.
var meterRanges = map[string]int{"today": 1, "7d": 7, "30d": 30, "90d": 90}

// meterNow is the clock the Meter reads; tests set it to a fixed time.
var meterNow = time.Now

// meterMaxDays caps a custom span, so a mistyped year can't ask for centuries.
const meterMaxDays = 3660

// meterDims are what the Meter filters and groups by, in the order the
// response lists its filters.
var meterDims = []string{"provider", "model", "account", "key", "app"}

// appLabels name each inbound API the way the panel shows it.
var appLabels = map[string]string{
	"claude.messages":    "Anthropic Messages",
	"openai.chat":        "Chat Completions",
	"openai.responses":   "Responses",
	"mcp.web_search":     "Web search",
	"mcp.web_fetch":      "Web fetch",
	"mcp.generate_image": "Image tool",
	"openai.images":      "Images API",
}

const quarterMillis = 15 * 60 * 1000

type meterTotals struct {
	Requests     int64   `json:"requests"`
	Input        int64   `json:"input"`
	Uncached     int64   `json:"uncached"`
	CacheRead    int64   `json:"cache_read"`
	CacheWrite   int64   `json:"cache_write"`
	Output       int64   `json:"output"`
	Tokens       int64   `json:"tokens"`
	USD          float64 `json:"usd"`
	Errors       int64   `json:"errors"`
	AvgLatencyMs int64   `json:"avg_latency_ms"`
	latency      int64   // summed, for the average
}

func (t *meterTotals) add(r *store.QuarterRow) {
	t.Requests += r.Requests
	t.Uncached += r.PromptTokens
	t.CacheRead += r.CacheReadTokens
	t.CacheWrite += r.CacheWriteTokens
	t.Output += r.CompletionTokens
	t.USD += r.USD
	t.Errors += r.Errors
	t.latency += r.LatencyMs
}

// done fills in the derived fields once everything is added.
func (t meterTotals) done() meterTotals {
	t.Input = proxy.InputTokens(t.Uncached, t.CacheRead, t.CacheWrite)
	t.Tokens = t.Input + t.Output
	if t.Requests > 0 {
		t.AvgLatencyMs = (t.latency + t.Requests/2) / t.Requests
	}
	return t
}

func (t meterTotals) donePtr() *meterTotals { d := t.done(); return &d }

// meterPoint is one bucket of a row's trend.
type meterPoint struct {
	Tokens   int64   `json:"tokens"`
	USD      float64 `json:"usd"`
	Requests int64   `json:"requests"`
	Errors   int64   `json:"errors"`
}

func (p *meterPoint) add(r *store.QuarterRow) {
	p.Tokens += proxy.InputTokens(r.PromptTokens, r.CacheReadTokens, r.CacheWriteTokens) + r.CompletionTokens
	p.USD += r.USD
	p.Requests += r.Requests
	p.Errors += r.Errors
}

// meterModelPoint is one model's share of a chart bucket.
type meterModelPoint struct {
	Tokens   int64   `json:"tokens"`
	USD      float64 `json:"usd"`
	Requests int64   `json:"requests"`
}

type meterBucket struct {
	Start  string                     `json:"start"`
	Label  string                     `json:"label"`
	Totals meterTotals                `json:"totals"`
	Models map[string]meterModelPoint `json:"models"`
	tot    meterTotals
}

type meterRow struct {
	ID       string       `json:"id"`
	Label    string       `json:"label"`
	Detail   string       `json:"detail"`
	Provider string       `json:"provider"`
	Totals   meterTotals  `json:"totals"`
	Previous *meterTotals `json:"previous"`
	Trend    []meterPoint `json:"trend"` // null for day rows, which are buckets themselves
}

type meterFilter struct {
	Dim   string `json:"dim"`
	ID    string `json:"id"`
	Label string `json:"label"`
}

type meterPrevious struct {
	From   string      `json:"from"`
	To     string      `json:"to"`
	Totals meterTotals `json:"totals"`
}

type meterResponse struct {
	Range       string                `json:"range"`
	From        string                `json:"from"`
	To          string                `json:"to"`
	Today       string                `json:"today"`
	TZ          string                `json:"tz"` // the instance timezone the days are in
	FirstDay    string                `json:"first_day"`
	Bucket      string                `json:"bucket"`
	Now         int64                 `json:"now"`
	Filters     []meterFilter         `json:"filters"`
	Totals      meterTotals           `json:"totals"`
	Previous    *meterPrevious        `json:"previous"`
	ChartModels []string              `json:"chart_models"`
	Series      []meterBucket         `json:"series"`
	Groups      map[string][]meterRow `json:"groups"`
}

// meterBadRequest is a query the Meter can't answer, as opposed to a
// database error.
type meterBadRequest struct{ error }

// meterQuery is what the panel asked for: a span of whole local days and
// exact-match filters. A filter value of "" means "none" (no account, no key).
type meterQuery struct {
	rng      string
	from, to time.Time // local midnights, both days included
	daily    bool      // one bucket per day, however long the span
	filters  map[string]string
}

// dayNumber counts calendar days, so differences ignore DST changes.
func dayNumber(t time.Time) int64 {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400
}

func midnight(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

const dayLayout = "2006-01-02"

// meterDayPattern is the shape of a from or to day, checked before parsing so
// a well-formed but impossible date gets its own message.
var meterDayPattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// parseMeterDay reads a from or to day in loc.
func parseMeterDay(name, raw string, loc *time.Location) (time.Time, error) {
	if !meterDayPattern.MatchString(raw) {
		return time.Time{}, fmt.Errorf("write %s as YYYY-MM-DD", name)
	}
	d, err := time.ParseInLocation(dayLayout, raw, loc)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s is %s, and that date doesn't exist", name, raw)
	}
	return d, nil
}

// parseMeterQuery reads range, from/to and the filters. firstDay is the first
// local day with usage, or today when there's none.
func parseMeterQuery(v url.Values, today, firstDay time.Time) (meterQuery, error) {
	q := meterQuery{rng: v.Get("range"), filters: map[string]string{}}
	loc := today.Location()
	switch v.Get("bucket") {
	case "":
	case "day":
		q.daily = true
	default:
		return q, fmt.Errorf("bucket must be day, or left out")
	}
	fromRaw, toRaw := v.Get("from"), v.Get("to")
	if (fromRaw == "") != (toRaw == "") {
		return q, fmt.Errorf("send both from and to, or neither")
	}
	custom := fromRaw != ""
	if _, known := meterRanges[q.rng]; !known && q.rng != "" && q.rng != "all" && !(custom && q.rng == "custom") {
		return q, fmt.Errorf("range must be today, 7d, 30d, 90d or all")
	}
	switch {
	case custom:
		from, err := parseMeterDay("from", fromRaw, loc)
		if err != nil {
			return q, err
		}
		to, err := parseMeterDay("to", toRaw, loc)
		if err != nil {
			return q, err
		}
		if from.After(to) {
			return q, fmt.Errorf("from is after to")
		}
		if dayNumber(to)-dayNumber(from)+1 > meterMaxDays {
			return q, fmt.Errorf("pick a span of %d days or fewer", meterMaxDays)
		}
		q.rng, q.from, q.to = "custom", from, to
	case q.rng == "all":
		// All history, but no longer than a custom span may be.
		q.from, q.to = firstDay, today
		if oldest := today.AddDate(0, 0, -(meterMaxDays - 1)); q.from.Before(oldest) {
			q.from = oldest
		}
		if q.from.After(today) {
			q.from = today
		}
	default:
		days, ok := meterRanges[q.rng]
		if !ok {
			q.rng, days = "today", 1
		}
		q.from, q.to = today.AddDate(0, 0, -(days-1)), today
	}
	for _, dim := range meterDims {
		val := strings.TrimSpace(v.Get(dim))
		if val == "" {
			continue
		}
		if val == "none" && (dim == "account" || dim == "key") {
			val = ""
		}
		q.filters[dim] = val
	}
	return q, nil
}

func meterDimValue(r *store.QuarterRow, dim string) string {
	switch dim {
	case "provider":
		return r.Provider
	case "model":
		return r.Model
	case "account":
		return r.CredentialID
	case "key":
		return r.KeyID
	}
	return r.Inbound
}

// meterMiss says which filters a row fails: -1 for none, the index in
// meterDims when exactly one, -2 for more. A group ignores the filter on its
// own dimension, so a row that fails only that one still counts there.
func meterMiss(r *store.QuarterRow, filters map[string]string) int {
	miss := -1
	for i, dim := range meterDims {
		want, on := filters[dim]
		if !on || meterDimValue(r, dim) == want {
			continue
		}
		if miss != -1 {
			return -2
		}
		miss = i
	}
	return miss
}

// meterGroup collects one row of a group-by.
type meterGroup struct {
	tot, prev meterTotals
	trend     []meterPoint
	providers map[string]int64 // requests per provider, to name a model's or account's provider
}

func (g *meterGroup) provider() string {
	best, n := "", int64(-1)
	for p, c := range g.providers {
		if c > n || (c == n && p < best) {
			best, n = p, c
		}
	}
	return best
}

// meterAxis places each quarter in the span's buckets.
type meterAxis struct {
	loc        *time.Location
	bucket     string // hour, day or week
	days       int    // days in the span
	prevDay0   int64  // dayNumber of the first day of the previous span
	weekDay0   int64  // dayNumber of the Monday the first week starts on
	lastQ      int64
	lastDay    int64
	lastHour   int
	haveCached bool
}

// place returns the quarter's day index from the previous span's start (the
// span itself starts at days) and its bucket index within the span.
func (a *meterAxis) place(q int64) (day int, bucket int) {
	if !a.haveCached || q != a.lastQ {
		t := time.UnixMilli(q * quarterMillis).In(a.loc)
		a.lastQ, a.lastDay, a.lastHour, a.haveCached = q, dayNumber(t), t.Hour(), true
	}
	day = int(a.lastDay - a.prevDay0)
	switch a.bucket {
	case "hour":
		return day, a.lastHour
	case "week":
		return day, int((a.lastDay - a.weekDay0) / 7)
	}
	return day, day - a.days
}

// meterBuckets lays out the chart's buckets: hours of one day, days, or
// Monday-started weeks.
func meterBuckets(q meterQuery, bucket string) []meterBucket {
	var out []meterBucket
	switch bucket {
	case "hour":
		for h := 0; h < 24; h++ {
			out = append(out, meterBucket{Start: fmt.Sprintf("%sT%02d", q.from.Format(dayLayout), h), Label: fmt.Sprintf("%02d:00", h)})
		}
	case "week":
		monday := q.from.AddDate(0, 0, -((int(q.from.Weekday()) + 6) % 7))
		for d := monday; !d.After(q.to); d = d.AddDate(0, 0, 7) {
			out = append(out, meterBucket{Start: d.Format(dayLayout), Label: d.Format("2 Jan")})
		}
	default:
		for d := q.from; !d.After(q.to); d = d.AddDate(0, 0, 1) {
			out = append(out, meterBucket{Start: d.Format(dayLayout), Label: strconv.Itoa(d.Day())})
		}
	}
	return out
}

// meterNames looks up what to call accounts and keys.
type meterNames struct {
	accounts map[string]domain.Credential
	keys     map[string]string
}

func newMeterNames(hub *proxy.Hub) meterNames {
	n := meterNames{accounts: map[string]domain.Credential{}, keys: map[string]string{}}
	creds, _ := hub.Vault.List()
	for _, c := range creds {
		n.accounts[c.ID] = c
	}
	keys, _ := hub.Keys.List()
	for _, k := range keys {
		n.keys[k.ID] = k.Name
	}
	return n
}

// label names a dimension value the way the panel shows it.
func (n meterNames) label(dim, id string) string {
	switch dim {
	case "provider":
		return providerName(domain.ProviderID(id))
	case "account":
		if id == "" {
			return "No account"
		}
		if c, ok := n.accounts[id]; ok {
			return c.Label
		}
		return "Removed account"
	case "key":
		if id == "" {
			return "No key"
		}
		if name, ok := n.keys[id]; ok {
			return name
		}
		return "Removed key"
	case "app":
		if l, ok := appLabels[id]; ok {
			return l
		}
	}
	return id
}

// meterRowID is how a dimension value appears in the response and in the
// panel's filters: no account and no key are "none".
func meterRowID(dim, val string) string {
	if val == "" && (dim == "account" || dim == "key") {
		return "none"
	}
	return val
}

// meterView sums the rollup for the Meter: totals, the same-length span
// before for comparison, a chart series split by the top models, and every
// group-by with its trend, all for whole days in loc.
func meterView(hub *proxy.Hub, v url.Values, loc *time.Location) (*meterResponse, error) {
	now := meterNow().In(loc)
	today := midnight(now)
	firstQ, hasData := hub.Usage.FirstQuarter()
	firstDay := today
	if hasData {
		firstDay = midnight(time.UnixMilli(firstQ * quarterMillis).In(loc))
	}
	q, err := parseMeterQuery(v, today, firstDay)
	if err != nil {
		return nil, meterBadRequest{err}
	}
	days := int(dayNumber(q.to)-dayNumber(q.from)) + 1
	bucket := "day"
	switch {
	case q.daily:
	case days == 1:
		bucket = "hour"
	case days > 92:
		bucket = "week"
	}
	prevFrom := q.from.AddDate(0, 0, -days)
	prevOK := hasData && !prevFrom.Before(firstDay)
	rows, err := hub.Usage.Quarters(prevFrom.UnixMilli(), q.to.AddDate(0, 0, 1).UnixMilli())
	if err != nil {
		return nil, err
	}
	// A span that holds today is still running, so the span before counts
	// only up to the same time of day (rounded up to the quarter, like the
	// quarter now is counted). For a span that's over this cut is past the
	// previous span's end and changes nothing.
	prevCut := today.AddDate(0, 0, -days).Add(now.Sub(today)).UnixMilli()

	series := meterBuckets(q, bucket)
	axis := meterAxis{loc: loc, bucket: bucket, days: days, prevDay0: dayNumber(prevFrom)}
	if bucket == "week" {
		axis.weekDay0 = dayNumber(q.from) - int64((int(q.from.Weekday())+6)%7)
	}
	clock := meterClockFor(q, bucket, axis, now, len(series))
	groups := map[string]map[string]*meterGroup{}
	for _, dim := range meterDims {
		groups[dim] = map[string]*meterGroup{}
	}
	group := func(dim, val string) *meterGroup {
		g := groups[dim][val]
		if g == nil {
			g = &meterGroup{trend: make([]meterPoint, len(series)), providers: map[string]int64{}}
			groups[dim][val] = g
		}
		return g
	}
	var totals, prevTotals, dayBefore, beforeNow meterTotals
	for i := range rows {
		r := &rows[i]
		day, b := axis.place(r.Q)
		if day < 0 || day >= 2*days {
			continue
		}
		miss := meterMiss(r, q.filters)
		if miss == -2 {
			continue
		}
		start := r.Q * quarterMillis
		if miss == -1 && start >= clock.beforeFrom && start < clock.beforeTo {
			beforeNow.add(r)
		}
		inSpan := day >= days
		if !inSpan && start >= prevCut {
			continue // later in the day than now
		}
		if miss == -1 {
			switch {
			case inSpan && b >= 0 && b < len(series):
				totals.add(r)
				series[b].tot.add(r)
			case !inSpan:
				prevTotals.add(r)
				if day == days-1 {
					dayBefore.add(r)
				}
			}
		}
		for di, dim := range meterDims {
			if miss != -1 && miss != di {
				continue
			}
			g := group(dim, meterDimValue(r, dim))
			g.providers[r.Provider] += r.Requests
			if !inSpan {
				g.prev.add(r)
				continue
			}
			g.tot.add(r)
			if b >= 0 && b < len(g.trend) {
				g.trend[b].add(r)
			}
		}
	}

	names := newMeterNames(hub)
	out := &meterResponse{
		Range: q.rng, From: q.from.Format(dayLayout), To: q.to.Format(dayLayout), Today: today.Format(dayLayout), TZ: loc.String(),
		FirstDay: firstDay.Format(dayLayout), Bucket: bucket, Now: now.UnixMilli(),
		Filters: []meterFilter{}, Totals: totals.done(), Groups: map[string][]meterRow{},
	}
	for _, dim := range meterDims {
		if val, on := q.filters[dim]; on {
			out.Filters = append(out.Filters, meterFilter{Dim: dim, ID: meterRowID(dim, val), Label: names.label(dim, val)})
		}
	}
	if prevOK {
		out.Previous = &meterPrevious{From: prevFrom.Format(dayLayout), To: q.from.AddDate(0, 0, -1).Format(dayLayout), Totals: prevTotals.done()}
	}
	for _, dim := range meterDims {
		out.Groups[dim] = meterGroupRows(dim, groups[dim], names, prevOK)
	}
	out.ChartModels, out.Series = meterChart(series, groups["model"], q.filters)
	out.Groups["day"] = meterDayRows(out.Series, bucket, q, firstDay, hasData, dayBefore, clock, beforeNow.done())
	return out, nil
}

// meterClock says where now falls in the span's buckets.
type meterClock struct {
	started int // buckets that have begun; the rest haven't happened yet
	current int // the bucket holding now, or -1 when now is outside the span
	// The part of the bucket before the current one that has had as long as
	// the current one so far, as unix ms [beforeFrom, beforeTo). The current
	// bucket compares with that, not with all of the bucket before.
	beforeFrom, beforeTo int64
}

func meterClockFor(q meterQuery, bucket string, axis meterAxis, now time.Time, n int) meterClock {
	today := midnight(now)
	c := meterClock{started: n, current: -1}
	switch {
	case today.Before(q.from):
		c.started = 0
		return c
	case today.After(q.to):
		return c
	}
	var curStart, prevStart time.Time
	switch bucket {
	case "hour":
		curStart = time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), 0, 0, 0, now.Location())
		prevStart = curStart.Add(-time.Hour)
		c.current = now.Hour()
	case "week":
		curStart = today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7))
		prevStart = curStart.AddDate(0, 0, -7)
		c.current = int((dayNumber(today) - axis.weekDay0) / 7)
	default:
		curStart = today
		prevStart = today.AddDate(0, 0, -1)
		c.current = int(dayNumber(today) - dayNumber(q.from))
	}
	c.started = c.current + 1
	cut := prevStart.Add(now.Sub(curStart))
	if cut.After(curStart) { // a bucket that's longer than the one before, across a DST change
		cut = curStart
	}
	c.beforeFrom, c.beforeTo = prevStart.UnixMilli(), cut.UnixMilli()
	return c
}

// meterGroupRows turns one group-by into rows, costliest first.
func meterGroupRows(dim string, gs map[string]*meterGroup, names meterNames, prevOK bool) []meterRow {
	out := make([]meterRow, 0, len(gs))
	for val, g := range gs {
		// A row used only in the span before stays, compared with zero now,
		// so the rows add up to the totals on both sides.
		if g.tot.Requests == 0 && (!prevOK || g.prev.Requests == 0) {
			continue
		}
		row := meterRow{ID: meterRowID(dim, val), Label: names.label(dim, val), Totals: g.tot.done(), Trend: g.trend}
		if prevOK {
			row.Previous = g.prev.donePtr()
		}
		switch dim {
		case "model":
			row.Provider = g.provider()
		case "account":
			if val != "" {
				row.Provider = g.provider()
				row.Detail = providerName(domain.ProviderID(row.Provider))
			}
		}
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Totals, out[j].Totals
		if a.USD != b.USD {
			return a.USD > b.USD
		}
		if a.Requests != b.Requests {
			return a.Requests > b.Requests
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// meterChart picks the chart's models (the top 4 by cost, then "other" when
// there are more) and splits each bucket between them. A model's group trend
// is exactly its filtered usage when it passes the model filter, because the
// model group only ignores that one filter.
func meterChart(series []meterBucket, models map[string]*meterGroup, filters map[string]string) ([]string, []meterBucket) {
	want, filtered := filters["model"]
	var ranked []string
	for m, g := range models {
		if g.tot.Requests > 0 && (!filtered || m == want) {
			ranked = append(ranked, m)
		}
	}
	sort.Slice(ranked, func(i, j int) bool {
		a, b := models[ranked[i]].tot, models[ranked[j]].tot
		if a.USD != b.USD {
			return a.USD > b.USD
		}
		if a.Requests != b.Requests {
			return a.Requests > b.Requests
		}
		return ranked[i] < ranked[j]
	})
	named := ranked
	if len(named) > 4 {
		named = ranked[:4]
	}
	chart := append([]string{}, named...)
	if len(ranked) > 4 {
		chart = append(chart, "other")
	}
	for b := range series {
		series[b].Totals = series[b].tot.done()
		series[b].Models = make(map[string]meterModelPoint, len(chart))
		for _, m := range chart {
			series[b].Models[m] = meterModelPoint{}
		}
		for i, m := range ranked {
			p := models[m].trend[b]
			key := m
			if i >= 4 {
				key = "other"
			}
			cur := series[b].Models[key]
			cur.Tokens += p.Tokens
			cur.USD += p.USD
			cur.Requests += p.Requests
			series[b].Models[key] = cur
		}
	}
	return chart, series
}

// meterDayRows lists every bucket of the span that has begun, newest first,
// each compared with the bucket before it when that one is whole and has
// data on record. The bucket holding now compares with the bucket before up
// to the same point.
func meterDayRows(series []meterBucket, bucket string, q meterQuery, firstDay time.Time, hasData bool, dayBefore meterTotals, clock meterClock, beforeNow meterTotals) []meterRow {
	out := make([]meterRow, 0, clock.started)
	first := firstDay.Format(dayLayout)
	for i := clock.started - 1; i >= 0; i-- {
		b := series[i]
		row := meterRow{ID: b.Start, Totals: b.Totals}
		switch bucket {
		case "hour":
			row.Label = b.Label
			if i > 0 && hasData && b.Start[:10] >= first {
				row.Previous = &series[i-1].Totals
			}
		case "week":
			start, _ := time.ParseInLocation(dayLayout, b.Start, q.from.Location())
			end := start.AddDate(0, 0, 6)
			if start.Before(q.from) {
				start = q.from
			}
			if end.After(q.to) {
				end = q.to
			}
			row.Label = start.Format("2 Jan") + " to " + end.Format("2 Jan")
			// The first week can start before the span, so it isn't whole.
			wholeBefore := i > 1 || (i == 1 && series[0].Start >= q.from.Format(dayLayout))
			if wholeBefore && hasData && series[i-1].Start >= first {
				row.Previous = &series[i-1].Totals
			}
		default:
			d, _ := time.ParseInLocation(dayLayout, b.Start, q.from.Location())
			row.Label = d.Format("Mon 2 Jan")
			before := d.AddDate(0, 0, -1).Format(dayLayout)
			switch {
			case !hasData || before < first:
			case i > 0:
				row.Previous = &series[i-1].Totals
			default:
				row.Previous = dayBefore.donePtr()
			}
		}
		if i == clock.current && row.Previous != nil {
			p := beforeNow
			row.Previous = &p
		}
		out = append(out, row)
	}
	return out
}

// ---- Keys ----

func keysView(hub *proxy.Hub, loc *time.Location) map[string]any {
	keys, _ := hub.Keys.List()
	lastUsed, _ := hub.Usage.LastUsed()
	byKey, _ := hub.Usage.GroupFrom(startOfToday(loc), "key_id")
	used := map[string]int64{}
	for _, b := range byKey {
		used[b.Key] = b.PromptTokens + b.CompletionTokens
	}
	sessions := map[string]int{}
	for _, s := range hub.Router.LiveSessions() {
		sessions[s.LocalKeyID]++
	}
	out := []map[string]any{}
	var totalUsed int64
	for _, k := range keys {
		if k.Revoked {
			continue
		}
		totalUsed += used[k.ID]
		out = append(out, map[string]any{
			"id": k.ID, "name": k.Name, "prefix": k.Prefix, "providers": k.Providers, "models": k.Models,
			"daily_cap": k.DailyCap, "used_today": used[k.ID], "sessions": sessions[k.ID],
			"last_used_at": lastUsed[k.ID], "created_at": k.CreatedAt,
		})
	}
	return map[string]any{"keys": out, "used_today": totalUsed}
}

func createKey(w http.ResponseWriter, r *http.Request, hub *proxy.Hub) {
	body, _ := httpx.ParseBody(r)
	m, _ := body.(map[string]any)
	name := strings.TrimSpace(httpx.JSONField(body, "name"))
	if name == "" || len(name) > 64 {
		apiError(w, 400, "name_invalid", "Name it after the machine or tool that will use it")
		return
	}
	existing, _ := hub.Keys.List()
	for _, k := range existing {
		if !k.Revoked && strings.EqualFold(k.Name, name) {
			apiError(w, 400, "name_taken", "A key called "+k.Name+" already exists")
			return
		}
	}
	var providers []domain.ProviderID
	if arr, ok := m["providers"].([]any); ok {
		for _, v := range arr {
			s, _ := v.(string)
			if domain.IsProviderID(s) {
				providers = append(providers, domain.ProviderID(s))
			}
		}
	}
	var models []string
	switch v := m["models"].(type) {
	case string:
		for _, part := range strings.Split(v, ",") {
			if p := strings.TrimSpace(part); p != "" {
				models = append(models, p)
			}
		}
	case []any:
		for _, part := range v {
			if s, _ := part.(string); strings.TrimSpace(s) != "" {
				models = append(models, strings.TrimSpace(s))
			}
		}
	}
	var cap *int64
	if raw := strings.TrimSpace(fmt.Sprint(m["daily_cap"])); raw != "" && raw != "<nil>" {
		n, err := parseTokenCount(raw)
		if err != nil || n <= 0 {
			apiError(w, 400, "cap_invalid", "Write the cap as a number of tokens, like 20M or 500k")
			return
		}
		cap = &n
	}
	created, err := hub.Keys.Create(name, providers, models, cap)
	if err != nil {
		apiError(w, 500, "create_failed", err.Error())
		return
	}
	hub.Activity.Add(store.ActivityKeyAdded, "", "", map[string]any{"key": name})
	httpx.JSON(w, 200, map[string]any{
		"secret": created.Secret,
		"key": map[string]any{"id": created.Key.ID, "name": created.Key.Name, "prefix": created.Key.Prefix,
			"providers": providers, "models": models, "daily_cap": cap, "created_at": created.Key.CreatedAt},
	})
}

// parseTokenCount reads "20M", "500k", "1.5m" or a plain number.
func parseTokenCount(s string) (int64, error) {
	s = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), ",", ""))
	mult := 1.0
	switch {
	case strings.HasSuffix(s, "m"):
		mult, s = 1e6, strings.TrimSuffix(s, "m")
	case strings.HasSuffix(s, "k"):
		mult, s = 1e3, strings.TrimSuffix(s, "k")
	case strings.HasSuffix(s, "b"):
		mult, s = 1e9, strings.TrimSuffix(s, "b")
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0, err
	}
	return int64(f * mult), nil
}

// ---- Models ----

func modelsView(hub *proxy.Hub) map[string]any {
	models := proxy.ListModels(hub)
	type row struct {
		ID       string   `json:"id"`
		ServedBy string   `json:"served_by"`
		Fallback string   `json:"fallback,omitempty"`
		Context  int      `json:"context_length,omitempty"`
		Efforts  []string `json:"efforts,omitempty"`
		Input    []string `json:"input,omitempty"`
		Name     string   `json:"name,omitempty"`
		Enabled  bool     `json:"enabled"`
	}
	off := proxy.DisabledModels(hub)
	rows := []row{}
	for _, m := range models {
		served, fallback := proxy.ServedBy(hub, m.ID)
		names := []string{}
		for _, p := range served {
			names = append(names, providerName(p))
		}
		fb := ""
		if fallback != "" {
			fb = providerName(fallback)
		}
		r := row{ID: m.ID, Context: m.ContextLength, Efforts: m.Efforts, Input: m.Input, Name: m.Name, Enabled: !off[m.ID]}
		if len(names) > 0 {
			r.ServedBy = names[0]
		}
		r.Fallback = fb
		rows = append(rows, r)
	}
	return map[string]any{"models": rows}
}

// ---- Settings ----

func settingOn(hub *proxy.Hub, key string, def bool) bool {
	v, ok := hub.Settings.Get(key)
	if !ok || v == "" {
		return def
	}
	return v == "1"
}

func settingInt(hub *proxy.Hub, key string, def int) int {
	if v, ok := hub.Settings.Get(key); ok {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return def
}

// usageRetainDays is how many days of usage history to keep; 0 keeps all of it.
func usageRetainDays(hub *proxy.Hub) int {
	v, _ := hub.Settings.Get(store.SettingUsageRetainDays)
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// PurgeUsage deletes usage older than the retention setting. With the
// setting off, the default, it deletes nothing.
func PurgeUsage(hub *proxy.Hub) (int64, error) {
	return hub.Usage.Purge(usageRetainDays(hub))
}

func settingsView(hub *proxy.Hub) map[string]any {
	trace, _ := hub.Settings.Get(proxy.SettingLogTrace)
	if trace == "" {
		trace = httpx.TraceOff
	}
	hash, _ := hub.Settings.Get(SettingHubKeyHash)
	created, _ := hub.Settings.Get(SettingHubKeyCreated)
	createdAt, _ := strconv.ParseInt(created, 10, 64)
	return map[string]any{
		"affinity_minutes":   settingInt(hub, SettingAffinityTTL, 60),
		"stale_minutes":      settingInt(hub, SettingStaleAfter, 60),
		"cursor_prefix":      settingOn(hub, proxy.SettingCursorPrefix, false),
		"cursor_list_fast":   settingOn(hub, proxy.SettingCursorListFast, true),
		"grok_failover":      settingOn(hub, proxy.SettingCursorGrokFailover, false),
		"trace":              trace,
		"websockets":         settingOn(hub, SettingWSEnabled, true),
		"claude_hour_cache":  settingOn(hub, proxy.SettingClaudeHourCache, true),
		"hub_enabled":        settingOn(hub, SettingHubEnabled, false),
		"hub_key":            hash != "",
		"hub_key_created_at": createdAt,
		"version":            Version,
		"update_check":       settingOn(hub, SettingUpdateCheck, true),
		"web_tools":          settingOn(hub, SettingWebTools, true),
		"image_tool":         imageToolOn(hub),
		"share_pool":         proxy.SharePool(hub),
		"timezone":           settingString(hub, proxy.SettingTimezone),
		"usage_retain_days":  usageRetainDays(hub),
	}
}

func updateSettings(hub *proxy.Hub, body any) error {
	m, _ := body.(map[string]any)
	setBool := func(field, key string) {
		if _, ok := m[field]; ok {
			v := "0"
			if jsonBool(m, field) {
				v = "1"
			}
			_ = hub.Settings.Set(key, v)
		}
	}
	setMinutes := func(field, key string) error {
		raw, ok := m[field]
		if !ok {
			return nil
		}
		n, _ := raw.(float64)
		if n < 5 || n > 24*60 {
			return fmt.Errorf("pick between 5 minutes and 24 hours")
		}
		return hub.Settings.Set(key, strconv.Itoa(int(n)))
	}
	if err := setMinutes("affinity_minutes", SettingAffinityTTL); err != nil {
		return err
	}
	if err := setMinutes("stale_minutes", SettingStaleAfter); err != nil {
		return err
	}
	applyRoutingSettings(hub.Router, hub.Settings)
	setBool("cursor_prefix", proxy.SettingCursorPrefix)
	setBool("cursor_list_fast", proxy.SettingCursorListFast)
	setBool("grok_failover", proxy.SettingCursorGrokFailover)
	setBool("websockets", SettingWSEnabled)
	setBool("claude_hour_cache", proxy.SettingClaudeHourCache)
	setBool("update_check", SettingUpdateCheck)
	setBool("web_tools", SettingWebTools)
	setBool("image_tool", SettingImageTool)
	setBool("share_pool", proxy.SettingSharePool)
	if _, ok := m["hub_enabled"]; ok {
		if jsonBool(m, "hub_enabled") {
			if h, _ := hub.Settings.Get(SettingHubKeyHash); h == "" {
				return fmt.Errorf("create a management key first")
			}
		}
		setBool("hub_enabled", SettingHubEnabled)
	}
	if tz, ok := m["timezone"].(string); ok {
		if _, valid := proxy.LoadZone(tz); !valid {
			return fmt.Errorf("pick a timezone from the list")
		}
		_ = hub.Settings.Set(proxy.SettingTimezone, tz)
	}
	if raw, ok := m["usage_retain_days"]; ok {
		n, isNum := raw.(float64)
		if !isNum || n != float64(int(n)) || !slices.Contains(store.UsageRetainChoices, int(n)) {
			return fmt.Errorf("keep usage forever, or for 30, 90, 180 or 365 days")
		}
		if err := hub.Settings.Set(store.SettingUsageRetainDays, strconv.Itoa(int(n))); err != nil {
			return err
		}
		// The panel confirmed the deletion, so it starts now rather than at the
		// next scheduled purge. It runs in the background: a first purge can be
		// millions of rows, and the settings reply shouldn't wait for it.
		go func() {
			if _, err := PurgeUsage(hub); err != nil {
				httpx.Logf("usage: purge failed: %v", err)
			}
		}()
	}
	if t, ok := m["trace"].(string); ok {
		switch t {
		case httpx.TraceOff, httpx.TraceErrors, httpx.TraceAlways:
			_ = hub.Settings.Set(proxy.SettingLogTrace, t)
			httpx.SetTraceMode(t)
		default:
			return fmt.Errorf("trace must be off, errors or always")
		}
	}
	return nil
}

// newHubKey creates the management key dashboards use. Only its hash is kept.
func newHubKey(hub *proxy.Hub) string {
	buf := make([]byte, 24)
	_, _ = rand.Read(buf)
	secret := "ms-hub-" + hex.EncodeToString(buf)
	_ = hub.Settings.Set(SettingHubKeyHash, fcrypto.SHA256Hex(secret))
	_ = hub.Settings.Set(SettingHubKeyCreated, strconv.FormatInt(time.Now().UnixMilli(), 10))
	_ = hub.Settings.Set(SettingHubEnabled, "1")
	return secret
}

func settingString(hub *proxy.Hub, key string) string {
	v, _ := hub.Settings.Get(key)
	return v
}
