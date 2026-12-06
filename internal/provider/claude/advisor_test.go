package claude

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/provider"
	"github.com/kacperkwapisz/mainspring/internal/translate"
)

// The refusal Claude sends for advisor results another account produced
// (CLIProxyAPI #7638).
var advisorRefusal = map[string]any{"type": "error", "error": map[string]any{
	"type": "invalid_request_error", "message": "Advisor tool result content could not be processed.",
}}

func advisorHistory() map[string]any {
	return map[string]any{"model": "claude-sonnet-5", "max_tokens": 10,
		"tools": []any{map[string]any{"type": "advisor_20260301", "name": "advisor", "model": "claude-opus-5"}},
		"messages": []any{
			map[string]any{"role": "user", "content": "plan it"},
			map[string]any{"role": "assistant", "content": []any{
				map[string]any{"type": "server_tool_use", "id": "srvtoolu_adv", "name": "advisor", "input": map[string]any{}},
				map[string]any{"type": "advisor_tool_result", "tool_use_id": "srvtoolu_adv", "content": map[string]any{"type": "advisor_redacted_result", "encrypted_content": "enc"}},
				map[string]any{"type": "server_tool_use", "id": "srvtoolu_ws", "name": "web_search", "input": map[string]any{"query": "go"}},
				map[string]any{"type": "text", "text": "here is the plan"},
			}},
			map[string]any{"role": "user", "content": "go on"},
			map[string]any{"role": "assistant", "content": []any{
				map[string]any{"type": "server_tool_use", "id": "srvtoolu_adv2", "name": "advisor", "input": map[string]any{}},
				map[string]any{"type": "advisor_tool_result", "tool_use_id": "srvtoolu_adv2", "content": map[string]any{"type": "advisor_result", "text": "ok"}},
			}},
			map[string]any{"role": "user", "content": "and?"},
		}}
}

// sentBodies answers each request to Claude with the next of replies and
// records the bodies it was sent.
func sentBodies(t *testing.T, replies ...*http.Response) *[]map[string]any {
	t.Helper()
	var sent []map[string]any
	restore := provider.SetJSONClientForTests(&http.Client{Transport: roundTrip(func(r *http.Request) *http.Response {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		sent = append(sent, body)
		if len(sent) > len(replies) {
			t.Fatalf("request %d, expected %d", len(sent), len(replies))
		}
		return replies[len(sent)-1]
	})})
	t.Cleanup(restore)
	return &sent
}

