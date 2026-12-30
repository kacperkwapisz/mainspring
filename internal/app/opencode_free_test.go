package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/provider/opencode"
	"github.com/kacperkwapisz/mainspring/internal/store"
)

// OpenCode refuses its free models outside OpenCode with a 429 and a long
// Retry-After. That says nothing about the account's paid models.
func TestOpenCodeFreeRefusalRestsOnlyThatModel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(raw, &body)
		w.Header().Set("Content-Type", "application/json")
		switch body.Model {
		case "big-pickle":
			w.Header().Set("Retry-After", "3660")
			w.WriteHeader(429)
			_, _ = io.WriteString(w, `{"type":"error","error":{"type":"FreeUsageLimitError","message":"Free usage limit reached. Free models work in OpenCode (https://opencode.ai)."}}`)
		case "busy":
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(429)
			_, _ = io.WriteString(w, `{"type":"error","error":{"type":"RateLimitError","message":"Slow down."}}`)
		default:
			_, _ = io.WriteString(w, `{"id":"c","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}]}`)
		}
	}))
	defer srv.Close()
	prev := opencode.SetInferenceRootForTest(srv.URL)
	defer opencode.SetInferenceRootForTest(prev)
	b := bootAPI(t)
	if _, err := b.Hub.Vault.Save(store.SaveCredential{Provider: domain.ProviderOpenCode, Label: "Console", Tokens: domain.CredentialTokens{AccessToken: "k", Extra: opencode.CredentialExtra()}}); err != nil {
		t.Fatal(err)
	}
	key, err := b.Hub.Keys.Create("laptop", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	post := func(model string) (int, string) {
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"opencode/`+model+`","messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+key.Secret)
		res := httptest.NewRecorder()
		b.Handler.ServeHTTP(res, req)
		return res.Code, res.Body.String()
	}

	if code, body := post("big-pickle"); code != 429 || !strings.Contains(body, "Free models work in OpenCode (https://opencode.ai)") {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := post("kimi-k2.6"); code != 200 {
		t.Fatalf("a paid model after a free one was refused: %d %s", code, body)
	}
	// Any other 429 still rests the account.
	post("busy")
	if code, _ := post("kimi-k2.6"); code != 429 {
		t.Fatalf("after a rate limit: %d", code)
	}
}
