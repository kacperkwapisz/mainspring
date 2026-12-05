package claude

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/provider"
	"github.com/kacperkwapisz/mainspring/internal/sub"
)

// The cedar_ember block as Claude Code 2.1.325 parses it.
const cedarBlock = `{
  "eligible": true,
  "next_grant_id": "full_dec",
  "grants": [
    {"id": "full_dec", "label": "Full reset", "resets_total": 1, "resets_left": 1, "ends_at": "2026-12-10T00:00:00Z",
     "clears": ["five_hour", "seven_day", "seven_day_opus"], "paused": false, "usable_now": true, "use_requires_limit": false, "type": "full"},
    {"id": "session_wk", "label": "", "resets_left": 2, "clears": ["five_hour"], "usable_now": false, "use_requires_limit": true,
     "type": "session", "unavailable_reason": "needs_limit"},
    {"id": "weekly_x", "label": "Weekly reset", "resets_left": 1, "clears": ["seven_day"], "usable_now": false,
     "unavailable_reason": "blocked_five_hour", "blocking": ["five_hour"]},
    {"id": "spent", "label": "Old", "resets_left": 0, "usable_now": false},
    {"id": "BAD ID", "label": "Malformed", "resets_left": 1, "usable_now": true}
  ]
}`

func TestParseClaudeResets(t *testing.T) {
	var raw any
	if err := json.Unmarshal([]byte(cedarBlock), &raw); err != nil {
		t.Fatal(err)
	}
	r := ParseResets(raw)
	if len(r.Grants) != 3 {
		t.Fatalf("grants %+v", r.Grants)
	}
	full := r.Grants[0]
	if full.ID != "full_dec" || full.Label != "Full reset" || !full.Usable || full.Left != 1 || full.ExpiresAt == nil {
		t.Fatalf("full %+v", full)
	}
	if strings.Join(full.Clears, ",") != "5 hours,7 days,7-day Opus" {
		t.Fatalf("clears %v", full.Clears)
	}
	if s := r.Grants[1]; s.Label != "5-hour reset" || s.Usable || s.Blocked != "It can be used once the account hits a limit" {
		t.Fatalf("session %+v", s)
	}
	if w := r.Grants[2]; w.Blocked != "It doesn't refill the 5-hour limit, which is out" {
		t.Fatalf("weekly %+v", w)
	}
	if r.Left() != 4 {
		t.Fatalf("left %d", r.Left())
	}
	if got := ParseResets(map[string]any{"eligible": false, "ineligible_reason": "surface", "grants": []any{map[string]any{"id": "x", "resets_left": 1}}}); len(got.Grants) != 0 {
		t.Fatalf("ineligible account holds %+v", got)
	}
	if got := ParseResets(nil); got.Grants == nil || len(got.Grants) != 0 {
		t.Fatalf("missing block: %+v", got)
	}
}

func TestReadAndUseClaudeReset(t *testing.T) {
	var claimed map[string]any
	restore := provider.SetJSONClientForTests(&http.Client{Transport: roundTrip(func(r *http.Request) *http.Response {
		if r.Header.Get("User-Agent") != ua || r.Header.Get("Authorization") != "Bearer oat" {
			t.Fatalf("headers %v", r.Header)
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/oauth/usage":
			if r.URL.RawQuery != "cedar_ember=1&skip_spend=1" {
				t.Fatalf("query %s", r.URL.RawQuery)
			}
			var block any
			_ = json.Unmarshal([]byte(cedarBlock), &block)
			return jsonResp(200, map[string]any{"five_hour": map[string]any{"utilization": 100}, "cedar_ember": block})
		case r.Method == http.MethodGet && r.URL.Path == "/api/oauth/profile":
			return jsonResp(200, map[string]any{"organization": map[string]any{"uuid": "0b1c2d3e-aaaa-bbbb-cccc-000000000001"}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/organizations/0b1c2d3e-aaaa-bbbb-cccc-000000000001/reset_rate_limits":
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &claimed)
			return jsonResp(200, map[string]any{"result": "reset", "resets_left": 0, "cleared": []any{"five_hour", "seven_day"}})
		}
		t.Fatalf("unexpected %s %s", r.Method, r.URL)
		return nil
	})})
	defer restore()
	cred := domain.Credential{Provider: domain.ProviderClaude, Tokens: domain.CredentialTokens{AccessToken: "oat"}}
	r, err := ReadResets(context.Background(), cred)
	if err != nil || len(r.Grants) != 3 {
		t.Fatalf("read %+v %v", r, err)
	}
	used, err := UseReset(context.Background(), cred, "full_dec", "req_12345678")
	if err != nil {
		t.Fatal(err)
	}
	if claimed["program"] != "cedar_ember" || claimed["grant_id"] != "full_dec" || claimed["request_id"] != "req_12345678" {
		t.Fatalf("claim body %v", claimed)
	}
	if strings.Join(used.Cleared, ",") != "5 hours,7 days" {
		t.Fatalf("cleared %v", used.Cleared)
	}
	var refused *sub.UseError
	if _, err := UseReset(context.Background(), cred, "", "req_12345678"); !errors.As(err, &refused) || refused.Code != "bad_request" {
		t.Fatalf("spending without naming a reset: %v", err)
	}
}

func TestClaudeClaimRefusals(t *testing.T) {
	for result, code := range map[string]string{
		"not_limited": "nothing_to_reset", "already_used": "no_reset", "cooldown": "not_now",
		"ineligible": "ineligible", "unavailable": "unavailable",
	} {
		_, err := parseClaim(map[string]any{"result": result})
		var refused *sub.UseError
		if !errors.As(err, &refused) || refused.Code != code {
			t.Fatalf("%s: %v", result, err)
		}
	}
	// An answer Mainspring doesn't know may have used the reset, so it isn't a refusal.
	for _, raw := range []any{map[string]any{"result": "something_new"}, nil} {
		_, err := parseClaim(raw)
		var refused *sub.UseError
		if err == nil || errors.As(err, &refused) {
			t.Fatalf("%v: %v", raw, err)
		}
	}
}
