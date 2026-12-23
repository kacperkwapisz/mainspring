package google

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/translate"
)

// fakeGoogle answers every request with one reply and keeps what it was sent.
type fakeGoogle struct {
	status int
	answer string
	calls  int
	path   string
	key    string
	body   map[string]any
}

func (g *fakeGoogle) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.calls++
	g.path, g.key, g.body = r.URL.Path, r.Header.Get("x-goog-api-key"), nil
	_ = json.NewDecoder(r.Body).Decode(&g.body)
	w.WriteHeader(g.status)
	_, _ = io.WriteString(w, g.answer)
}

func startGoogle(t *testing.T, status int, answer string) *fakeGoogle {
	t.Helper()
	g := &fakeGoogle{status: status, answer: answer}
	srv := httptest.NewServer(g)
	restore := SetAPIForTest(srv.URL)
	t.Cleanup(func() { restore(); srv.Close() })
	return g
}

func pngOf(w, h int) string {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)))
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func call(t *testing.T, edit bool, body map[string]any) (int, map[string]any) {
	t.Helper()
	cred := domain.Credential{ID: "g", Tokens: domain.CredentialTokens{AccessToken: "the-key"}}
	res, err := NewExecutor().Images(context.Background(), cred, edit, body, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, out
}

func message(out map[string]any) string {
	return translate.AsStr(translate.AsMap(out["error"])["message"])
}

func pictureAnswer(data string) string {
	return `{"status":"completed","steps":[
	  {"type":"thought","content":[{"type":"image","data":"ZHJhZnQ=","mime_type":"image/png"}]},
	  {"type":"model_output","content":[{"type":"text","text":"Here."},{"type":"image","data":"` + data + `","mime_type":"image/png"}]}],
	  "usage":{"total_input_tokens":20,"total_output_tokens":1130,"total_thought_tokens":100,"total_tokens":1250,
	    "output_tokens_by_modality":[{"modality":"text","tokens":10},{"modality":"image","tokens":1120}]}}`
}

func TestImagesTranslatesBothWays(t *testing.T) {
	drawn := pngOf(12, 8)
	g := startGoogle(t, 200, pictureAnswer(drawn))
	status, out := call(t, false, map[string]any{
		"model": "gemini-nano-banana-3", "prompt": "a fox", "size": "1536x1024", "background": "transparent",
		"output_format": "png", "quality": "auto", "n": 1.0, "stream": false, "response_format": "b64_json",
	})
	if status != 200 {
		t.Fatalf("%d %v", status, out)
	}
	if g.path != "/interactions" || g.key != "the-key" {
		t.Fatalf("path %q key %q", g.path, g.key)
	}
	want := map[string]any{
		"model": "gemini-nano-banana-3", "store": false,
		"input": []any{map[string]any{"type": "text", "text": "a fox"}},
		"response_format": map[string]any{
			"type": "image", "aspect_ratio": "3:2", "image_size": "1K", "background": "transparent", "mime_type": "image/png",
		},
	}
	if !reflect.DeepEqual(g.body, want) {
		t.Fatalf("sent %v\nwant %v", g.body, want)
	}
	// Only the finished picture comes back, not the draft from its thinking.
	if data := translate.AsArr(out["data"]); len(data) != 1 || translate.AsMap(data[0])["b64_json"] != drawn {
		t.Fatalf("data %v", data)
	}
	if out["size"] != "12x8" || out["output_format"] != "png" {
		t.Fatalf("size %v format %v", out["size"], out["output_format"])
	}
	u, _ := translate.ParseUsage(out["usage"])
	if u.Input != 20 || u.Output != 1230 || u.ImageOutput != 1120 || u.Reasoning != 100 {
		t.Fatalf("usage %+v", u)
	}
	// 20 in at $1.50, 110 text and thinking at $7.50, 1120 of picture at $30.
	if usd := Cost("gemini-nano-banana-3", u); math.Abs(usd-0.034455) > 1e-9 {
		t.Fatalf("cost %v", usd)
	}
}

func TestEditsSendTheirPictures(t *testing.T) {
	g := startGoogle(t, 200, pictureAnswer(pngOf(1, 1)))
	status, out := call(t, true, map[string]any{"model": "gemini-nano-banana-3", "prompt": "add a hat", "images": []any{
		map[string]any{"image_url": "data:image/webp;base64,UklGRg=="},
		map[string]any{"image_url": "https://example.com/fox.png"},
	}})
	if status != 200 {
		t.Fatalf("%d %v", status, out)
	}
	want := []any{
		map[string]any{"type": "image", "mime_type": "image/webp", "data": "UklGRg=="},
		map[string]any{"type": "image", "uri": "https://example.com/fox.png"},
		map[string]any{"type": "text", "text": "add a hat"},
	}
	if !reflect.DeepEqual(g.body["input"], want) {
		t.Fatalf("input %v", g.body["input"])
	}
}

func TestWhatGoogleCantDoIsRefusedUnpaid(t *testing.T) {
	g := startGoogle(t, 200, pictureAnswer(pngOf(1, 1)))
	for field, value := range map[string]any{
		"quality": "high", "n": 2.0, "stream": true, "size": "1000x300", "output_format": "webp",
		"response_format": "url", "mask": map[string]any{"image_url": "data:image/png;base64,aGk="},
		"images": []any{map[string]any{"file_id": "file-1"}},
	} {
		status, out := call(t, false, map[string]any{"model": "gemini-nano-banana-3", "prompt": "a fox", field: value})
		if status != 400 || message(out) == "" {
			t.Errorf("%s: %d %v", field, status, out)
		}
	}
	if status, _ := call(t, true, map[string]any{"model": "gemini-nano-banana-3", "prompt": "a hat"}); status != 400 {
		t.Errorf("an edit without pictures: %d", status)
	}
	if g.calls != 0 {
		t.Fatalf("%d refused requests reached Google", g.calls)
	}
}

func TestGoogleSize(t *testing.T) {
	for size, want := range map[string]string{
		"512x512": "1:1 512", "1024x1024": "1:1 1K", "1536x1024": "3:2 1K", "1024x1536": "2:3 1K", "1792x1024": "16:9 1K",
		"2048x2048": "1:1 2K", "1920x1080": "16:9 2K", "3840x2160": "16:9 4K", "8192x8192": "1:1 8K",
		// Google's own rounded sizes, as an earlier answer reports them.
		"1376x768": "16:9 1K", "895x1120": "4:5 1K", "6122x2624": "21:9 4K", "352x2816": "1:8 1K",
	} {
		ratio, tier, err := googleSize(size)
		if err != nil || ratio+" "+tier != want {
			t.Errorf("%s: %s %s %v, want %s", size, ratio, tier, err, want)
		}
	}
	for _, bad := range []string{"", "big", "1024", "0x0", "-1x-1", "1024x1024x2", "1000x700"} {
		if _, _, err := googleSize(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}

func TestGoogleErrors(t *testing.T) {
	// As the Interactions API really answers a bad key: a 400, in a list.
	badKey := `[{"error":{"code":400,"message":"API key not valid. Please pass a valid API key.","status":"INVALID_ARGUMENT","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"API_KEY_INVALID"}]}}]`
	for _, c := range []struct {
		name         string
		status       int
		answer       string
		want         int
		wantsMessage string
	}{
		{"bad key", 400, badKey, 401, "API key not valid"},
		{"blocked project", 403, `{"error":{"message":"Your project has been denied access."}}`, 401, "denied access"},
		{"bad request", 400, `{"error":{"message":"Unsupported image size."}}`, 400, "Unsupported image size"},
		{"out of quota", 429, `{"error":{"message":"You exceeded your current quota."}}`, 429, "exceeded your current quota"},
		{"no message", 503, `oops`, 503, "Google answered 503"},
		{"declined", 200, `{"status":"completed","steps":[{"type":"model_output","content":[{"type":"text","text":"I can't draw that."}]}]}`, 400, "I can't draw that"},
	} {
		startGoogle(t, c.status, c.answer)
		status, out := call(t, false, map[string]any{"model": "gemini-nano-banana-3", "prompt": "a fox"})
		if status != c.want || !strings.Contains(message(out), c.wantsMessage) {
			t.Errorf("%s: %d %q", c.name, status, message(out))
		}
	}
}

func TestModelsListsOnlyImageModels(t *testing.T) {
	startGoogle(t, 200, `{"models":[
	  {"name":"models/gemini-4-carbon","displayName":"Gemini 4 Carbon"},
	  {"name":"models/gemini-nano-banana-3","displayName":"Nano Banana 3","inputTokenLimit":131072,"outputTokenLimit":65536},
	  {"name":"models/gemini-9-flash-image","displayName":"Nano Banana 9"}]}`)
	models := NewExecutor().ModelsFor(context.Background(), domain.Credential{ID: "g"})
	if len(models) != 2 || models[0].ID != "gemini-nano-banana-3" || models[1].ID != "gemini-9-flash-image" {
		t.Fatalf("%+v", models)
	}
	if m := models[0]; m.ContextLength != 131072 || m.Cost == nil || *m.Cost.OutputImage != 30 || m.OutputModalities[0] != "image" {
		t.Fatalf("%+v", m)
	}
	if models[1].Cost != nil {
		t.Fatal("a model Mainspring has no price for shouldn't show one")
	}
}
