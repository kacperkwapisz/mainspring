package codex

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/provider"
	"github.com/kacperkwapisz/mainspring/internal/sub"
)

func TestParseCodexResets(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC).UnixMilli()
	// The empty list is what a live free account answered on 2026-12-05.
	if r := ParseResets(map[string]any{"credits": []any{}, "available_count": 0, "total_earned_count": 0}, now); len(r.Grants) != 0 || r.Grants == nil {
		t.Fatalf("empty %+v", r)
	}
	r := ParseResets(map[string]any{
		"available_count": 3,
		"credits": []any{
			map[string]any{"id": "c1", "status": "available", "expires_at": "2027-01-04T10:00:00Z", "is_supported_by_plan": true},
			map[string]any{"id": "c2", "status": "available", "expires_at": "2026-12-20T10:00:00Z", "is_supported_by_plan": true},
			map[string]any{"id": "c3", "status": "available", "expires_at": "2026-12-01T10:00:00Z"}, // expired
			map[string]any{"id": "c4", "status": "redeemed", "expires_at": "2026-12-30T10:00:00Z"},
			map[string]any{"id": "c5", "status": "available", "expires_at": "2026-12-08T10:00:00Z", "is_supported_by_plan": false},
		},
	}, now)
	if len(r.Grants) != 1 {
		t.Fatalf("%+v", r)
	}
	g := r.Grants[0]
	if g.Left != 2 || !g.Usable || g.ID != "" || g.ExpiresAt == nil || time.UnixMilli(*g.ExpiresAt).UTC().Day() != 20 {
		t.Fatalf("%+v", g)
	}
	// Only the count, no list.
	if r := ParseResets(map[string]any{"available_count": 1}, now); r.Left() != 1 {
		t.Fatalf("count only %+v", r)
	}
}

func TestUseCodexReset(t *testing.T) {
	var sent map[string]any
	restore := provider.SetJSONClientForTests(&http.Client{Transport: roundTrip(func(r *http.Request) *http.Response {
		if r.Method != http.MethodPost || r.URL.Path != "/backend-api/wham/rate-limit-reset-credits/consume" || r.Header.Get("ChatGPT-Account-Id") != "acct" {
			t.Fatalf("%s %s %v", r.Method, r.URL, r.Header)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &sent)
		return jsonResp(200, map[string]any{"code": "reset", "windows_reset": []any{"primary", "secondary"}})
	})})
	defer restore()
	cred := domain.Credential{Provider: domain.ProviderCodex, Tokens: domain.CredentialTokens{AccessToken: "tok", AccountID: "acct"}}
	used, err := UseReset(context.Background(), cred, "", "req_12345678")
	if err != nil {
		t.Fatal(err)
	}
	if sent["redeem_request_id"] != "req_12345678" {
		t.Fatalf("body %v", sent)
	}
	if _, named := sent["credit_id"]; named {
		t.Fatalf("named a credit it wasn't given: %v", sent)
	}
	if strings.Join(used.Cleared, ",") != "5 hours,7 days" {
		t.Fatalf("cleared %v", used.Cleared)
	}
}

func TestCodexConsumeVerdicts(t *testing.T) {
	if used, err := parseConsume(map[string]any{"code": "already_redeemed"}); err != nil || !used.Replayed {
		t.Fatalf("a replayed request is the one that landed: %+v %v", used, err)
	}
	// An empty or unknown answer may have spent the credit, so it isn't a refusal.
	for _, raw := range []any{nil, map[string]any{"code": "something_new"}} {
		_, err := parseConsume(raw)
		var refused *sub.UseError
		if err == nil || errors.As(err, &refused) {
			t.Fatalf("%v: %v", raw, err)
		}
	}
	for code, want := range map[string]string{"nothing_to_reset": "nothing_to_reset", "no_credit": "no_reset"} {
		_, err := parseConsume(map[string]any{"code": code})
		var refused *sub.UseError
		if !errors.As(err, &refused) || refused.Code != want {
			t.Fatalf("%q: %v", code, err)
		}
	}
}
