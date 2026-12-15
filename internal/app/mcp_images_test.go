package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/provider"
	"github.com/kacperkwapisz/mainspring/internal/proxy"
	"github.com/kacperkwapisz/mainspring/internal/store"
)

var fakePNG = []byte("\x89PNG\r\n\x1a\nfake picture")

// fakeImages is the Codex executor with its Images API replaced.
type fakeImages struct {
	provider.Executor
	calls *[]map[string]any
	edits *[]bool
}

func (f fakeImages) Images(_ context.Context, _ domain.Credential, edit bool, body map[string]any, _ map[string]string) (*http.Response, error) {
	*f.calls = append(*f.calls, body)
	*f.edits = append(*f.edits, edit)
	answer := `{"created":1,"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString(fakePNG) + `"}],"usage":{"input_tokens":10,"output_tokens":100}}`
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(answer))}, nil
}

func imageToolBoot(t *testing.T) (*Booted, string, *[]map[string]any, *[]bool) {
	t.Helper()
	b := bootAPI(t)
	var calls []map[string]any
	var edits []bool
	b.Hub.Executors[domain.ProviderCodex] = fakeImages{Executor: b.Hub.Executors[domain.ProviderCodex], calls: &calls, edits: &edits}
	created, err := b.Hub.Keys.Create("laptop", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return b, created.Secret, &calls, &edits
}

func addCodex(t *testing.T, b *Booted) {
	t.Helper()
	if _, err := b.Hub.Vault.Save(store.SaveCredential{Provider: domain.ProviderCodex, Label: "a", Tokens: domain.CredentialTokens{AccessToken: "t"}}); err != nil {
		t.Fatal(err)
	}
}

func toolNames(t *testing.T, b *Booted, secret string) []string {
	t.Helper()
	_, list := mcpCall(t, b, secret, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	var names []string
	for _, tool := range asList(list["result"].(map[string]any)["tools"]) {
		names = append(names, tool.(map[string]any)["name"].(string))
	}
	return names
}

func callImageTool(t *testing.T, b *Booted, secret string, args map[string]any) map[string]any {
	t.Helper()
	params, _ := json.Marshal(map[string]any{"name": "generate_image", "arguments": args})
	_, out := mcpCall(t, b, secret, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":`+string(params)+`}`)
	res, _ := out["result"].(map[string]any)
	if res == nil {
		t.Fatalf("no result: %v", out)
	}
	return res
}

func imageURLs(t *testing.T, res map[string]any) []string {
	t.Helper()
	if res["isError"] == true {
		t.Fatalf("tool error: %v", res)
	}
	var urls []string
	for _, img := range asList(res["structuredContent"].(map[string]any)["images"]) {
		urls = append(urls, img.(map[string]any)["url"].(string))
	}
	return urls
}

func getImage(b *Booted, link string) *httptest.ResponseRecorder {
	res := httptest.NewRecorder()
	b.Handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, link, nil))
	return res
}

func TestImageToolIsListedWithACodexAccount(t *testing.T) {
	b, secret, _, _ := imageToolBoot(t)
	if names := toolNames(t, b, secret); strings.Contains(strings.Join(names, ","), "generate_image") {
		t.Fatalf("no Codex account, yet listed: %v", names)
	}
	addCodex(t, b)
	if names := toolNames(t, b, secret); strings.Join(names, ",") != "web_search,web_fetch,generate_image" {
		t.Fatalf("tools: %v", names)
	}
	// Each switch hides its own tools; /mcp stays up while either is on.
	_ = b.Hub.Settings.Set(SettingWebTools, "0")
	if names := toolNames(t, b, secret); strings.Join(names, ",") != "generate_image" {
		t.Fatalf("web tools off: %v", names)
	}
	_, call := mcpCall(t, b, secret, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"web_search","arguments":{"query":"x"}}}`)
	if call["result"].(map[string]any)["isError"] != true {
		t.Fatalf("web_search while off: %v", call)
	}
	_ = b.Hub.Settings.Set(SettingImageTool, "0")
	if code, _ := mcpCall(t, b, secret, `{"jsonrpc":"2.0","id":4,"method":"tools/list"}`); code != 404 {
		t.Fatalf("both off: %d", code)
	}
}

func TestImageToolAnswersWithASignedLink(t *testing.T) {
	b, secret, calls, edits := imageToolBoot(t)
	addCodex(t, b)
	urls := imageURLs(t, callImageTool(t, b, secret, map[string]any{"prompt": "a fox", "size": "1024x1024", "quality": "low"}))
	if len(urls) != 1 || !strings.HasPrefix(urls[0], "http://example.com/images/") || !strings.HasSuffix(strings.SplitN(urls[0], "?", 2)[0], ".png") {
		t.Fatalf("urls: %v", urls)
	}
	body := (*calls)[0]
	if body["model"] != "gpt-image-2" || body["prompt"] != "a fox" || body["size"] != "1024x1024" || body["quality"] != "low" || len(body) != 4 || (*edits)[0] {
		t.Fatalf("request: %v edit=%v", body, (*edits)[0])
	}
	link := strings.TrimPrefix(urls[0], "http://example.com")
	res := getImage(b, link)
	if res.Code != 200 || res.Header().Get("Content-Type") != "image/png" || res.Body.String() != string(fakePNG) {
		t.Fatalf("download: %d %q", res.Code, res.Header().Get("Content-Type"))
	}
	// Every refusal is the same 404.
	for name, bad := range map[string]string{
		"no signature":      strings.SplitN(link, "&sig=", 2)[0],
		"changed signature": link[:len(link)-2] + "xx",
		"longer expiry":     strings.Replace(link, "?exp=", "?exp=9", 1),
		"another picture":   "/images/AAAAAAAAAAAAAAAAAAAAAA.png?" + strings.SplitN(link, "?", 2)[1],
	} {
		if code := getImage(b, bad).Code; code != 404 {
			t.Errorf("%s: %d", name, code)
		}
	}
	// An expired link, correctly signed, is refused too.
	name := strings.TrimPrefix(strings.SplitN(link, "?", 2)[0], "/images/")
	old := imageLink(b.Hub, "", name, time.Now().Add(-time.Minute))
	if code := getImage(b, old).Code; code != 404 {
		t.Fatalf("expired: %d", code)
	}
	// Turning the tool off stops its links.
	_ = b.Hub.Settings.Set(SettingImageTool, "0")
	if code := getImage(b, link).Code; code != 404 {
		t.Fatalf("off: %d", code)
	}
}

func TestImageToolEditsItsOwnPictures(t *testing.T) {
	b, secret, calls, edits := imageToolBoot(t)
	addCodex(t, b)
	first := imageURLs(t, callImageTool(t, b, secret, map[string]any{"prompt": "a fox"}))[0]
	inline := "data:image/webp;base64,UklGRg=="
	imageURLs(t, callImageTool(t, b, secret, map[string]any{"prompt": "add a hat", "images": []any{first, inline}}))
	if !(*edits)[1] {
		t.Fatal("passing images should make an edit")
	}
	images := asList((*calls)[1]["images"])
	want := []string{"data:image/png;base64," + base64.StdEncoding.EncodeToString(fakePNG), inline}
	for i, w := range want {
		if got := images[i].(map[string]any)["image_url"]; got != w {
			t.Fatalf("image %d: %v", i, got)
		}
	}
	// A link this tool gave that has expired says so instead of downloading.
	name := strings.TrimPrefix(strings.SplitN(strings.TrimPrefix(first, "http://example.com"), "?", 2)[0], "/images/")
	old := "http://example.com" + imageLink(b.Hub, "", name, time.Now().Add(-time.Minute))
	res := callImageTool(t, b, secret, map[string]any{"prompt": "x", "images": []any{old}})
	text := res["content"].([]any)[0].(map[string]any)["text"].(string)
	if res["isError"] != true || !strings.Contains(text, "expired") {
		t.Fatalf("expired input: %v", res)
	}
	for _, bad := range []string{"data:text/plain;base64,aGk=", "file:///etc/passwd", "http://127.0.0.1/x.png"} {
		if res := callImageTool(t, b, secret, map[string]any{"prompt": "x", "images": []any{bad}}); res["isError"] != true {
			t.Errorf("%s should be refused: %v", bad, res)
		}
	}
	if len(*calls) != 2 {
		t.Fatalf("refused inputs shouldn't reach Codex: %d calls", len(*calls))
	}
}

func TestImageStorePurgesOldPictures(t *testing.T) {
	dir := t.TempDir()
	s := store.NewImageStore(dir)
	name, err := s.Save(fakePNG)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save([]byte("not a picture")); err == nil {
		t.Fatal("non-pictures should be refused")
	}
	for _, bad := range []string{"../images.go", name + "/..", "short.png", strings.TrimSuffix(name, ".png") + ".svg"} {
		if _, _, err := s.Open(bad); err == nil {
			t.Errorf("%q should not open", bad)
		}
	}
	if n, _ := s.Purge(time.Hour); n != 0 {
		t.Fatalf("purged a new picture: %d", n)
	}
	if n, _ := s.Purge(-time.Second); n != 1 {
		t.Fatalf("want the old picture purged, got %d", n)
	}
	if _, _, err := s.Open(name); err == nil {
		t.Fatal("purged picture still opens")
	}
}

func TestImageLinksAnswerHEADAndRefuseOddNames(t *testing.T) {
	b, secret, _, _ := imageToolBoot(t)
	addCodex(t, b)
	link := strings.TrimPrefix(imageURLs(t, callImageTool(t, b, secret, map[string]any{"prompt": "a fox"}))[0], "http://example.com")
	res := httptest.NewRecorder()
	b.Handler.ServeHTTP(res, httptest.NewRequest(http.MethodHead, link, nil))
	if res.Code != 200 || res.Body.Len() != 0 || res.Header().Get("Content-Length") != strconv.Itoa(len(fakePNG)) {
		t.Fatalf("HEAD: %d %q %d", res.Code, res.Header().Get("Content-Length"), res.Body.Len())
	}
	query := strings.SplitN(link, "?", 2)[1]
	for _, path := range []string{"/images/..%2Fmainspring.sqlite?" + query, "/images/x.png?" + query, "/images/?" + query} {
		if code := getImage(b, path).Code; code != 404 {
			t.Errorf("%s: %d", path, code)
		}
	}
}

func TestImageToolTellsOurLinksFromOthers(t *testing.T) {
	b, secret, calls, _ := imageToolBoot(t)
	addCodex(t, b)
	text := func(res map[string]any) string {
		return res["content"].([]any)[0].(map[string]any)["text"].(string)
	}
	// Our address with a signature that doesn't verify: one of ours, gone bad.
	ours := "http://example.com/images/AAAAAAAAAAAAAAAAAAAAAA.png?exp=9999999999&sig=bad"
	if res := callImageTool(t, b, secret, map[string]any{"prompt": "x", "images": []any{ours}}); !strings.Contains(text(res), "expired or isn't valid") {
		t.Fatalf("ours: %v", res)
	}
	// The same shape on another host, like a storage service's signed URL,
	// is downloaded (and refused here only because it's a private address).
	other := "http://127.0.0.1/images/AAAAAAAAAAAAAAAAAAAAAA.png?exp=1&sig=x"
	if res := callImageTool(t, b, secret, map[string]any{"prompt": "x", "images": []any{other}}); !strings.Contains(text(res), "couldn't download") {
		t.Fatalf("other: %v", res)
	}
	for bad, why := range map[string]string{
		"data:text/plain;base64,aGk=": "data:image",
		"file:///etc/passwd":          "public http(s) address",
	} {
		if res := callImageTool(t, b, secret, map[string]any{"prompt": "x", "images": []any{bad}}); !strings.Contains(text(res), why) {
			t.Errorf("%s: %v", bad, res)
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("refused inputs reached Codex: %d", len(*calls))
	}
}

func TestImageToolPassesCodexErrorsOn(t *testing.T) {
	b, secret, _, _ := imageToolBoot(t)
	addCodex(t, b)
	b.Hub.Executors[domain.ProviderCodex] = refusingImages{b.Hub.Executors[domain.ProviderCodex]}
	res := callImageTool(t, b, secret, map[string]any{"prompt": "x"})
	text := res["content"].([]any)[0].(map[string]any)["text"].(string)
	if res["isError"] != true || !strings.Contains(text, "Your request was rejected by the safety system") {
		t.Fatalf("%v", res)
	}
}

type refusingImages struct{ provider.Executor }

func (refusingImages) Images(context.Context, domain.Credential, bool, map[string]any, map[string]string) (*http.Response, error) {
	body := `{"error":{"message":"Your request was rejected by the safety system.","type":"image_generation_user_error"}}`
	return &http.Response{StatusCode: 400, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestImageToolIsHiddenWhenItCantRun(t *testing.T) {
	b, _, _, _ := imageToolBoot(t)
	addCodex(t, b)
	claudeOnly, err := b.Hub.Keys.Create("claude only", []domain.ProviderID{domain.ProviderClaude}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if names := strings.Join(toolNames(t, b, claudeOnly.Secret), ","); strings.Contains(names, "generate_image") {
		t.Fatalf("a key without Codex sees %s", names)
	}
	_ = b.Hub.Settings.SetJSON(proxy.SettingDisabledModels, []string{"gpt-image-2"})
	everyone, _ := b.Hub.Keys.Create("all", nil, nil, nil)
	if names := strings.Join(toolNames(t, b, everyone.Secret), ","); strings.Contains(names, "generate_image") {
		t.Fatalf("gpt-image-2 is off, yet listed: %s", names)
	}
}

func TestInMemoryImageStorePurges(t *testing.T) {
	s := store.NewImageStore("")
	name, _ := s.Save(fakePNG)
	if n, _ := s.Purge(-time.Second); n != 1 {
		t.Fatalf("purged %d", n)
	}
	if _, _, err := s.Open(name); err == nil {
		t.Fatal("still there")
	}
}
