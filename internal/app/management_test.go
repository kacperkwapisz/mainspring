package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/provider"
)

// liveListExec answers ModelsFor like an executor that asks its provider.
type liveListExec struct {
	provider.Executor
	list []domain.ModelInfo
}

func (e liveListExec) ModelsFor(context.Context, domain.Credential) []domain.ModelInfo {
	return e.list
}

func managementKey(t *testing.T, b *Booted) string {
	t.Helper()
	_, out := apiCall(t, b, http.MethodPost, "/api/settings/hub-key", nil)
	key, _ := out["secret"].(string)
	if key == "" {
		t.Fatalf("no hub key: %v", out)
	}
	return key
}

func managementGet(b *Booted, key, path string) (int, map[string]any) {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	res := httptest.NewRecorder()
	b.Handler.ServeHTTP(res, req)
	var out map[string]any
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	return res.Code, out
}

func modelIDs(t *testing.T, out map[string]any) []string {
	t.Helper()
	list, ok := out["models"].([]any)
	if !ok {
		t.Fatalf("models is not a list: %v", out)
	}
	ids := []string{}
	for _, m := range list {
		ids = append(ids, m.(map[string]any)["id"].(string))
	}
	return ids
}

func TestManagementListsGrokAsXAI(t *testing.T) {
	b := bootAPI(t)
	g := saveCred(t, b, domain.ProviderGrok, "g@x.pl")
	saveCred(t, b, domain.ProviderCursor, "c@x.pl")
	code, out := managementGet(b, managementKey(t, b), "/v0/management/auth-files")
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	files := out["files"].([]any)
	if len(files) != 1 {
		t.Fatalf("only Claude, Codex and Grok accounts are listed: %v", files)
	}
	f := files[0].(map[string]any)
	if f["id"] != g.ID || f["auth_index"] != g.ID || f["provider"] != "xai" || f["type"] != "xai" || f["email"] != "g@x.pl" || f["disabled"] != false {
		t.Fatalf("%v", f)
	}
}

func TestManagementAuthFileModels(t *testing.T) {
	b := bootAPI(t)
	key := managementKey(t, b)
	codexAcct := saveCred(t, b, domain.ProviderCodex, "k@x.pl")
	benched := saveCred(t, b, domain.ProviderCodex, "off@x.pl")
	grok := saveCred(t, b, domain.ProviderGrok, "g@x.pl")
	b.Hub.Executors[domain.ProviderCodex] = liveListExec{
		Executor: b.Hub.Executors[domain.ProviderCodex],
		list: []domain.ModelInfo{
			{ID: "gpt-live-1", OwnedBy: "codex", DisplayName: "Live One"},
			{ID: "gpt-live-2", OwnedBy: "codex"},
		},
	}
	b.Hub.Router.SetBenched(benched.ID, true)

	code, out := managementGet(b, "", "/v0/management/auth-files/models?name="+codexAcct.ID)
	if code != 401 {
		t.Fatalf("needs the management key: %d", code)
	}

	code, out = managementGet(b, key, "/v0/management/auth-files/models?name="+url.QueryEscape(codexAcct.ID))
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	if got := strings.Join(modelIDs(t, out), ","); got != "gpt-live-1,gpt-live-2" {
		t.Fatalf("live list: %s", got)
	}
	first := out["models"].([]any)[0].(map[string]any)
	if first["display_name"] != "Live One" || first["owned_by"] != "codex" || first["type"] != "codex" {
		t.Fatalf("%v", first)
	}

	// The label finds an account too, as CLIProxyAPI's file name does.
	if code, out = managementGet(b, key, "/v0/management/auth-files/models?name=k@x.pl"); code != 200 || len(modelIDs(t, out)) != 2 {
		t.Fatalf("%d %v", code, out)
	}

	// Grok has no live list, so the account serves the provider's catalog.
	code, out = managementGet(b, key, "/v0/management/auth-files/models?name="+grok.ID)
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	want := b.Hub.Executors[domain.ProviderGrok].Models()
	if len(want) == 0 || len(modelIDs(t, out)) != len(want) || modelIDs(t, out)[0] != want[0].ID {
		t.Fatalf("grok catalog %v, got %v", want, out)
	}
	if out["models"].([]any)[0].(map[string]any)["type"] != "xai" {
		t.Fatalf("%v", out["models"])
	}

	// An account out of rotation serves nothing.
	if code, out = managementGet(b, key, "/v0/management/auth-files/models?name="+benched.ID); code != 200 || len(modelIDs(t, out)) != 0 {
		t.Fatalf("benched: %d %v", code, out)
	}

	if code, _ = managementGet(b, key, "/v0/management/auth-files/models"); code != 400 {
		t.Fatalf("missing name: %d", code)
	}
	if code, _ = managementGet(b, key, "/v0/management/auth-files/models?name=nope"); code != 404 {
		t.Fatalf("unknown name: %d", code)
	}
}

func TestManagementAPICallAllowlist(t *testing.T) {
	const grokBilling = "https://cli-chat-proxy.grok.com/v1/billing?format=credits"
	if p, ok := managementTarget("GET", grokBilling); !ok || p != domain.ProviderGrok {
		t.Fatalf("Grok credit usage must be allowed for Grok accounts: %v %v", p, ok)
	}
	for _, c := range [][2]string{
		{"POST", grokBilling},
		{"GET", "https://cli-chat-proxy.grok.com/v1/billing"},
		{"GET", "https://cli-chat-proxy.grok.com/v1/billing?format=credits&x=1"},
		{"GET", "https://cli-chat-proxy.grok.com/v1/responses"},
		{"GET", "https://cli-chat-proxy.grok.com/v1/models"},
		{"GET", "https://cli-chat-proxy.grok.com.evil.example/v1/billing?format=credits"},
		{"GET", "http://cli-chat-proxy.grok.com/v1/billing?format=credits"},
		{"GET", "https://api.x.ai/v1/billing?format=credits"},
	} {
		if p, ok := managementTarget(c[0], c[1]); ok {
			t.Fatalf("%s %s must be refused (provider %v)", c[0], c[1], p)
		}
	}

	b := bootAPI(t)
	key := managementKey(t, b)
	codexAcct := saveCred(t, b, domain.ProviderCodex, "k@x.pl")
	call := func(method, target string) int {
		body := strings.NewReader(`{"auth_index":"` + codexAcct.ID + `","method":"` + method + `","url":"` + target + `","header":{"Authorization":"Bearer $TOKEN$"}}`)
		req := httptest.NewRequest(http.MethodPost, "/v0/management/api-call", body)
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		b.Handler.ServeHTTP(res, req)
		return res.Code
	}
	// 404: the URL is allowed but belongs to Grok accounts, and this one is Codex.
	if code := call("GET", grokBilling); code != 404 {
		t.Fatalf("a Codex account must not reach Grok's URL: %d", code)
	}
	if code := call("GET", "https://cli-chat-proxy.grok.com/v1/responses"); code != 403 {
		t.Fatalf("other Grok URLs must stay refused: %d", code)
	}
	if code := call("GET", "https://evil.example/steal"); code != 403 {
		t.Fatalf("other hosts must stay refused: %d", code)
	}
}
