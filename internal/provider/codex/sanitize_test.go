package codex

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/kacperkwapisz/mainspring/internal/translate"
)

func TestSanitizeCodexBody(t *testing.T) {
	out := SanitizeBody(map[string]any{"instructions": nil, "input": []any{}}, nil)
	if out["instructions"] != "" {
		t.Fatalf("%v", out["instructions"])
	}
	if out["store"] != false {
		t.Fatalf("store %v", out["store"])
	}
	if out["stream"] != true {
		t.Fatalf("stream %v", out["stream"])
	}
	out = SanitizeBody(map[string]any{"max_output_tokens": 16.0, "max_tokens": 16.0, "temperature": 0.2, "top_p": 0.9}, nil)
	for _, key := range []string{"max_tokens", "top_p"} {
		if _, ok := out[key]; ok {
			t.Fatal(key)
		}
	}
	if out["max_output_tokens"] != 16.0 {
		t.Fatalf("max_output_tokens %v", out["max_output_tokens"])
	}
	if _, ok := out["temperature"]; ok {
		t.Fatal("temperature")
	}
	inc, _ := out["include"].([]any)
	if len(inc) != 1 || inc[0] != "reasoning.encrypted_content" {
		t.Fatalf("include %v", out["include"])
	}
	out = SanitizeBody(map[string]any{"parallel_tool_calls": true}, nil)
	if _, ok := out["parallel_tool_calls"]; ok {
		t.Fatal("expected drop")
	}
	long := "msg_" + strings.Repeat("a", 80)
	out = SanitizeBody(map[string]any{"input": []any{map[string]any{"type": "message", "id": long, "role": "user", "content": "hi"}}}, nil)
	id := out["input"].([]any)[0].(map[string]any)["id"].(string)
	if len([]rune(id)) > 64 || !strings.HasPrefix(id, "msg_") {
		t.Fatalf("%s", id)
	}
}

func TestCodexUpstreamHeaders(t *testing.T) {
	h := UpstreamHeaders("tok", "acct", map[string]string{"user-agent": "Cursor/1.0", "originator": "", "session-id": "sess"}, false, "cache-1")
	if h["Originator"] != Originator || h["User-Agent"] != UserAgent || h["ChatGPT-Account-Id"] != "acct" || h["Session-Id"] != "sess" {
		t.Fatalf("%+v", h)
	}
	if h["X-Client-Request-Id"] != "sess" {
		t.Fatalf("request id %+v", h)
	}
	stream := UpstreamHeaders("tok", "acct", nil, true, "")
	if stream["OpenAI-Beta"] != "responses=experimental" || stream["Accept"] != "text/event-stream" || stream["Session-Id"] == "" {
		t.Fatalf("%+v", stream)
	}
}

func TestForwardsCodexExcludeHeaders(t *testing.T) {
	h := UpstreamHeaders("tok", "acct", map[string]string{
		"x-codex-exclude":               "tools,usage.attribution",
		"X-Codex-Exclude-Stream-Fields": "delta.sequence_number,reasoning.added.encrypted_content",
	}, true, "")
	if h["X-Codex-Exclude"] != "tools,usage.attribution" || h["X-Codex-Exclude-Stream-Fields"] != "delta.sequence_number,reasoning.added.encrypted_content" {
		t.Fatalf("%v", h)
	}
	none := UpstreamHeaders("tok", "acct", nil, true, "")
	if _, ok := none["X-Codex-Exclude"]; ok {
		t.Fatalf("must not invent exclusions: %v", none)
	}
}

func TestForwardsCodexInstallationID(t *testing.T) {
	// Codex 0.177 sends its installation id as a header on Responses requests
	// (it was only in client_metadata before), so a real client's must reach Codex.
	h := UpstreamHeaders("tok", "acct", map[string]string{"x-codex-installation-id": "b1f0c7"}, true, "")
	if h["X-Codex-Installation-Id"] != "b1f0c7" {
		t.Fatalf("%v", h)
	}
	if _, ok := UpstreamHeaders("tok", "acct", nil, true, "")["X-Codex-Installation-Id"]; ok {
		t.Fatal("must not invent an installation id")
	}
}

