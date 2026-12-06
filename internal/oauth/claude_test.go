package oauth

import (
	"context"
	"net/url"
	"testing"

	"github.com/kacperkwapisz/mainspring/internal/env"
)

// Claude Code 2.1.337 signs in with user:plugins and user:privacy_consents:write.
func TestClaudeSignInScope(t *testing.T) {
	e, _ := env.Load(map[string]string{"JWT_SECRET": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "DATABASE_PATH": ":memory:"})
	start, err := ClaudeLogin(e).Start(context.Background(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(start.URL)
	want := "org:create_api_key user:profile user:inference user:sessions:claude_code user:mcp_servers user:file_upload user:plugins user:privacy_consents:write"
	if got := u.Query().Get("scope"); got != want {
		t.Fatalf("scope\ngot  %s\nwant %s", got, want)
	}
}
