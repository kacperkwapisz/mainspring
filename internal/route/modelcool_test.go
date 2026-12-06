package route

import (
	"net/http"
	"testing"
	"time"

	"github.com/kacperkwapisz/mainspring/internal/db"
	"github.com/kacperkwapisz/mainspring/internal/domain"
)

// fableRejected is the 429 from CLIProxyAPI #7197 (commit 0130d6f3): the
// weekly Fable window (7d_oi) is spent, the account's 7d window is allowed and
// no 5h headers came at all.
func fableRejected(weeklyReset int64) http.Header {
	return hdr(
		"Retry-After", "546534",
		"X-Should-Retry", "true",
		"anthropic-ratelimit-unified-status", "rejected",
		"anthropic-ratelimit-unified-representative-claim", "seven_day_overage_included",
		"anthropic-ratelimit-unified-7d-status", "allowed",
		"anthropic-ratelimit-unified-7d-utilization", "0.62",
		"anthropic-ratelimit-unified-7d-reset", itoa(weeklyReset),
		"anthropic-ratelimit-unified-7d_oi-status", "rejected",
		"anthropic-ratelimit-unified-7d_oi-utilization", "1.0",
		"anthropic-ratelimit-unified-7d_oi-surpassed-threshold", "1.0",
		"anthropic-ratelimit-unified-7d_oi-reset", itoa(weeklyReset),
		"anthropic-ratelimit-unified-overage-status", "rejected",
		"anthropic-ratelimit-unified-overage-disabled-reason", "out_of_credits",
		"anthropic-ratelimit-unified-fallback-percentage", "0.5",
		"anthropic-ratelimit-unified-reset", itoa(weeklyReset),
	)
}

func TestClaudeWindowsMarkScopedWindows(t *testing.T) {
	ws := ClaudeWindows(fableRejected(time.Now().Add(6 * 24 * time.Hour).Unix()))
	byID := map[string]Window{}
	for _, w := range ws {
		byID[w.ID] = w
	}
	oi := byID["claude-7d_oi"]
	if !oi.Scoped || oi.Label != "7-day Fable" || oi.PeriodMS != 7*dayMS {
		t.Fatalf("7d_oi %+v", oi)
	}
	if byID["claude-7d"].Scoped || byID["claude-overage"].Scoped {
		t.Fatalf("only narrower windows are scoped: %+v", ws)
	}
	for _, key := range []string{"5h", "7d", "14d", "7d_", "overage"} {
		if claudeScoped(key) {
			t.Fatalf("%s must not be scoped", key)
		}
	}
	if !claudeScoped("7d_op") {
		t.Fatal("7d_op is scoped")
	}
}

func TestClaudeLimitScopesModelOnlyLimits(t *testing.T) {
	now := time.Now().UnixMilli()
	weekly := now/1000 + 6*86400
	cases := []struct {
		name   string
		h      http.Header
		scoped bool
		until  int64
		label  string
	}{
		{"fable week spent, account week allowed", fableRejected(weekly), true, weekly * 1000, "7-day Fable"},
		{"account week spent, fable week allowed", hdr(
			"anthropic-ratelimit-unified-status", "rejected",
			"anthropic-ratelimit-unified-7d-status", "rejected",
			"anthropic-ratelimit-unified-7d-utilization", "1.0",
			"anthropic-ratelimit-unified-7d-reset", itoa(weekly),
			"anthropic-ratelimit-unified-7d_oi-status", "allowed",
			"anthropic-ratelimit-unified-7d_oi-utilization", "0.3",
			"anthropic-ratelimit-unified-7d_oi-reset", itoa(weekly),
		), false, weekly * 1000, "7 days"},
		{"fable week spent, nothing else reported", hdr(
			"anthropic-ratelimit-unified-status", "rejected",
			"anthropic-ratelimit-unified-7d_oi-status", "rejected",
			"anthropic-ratelimit-unified-7d_oi-utilization", "1.0",
			"anthropic-ratelimit-unified-7d_oi-reset", itoa(weekly),
		), false, weekly * 1000, "7-day Fable"},
		{"5h spent beats a scoped week", func() http.Header {
			h := fableRejected(weekly)
			h.Set("anthropic-ratelimit-unified-5h-status", "rejected")
			h.Set("anthropic-ratelimit-unified-5h-utilization", "1.0")
			h.Set("anthropic-ratelimit-unified-5h-reset", itoa(now/1000+3600))
			h.Del("Retry-After")
			return h
		}(), false, (now/1000 + 3600) * 1000, "5 hours"},
		{"claim only, account week allowed", hdr(
			"anthropic-ratelimit-unified-status", "rejected",
			"anthropic-ratelimit-unified-representative-claim", "seven_day_overage_included",
			"anthropic-ratelimit-unified-reset", itoa(weekly),
			"anthropic-ratelimit-unified-7d-status", "allowed",
			"anthropic-ratelimit-unified-7d-utilization", "0.5",
		), true, weekly * 1000, "7-day Fable"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lim := ClaudeLimit(c.h, now)
			if !lim.Account || lim.Scoped != c.scoped || lim.Until != c.until || lim.Label != c.label {
				t.Fatalf("got %+v, want scoped=%v until=%d label=%q", lim, c.scoped, c.until, c.label)
			}
		})
	}
}

