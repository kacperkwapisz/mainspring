package claude

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/kacperkwapisz/mainspring/internal/translate"
)

func TestUnconfirmedCallersGetCLIBetas(t *testing.T) {
	prepared := PrepareUpstream(
		map[string]any{
			"model":    "claude-opus-4-7",
			"messages": []any{map[string]any{"role": "user", "content": "hi"}},
			"tools":    []any{map[string]any{"name": "lookup", "input_schema": map[string]any{"type": "object"}}},
		},
		"sk-ant-oat-test", "cred-1", "",
		map[string]string{"user-agent": "Cursor/1.0"},
		false, false, "key-1",
	)
	if prepared.Headers["User-Agent"] != ua {
		t.Fatalf("ua %s", prepared.Headers["User-Agent"])
	}
	beta := prepared.Headers["anthropic-beta"]
	for _, want := range []string{"claude-code-20250219", "oauth-2025-04-20", "advanced-tool-use-2025-11-20"} {
		if !strings.Contains(beta, want) {
			t.Fatalf("missing %s in %s", want, beta)
		}
	}
	body := translate.AsMap(prepared.Body)
	system := translate.AsArr(body["system"])
	if !strings.HasPrefix(translate.AsStr(translate.AsMap(system[0])["text"]), "x-anthropic-billing-header:") {
		t.Fatalf("%v", system[0])
	}
	if !strings.Contains(translate.AsStr(translate.AsMap(system[0])["text"]), "cch=") {
		t.Fatal("cch")
	}
	if translate.AsStr(translate.AsMap(system[1])["text"]) != cliIdentity {
		t.Fatalf("%v", system[1])
	}
}

func TestOmitsRedactWhenThinkingDisplay(t *testing.T) {
	prepared := PrepareUpstream(
		map[string]any{
			"model":    "claude-opus-4-7",
			"messages": []any{map[string]any{"role": "user", "content": "hi"}},
			"thinking": map[string]any{"type": "enabled", "display": "summarized"},
		},
		"sk-ant-oat-test", "cred-1", "", map[string]string{}, false, false, "key-1",
	)
	if strings.Contains(prepared.Headers["anthropic-beta"], "redact-thinking-2026-02-12") {
		t.Fatal(prepared.Headers["anthropic-beta"])
	}
}

// Sampling, thinking and a forced tool_choice reach Claude as the client sent
// them, recognised as Claude Code or not; Claude answers for what it refuses.
func TestSamplingAndThinkingGoThroughAsSent(t *testing.T) {
	native := map[string]string{
		"User-Agent": "claude-cli/2.1.322 (external, cli)", "x-app": "cli",
		"anthropic-beta": "claude-code-20250219,oauth-2025-04-20",
	}
	for name, inbound := range map[string]map[string]string{"native": native, "cloaked": {"User-Agent": "curl/8"}} {
		body := map[string]any{
			"model":         "claude-opus-5",
			"metadata":      map[string]any{"user_id": "{\"session_id\":\"s\"}"},
			"messages":      []any{map[string]any{"role": "user", "content": "hi"}},
			"thinking":      map[string]any{"type": "enabled", "budget_tokens": 1024.0},
			"output_config": map[string]any{"effort": "high"},
			"tool_choice":   map[string]any{"type": "tool", "name": "t"},
			"tools":         []any{map[string]any{"name": "t", "input_schema": map[string]any{"type": "object"}}},
			"temperature":   0.2,
			"top_p":         0.5,
			"top_k":         5.0,
		}
		got := translate.AsMap(PrepareUpstream(body, "tok", "cred", "", inbound, false, false, "k").Body)
		for _, f := range []string{"temperature", "top_p", "top_k"} {
			if got[f] != body[f] {
				t.Errorf("%s: %s = %v, want %v", name, f, got[f], body[f])
			}
		}
		if translate.AsMap(got["thinking"])["type"] != "enabled" {
			t.Errorf("%s: thinking %v", name, got["thinking"])
		}
		if translate.AsMap(got["output_config"])["effort"] != "high" {
			t.Errorf("%s: output_config %v", name, got["output_config"])
		}
		if translate.AsMap(got["tool_choice"])["type"] != "tool" {
			t.Errorf("%s: tool_choice %v", name, got["tool_choice"])
		}
	}
}

