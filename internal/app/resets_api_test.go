package app

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/sub"
)

func TestAPIShowsAndSpendsResets(t *testing.T) {
	const p domain.ProviderID = "resets-api-test"
	var requests []string
	left := 1
	var lost error
	sub.RegisterResets(p, sub.ResetAPI{
		Read: func(context.Context, domain.Credential) (domain.Resets, error) {
			if left == 0 {
				return domain.Resets{}, nil
			}
			return domain.Resets{Grants: []domain.Reset{{ID: "full", Label: "Full reset", Left: left, Usable: true}}}, nil
		},
		Use: func(_ context.Context, _ domain.Credential, resetID, requestID string) (sub.Used, error) {
			requests = append(requests, requestID)
			if lost != nil {
				return sub.Used{}, lost
			}
			if left == 0 {
				return sub.Used{}, &sub.UseError{Code: "no_reset", Message: "It has no resets left"}
			}
			left--
			return sub.Used{Cleared: []string{"5 hours"}}, nil
		},
	})
	b := bootAPI(t)
	a := saveCred(t, b, p, "work@example.com")
	_, out := apiCall(t, b, http.MethodGet, "/api/accounts/"+a.ID, nil)
	acct := out["account"].(map[string]any)
	if acct["can_reset"] != true || acct["resets"] != nil {
		t.Fatalf("before a read: %v", acct)
	}

	code, out := apiCall(t, b, http.MethodPost, "/api/accounts/"+a.ID+"/resets/use", map[string]any{"reset_id": "full", "request_id": "req_from_dialog_1"})
	if code != 200 || len(requests) != 1 || requests[0] != "req_from_dialog_1" {
		t.Fatalf("%d %v %v", code, out, requests)
	}
	if cleared, _ := out["cleared"].([]any); len(cleared) != 1 {
		t.Fatalf("cleared %v", out["cleared"])
	}
	resets := out["account"].(map[string]any)["resets"].(map[string]any)
	if resets["left"] != 0.0 {
		t.Fatalf("resets after spending %v", resets)
	}

	code, out = apiCall(t, b, http.MethodPost, "/api/accounts/"+a.ID+"/resets/use", map[string]any{"reset_id": "full"})
	errm, _ := out["error"].(map[string]any)
	if code != 409 || errm["code"] != "no_reset" || !sub.ValidRequestID(requests[1]) {
		t.Fatalf("%d %v %v", code, out, requests)
	}

	if code, _ := apiCall(t, b, http.MethodPost, "/api/accounts/"+a.ID+"/resets/use", map[string]any{"reset_id": "full", "request_id": "no spaces allowed"}); code != 400 || len(requests) != 2 {
		t.Fatalf("a malformed request id: %d, %d spends", code, len(requests))
	}

	lost = errors.New("connection reset by peer")
	code, out = apiCall(t, b, http.MethodPost, "/api/accounts/"+a.ID+"/resets/use", map[string]any{"reset_id": "full", "request_id": "req_lost_answer"})
	errm, _ = out["error"].(map[string]any)
	if code != 502 || errm["code"] != "reset_unknown" || errm["request_id"] != "req_lost_answer" {
		t.Fatalf("no answer: %d %v", code, out)
	}
	lost = &sub.NotSentError{Err: errors.New("no organization")}
	code, out = apiCall(t, b, http.MethodPost, "/api/accounts/"+a.ID+"/resets/use", map[string]any{"reset_id": "full", "request_id": "req_never_sent"})
	if errm, _ = out["error"].(map[string]any); code != 502 || errm["code"] != "reset_not_sent" {
		t.Fatalf("not sent: %d %v", code, out)
	}

	other := saveCred(t, b, domain.ProviderGrok, "grok")
	if code, _ := apiCall(t, b, http.MethodPost, "/api/accounts/"+other.ID+"/resets/use", map[string]any{}); code != 400 {
		t.Fatalf("a provider without resets: %d", code)
	}
}
