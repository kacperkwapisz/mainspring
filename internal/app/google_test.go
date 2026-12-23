package app

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/provider/google"
	"github.com/kacperkwapisz/mainspring/internal/store"
)

// googleBoot is a Mainspring whose Google API is a local server: key "good"
// works, and any other is refused the way Google refuses one.
func googleBoot(t *testing.T) (b *Booted, secret string, keysUsed *[]string) {
	t.Helper()
	b = bootAPI(t)
	used := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("x-goog-api-key")
		if r.URL.Path == "/interactions" {
			used = append(used, key)
		}
		if key != "good" {
			w.WriteHeader(400)
			_, _ = io.WriteString(w, `[{"error":{"message":"API key not valid. Please pass a valid API key.","details":[{"reason":"API_KEY_INVALID"}]}}]`)
			return
		}
		if r.URL.Path == "/models" {
			_, _ = io.WriteString(w, `{"models":[{"name":"models/gemini-3-pro-image"},{"name":"models/gemini-nano-banana-3"},{"name":"models/gemini-4-carbon"}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"steps":[{"type":"model_output","content":[{"type":"image","mime_type":"image/png","data":"`+base64.StdEncoding.EncodeToString(fakePNG)+`"}]}],
		  "usage":{"total_input_tokens":0,"total_output_tokens":1120}}`)
	}))
	restore := google.SetAPIForTest(srv.URL)
	t.Cleanup(func() { restore(); srv.Close() })
	created, err := b.Hub.Keys.Create("laptop", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return b, created.Secret, &used
}

func addGoogle(t *testing.T, b *Booted, key string) {
	t.Helper()
	if _, err := b.Hub.Vault.Save(store.SaveCredential{Provider: domain.ProviderGoogle, Label: key, Tokens: domain.CredentialTokens{AccessToken: key}}); err != nil {
		t.Fatal(err)
	}
}

func postJSON(b *Booted, secret, path, body string) (int, map[string]any) {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	b.Handler.ServeHTTP(res, req)
	var out map[string]any
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	return res.Code, out
}

const foxRequest = `{"model":"gemini-nano-banana-3","prompt":"a fox"}`

func TestGoogleImagesOverTheImagesAPI(t *testing.T) {
	b, secret, used := googleBoot(t)
	// Without a Google key the request doesn't end up on a Codex account,
	// which would draw it with another model.
	addCodex(t, b)
	if code, out := postJSON(b, secret, "/v1/images/generations", foxRequest); code != 503 || !strings.Contains(errorText(out), "Google") {
		t.Fatalf("no key: %d %v", code, out)
	}
	// A key Google refuses is passed over for the next one.
	addGoogle(t, b, "bad")
	addGoogle(t, b, "good")
	code, out := postJSON(b, secret, "/v1/images/generations", foxRequest)
	if code != 200 || len(asList(out["data"])) != 1 {
		t.Fatalf("%d %v", code, out)
	}
	if last := (*used)[len(*used)-1]; (*used)[0] != "bad" || last != "good" {
		t.Fatalf("keys used: %v", *used)
	}
	totals, err := b.Hub.Usage.TotalsFrom(0)
	if err != nil {
		t.Fatal(err)
	}
	if totals.USD < 0.0335 || totals.USD > 0.0337 {
		t.Fatalf("a 1K picture costs $0.0336, the meter says %v", totals.USD)
	}
}

func errorText(out map[string]any) string {
	e, _ := out["error"].(map[string]any)
	s, _ := e["message"].(string)
	return s
}

func TestGoogleModelsAreListedAndRefuseChat(t *testing.T) {
	b, secret, used := googleBoot(t)
	addGoogle(t, b, "good")
	models := map[string]string{}
	for _, m := range servedModelsWithAPI(b.Hub) {
		models[m.ID] = m.API
	}
	if len(models) != 2 || models["gemini-nano-banana-3"] != "openai-images" || models["gemini-3-pro-image"] != "openai-images" {
		t.Fatalf("models %v", models)
	}
	code, out := postJSON(b, secret, "/v1/chat/completions", `{"model":"gemini-nano-banana-3","messages":[{"role":"user","content":"hi"}]}`)
	if code != 400 || !strings.Contains(errorText(out), "/v1/images/generations") {
		t.Fatalf("chat: %d %v", code, out)
	}
	if len(*used) != 0 {
		t.Fatal("chat reached Google")
	}
}

func TestImageToolPicksTheModel(t *testing.T) {
	b, secret, used := googleBoot(t)
	var calls []map[string]any
	var edits []bool
	b.Hub.Executors[domain.ProviderCodex] = fakeImages{Executor: b.Hub.Executors[domain.ProviderCodex], calls: &calls, edits: &edits}
	addGoogle(t, b, "good")
	key, _ := b.Hub.Keys.Verify(secret)
	if got := strings.Join(imageToolModels(b.Hub, *key), ","); got != "gemini-nano-banana-3,gemini-3-pro-image" {
		t.Fatalf("Google only: %s", got)
	}
	imageURLs(t, callImageTool(t, b, secret, map[string]any{"prompt": "a fox"}))
	if len(*used) != 1 {
		t.Fatalf("Google calls: %d", len(*used))
	}
	// With a ChatGPT plan in the pool, a call that names no model costs nothing.
	addCodex(t, b)
	imageURLs(t, callImageTool(t, b, secret, map[string]any{"prompt": "a fox"}))
	if len(calls) != 1 || calls[0]["model"] != "gpt-image-2" || len(*used) != 1 {
		t.Fatalf("Codex calls %v, Google calls %d", calls, len(*used))
	}
	imageURLs(t, callImageTool(t, b, secret, map[string]any{"prompt": "a fox", "model": "gemini-3-pro-image"}))
	if len(calls) != 1 || len(*used) != 2 {
		t.Fatalf("Codex calls %d, Google calls %d", len(calls), len(*used))
	}
	if res := callImageTool(t, b, secret, map[string]any{"prompt": "a fox", "model": "dall-e-3"}); res["isError"] != true {
		t.Fatalf("an unknown model should be refused: %v", res)
	}
}

func TestGoogleLoginTellsKeysApart(t *testing.T) {
	b, _, _ := googleBoot(t)
	var labels []string
	for _, key := range []string{"one", "two", "one"} {
		cred, existed, err := saveLogin(b.Hub, googleLogin(b.Hub, key))
		if err != nil {
			t.Fatal(err)
		}
		if existed != (len(labels) == 2) {
			t.Fatalf("%s: existed %v", key, existed)
		}
		labels = append(labels, cred.Label)
	}
	if strings.Join(labels, ",") != "Gemini key,Gemini key 2,Gemini key" {
		t.Fatalf("labels %v", labels)
	}
}
