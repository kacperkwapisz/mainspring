package claude

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/kacperkwapisz/mainspring/internal/domain"
)

func TestRefreshAsksForClaudeCodesScopes(t *testing.T) {
	for name, tc := range map[string]struct {
		replies []string
		scopes  []string
	}{
		"current login": {
			replies: []string{`{"access_token":"new"}`},
			scopes:  []string{refreshScope},
		},
		// Logins from before user:plugins can be refused it; Claude Code then
		// refreshes with the scopes the login holds.
		"older login": {
			replies: []string{`{"error":"invalid_scope","error_description":"scope not granted"}`, `{"access_token":"new"}`},
			scopes:  []string{refreshScope, legacyRefreshScope},
		},
	} {
		var asked []string
		was := oauthDo
		oauthDo = func(req *http.Request) (*http.Response, error) {
			var payload map[string]string
			_ = json.NewDecoder(req.Body).Decode(&payload)
			asked = append(asked, payload["scope"])
			reply := tc.replies[len(asked)-1]
			status := http.StatusOK
			if strings.Contains(reply, `"error"`) {
				status = http.StatusBadRequest
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(reply))}, nil
		}
		got, err := Executor{ClientID: "client"}.Refresh(context.Background(), domain.Credential{Tokens: domain.CredentialTokens{AccessToken: "old", RefreshToken: "refresh"}})
		oauthDo = was
		if err != nil || got.Tokens.AccessToken != "new" {
			t.Fatalf("%s: token %q, err %v", name, got.Tokens.AccessToken, err)
		}
		if strings.Join(asked, "|") != strings.Join(tc.scopes, "|") {
			t.Fatalf("%s: scopes\ngot  %q\nwant %q", name, asked, tc.scopes)
		}
	}
	if !strings.Contains(refreshScope, "user:plugins") {
		t.Fatal(refreshScope)
	}
}