func TestNativeClaudeCodeKeepsItsSDKFingerprint(t *testing.T) {
	inbound := map[string]string{
		"User-Agent": "claude-cli/2.1.322 (external, cli)", "x-app": "cli",
		"anthropic-beta":              "claude-code-20250219,oauth-2025-04-20",
		"X-Stainless-Package-Version": "0.128.0", "X-Stainless-Runtime-Version": "v26.12.1",
	}
	body := map[string]any{"model": "claude-opus-5", "metadata": map[string]any{"user_id": "{\"session_id\":\"s\"}"},
		"messages": []any{map[string]any{"role": "user", "content": "hi"}}}
	p := PrepareUpstream(body, "tok", "cred", "", inbound, false, false, "k")
	if p.Headers["User-Agent"] != "claude-cli/2.1.322 (external, cli)" || p.Headers["X-Stainless-Package-Version"] != "0.128.0" || p.Headers["X-Stainless-Runtime-Version"] != "v26.12.1" {
		t.Fatalf("native fingerprint not kept: %v", p.Headers)
	}
	if p.Headers["anthropic-beta"] != "claude-code-20250219,oauth-2025-04-20" {
		t.Fatalf("native betas changed: %s", p.Headers["anthropic-beta"])
	}
}

// Claude Code 2.1.337 sends role "system" messages without a beta (the
// mid-conversation-system beta is generally available), so the disguise adds
// none; a client that asks for it keeps it.
func TestCloakedSystemPromptAddsNoMidSystemBeta(t *testing.T) {
	body := map[string]any{"model": "claude-sonnet-5", "system": "Answer in French.",
		"messages": []any{map[string]any{"role": "user", "content": "hi"}}}
	p := PrepareUpstream(body, "tok", "cred", "", map[string]string{"User-Agent": "curl/8"}, false, false, "k")
	if !hasRoleSystem(p.Body.(map[string]any)) {
		t.Fatal("the disguise should move the system prompt into a role system message")
	}
	if strings.Contains(p.Headers["anthropic-beta"], "mid-conversation-system-2026-04-07") {
		t.Fatalf("beta added: %s", p.Headers["anthropic-beta"])
	}
	asked := PrepareUpstream(body, "tok", "cred", "", map[string]string{"User-Agent": "curl/8", "anthropic-beta": "mid-conversation-system-2026-04-07"}, false, false, "k")
	if !strings.Contains(asked.Headers["anthropic-beta"], "mid-conversation-system-2026-04-07") {
		t.Fatalf("asked beta dropped: %s", asked.Headers["anthropic-beta"])
	}
}

func TestModelsThatRefuseMidSystemKeepTheSystemField(t *testing.T) {
	refusal := map[string]any{"error": map[string]any{"message": "role 'system' is not supported on this model"}}
	if !RefusesMidSystem(refusal) {
		t.Fatal("refusal not recognised")
	}
	noMidSystem.Store("claude-old-1", true)
	defer noMidSystem.Delete("claude-old-1")
	body := map[string]any{"model": "claude-old-1", "system": "Answer in French.",
		"messages": []any{map[string]any{"role": "user", "content": "hi"}}}
	p := PrepareUpstream(body, "tok", "cred", "", map[string]string{"User-Agent": "curl/8"}, false, false, "k")
	got := p.Body.(map[string]any)
	if hasRoleSystem(got) {
		t.Fatal("must not send role system messages to this model")
	}
	sys := translate.AsArr(got["system"])
	if translate.AsStr(translate.AsMap(sys[len(sys)-1])["text"]) != "Answer in French." {
		t.Fatalf("system prompt lost: %v", sys)
	}
}

func hasRoleSystem(body map[string]any) bool {
	for _, m := range translate.AsArr(body["messages"]) {
		if translate.AsStr(translate.AsMap(m)["role"]) == "system" {
			return true
		}
	}
	return false
}

// claudeCodeHeaders is what Claude Code 2.1.337 sends with a Mainspring key
// as ANTHROPIC_AUTH_TOKEN, as captured, with ua and xApp swapped in.
func claudeCodeHeaders(ua, xApp string) map[string]string {
	return map[string]string{
		"Accept": "application/json", "Authorization": "Bearer sk-ms-local", "Content-Type": "application/json",
		"User-Agent": ua, "X-Claude-Code-Session-Id": "9bc85ae3-d536-48a4-b81b-1ca682baaeb2",
		"X-Stainless-Arch": "arm64", "X-Stainless-Lang": "js", "X-Stainless-OS": "MacOS",
		"X-Stainless-Package-Version": "0.128.0", "X-Stainless-Retry-Count": "1", "X-Stainless-Runtime": "node",
		"X-Stainless-Runtime-Version": "v26.12.1", "X-Stainless-Timeout": "600",
		"anthropic-beta": "claude-code-20250219,oauth-2025-04-20,interleaved-thinking-2025-05-14,context-management-2025-06-27,per-turn-control-2026-07-01,mid-conversation-tool-changes-2026-07-01,thinking-token-count-2026-05-13,advanced-tool-use-2025-11-20,effort-2025-11-24,extended-cache-ttl-2025-04-11",
		"anthropic-dangerous-direct-browser-access": "true", "anthropic-version": "2023-06-01", "x-app": xApp,
		"x-claude-code-request-class": "main", "x-claude-1p-request-class": "main",
		"x-claude-code-prompt-id": "5bf95c1e-92d8-45b8-b2f7-52b89db0b1d6", "x-claude-code-sandy-plover": "[]",
		"x-client-request-id": "0719eecb-f5ae-417f-8580-23ae76f144bf", "Connection": "keep-alive",
		"Accept-Encoding": "gzip, deflate, br, zstd",
	}
}

