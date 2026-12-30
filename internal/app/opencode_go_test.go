package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/provider/opencode"
	"github.com/kacperkwapisz/mainspring/internal/store"
)

// fakeGo stands in for OpenCode Go. Its answers follow OpenCode's docs and the
// error bodies OpenCode's own client reads.
type fakeGo struct {
	t         *testing.T
	mu        sync.Mutex
	spent     map[string]bool // keys whose 5-hour limit ran out
	calls     []goCall
	usageRead chan string
	resetsAt  time.Time
}

type goCall struct{ path, key, model, session, agent, beta, client string }

func (f *fakeGo) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	answer := func(status int, format string, args ...any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		fmt.Fprintf(w, format, args...)
	}
	if agent := r.Header.Get("User-Agent"); strings.HasPrefix(agent, "Go-http-client") {
		f.t.Errorf("%s came from %q, a library's name", r.URL.Path, agent)
	}
	switch r.URL.Path {
	case "/go/v1/models": // public: any key, or none
		answer(200, `{"data":[
			{"id":"kimi-k3","name":"Kimi K3","type":"chat","modalities":{"input":["text","image/png","image/jpeg"]},"limit":{"context":1048576,"output":65536},"recommended_api":"chat-completions"},
			{"id":"claude-haiku-5-5","name":"Claude Haiku 5.5","type":"chat","limit":{"context":1000000},"recommended_api":"messages"},
			{"id":"new-model","name":"New Model","type":"chat","limit":{"context":500000},"recommended_api":"responses"},
			{"id":"jev-1.16","type":"decision","recommended_api":"systemone"},
			{"id":"odd","type":"chat","limit":"unknown"}]}`)
		return
	case "/go/v1/usage":
		switch key {
		case "key-a", "key-b":
			percent, status, month := 30, "ok", 5
			if f.spent[key] {
				percent, status = 100, "rate-limited"
			}
			if key == "key-b" {
				month = 20
			}
			answer(200, `{"usage":{"rolling":{"status":%q,"percent":%d,"resetsAt":%q},"weekly":{"status":"ok","percent":40,"resetsAt":%q},"monthly":{"status":"ok","percent":50,"resetsAt":%q}}}`,
				status, percent, f.resetsAt.Format(time.RFC3339Nano), time.Now().Add(72*time.Hour).Format(time.RFC3339Nano), time.Now().AddDate(0, 0, month).Format(time.RFC3339Nano))
			f.usageRead <- key
		case "key-no-plan":
			answer(403, `{"type":"error","error":{"type":"EntitlementError","message":"OpenCode Go subscription required."}}`)
		default:
			answer(401, `{"type":"error","error":{"type":"AuthError","message":"Unauthorized"}}`)
		}
		return
	}
	raw, _ := io.ReadAll(r.Body)
	var body struct {
		Model string `json:"model"`
	}
	_ = json.Unmarshal(raw, &body)
	f.calls = append(f.calls, goCall{r.URL.Path, key, body.Model, r.Header.Get("x-opencode-session"), r.Header.Get("User-Agent"), r.Header.Get("anthropic-beta"), r.Header.Get("x-opencode-client")})
	switch {
	case strings.HasPrefix(r.Header.Get("User-Agent"), "Python-urllib/"):
		if strings.HasSuffix(r.Header.Get("User-Agent"), "/2.7") {
			answer(403, "error code: 1010\n")
			return
		}
		answer(403, `{"title":"Error 1010: Access denied","status":403,"detail":"The site owner has blocked access based on your browser's signature.","error_code":1010,"error_name":"browser_signature_banned","cloudflare_error":true}`)
	case r.Header.Get("x-opencode-session") == "":
		answer(400, `{"type":"error","error":{"type":"MissingSessionID","message":"Request is missing x-opencode-session"}}`)
	case body.Model == "blocked":
		answer(400, `{"error":{"type":"invalid_request_error","message":"Every provider serving this model trains on request data. Turn on \"Allow paid endpoints that train on request data\" at https://opencode.ai/console/wrk_1/settings/privacy#training to use it."}}`)
	case body.Model == "free":
		w.Header().Set("Retry-After", "600")
		answer(429, `{"type":"error","error":{"type":"FreeUsageLimitError","message":"Rate limit exceeded."}}`)
	case f.spent[key]:
		answer(429, `{"type":"error","error":{"type":"GoUsageLimitError","message":"5 hour usage limit reached."},"metadata":{"workspace":"wrk_1","limitName":"5 hour","resetsAt":%q}}`, f.resetsAt.Format(time.RFC3339Nano))
	case strings.HasPrefix(r.URL.Path, "/go/anthropic/"):
		answer(200, `{"id":"m","type":"message","role":"assistant","content":[{"type":"text","text":"hi"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":1}}`)
	case r.URL.Path == "/go/openai/v1/responses":
		answer(200, `{"id":"r","object":"response","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hi"}]}],"usage":{"input_tokens":3,"output_tokens":1}}`)
	default:
		answer(200, `{"id":"c","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
	}
}

func (f *fakeGo) last() goCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[len(f.calls)-1]
}

func (f *fakeGo) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// awaitUsage waits for n usage reads, so none is left running in the background.
func (f *fakeGo) awaitUsage(n int) {
	f.t.Helper()
	for range n {
		select {
		case <-f.usageRead:
		case <-time.After(10 * time.Second):
			f.t.Fatal("usage wasn't read")
		}
	}
}

func bootGo(t *testing.T) (*Booted, *fakeGo, func(path string, headers map[string]string, body string) (int, string)) {
	t.Helper()
	f := &fakeGo{t: t, spent: map[string]bool{}, usageRead: make(chan string, 64), resetsAt: time.Now().Add(2 * time.Hour).Truncate(time.Millisecond)}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	prev := opencode.SetInferenceRootForTest(srv.URL)
	t.Cleanup(func() { opencode.SetInferenceRootForTest(prev) })
	b := bootAPI(t)
	key, err := b.Hub.Keys.Create("laptop", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return b, f, func(path string, headers map[string]string, body string) (int, string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+key.Secret)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		res := httptest.NewRecorder()
		b.Handler.ServeHTTP(res, req)
		return res.Code, res.Body.String()
	}
}

// addGo adds a key as the panel does and returns the account's id. Adding
// reads usage twice: to check the key, then for the new account's limits.
func addGo(t *testing.T, b *Booted, f *fakeGo, key string) string {
	t.Helper()
	code, out := apiCall(t, b, http.MethodPost, "/api/login/opencode-go/secret", map[string]any{"secret": key})
	if code != 200 {
		t.Fatalf("add %s: %d %v", key, code, out)
	}
	f.awaitUsage(2)
	id := out["account_id"].(string)
	if code, out := apiCall(t, b, http.MethodPost, "/api/accounts/"+id+"/check", nil); code != 200 {
		t.Fatalf("check %s: %d %v", key, code, out)
	}
	f.awaitUsage(1)
	return id
}

const goChat = `{"model":"opencode-go/kimi-k3","messages":[{"role":"user","content":"fix the build"}]}`

func TestOpenCodeGoKeysAreCheckedAgainstThePlan(t *testing.T) {
	b, f, _ := bootGo(t)
	for key, want := range map[string]string{"nonsense": "didn't accept the key", "key-no-plan": "OpenCode Go subscription required"} {
		code, out := apiCall(t, b, http.MethodPost, "/api/login/opencode-go/secret", map[string]any{"secret": key})
		if msg := fmt.Sprint(out["error"]); code != 400 || !strings.Contains(msg, want) {
			t.Fatalf("%s: %d %s", key, code, msg)
		}
	}
	first, second := addGo(t, b, f, "key-a"), addGo(t, b, f, "key-b")
	if again := addGo(t, b, f, "key-a"); again != first || first == second {
		t.Fatalf("accounts %s %s, key-a again %s", first, second, again)
	}

	_, pool := apiCall(t, b, http.MethodGet, "/api/pool", nil)
	g := pool["groups"].([]any)[0].(map[string]any)
	accounts := g["accounts"].([]any)
	if g["name"] != "OpenCode Go" || len(accounts) != 2 || g["next_up"] != first {
		t.Fatalf("group %v", g)
	}
	a := accounts[0].(map[string]any)
	labels := []string{}
	for _, w := range a["windows"].([]any) {
		labels = append(labels, w.(map[string]any)["label"].(string))
	}
	if strings.Join(labels, ",") != "5 hours,7 days,Monthly" || a["short"].(map[string]any)["left"] != 70.0 || a["long"].(map[string]any)["left"] != 50.0 {
		t.Fatalf("limits %v", a)
	}
}

func TestOpenCodeGoRequests(t *testing.T) {
	b, f, post := bootGo(t)
	addGo(t, b, f, "key-a")

	ids := map[string]bool{}
	for _, m := range servedModelsWithAPI(b.Hub) {
		ids[m.ID+" "+m.API] = true
	}
	if len(ids) != 3 || !ids["opencode-go/kimi-k3 openai-completions"] || !ids["opencode-go/claude-haiku-5-5 anthropic-messages"] || !ids["opencode-go/new-model openai-responses"] {
		t.Fatalf("models %v", ids)
	}

	// Each model goes to the API it speaks, with the client's own session and name.
	claude := map[string]string{"X-Claude-Code-Session-Id": "s-1", "User-Agent": "claude-cli/2.1", "anthropic-beta": "b-1"}
	for model, path := range map[string]string{
		"kimi-k3": "/go/openai/v1/chat/completions", "claude-haiku-5-5": "/go/anthropic/v1/messages", "new-model": "/go/openai/v1/responses",
	} {
		code, out := post("/v1/messages", claude, `{"model":"opencode-go/`+model+`","max_tokens":9,"messages":[{"role":"user","content":"hi"}]}`)
		got := f.last()
		if code != 200 || got.path != path || got.model != model || got.session != "s-1" || got.agent != "claude-cli/2.1" {
			t.Fatalf("%s: %d %s %+v", model, code, out, got)
		}
		if (got.beta == "b-1") != (model == "claude-haiku-5-5") {
			t.Fatalf("%s: beta %q", model, got.beta)
		}
	}

	// OpenCode's own header wins; a client without a session gets one that
	// lasts for the conversation.
	post("/v1/chat/completions", map[string]string{"x-opencode-session": "ses_1", "X-Session-Id": "other", "x-opencode-client": "opencode"}, goChat)
	if got := f.last(); got.session != "ses_1" || got.client != "opencode" {
		t.Fatalf("%+v", got)
	}
	// A Codex subagent is a conversation of its own.
	post("/v1/chat/completions", map[string]string{"session-id": "child", "x-codex-parent-thread-id": "parent"}, goChat)
	if got := f.last().session; got != "child" {
		t.Fatalf("session %q", got)
	}
	// OpenCode's firewall refuses some library names without saying why.
	for _, agent := range []string{"Python-urllib/3.12", "Python-urllib/2.7"} {
		if code, body := post("/v1/chat/completions", map[string]string{"User-Agent": agent}, goChat); code != 400 || !strings.Contains(body, "Set a User-Agent") {
			t.Fatalf("%s: %d %s", agent, code, body)
		}
	}
	post("/v1/chat/completions", nil, goChat)
	turn1 := f.last().session
	if got := f.last().agent; !strings.HasPrefix(got, "mainspring") {
		t.Fatalf("agent %q", got)
	}
	post("/v1/chat/completions", nil, `{"model":"opencode-go/kimi-k3","messages":[{"role":"system","content":"x"},{"role":"user","content":[{"type":"text","text":"fix the build","cache_control":{"type":"ephemeral"}}]},{"role":"assistant","content":"ok"},{"role":"user","content":"go on"}]}`)
	turn2 := f.last().session
	post("/v1/chat/completions", nil, `{"model":"opencode-go/kimi-k3","messages":[{"role":"user","content":"another task"}]}`)
	if turn1 == "" || turn1 != turn2 || turn1 == f.last().session {
		t.Fatalf("sessions %q %q, other conversation %q", turn1, turn2, f.last().session)
	}
}

func TestOpenCodeGoLimitMovesToTheNextAccount(t *testing.T) {
	b, f, post := bootGo(t)
	first, second := addGo(t, b, f, "key-a"), addGo(t, b, f, "key-b")
	if code, out := post("/v1/chat/completions", nil, goChat); code != 200 || f.last().key != "key-a" {
		t.Fatalf("%d %s %+v", code, out, f.last())
	}

	// A model that's off, or a free model's limit, says nothing about the rest.
	if code, out := post("/v1/chat/completions", nil, strings.Replace(goChat, "kimi-k3", "blocked", 1)); code != 400 || !strings.Contains(out, "https://opencode.ai/console/wrk_1/settings/privacy#training") {
		t.Fatalf("%d %s", code, out)
	}
	if code, _ := post("/v1/chat/completions", nil, strings.Replace(goChat, "kimi-k3", "free", 1)); code != 429 {
		t.Fatalf("free: %d", code)
	}
	now := time.Now().UnixMilli()
	for _, id := range []string{first, second} {
		if st := b.Hub.Router.Get(id); !st.Usable(now) || st.ModelCoolUntil("opencode-go/free", now) < now+500_000 {
			t.Fatalf("%s: %+v", id, st)
		}
	}

	// The plan running out rests the account until the time OpenCode names.
	f.mu.Lock()
	f.spent["key-a"] = true
	f.mu.Unlock()
	if code, out := post("/v1/chat/completions", nil, goChat); code != 200 || f.last().key != "key-b" {
		t.Fatalf("%d %s %+v", code, out, f.last())
	}
	if st := b.Hub.Router.Get(first); st.CoolUntil != f.resetsAt.UnixMilli() || st.CoolWindow != "5 hours" {
		t.Fatalf("%+v", st)
	}
	f.mu.Lock()
	f.spent["key-b"] = true
	f.mu.Unlock()
	post("/v1/chat/completions", nil, goChat)
	n := f.count()
	if code, out := post("/v1/chat/completions", nil, goChat); code != 429 || !strings.Contains(out, "every OpenCode Go account is resting") || f.count() != n {
		t.Fatalf("%d %s, %d calls after %d", code, out, f.count(), n)
	}
}

// Someone who set Go up as an OpenAI-compatible source keeps using it.
func TestOpenCodeGoPrefixFallsBackToASource(t *testing.T) {
	b, f, post := bootGo(t)
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Path
		fmt.Fprint(w, `{"choices":[]}`)
	}))
	defer srv.Close()
	if _, err := b.Hub.Vault.Save(store.SaveCredential{Provider: domain.ProviderOpenAI, Label: "opencode-go",
		Tokens: domain.CredentialTokens{Extra: map[string]any{"base_url": srv.URL, "slug": "opencode-go"}}}); err != nil {
		t.Fatal(err)
	}
	if code, out := post("/v1/chat/completions", nil, goChat); code != 200 || got != "/v1/chat/completions" {
		t.Fatalf("%d %s %q", code, out, got)
	}
	addGo(t, b, f, "key-a")
	if post("/v1/chat/completions", nil, goChat); f.count() != 1 {
		t.Fatal("the Go account wasn't used")
	}
}