func TestStringInputBecomesAUserMessage(t *testing.T) {
	out := SanitizeBody(map[string]any{"model": "gpt-6.3-astra", "input": "Reply with ok"}, nil)
	items := translate.AsArr(out["input"])
	msg := translate.AsMap(items[0])
	part := translate.AsMap(translate.AsArr(msg["content"])[0])
	if len(items) != 1 || msg["role"] != "user" || part["type"] != "input_text" || part["text"] != "Reply with ok" {
		t.Fatalf("%v", out["input"])
	}
	list := []any{map[string]any{"type": "message", "role": "user", "content": "hi"}}
	if got := SanitizeBody(map[string]any{"input": list}, nil)["input"]; len(translate.AsArr(got)) != 1 || translate.AsMap(translate.AsArr(got)[0])["content"] != "hi" {
		t.Fatalf("a list must pass as sent: %v", got)
	}
}

func TestSanitizeCompactBody(t *testing.T) {
	out := SanitizeCompactBody(map[string]any{"instructions": nil}, nil)
	if out["stream"] != false || out["store"] != false {
		t.Fatalf("%+v", out)
	}
}

func TestCollectCodexResponse(t *testing.T) {
	ch := make(chan any, 2)
	ch <- map[string]any{"type": "response.created", "response": map[string]any{"id": "resp_1"}}
	ch <- map[string]any{"type": "response.completed", "response": map[string]any{"id": "resp_1", "status": "completed", "output": []any{}}}
	close(ch)
	out := translate.AsMap(collectCodexResponse(ch))
	if translate.AsStr(out["id"]) != "resp_1" || translate.AsStr(out["status"]) != "completed" {
		t.Fatalf("%+v", out)
	}
}

func TestChatgptAccountIDFromAccessJWT(t *testing.T) {
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"https://api.openai.com/auth":{"chatgpt_account_id":"acct-from-access"}}`))
	token := "aaa." + payload + ".sig"
	if got := chatgptAccountID(token, ""); got != "acct-from-access" {
		t.Fatalf("%s", got)
	}
}

func TestRealCodexKeepsItsUserAgent(t *testing.T) {
	h := UpstreamHeaders("tok", "acct", map[string]string{"User-Agent": "codex_cli_rs/0.174.0 (Mac OS 26.5.2; arm64)", "originator": "codex_cli_rs"}, true, "")
	if h["User-Agent"] != "codex_cli_rs/0.174.0 (Mac OS 26.5.2; arm64)" || h["Originator"] != "codex_cli_rs" {
		t.Fatalf("%v", h)
	}
	if other := UpstreamHeaders("tok", "acct", map[string]string{"User-Agent": "curl/8"}, true, ""); other["User-Agent"] != UserAgent {
		t.Fatalf("non-Codex client must get the Codex UA: %v", other["User-Agent"])
	}
}

func TestCollectGathersItemsCodexLeavesOutOfCompleted(t *testing.T) {
	ch := make(chan any, 8)
	ch <- map[string]any{"type": "response.output_item.done", "output_index": 1.0, "item": map[string]any{"type": "message", "id": "m"}}
	ch <- map[string]any{"type": "response.output_item.done", "output_index": 0.0, "item": map[string]any{"type": "web_search_call", "id": "w"}}
	ch <- map[string]any{"type": "response.completed", "response": map[string]any{"status": "completed", "output": []any{}}}
	close(ch)
	out := translate.AsArr(translate.AsMap(collectCodexResponse(ch))["output"])
	if len(out) != 2 || translate.AsMap(out[0])["id"] != "w" || translate.AsMap(out[1])["id"] != "m" {
		t.Fatalf("output %v", out)
	}
}
