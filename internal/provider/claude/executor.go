package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/provider"
	"github.com/kacperkwapisz/mainspring/internal/translate"
)

const api = "https://api.anthropic.com"

// refreshScope is what Claude Code 2.1.337 asks for when it refreshes a
// subscription login. Logins from before user:plugins existed may be refused
// it (invalid_scope); Claude Code then refreshes with the scopes the login
// holds, which for Mainspring's older logins is legacyRefreshScope.
const (
	refreshScope       = "user:profile user:inference user:sessions:claude_code user:mcp_servers user:file_upload user:plugins"
	legacyRefreshScope = "user:profile user:inference user:sessions:claude_code user:mcp_servers user:file_upload"
)

var (
	tokenURL = "https://platform.claude.com/v1/oauth/token"
	oauthDo  = provider.ClaudeOAuthDo
)

type Executor struct{ ClientID string }

func (e Executor) ID() domain.ProviderID         { return domain.ProviderClaude }
func (e Executor) Format() domain.ExecutorFormat { return domain.FormatClaude }
func (e Executor) Models() []domain.ModelInfo    { return provider.CatalogModels(domain.ProviderClaude) }

func (e Executor) Execute(ctx context.Context, credential domain.Credential, body any, opts provider.ExecuteOptions) (provider.ExecuteResult, error) {
	prepared := prepareUpstream(body, credential.Tokens.AccessToken, credential.ID, credential.Tokens.AccountID, opts.InboundHeaders, opts.Stream, opts.CountTokens, opts.CallerKey, opts.CacheTTL)
	path := "/v1/messages?beta=true"
	if opts.CountTokens {
		path = "/v1/messages/count_tokens"
	}
	res, err := provider.PostJSON(ctx, api+path, prepared.Body, prepared.Headers)
	if err != nil {
		return provider.FailFromErr(err), nil
	}
	result, err := wrap(res, opts.Stream && !opts.CountTokens, prepared.Reverse)
	// Older models refuse the role "system" messages the disguise uses. Remember
	// the model and send this request again with the system prompt in place.
	model := translate.AsStr(translate.AsMap(body)["model"])
	if err == nil && !result.OK && result.Status == 400 && RefusesMidSystem(result.Body) && model != "" {
		if _, known := noMidSystem.LoadOrStore(model, true); !known {
			return e.Execute(ctx, credential, body, opts)
		}
	}
	// Advisor results are tied to the account that produced them, so a session
	// that moved accounts is refused. Send it again once without them. Claude
	// Code does this itself, and can leave them out of later turns once it
	// knows, so its requests pass through as sent.
	if err == nil && !result.OK && result.Status == 400 && refusesAdvisorResults(result.Body) && !detectNative(opts.InboundHeaders, body, opts.CountTokens) {
		if stripped, found := withoutAdvisorBlocks(body); found {
			return e.Execute(ctx, credential, stripped, opts)
		}
	}
	return result, err
}

func (e Executor) Refresh(ctx context.Context, credential domain.Credential) (domain.Credential, error) {
	if credential.Tokens.RefreshToken == "" {
		return credential, nil
	}
	status, raw, err := e.refresh(ctx, credential.Tokens.RefreshToken, refreshScope)
	if err == nil && status == http.StatusBadRequest && oauthErrorCode(raw) == "invalid_scope" {
		status, raw, err = e.refresh(ctx, credential.Tokens.RefreshToken, legacyRefreshScope)
	}
	if err != nil {
		return credential, err
	}
	if status < 200 || status >= 300 {
		return credential, &provider.RefreshError{Provider: domain.ProviderClaude, Status: status}
	}
	var jsonMap map[string]any
	_ = json.Unmarshal(raw, &jsonMap)
	credential.Tokens.AccessToken = translate.AsStr(jsonMap["access_token"], credential.Tokens.AccessToken)
	if r := translate.AsStr(jsonMap["refresh_token"]); r != "" {
		credential.Tokens.RefreshToken = r
	}
	if n, ok := jsonMap["expires_in"].(float64); ok {
		v := time.Now().UnixMilli() + int64(n)*1000
		credential.ExpiresAt = &v
	}
	credential.UpdatedAt = time.Now().UnixMilli()
	return credential, nil
}

func (e Executor) refresh(ctx context.Context, refreshToken, scope string) (int, []byte, error) {
	payload, _ := json.Marshal(map[string]string{
		"client_id": e.ClientID, "grant_type": "refresh_token", "refresh_token": refreshToken, "scope": scope,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, err
	}
	res, err := oauthDo(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, raw, nil
}

// oauthErrorCode reads the error code of an OAuth error response, given as
// {"error":"invalid_scope"} or {"error":{"type":"invalid_scope"}}.
func oauthErrorCode(raw []byte) string {
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	if s := translate.AsStr(body["error"]); s != "" {
		return s
	}
	return translate.AsStr(translate.AsMap(body["error"])["type"])
}

func wrap(res *http.Response, stream bool, reverse map[string]string) (provider.ExecuteResult, error) {
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return provider.FailFromResponse(res), nil
	}
	if stream {
		ch := make(chan any, 16)
		go func() {
			defer res.Body.Close()
			provider.ParseSSE(res.Body, ch)
		}()
		out := make(chan any, 16)
		go func() {
			defer close(out)
			for chunk := range ch {
				out <- RestoreStreamChunk(chunk, reverse)
			}
		}()
		return provider.ExecuteResult{OK: true, Status: res.StatusCode, Stream: out, Header: res.Header}, nil
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var body any
	_ = json.Unmarshal(raw, &body)
	if reverse != nil {
		body = RestoreClaudeToolNames(body, reverse)
	}
	return provider.ExecuteResult{OK: true, Status: res.StatusCode, Body: body, Header: res.Header}, nil
}