func runExecute(t *testing.T, body map[string]any, inbound map[string]string) provider.ExecuteResult {
	t.Helper()
	res, err := Executor{}.Execute(context.Background(), domain.Credential{ID: "cred-b", Provider: domain.ProviderClaude,
		Tokens: domain.CredentialTokens{AccessToken: "oat"}}, body, provider.ExecuteOptions{InboundHeaders: inbound, CallerKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func blockTypes(body map[string]any) []string {
	var out []string
	for _, m := range translate.AsArr(body["messages"]) {
		for _, c := range translate.AsArr(translate.AsMap(m)["content"]) {
			b := translate.AsMap(c)
			out = append(out, translate.AsStr(b["type"])+":"+translate.AsStr(b["name"]))
		}
	}
	return out
}

func TestAdvisorRefusalRetriesOnceWithoutAdvisorBlocks(t *testing.T) {
	body := advisorHistory()
	before := translate.CloneJSON(body)
	ok := map[string]any{"type": "message", "role": "assistant", "content": []any{map[string]any{"type": "text", "text": "done"}}}
	sent := sentBodies(t, jsonResp(400, advisorRefusal), jsonResp(200, ok))
	res := runExecute(t, body, curl)
	if !res.OK || len(*sent) != 2 {
		t.Fatalf("ok %v after %d requests: %v", res.OK, len(*sent), res.Body)
	}
	if got := blockTypes((*sent)[0]); !containsStr(got, "advisor_tool_result:") {
		t.Fatalf("the first request was changed: %v", got)
	}
	retry := (*sent)[1]
	for _, typ := range blockTypes(retry) {
		if typ == "advisor_tool_result:" || typ == "server_tool_use:advisor" {
			t.Fatalf("retry kept %s: %v", typ, blockTypes(retry))
		}
	}
	// Everything else stays: the other server tool, the text, the advisor
	// tool itself, and each user turn. The turn that held only advisor blocks goes.
	if got := blockTypes(retry); !containsStr(got, "server_tool_use:web_search") || !containsStr(got, "text:") {
		t.Fatalf("retry lost other blocks: %v", got)
	}
	if n := len(translate.AsArr((*sent)[0]["messages"])) - len(translate.AsArr(retry["messages"])); n != 1 {
		t.Fatalf("retry dropped %d messages", n)
	}
	if translate.AsStr(translate.AsMap(translate.AsArr(retry["tools"])[0])["type"]) != "advisor_20260301" {
		t.Fatalf("retry changed tools: %v", retry["tools"])
	}
	if raw, _ := json.Marshal(body); string(raw) != mustJSON(before) {
		t.Fatal("changed the caller's body")
	}
}

// The stripped body has no advisor blocks, so a second refusal is returned.
func TestAdvisorRefusalRetriesOnlyOnce(t *testing.T) {
	sent := sentBodies(t, jsonResp(400, advisorRefusal), jsonResp(400, advisorRefusal))
	res := runExecute(t, advisorHistory(), curl)
	if res.OK || res.Status != 400 || len(*sent) != 2 || !refusesAdvisorResults(res.Body) {
		t.Fatalf("status %d after %d requests: %v", res.Status, len(*sent), res.Body)
	}
}

func TestOtherBadRequestIsReturnedAsIs(t *testing.T) {
	other := map[string]any{"type": "error", "error": map[string]any{"type": "invalid_request_error", "message": "messages.1.content.0: unexpected tool_use_id"}}
	sent := sentBodies(t, jsonResp(400, other))
	res := runExecute(t, advisorHistory(), curl)
	if res.OK || res.Status != 400 || len(*sent) != 1 || res.Message != "messages.1.content.0: unexpected tool_use_id" {
		t.Fatalf("status %d after %d requests: %q", res.Status, len(*sent), res.Message)
	}
}

func TestRequestWithoutAdvisorBlocksIsNeverChanged(t *testing.T) {
	body := map[string]any{"model": "claude-sonnet-5", "max_tokens": 10,
		"messages": []any{
			map[string]any{"role": "user", "content": "hi"},
			map[string]any{"role": "assistant", "content": []any{
				map[string]any{"type": "server_tool_use", "id": "srvtoolu_ws", "name": "web_search", "input": map[string]any{}},
				map[string]any{"type": "text", "text": "x"},
			}},
			map[string]any{"role": "user", "content": "more"},
		}}
	if _, found := withoutAdvisorBlocks(body); found {
		t.Fatal("found advisor blocks")
	}
	sent := sentBodies(t, jsonResp(400, advisorRefusal))
	res := runExecute(t, body, curl)
	if res.Status != 400 || len(*sent) != 1 {
		t.Fatalf("status %d after %d requests", res.Status, len(*sent))
	}
}

// Claude Code strips advisor blocks itself on this refusal, so its requests
// pass through as sent.
func TestNativeAdvisorRefusalIsReturnedToClaudeCode(t *testing.T) {
	native := map[string]string{
		"User-Agent": "claude-cli/2.1.322 (external, cli)", "x-app": "cli",
		"anthropic-beta": "claude-code-20250219,oauth-2025-04-20,advisor-tool-2026-03-01",
	}
	body := advisorHistory()
	body["metadata"] = map[string]any{"user_id": "{\"session_id\":\"s\"}"}
	sent := sentBodies(t, jsonResp(400, advisorRefusal))
	res := runExecute(t, body, native)
	if res.Status != 400 || len(*sent) != 1 {
		t.Fatalf("status %d after %d requests", res.Status, len(*sent))
	}
}

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func mustJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}