func TestModelCooldownRestsOnlyThatModel(t *testing.T) {
	e, _ := New(nil)
	now := time.Now().UnixMilli()
	e.now = func() int64 { return now }
	weekly := now/1000 + 6*86400
	creds := []domain.Credential{cred("a", 1), cred("b", 2)}
	h := fableRejected(weekly)
	e.ObserveWindows("a", "headers", ClaudeWindows(h))
	lim := ClaudeLimit(h, now)
	if back := e.ModelLimited("a", "claude-fable-5-2", lim); back != weekly*1000 {
		t.Fatalf("back %d", back)
	}
	if st := e.Get("a"); !st.Usable(now) || st.Cooling(now) {
		t.Fatalf("the account itself must keep serving: %+v", st)
	}
	if o, _ := e.OrderFor(domain.ProviderClaude, creds, "", "claude-fable-5-2"); ids(o) != "b" {
		t.Fatalf("fable order %s", ids(o))
	}
	if o, _ := e.OrderFor(domain.ProviderClaude, creds, "", "claude-opus-4-7"); len(o) != 2 {
		t.Fatalf("opus order %s", ids(o))
	}
	if o, _ := e.Order(domain.ProviderClaude, creds, ""); len(o) != 2 {
		t.Fatalf("order without a model %s", ids(o))
	}
	e.ModelLimited("b", "claude-fable-5-2", Limit{Until: now + 3_600_000, Label: "7-day Fable", WindowID: "claude-7d_oi", Account: true, Scoped: true})
	o, back := e.OrderFor(domain.ProviderClaude, creds, "", "claude-fable-5-2")
	if len(o) != 0 || back != now+3_600_000 {
		t.Fatalf("all resting for fable: %s back %d", ids(o), back)
	}

	e.ClearCooldown("b")
	if o, _ := e.OrderFor(domain.ProviderClaude, creds, "", "claude-fable-5-2"); ids(o) != "b" {
		t.Fatalf("clearing b's cooldown clears its model cooldowns: %s", ids(o))
	}
	now = weekly*1000 + 1
	if o, _ := e.OrderFor(domain.ProviderClaude, creds, "", "claude-fable-5-2"); len(o) != 2 {
		t.Fatalf("model cooldowns end when the window resets: %s", ids(o))
	}
}

func TestModelCooldownEndsWhenTheWindowHasRoomAgain(t *testing.T) {
	e, _ := New(nil)
	now := time.Now().UnixMilli()
	e.now = func() int64 { return now }
	until := now + 86_400_000
	e.ModelLimited("a", "claude-fable-5-2", Limit{Until: until, Label: "7-day Fable", WindowID: "claude-7d_oi", Account: true, Scoped: true})
	full, some := 100.0, 40.0
	e.ObserveWindows("a", "headers", []Window{{ID: "claude-7d_oi", Label: "7-day Fable", UsedPercent: &full, ResetsAt: &until, Scoped: true}})
	if e.Get("a").ModelCoolUntil("claude-fable-5-2", now) == 0 {
		t.Fatal("a spent window keeps the model resting")
	}
	e.ObserveWindows("a", "usage", []Window{{ID: "claude-7d_oi", Label: "7-day Fable", UsedPercent: &some, ResetsAt: &until, Scoped: true}})
	if e.Get("a").ModelCoolUntil("claude-fable-5-2", now) != 0 {
		t.Fatal("room in the window ends the model's rest")
	}
}

func TestRefillClearsModelCooldowns(t *testing.T) {
	now := time.Now().UnixMilli()
	until := now + 86_400_000
	setup := func() *Engine {
		e, _ := New(nil)
		e.now = func() int64 { return now }
		full := 100.0
		e.ObserveWindows("a", "headers", []Window{
			{ID: "claude-5h", Label: "5 hours", UsedPercent: &full, ResetsAt: &until},
			{ID: "claude-7d_oi", Label: "7-day Fable", UsedPercent: &full, ResetsAt: &until, Scoped: true},
		})
		e.ModelLimited("a", "claude-fable-5-2", Limit{Until: until, Label: "7-day Fable", WindowID: "claude-7d_oi", Account: true, Scoped: true})
		return e
	}
	for name, tc := range map[string]struct {
		labels  []string
		resting bool
	}{
		"fable named": {[]string{"7-day Fable"}, false},
		"all":         {nil, false},
		"other named": {[]string{"5 hours"}, true},
		"unknown":     {[]string{"7-day Cowork"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			e := setup()
			e.Refill("a", tc.labels)
			if got := e.Get("a").ModelCoolUntil("claude-fable-5-2", now) > 0; got != tc.resting {
				t.Fatalf("resting %v, want %v", got, tc.resting)
			}
		})
	}
}

func TestModelCooldownsPersist(t *testing.T) {
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	e, err := New(d)
	if err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(time.Hour).UnixMilli()
	e.ModelLimited("a", "claude-fable-5-2", Limit{Until: until, Label: "7-day Fable", WindowID: "claude-7d_oi", Account: true, Scoped: true})
	again, err := New(d)
	if err != nil {
		t.Fatal(err)
	}
	mc := again.Get("a").ModelCools
	if len(mc) != 1 || mc[0].Model != "claude-fable-5-2" || mc[0].Until != until || mc[0].Window != "7-day Fable" || mc[0].WindowID != "claude-7d_oi" {
		t.Fatalf("persisted %+v", mc)
	}
}
