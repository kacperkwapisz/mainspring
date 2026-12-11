package proxy

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/provider"
	"github.com/kacperkwapisz/mainspring/internal/route"
	"github.com/kacperkwapisz/mainspring/internal/store"
)

func okClaude() provider.ExecuteResult {
	return provider.ExecuteResult{OK: true, Status: 200, Body: map[string]any{
		"id": "msg", "content": []any{map[string]any{"type": "text", "text": "ok"}},
		"stop_reason": "end_turn", "usage": map[string]any{"input_tokens": 1.0, "output_tokens": 1.0},
	}}
}

func claudeOnly(fn func(domain.Credential) provider.ExecuteResult, refresh func(domain.Credential) (domain.Credential, error)) map[domain.ProviderID]provider.Executor {
	return map[domain.ProviderID]provider.Executor{
		domain.ProviderClaude: fakeExec{
			id: domain.ProviderClaude, format: domain.FormatClaude,
			models: []domain.ModelInfo{{ID: "claude-opus-4-7", Object: "model", OwnedBy: "claude"}},
			fn:     fn, refresh: refresh,
		},
	}
}

func call(t *testing.T, hub *Hub, headers map[string]string) Result {
	t.Helper()
	created, err := hub.Keys.Create("t"+strconv.FormatInt(time.Now().UnixNano(), 36), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := hub.Keys.Verify(created.Secret)
	res, err := Proxy(context.Background(), hub, Request{
		Inbound:        domain.InboundOpenAIChat,
		Body:           map[string]any{"model": "claude-opus-4-7", "messages": []any{map[string]any{"role": "user", "content": "hi"}}},
		Key:            *key,
		InboundHeaders: headers,
	})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func save(hub *Hub, id string) {
	_, _ = hub.Vault.Save(store.SaveCredential{ID: id, Provider: domain.ProviderClaude, Label: id + "@x", Tokens: domain.CredentialTokens{AccessToken: id, Extra: map[string]any{}}})
}

func TestLimitedAccountIsSkippedUntilReset(t *testing.T) {
	reset := time.Now().Add(time.Hour).Unix()
	var seen []string
	hub, d := testHub(t, claudeOnly(func(c domain.Credential) provider.ExecuteResult {
		seen = append(seen, c.ID)
		if c.ID == "a" {
			h := http.Header{}
			h.Set("anthropic-ratelimit-unified-status", "rejected")
			h.Set("anthropic-ratelimit-unified-5h-status", "rejected")
			h.Set("anthropic-ratelimit-unified-5h-utilization", "1.0")
			h.Set("anthropic-ratelimit-unified-5h-reset", strconv.FormatInt(reset, 10))
			return provider.ExecuteResult{OK: false, Status: 429, Retryable: true, Header: h, Message: "limit"}
		}
		return okClaude()
	}, nil))
	defer d.Close()
	save(hub, "a")
	save(hub, "b")
	sess := map[string]string{"X-Claude-Code-Session-Id": "s1"}
	if res := call(t, hub, sess); !res.OK {
		t.Fatalf("%+v", res)
	}
	if res := call(t, hub, sess); !res.OK {
		t.Fatalf("%+v", res)
	}
	if got := len(seen); got != 3 || seen[2] != "b" {
		t.Fatalf("second request must skip the limited account: %v", seen)
	}
	st := hub.Router.Get("a")
	if st.CoolUntil != reset*1000 || st.CoolWindow != "5 hours" {
		t.Fatalf("cooldown %+v", st)
	}
	events, _ := hub.Activity.Since(0, 10)
	if len(events) == 0 || events[len(events)-1].Kind != store.ActivityLimit {
		t.Fatalf("activity %+v", events)
	}
}

func TestEveryAccountRestingReturns429WithRetryAfter(t *testing.T) {
	hub, d := testHub(t, claudeOnly(func(domain.Credential) provider.ExecuteResult { return okClaude() }, nil))
	defer d.Close()
	save(hub, "a")
	hub.Router.RateLimited("a", routeLimit(time.Now().Add(50*time.Minute).UnixMilli()))
	res := call(t, hub, nil)
	if res.OK || res.Status != 429 {
		t.Fatalf("%+v", res)
	}
	ra, _ := strconv.Atoi(res.Header.Get("Retry-After"))
	if ra < 2990 || ra > 3001 {
		t.Fatalf("retry-after %d", ra)
	}
}

func TestSignedOutAccountsAreNamedWhenNothingServes(t *testing.T) {
	hub, d := testHub(t, claudeOnly(func(domain.Credential) provider.ExecuteResult { return okClaude() }, nil))
	defer d.Close()
	save(hub, "a")
	save(hub, "b")
	save(hub, "c")
	hub.Router.RateLimited("a", routeLimit(time.Now().Add(50*time.Minute).UnixMilli()))
	hub.Router.MarkSignIn("b", "refresh token rejected")
	hub.Router.MarkSignIn("c", "refresh token rejected")

	// Some rest, some are signed out: still a 429 with the retry time, and the
	// sign-ins are named so nobody only waits.
	res := call(t, hub, nil)
	raw, _ := json.Marshal(res.Body)
	body := string(raw)
	if res.Status != 429 || res.Header.Get("Retry-After") == "" || !strings.Contains(body, "resting or signed out") || !strings.Contains(body, "2 need signing in again") {
		t.Fatalf("%d %s", res.Status, body)
	}

	// Only signed-out accounts: waiting won't help, so no 429 and no retry time.
	hub.Router.ClearCooldown("a")
	hub.Router.MarkSignIn("a", "refresh token rejected")
	res = call(t, hub, nil)
	raw, _ = json.Marshal(res.Body)
	body = string(raw)
	if res.Status != 503 || res.Header.Get("Retry-After") != "" || !strings.Contains(body, "3 need signing in again") {
		t.Fatalf("%d %s", res.Status, body)
	}
}

func TestRejectedRefreshMarksNeedsSignIn(t *testing.T) {
	var seen []string
	hub, d := testHub(t, claudeOnly(func(c domain.Credential) provider.ExecuteResult {
		seen = append(seen, c.ID)
		if c.ID == "a" {
			return provider.ExecuteResult{OK: false, Status: 401, Retryable: true}
		}
		return okClaude()
	}, func(c domain.Credential) (domain.Credential, error) {
		if c.ID == "a" {
			return c, &provider.RefreshError{Provider: domain.ProviderClaude, Status: 400}
		}
		return c, nil
	}))
	defer d.Close()
	save(hub, "a")
	save(hub, "b")
	if res := call(t, hub, nil); !res.OK {
		t.Fatalf("%+v", res)
	}
	if !hub.Router.Get("a").NeedsSignIn {
		t.Fatal("a needs sign-in")
	}
	seen = nil
	_ = call(t, hub, nil)
	if len(seen) != 1 || seen[0] != "b" {
		t.Fatalf("needs-sign-in account must be skipped: %v", seen)
	}
}

func TestSessionsStickAndBenchedIsSkipped(t *testing.T) {
	var seen []string
	hub, d := testHub(t, claudeOnly(func(c domain.Credential) provider.ExecuteResult {
		seen = append(seen, c.ID)
		return okClaude()
	}, nil))
	defer d.Close()
	save(hub, "a")
	save(hub, "b")
	hub.Router.Bind(domain.ProviderClaude, "claude:s2", "b")
	for i := 0; i < 3; i++ {
		call(t, hub, map[string]string{"X-Claude-Code-Session-Id": "s2"})
	}
	if seen[0] != "b" || seen[1] != "b" || seen[2] != "b" {
		t.Fatalf("affinity: %v", seen)
	}
	hub.Router.SetBenched("b", true)
	seen = nil
	call(t, hub, map[string]string{"X-Claude-Code-Session-Id": "s2"})
	if seen[0] != "a" {
		t.Fatalf("benched skipped: %v", seen)
	}
	live := hub.Router.LiveSessions()
	if len(live) != 1 || live[0].CredID != "a" || live[0].MovedFrom != "b" || live[0].Requests != 4 {
		t.Fatalf("live %+v", live)
	}
}

func routeLimit(until int64) route.Limit {
	return route.Limit{Until: until, Account: true, Label: "5 hours"}
}

func TestParallelRequestsNearExpiryRefreshOnce(t *testing.T) {
	var mu sync.Mutex
	valid, calls := "r0", 0
	hub, d := testHub(t, claudeOnly(func(c domain.Credential) provider.ExecuteResult {
		return okClaude()
	}, func(c domain.Credential) (domain.Credential, error) {
		time.Sleep(10 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		calls++
		// Claude rotates refresh tokens: the old one stops working.
		if c.Tokens.RefreshToken != valid {
			return c, &provider.RefreshError{Provider: domain.ProviderClaude, Status: 400}
		}
		valid = "r" + strconv.Itoa(calls)
		c.Tokens.AccessToken, c.Tokens.RefreshToken = "a"+strconv.Itoa(calls), valid
		exp := time.Now().Add(8 * time.Hour).UnixMilli()
		c.ExpiresAt = &exp
		return c, nil
	}))
	defer d.Close()
	exp := time.Now().Add(time.Minute).UnixMilli()
	_, _ = hub.Vault.Save(store.SaveCredential{ID: "a", Provider: domain.ProviderClaude, Label: "a@x",
		Tokens: domain.CredentialTokens{AccessToken: "a0", RefreshToken: "r0", Extra: map[string]any{}}, ExpiresAt: &exp})
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if res := call(t, hub, nil); !res.OK {
				t.Errorf("%+v", res)
			}
		}()
	}
	wg.Wait()
	if calls != 1 {
		t.Fatalf("token endpoint called %d times, want 1", calls)
	}
	if hub.Router.Get("a").NeedsSignIn {
		t.Fatal("racing refreshes flagged a working account for sign-in")
	}
}

func TestKeepaliveRefreshesAheadOfTheNextRun(t *testing.T) {
	refreshed := 0
	hub, d := testHub(t, claudeOnly(func(domain.Credential) provider.ExecuteResult { return okClaude() },
		func(c domain.Credential) (domain.Credential, error) {
			refreshed++
			c.Tokens.AccessToken = "new"
			exp := time.Now().Add(8 * time.Hour).UnixMilli()
			c.ExpiresAt = &exp
			return c, nil
		}))
	defer d.Close()
	soon := time.Now().Add(UsageMaxAge + 10*time.Minute).UnixMilli()
	later := time.Now().Add(4 * time.Hour).UnixMilli()
	_, _ = hub.Vault.Save(store.SaveCredential{ID: "soon", Provider: domain.ProviderClaude, Label: "soon",
		Tokens: domain.CredentialTokens{AccessToken: "old", RefreshToken: "r", Extra: map[string]any{}}, ExpiresAt: &soon})
	_, _ = hub.Vault.Save(store.SaveCredential{ID: "later", Provider: domain.ProviderClaude, Label: "later",
		Tokens: domain.CredentialTokens{AccessToken: "old", RefreshToken: "r", Extra: map[string]any{}}, ExpiresAt: &later})
	n, err := KeepaliveCredentials(context.Background(), hub)
	if err != nil || n != 1 || refreshed != 1 {
		t.Fatalf("n=%d refreshed=%d err=%v", n, refreshed, err)
	}
}

// modelExec is a Claude executor that answers by the model the request names.
type modelExec struct {
	fakeExec
	answer func(c domain.Credential, model string) provider.ExecuteResult
}

func (m modelExec) Execute(_ context.Context, c domain.Credential, body any, _ provider.ExecuteOptions) (provider.ExecuteResult, error) {
	model, _ := body.(map[string]any)["model"].(string)
	return m.answer(c, model), nil
}

// fableRejected429 is the 429 from CLIProxyAPI #7197: the weekly Fable window
// is spent, the account's weekly window is allowed and no 5h headers came.
func fableRejected429(weeklyReset int64) provider.ExecuteResult {
	h := http.Header{}
	reset := strconv.FormatInt(weeklyReset, 10)
	for k, v := range map[string]string{
		"Retry-After": "546534", "X-Should-Retry": "true",
		"Anthropic-Ratelimit-Unified-Status":                    "rejected",
		"Anthropic-Ratelimit-Unified-Representative-Claim":      "seven_day_overage_included",
		"Anthropic-Ratelimit-Unified-7d-Status":                 "allowed",
		"Anthropic-Ratelimit-Unified-7d-Utilization":            "0.62",
		"Anthropic-Ratelimit-Unified-7d-Reset":                  reset,
		"Anthropic-Ratelimit-Unified-7d_oi-Status":              "rejected",
		"Anthropic-Ratelimit-Unified-7d_oi-Utilization":         "1.0",
		"Anthropic-Ratelimit-Unified-7d_oi-Surpassed-Threshold": "1.0",
		"Anthropic-Ratelimit-Unified-7d_oi-Reset":               reset,
		"Anthropic-Ratelimit-Unified-Overage-Status":            "rejected",
		"Anthropic-Ratelimit-Unified-Overage-Disabled-Reason":   "out_of_credits",
		"Anthropic-Ratelimit-Unified-Fallback-Percentage":       "0.5",
		"Anthropic-Ratelimit-Unified-Reset":                     reset,
	} {
		h.Set(k, v)
	}
	return provider.ExecuteResult{OK: false, Status: 429, Retryable: true, Header: h, Message: "This request would exceed your account's rate limit. Please try again later."}
}

func callModel(t *testing.T, hub *Hub, model string, headers map[string]string) Result {
	t.Helper()
	created, err := hub.Keys.Create("t"+strconv.FormatInt(time.Now().UnixNano(), 36), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := hub.Keys.Verify(created.Secret)
	res, err := Proxy(context.Background(), hub, Request{
		Inbound: domain.InboundClaudeMessages,
		Body:    map[string]any{"model": model, "max_tokens": 16.0, "messages": []any{map[string]any{"role": "user", "content": "hi"}}},
		Key:     *key, InboundHeaders: headers,
	})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestFableOnlyLimitRestsFableNotTheAccount(t *testing.T) {
	weekly := time.Now().Add(6 * 24 * time.Hour).Unix()
	type try struct{ cred, model string }
	var seen []try
	fableOutOn := map[string]bool{"a": true}
	hub, d := testHub(t, map[domain.ProviderID]provider.Executor{domain.ProviderClaude: modelExec{
		fakeExec: fakeExec{id: domain.ProviderClaude, format: domain.FormatClaude},
		answer: func(c domain.Credential, model string) provider.ExecuteResult {
			seen = append(seen, try{c.ID, model})
			if strings.HasPrefix(model, "claude-fable") && fableOutOn[c.ID] {
				return fableRejected429(weekly)
			}
			return okClaude()
		},
	}})
	defer d.Close()
	save(hub, "a")
	save(hub, "b")
	sess := map[string]string{"X-Claude-Code-Session-Id": "s-fable"}
	hub.Router.Bind(domain.ProviderClaude, "claude:s-fable", "a")

	if res := callModel(t, hub, "claude-fable-5-2", sess); !res.OK {
		t.Fatalf("fable should move to b: %+v", res)
	}
	if len(seen) != 2 || seen[0] != (try{"a", "claude-fable-5-2"}) || seen[1].cred != "b" {
		t.Fatalf("tries %v", seen)
	}
	st := hub.Router.Get("a")
	if st.Cooling(time.Now().UnixMilli()) || !st.Usable(time.Now().UnixMilli()) {
		t.Fatalf("a must not rest as a whole: %+v", st)
	}
	if got := st.ModelCoolUntil("claude-fable-5-2", time.Now().UnixMilli()); got != weekly*1000 {
		t.Fatalf("fable rests until %d, want %d", got, weekly*1000)
	}

	seen = nil
	hub.Router.Bind(domain.ProviderClaude, "claude:s-opus", "a")
	if res := callModel(t, hub, "claude-opus-4-7", map[string]string{"X-Claude-Code-Session-Id": "s-opus"}); !res.OK {
		t.Fatalf("%+v", res)
	}
	if len(seen) != 1 || seen[0] != (try{"a", "claude-opus-4-7"}) {
		t.Fatalf("opus must still go to a: %v", seen)
	}

	seen = nil
	hub.Router.Bind(domain.ProviderClaude, "claude:s-fable2", "a")
	if res := callModel(t, hub, "claude-fable-5-2", map[string]string{"X-Claude-Code-Session-Id": "s-fable2"}); !res.OK {
		t.Fatalf("%+v", res)
	}
	if len(seen) != 1 || seen[0].cred != "b" {
		t.Fatalf("fable must skip a without asking it again: %v", seen)
	}

	events, _ := hub.Activity.Since(0, 10)
	if len(events) == 0 || events[0].Kind != store.ActivityLimit || events[0].Data["model"] != "claude-fable-5-2" || events[0].Data["window"] != "7-day Fable" {
		t.Fatalf("activity %+v", events)
	}

	// Once b is out of Fable too, Fable gets a 429 with Retry-After, and Opus still works.
	fableOutOn["b"] = true
	seen = nil
	res := callModel(t, hub, "claude-fable-5-2", nil)
	if res.OK || res.Status != 429 {
		t.Fatalf("%+v", res)
	}
	seen = nil
	res = callModel(t, hub, "claude-fable-5-2", nil)
	if res.OK || res.Status != 429 || len(seen) != 0 {
		t.Fatalf("every account rests for fable: %+v tries %v", res, seen)
	}
	ra, _ := strconv.ParseInt(res.Header.Get("Retry-After"), 10, 64)
	if want := weekly - time.Now().Unix(); ra < want-5 || ra > want+5 {
		t.Fatalf("retry-after %d, want about %d", ra, want)
	}
	if res := callModel(t, hub, "claude-opus-4-7", nil); !res.OK {
		t.Fatalf("opus must still be served: %+v", res)
	}
}