func claudeCodeBody() map[string]any {
	return map[string]any{
		"model": "claude-sonnet-5-5",
		"messages": []any{
			map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "text", "text": "<system-reminder>\nAttribution for git commits\n</system-reminder>\n"},
				map[string]any{"type": "text", "text": "hello there friend, how are you"},
			}},
			map[string]any{"role": "system", "content": []any{map[string]any{"type": "text", "text": "# Environment\n\nToday's date is 2026-12-06.", "cache_control": map[string]any{"type": "ephemeral", "ttl": "1h"}}}, "output_config": map[string]any{"effort": "medium"}},
		},
		"system": []any{
			map[string]any{"type": "text", "text": "x-anthropic-billing-header: cc_version=2.1.337.355; cc_entrypoint=cli; cch=00000;"},
			map[string]any{"type": "text", "text": cliIdentity},
		},
		"tools":              []any{map[string]any{"name": "Bash", "input_schema": map[string]any{"type": "object"}}},
		"metadata":           map[string]any{"user_id": `{"device_id":"ae6a3ddf65b7bf440e5f0e568337091edc8e20a03f257b4956f52702dcb1bedb","account_uuid":"","session_id":"9bc85ae3-d536-48a4-b81b-1ca682baaeb2"}`},
		"max_tokens":         128000.0,
		"thinking":           map[string]any{"type": "adaptive", "display": "omitted"},
		"context_management": map[string]any{"edits": []any{map[string]any{"type": "clear_thinking_20251015", "keep": "all"}}},
		"output_config":      map[string]any{"effort": "medium"},
		"stream":             true,
	}
}

var acceptedClaudeCodeShapes = map[string]map[string]string{
	"cli":                    claudeCodeHeaders("claude-cli/2.1.337 (external, cli)", "cli"),
	"background session":     claudeCodeHeaders("claude-cli/2.1.337 (external, cli)", "cli-bg"),
	"cron workload":          claudeCodeHeaders("claude-cli/2.1.337 (external, cli, workload/cron)", "cli-bg"),
	"print mode":             claudeCodeHeaders("claude-cli/2.1.337 (external, sdk-cli)", "cli"),
	"agent sdk":              claudeCodeHeaders("claude-cli/2.1.337 (external, sdk-ts, agent-sdk/0.3.12, client-app/my-app)", "cli"),
	"python sdk":             claudeCodeHeaders("claude-cli/2.1.337 (external, sdk-py, agent-sdk/0.3.12)", "cli"),
	"vs code":                claudeCodeHeaders("claude-cli/2.1.337 (external, claude-vscode)", "cli"),
	"desktop":                claudeCodeHeaders("claude-cli/2.1.337 (external, claude-desktop)", "cli"),
	"github action":          claudeCodeHeaders("claude-cli/2.1.337 (external, claude-code-github-action)", "cli"),
	"remote":                 claudeCodeHeaders("claude-cli/2.1.337 (external, remote_mobile)", "cli"),
	"local projects":         claudeCodeHeaders("claude-cli/2.1.337 (external, local_projects)", "cli"),
	"host-named desktop":     claudeCodeHeaders("claude-cli/2.1.337 (external, claude-desktop-3p-acme)", "cli"),
	"older patch":            claudeCodeHeaders("claude-cli/2.1.322 (external, cli)", "cli"),
	"workload and agent sdk": claudeCodeHeaders("claude-cli/2.1.337 (external, sdk-cli, agent-sdk/0.3.12, workload/cron)", "cli-bg"),
}

