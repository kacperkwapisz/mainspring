package oauth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/env"
	"github.com/kacperkwapisz/mainspring/internal/provider"
)

const ClaudeRedirectURI = "http://localhost:54545/callback"

// ClaudeCopyCodeRedirectURI makes Anthropic show the code on its own page, for
// when the browser and Mainspring are on different machines.
const ClaudeCopyCodeRedirectURI = "https://platform.claude.com/oauth/code/callback"

const (
	claudeAuthURL  = "https://claude.ai/oauth/authorize"
	claudeTokenURL = "https://platform.claude.com/v1/oauth/token"
	// claudeScope is the scope Claude Code 2.1.337 asks for when it signs in.
	claudeScope = "org:create_api_key user:profile user:inference user:sessions:claude_code user:mcp_servers user:file_upload user:plugins user:privacy_consents:write"
)

type claudeLogin struct{ clientID string }

func ClaudeLogin(e *env.Env) ProviderLogin { return &claudeLogin{clientID: e.ClaudeClientID} }

func (l *claudeLogin) ID() domain.ProviderID { return domain.ProviderClaude }

// Start begins a Claude sign-in. mode "copy_code" sends the browser to
// Anthropic's page that shows a code to paste back; anything else redirects to
// the local callback listener.
func (l *claudeLogin) Start(_ context.Context, _, mode string) (LoginStart, error) {
	verifier, challenge := PKCE()
	state := RandomState()
	redirect := ClaudeRedirectURI
	kind := "redirect"
	if mode == "copy_code" {
		redirect, kind = ClaudeCopyCodeRedirectURI, "code"
	}
	PutPending(PendingLogin{
		Provider:    domain.ProviderClaude,
		State:       state,
		Verifier:    verifier,
		RedirectURI: redirect,
		CreatedAt:   time.Now().UnixMilli(),
	})
	u, _ := url.Parse(claudeAuthURL)
	q := u.Query()
	q.Set("code", "true")
	q.Set("client_id", l.clientID)
	q.Set("response_type", "code")
	q.Set("redirect_uri", redirect)
	q.Set("scope", claudeScope)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	q.Set("state", state)
	u.RawQuery = q.Encode()
	return LoginStart{Kind: kind, URL: u.String(), State: state}, nil
}

func (l *claudeLogin) Complete(ctx context.Context, code, state, _, _ string) (LoginResult, error) {
	if code == "" {
		return LoginResult{}, fmt.Errorf("missing authorization code")
	}
	var pending *PendingLogin
	if state != "" {
		pending = TakePending(state)
	}
	if pending == nil {
		pending = TakePendingForProvider(domain.ProviderClaude)
	}
	if pending == nil || pending.Provider != domain.ProviderClaude {
		return LoginResult{}, fmt.Errorf("unknown or expired oauth state — start login again")
	}
	body, _ := json.Marshal(map[string]string{
		"grant_type":    "authorization_code",
		"client_id":     l.clientID,
		"code":          code,
		"redirect_uri":  pending.RedirectURI,
		"code_verifier": pending.Verifier,
		"state":         pending.State,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, claudeTokenURL, bytes.NewReader(body))
	if err != nil {
		return LoginResult{}, err
	}
	res, err := provider.ClaudeOAuthDo(req)
	if err != nil {
		return LoginResult{}, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return LoginResult{}, fmt.Errorf("claude token exchange failed: %d %s", res.StatusCode, raw)
	}
	var jsonMap map[string]any
	if err := json.Unmarshal(raw, &jsonMap); err != nil {
		return LoginResult{}, err
	}
	return claudeLoginResult(jsonMap)
}

// claudeLoginResult reads Claude's token response.
func claudeLoginResult(jsonMap map[string]any) (LoginResult, error) {
	access := asString(jsonMap["access_token"])
	if access == "" {
		return LoginResult{}, fmt.Errorf("claude token response missing access_token")
	}
	// Claude Code reads account.email_address, account.uuid and organization.uuid.
	account, org := asMap(jsonMap["account"]), asMap(jsonMap["organization"])
	email := firstString(asString(account["email_address"]), asString(account["email"]), asString(jsonMap["email"]))
	extra := map[string]any{}
	if v := asString(org["uuid"]); v != "" {
		extra["organization_uuid"] = v
	}
	if v := asString(org["name"]); v != "" {
		extra["organization_name"] = v
	}
	label := email
	if label == "" {
		label = "Claude"
	}
	var exp *int64
	if n, ok := jsonMap["expires_in"].(float64); ok {
		v := time.Now().UnixMilli() + int64(n)*1000
		exp = &v
	}
	return LoginResult{
		Provider: domain.ProviderClaude,
		Label:    label,
		Tokens: domain.CredentialTokens{
			AccessToken:  access,
			RefreshToken: asString(jsonMap["refresh_token"]),
			AccountID:    asString(account["uuid"]),
			Email:        email,
			Extra:        extra,
		},
		ExpiresAt: exp,
	}, nil
}