func TestDetectNative(t *testing.T) {
	body := claudeCodeBody()
	for name, inbound := range acceptedClaudeCodeShapes {
		if !detectNative(inbound, body, false) {
			t.Errorf("%s: not recognised: %s / %s", name, inbound["User-Agent"], inbound["x-app"])
		}
	}
	without := func(name string) map[string]string {
		h := claudeCodeHeaders("claude-cli/2.1.337 (external, cli)", "cli")
		delete(h, name)
		return h
	}
	with := func(name, value string) map[string]string {
		h := claudeCodeHeaders("claude-cli/2.1.337 (external, cli)", "cli")
		h[name] = value
		return h
	}
	for name, inbound := range map[string]map[string]string{
		"other x-app":           with("x-app", "pi"),
		"no x-app":              without("x-app"),
		"unknown entrypoint":    with("User-Agent", "claude-cli/2.1.337 (external, pi)"),
		"not claude-cli":        with("User-Agent", "pi/1.5.2 (external, cli)"),
		"no version":            with("User-Agent", "claude-cli/latest (external, cli)"),
		"not external":          with("User-Agent", "claude-cli/2.1.337 (cli)"),
		"field without a value": with("User-Agent", "claude-cli/2.1.337 (external, cli, workload)"),
		"nested parentheses":    with("User-Agent", "claude-cli/2.1.337 (external, cli, x/(y))"),
		"no claude-code beta":   with("anthropic-beta", "oauth-2025-04-20"),
	} {
		if detectNative(inbound, body, false) {
			t.Errorf("%s: recognised as Claude Code: %v", name, inbound)
		}
	}
	noMeta := claudeCodeBody()
	delete(noMeta, "metadata")
	inbound := claudeCodeHeaders("claude-cli/2.1.337 (external, cli)", "cli")
	if detectNative(inbound, noMeta, false) {
		t.Error("a message without metadata.user_id is not Claude Code's")
	}
	if !detectNative(inbound, noMeta, true) {
		t.Error("count_tokens carries no metadata")
	}
}

// A real Claude Code request reaches Claude as it was sent: the same body
// and the same Claude Code headers, with only the account's token swapped in.
func TestRealClaudeCodePassesThroughUnchanged(t *testing.T) {
	for name, inbound := range acceptedClaudeCodeShapes {
		raw, _ := json.Marshal(claudeCodeBody())
		var sent map[string]any
		_ = json.Unmarshal([]byte(SignCch(string(raw), "")), &sent)
		want, _ := json.Marshal(sent)

		p := PrepareUpstream(sent, "sk-ant-oat01-pool", "cred-1", "", inbound, true, false, "key-1")
		got, _ := json.Marshal(p.Body)
		if string(got) != string(want) {
			t.Errorf("%s: body changed\ngot  %s\nwant %s", name, got, want)
		}
		if p.Reverse != nil {
			t.Errorf("%s: tools renamed: %v", name, p.Reverse)
		}
		for k, v := range inbound {
			switch k {
			case "Authorization":
				v = "Bearer sk-ant-oat01-pool"
			case "Content-Type":
				continue
			}
			if out := header(p.Headers, k); out != v {
				t.Errorf("%s: header %s = %q, want %q", name, k, out, v)
			}
		}
	}
}

func TestDisguiseMetadataUserID(t *testing.T) {
	body := map[string]any{"model": "claude-opus-5", "messages": []any{map[string]any{"role": "user", "content": "hi"}},
		"metadata": map[string]any{"user_id": `{"session_id":"s","parent_session_id":"p","device_id":"d"}`}}
	userID := func(cred string) string {
		p := PrepareUpstream(body, "tok", cred, "", map[string]string{"x-claude-code-session-id": "sess"}, false, false, "k")
		return translate.AsStr(translate.AsMap(translate.AsMap(p.Body)["metadata"])["user_id"])
	}
	device := sha256.Sum256([]byte("cred-1:device"))
	want := `{"device_id":"` + hex.EncodeToString(device[:]) + `","account_uuid":"` + uuidFrom("cred-1:account") + `","session_id":"sess","parent_session_id":"p"}`
	if got := userID("cred-1"); got != want {
		t.Fatalf("user_id\ngot  %s\nwant %s", got, want)
	}
	if !regexp.MustCompile(`"device_id":"[0-9a-f]{64}"`).MatchString(want) {
		t.Fatal("device_id is 64 lowercase hex")
	}
	if userID("cred-2") == want {
		t.Fatal("device_id is per credential")
	}
}

func TestSessionFallbackFollowsTheConversation(t *testing.T) {
	session := func(first, last string) string {
		body := map[string]any{"model": "claude-opus-5", "messages": []any{
			map[string]any{"role": "user", "content": first},
			map[string]any{"role": "assistant", "content": "ok"},
			map[string]any{"role": "user", "content": last},
		}}
		p := PrepareUpstream(body, "tok", "cred-1", "", map[string]string{"User-Agent": "curl/8"}, false, false, "k")
		return p.Headers["X-Claude-Code-Session-Id"]
	}
	a := session("plan the migration", "go on")
	if !looksUUID(a) {
		t.Fatalf("session id %q", a)
	}
	if session("plan the migration", "and the tests?") != a {
		t.Fatal("one conversation should keep one session id")
	}
	if session("fix the login bug", "go on") == a {
		t.Fatal("another conversation should get another session id")
	}
	header := PrepareUpstream(map[string]any{"messages": []any{map[string]any{"role": "user", "content": "x"}}}, "tok", "cred-1", "",
		map[string]string{"User-Agent": "curl/8", "X-Claude-Code-Session-Id": "client-session"}, false, false, "k")
	if header.Headers["X-Claude-Code-Session-Id"] != "client-session" {
		t.Fatal("the client's session id comes first")
	}
}

// The fingerprints Claude Code 2.1.337 sent for these first messages.
func TestFingerprintMatchesClaudeCode(t *testing.T) {
	for text, want := range map[string]string{
		"hello there friend, how are youand a second question please": "355",
		"Résumé 🎉 check: tell me a joke please":                       "64c",
	} {
		if got := fingerprint(text, "2.1.337"); got != want {
			t.Errorf("%q: %s, want %s", text, got, want)
		}
	}
	// And the one Claude Code 2.1.346 sent for the same message.
	if got := fingerprint("Résumé 🎉 check: tell me a joke please", "2.1.346"); got != "50a" {
		t.Errorf("2.1.346: %s, want 50a", got)
	}
}

func TestBillingHeaderHashesTheFirstUserMessage(t *testing.T) {
	body := map[string]any{"messages": []any{
		map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "text", "text": dateReminder()},
			map[string]any{"type": "text", "text": "<system-reminder>\nAttribution for git commits\n</system-reminder>\n"},
			map[string]any{"type": "text", "text": "Résumé 🎉 check: tell me a joke please"},
		}},
		map[string]any{"role": "assistant", "content": "ok"},
		map[string]any{"role": "user", "content": "a later message that must not count"},
	}}
	want := "x-anthropic-billing-header: cc_version=2.1.346.50a; cc_entrypoint=cli; cch=00000;"
	if got := billingHeader(body, true); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestRequestClassHeaders(t *testing.T) {
	body := map[string]any{"model": "claude-opus-5", "messages": []any{map[string]any{"role": "user", "content": "hi"}}}
	p := PrepareUpstream(body, "tok", "cred", "", map[string]string{"User-Agent": "curl/8"}, true, false, "k")
	if p.Headers["x-claude-code-request-class"] != "main" || p.Headers["x-claude-1p-request-class"] != "main" {
		t.Fatalf("request class: %v", p.Headers)
	}
	count := PrepareUpstream(body, "tok", "cred", "", map[string]string{"User-Agent": "curl/8"}, false, true, "k")
	if _, ok := count.Headers["x-claude-code-request-class"]; ok {
		t.Fatal("count_tokens is not a main-loop request")
	}
}

// Web search sends a request Mainspring builds in Claude Code's shape; it has
// no user_id of its own and takes the credential's.
func TestOwnClaudeCodeShapedRequestsGetTheCredentialsUserID(t *testing.T) {
	body := nativeBody("claude-haiku-4-5", "search", "q", 1024)
	inbound := map[string]string{"User-Agent": ua, "x-app": "cli", "anthropic-beta": codeBeta}
	p := PrepareUpstream(body, "tok", "cred-1", "", inbound, false, false, "")
	if !hasDeviceID(translate.AsMap(p.Body)) {
		t.Fatalf("user_id %v", translate.AsMap(p.Body)["metadata"])
	}
}

func TestRealClaudeCodeCountTokensPassesThroughUnchanged(t *testing.T) {
	body := claudeCodeBody()
	delete(body, "metadata")
	delete(body, "stream")
	inbound := claudeCodeHeaders("claude-cli/2.1.337 (external, cli)", "cli")
	raw, _ := json.Marshal(body)
	var sent map[string]any
	_ = json.Unmarshal([]byte(SignCch(string(raw), "")), &sent)
	want, _ := json.Marshal(sent)
	got, _ := json.Marshal(PrepareUpstream(sent, "tok", "cred-1", "", inbound, false, true, "k").Body)
	if string(got) != string(want) {
		t.Fatalf("body changed\ngot  %s\nwant %s", got, want)
	}
}
