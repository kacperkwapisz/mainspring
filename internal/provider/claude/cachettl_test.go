package claude

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/kacperkwapisz/mainspring/internal/translate"
)

func eph() map[string]any { return map[string]any{"type": "ephemeral"} }

func TestSetCacheTTLGivesEveryBreakpointAnHour(t *testing.T) {
	body := map[string]any{
		"tools":  []any{map[string]any{"name": "t", "cache_control": eph()}},
		"system": []any{map[string]any{"type": "text", "text": "s", "cache_control": eph()}},
		"messages": []any{map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "text", "text": "a"},
			map[string]any{"type": "text", "text": "b", "cache_control": eph()},
		}}},
	}
	setCacheTTL(body, "1h")
	for _, cc := range []any{
		translate.AsMap(translate.AsArr(body["tools"])[0])["cache_control"],
		translate.AsMap(translate.AsArr(body["system"])[0])["cache_control"],
		translate.AsMap(translate.AsArr(translate.AsMap(translate.AsArr(body["messages"])[0])["content"])[1])["cache_control"],
	} {
		if translate.AsMap(cc)["ttl"] != "1h" {
			t.Fatalf("%v", cc)
		}
	}
	if _, has := translate.AsMap(translate.AsArr(translate.AsMap(translate.AsArr(body["messages"])[0])["content"])[0])["cache_control"]; has {
		t.Fatal("a block without a breakpoint gained one")
	}
}

// A client that names a TTL anywhere chose its caching; mixing would also be
// refused, since a one-hour breakpoint can't follow a five-minute one.
func TestSetCacheTTLLeavesAClientsOwnChoice(t *testing.T) {
	body := map[string]any{
		"system":   []any{map[string]any{"type": "text", "text": "s", "cache_control": map[string]any{"type": "ephemeral", "ttl": "5m"}}},
		"messages": []any{map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "b", "cache_control": eph()}}}},
	}
	setCacheTTL(body, "1h")
	if _, has := translate.AsMap(translate.AsMap(translate.AsArr(translate.AsMap(translate.AsArr(body["messages"])[0])["content"])[0])["cache_control"])["ttl"]; has {
		t.Fatal("changed a body whose client named a TTL")
	}
}

// The hour is part of the signed body Claude receives.
func TestPrepareUpstreamSendsTheHour(t *testing.T) {
	body := map[string]any{"model": "claude-sonnet-5", "max_tokens": 10,
		"system":   []any{map[string]any{"type": "text", "text": "s", "cache_control": eph()}},
		"messages": []any{map[string]any{"role": "user", "content": "hi"}}}
	p := prepareUpstream(body, "tok", "cred", "", map[string]string{"User-Agent": "curl/8"}, false, false, "k", "1h")
	found := false
	for _, s := range translate.AsArr(translate.AsMap(p.Body)["system"]) {
		if translate.AsMap(translate.AsMap(s)["cache_control"])["ttl"] == "1h" {
			found = true
		}
	}
	if !found {
		t.Fatalf("%v", p.Body)
	}
	if !strings.Contains(p.Headers["anthropic-beta"]+p.Headers["Anthropic-Beta"], "extended-cache-ttl") {
		t.Fatalf("beta header %v", p.Headers)
	}
	if q := PrepareUpstream(body, "tok", "cred", "", map[string]string{"User-Agent": "curl/8"}, false, false, "k"); strings.Contains(fmt.Sprint(q.Body), "ttl:1h") {
		t.Fatal("without a TTL the body must stay as it was")
	}
}

func countBreakpoints(v any) int {
	n := 0
	switch t := v.(type) {
	case map[string]any:
		if _, ok := t["cache_control"]; ok {
			n++
		}
		for _, x := range t {
			n += countBreakpoints(x)
		}
	case []any:
		for _, x := range t {
			n += countBreakpoints(x)
		}
	}
	return n
}

// A Claude Code request that isn't recognised as Claude Code (no claude-code
// beta) already carries four breakpoints; reshaping must not push it past
// Claude's limit of four.
func TestReshapedRequestStaysWithinFourBreakpoints(t *testing.T) {
	body := map[string]any{"model": "claude-sonnet-5", "max_tokens": 10,
		"system": []any{
			map[string]any{"type": "text", "text": "a"},
			map[string]any{"type": "text", "text": "b", "cache_control": eph()},
			map[string]any{"type": "text", "text": "c", "cache_control": eph()},
		},
		"messages": []any{
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "1"}}},
			map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": "2", "cache_control": eph()}}},
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "3", "cache_control": eph()}}},
		}}
	for _, h := range []map[string]string{
		{"User-Agent": "claude-cli/2.1.322 (external, cli)", "x-app": "cli", "anthropic-beta": "oauth-2025-04-20"},
		{"User-Agent": "curl/8"},
	} {
		for _, ttl := range []string{"", "1h"} {
			p := prepareUpstream(translate.CloneJSON(body), "tok", "cred", "", h, false, false, "k", ttl)
			if n := countBreakpoints(p.Body); n > maxBreakpoints {
				t.Fatalf("%v ttl %q: %d breakpoints", h, ttl, n)
			}
			// The newest message keeps its breakpoint: it caches the whole conversation.
			msgs := translate.AsArr(translate.AsMap(p.Body)["messages"])
			last := translate.AsArr(translate.AsMap(msgs[len(msgs)-1])["content"])
			if _, ok := translate.AsMap(last[len(last)-1])["cache_control"]; !ok {
				t.Fatalf("%v: lost the last message's breakpoint", h)
			}
		}
	}
}

func breakpointTexts(body any) []string {
	var out []string
	eachBlock(translate.AsMap(body), func(b map[string]any) {
		if _, ok := b["cache_control"]; ok {
			out = append(out, translate.AsStr(b["text"])+translate.AsStr(b["name"]))
		}
	})
	return out
}

// Claude Code recognised as such is forwarded with its breakpoints as sent,
// even past four: Claude answers for that.
func TestNativeBreakpointsAreNeverCapped(t *testing.T) {
	native := map[string]string{
		"User-Agent": "claude-cli/2.1.322 (external, cli)", "x-app": "cli",
		"anthropic-beta": "claude-code-20250219,oauth-2025-04-20",
	}
	body := map[string]any{"model": "claude-sonnet-5", "max_tokens": 10,
		"metadata": map[string]any{"user_id": "{\"session_id\":\"s\"}"},
		"tools":    []any{map[string]any{"name": "t", "input_schema": map[string]any{"type": "object"}, "cache_control": eph()}},
		"system": []any{
			map[string]any{"type": "text", "text": "x-anthropic-billing-header: cc_version=2.1.322.abc; cc_entrypoint=cli; cch=00000;"},
			map[string]any{"type": "text", "text": "s", "cache_control": eph()},
		},
		"messages": []any{
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "1", "cache_control": eph()}}},
			map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": "2", "cache_control": eph()}}},
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "3", "cache_control": eph()}}},
		}}
	p := PrepareUpstream(body, "tok", "cred", "", native, false, false, "k")
	if got := breakpointTexts(p.Body); strings.Join(got, ",") != "t,s,1,2,3" {
		t.Fatalf("breakpoints %v", got)
	}
}

// A request that isn't recognised as Claude Code gets the disguise's
// breakpoint on Claude Code's identity; exactly one of the client's four
// makes room for it, the second, and the disguise's stays.
func TestDisguiseDropsOnlyAsManyClientBreakpointsAsItAdds(t *testing.T) {
	tool := func(name string) map[string]any {
		return map[string]any{"name": name, "input_schema": map[string]any{"type": "object"}, "cache_control": eph()}
	}
	body := map[string]any{"model": "claude-sonnet-5", "max_tokens": 10,
		"tools": []any{tool("t1"), tool("t2")},
		"messages": []any{
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "1"}}},
			map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": "2", "cache_control": eph()}}},
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "3", "cache_control": eph()}}},
		}}
	p := PrepareUpstream(body, "tok", "cred", "", map[string]string{"User-Agent": "curl/8"}, false, false, "k")
	got := breakpointTexts(p.Body)
	tools := translate.AsArr(translate.AsMap(p.Body)["tools"])
	if _, ok := translate.AsMap(tools[1])["cache_control"]; ok || len(got) != maxBreakpoints || got[1] != cliIdentity || got[2] != "2" || got[3] != "3" {
		t.Fatalf("breakpoints %q", got)
	}
	if raw, _ := json.Marshal(p.Body); strings.Contains(string(raw), "mainspring-client-breakpoint") {
		t.Fatalf("internal tag reached Claude: %s", raw)
	}

	// A client that sends five itself gets Claude's error: only the
	// disguise's one is made room for.
	five := translate.AsMap(translate.CloneJSON(body))
	five["messages"] = append(translate.AsArr(five["messages"]), map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": "4", "cache_control": eph()}}})
	p = PrepareUpstream(five, "tok", "cred", "", map[string]string{"User-Agent": "curl/8"}, false, false, "k")
	if got := breakpointTexts(p.Body); len(got) != 5 {
		t.Fatalf("breakpoints %q", got)
	}
}

// breakpointTTLs lists the TTL of every breakpoint in the order Claude caches
// them, the top-level one (automatic caching, on the last cacheable block)
// last. A breakpoint without a TTL lasts five minutes.
func breakpointTTLs(body any) []string {
	var out []string
	add := func(b map[string]any) {
		cc, ok := b["cache_control"].(map[string]any)
		if !ok {
			return
		}
		out = append(out, translate.AsStr(cc["ttl"], "5m"))
	}
	eachBlock(translate.AsMap(body), add)
	add(translate.AsMap(body))
	return out
}

// Claude refuses a one-hour breakpoint after a five-minute one.
func ttlsOrdered(ttls []string) bool {
	for i := 1; i < len(ttls); i++ {
		if ttls[i] == "1h" && ttls[i-1] != "1h" {
			return false
		}
	}
	return true
}

var curl = map[string]string{"User-Agent": "curl/8"}

// Automatic caching puts cache_control at the top level, and Claude applies it
// to the last cacheable block. When the hour reached only the block-level
// breakpoints, Claude answered "Top-level cache_control has ttl='5m' but the
// target block already has cache_control with ttl='1h'" (CLIProxyAPI #7366).
func TestSetCacheTTLGivesTheTopLevelBreakpointTheSameHour(t *testing.T) {
	native := map[string]string{
		"User-Agent": "claude-cli/2.1.322 (external, cli)", "x-app": "cli",
		"anthropic-beta": "claude-code-20250219,oauth-2025-04-20",
	}
	body := map[string]any{"model": "claude-sonnet-5", "max_tokens": 10,
		"metadata":      map[string]any{"user_id": "{\"session_id\":\"s\"}"},
		"cache_control": eph(),
		"system":        []any{map[string]any{"type": "text", "text": "x-anthropic-billing-header: cc_version=2.1.322.abc; cc_entrypoint=cli; cch=00000;"}, map[string]any{"type": "text", "text": "You are a helpful assistant.", "cache_control": eph()}},
		"messages": []any{map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "text", "text": "What time is it?", "cache_control": eph()},
		}}}}
	for _, h := range []map[string]string{native, curl} {
		p := prepareUpstream(translate.CloneJSON(body), "tok", "cred", "", h, false, false, "k", "1h")
		got := breakpointTTLs(p.Body)
		if got[len(got)-1] != "1h" || !ttlsOrdered(got) {
			t.Fatalf("%v: TTLs %v", h["User-Agent"], got)
		}
	}

	// A top-level TTL is the client's choice like any other.
	chose := translate.AsMap(translate.CloneJSON(body))
	chose["cache_control"] = map[string]any{"type": "ephemeral", "ttl": "5m"}
	setCacheTTL(chose, "1h")
	if got := breakpointTTLs(chose); strings.Join(got, ",") != "5m,5m,5m" {
		t.Fatalf("TTLs %v", got)
	}
}

// Claude counts the top-level breakpoint as one of its four. A client that
// uses all four, three on blocks and the top-level one, got "A maximum of 4
// blocks with cache_control may be provided. Found 5." once the disguise added
// its own (CLIProxyAPI #7366).
func TestDisguiseCountsTheTopLevelBreakpoint(t *testing.T) {
	body := map[string]any{"model": "claude-sonnet-5", "max_tokens": 10,
		"cache_control": eph(),
		"tools":         []any{map[string]any{"name": "t1", "input_schema": map[string]any{"type": "object"}, "cache_control": eph()}},
		"messages": []any{
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "1"}}},
			map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": "2", "cache_control": eph()}}},
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "3", "cache_control": eph()}}},
		}}
	for _, ttl := range []string{"", "1h"} {
		p := prepareUpstream(translate.CloneJSON(body), "tok", "cred", "", curl, false, false, "k", ttl)
		if n := countBreakpoints(p.Body); n > maxBreakpoints {
			t.Fatalf("ttl %q: %d breakpoints", ttl, n)
		}
		if _, ok := translate.AsMap(p.Body)["cache_control"]; !ok {
			t.Fatalf("ttl %q: dropped the top-level breakpoint", ttl)
		}
		// One of the client's in between makes room, the assistant's: the
		// first, the newest and the disguise's stay.
		got := breakpointTexts(p.Body)
		tools := translate.AsArr(translate.AsMap(p.Body)["tools"])
		if _, ok := translate.AsMap(tools[0])["cache_control"]; !ok || len(got) != 3 || got[1] != cliIdentity || got[2] != "3" {
			t.Fatalf("ttl %q: breakpoints %q", ttl, got)
		}
		if !ttlsOrdered(breakpointTTLs(p.Body)) {
			t.Fatalf("ttl %q: TTLs %v", ttl, breakpointTTLs(p.Body))
		}
	}
}

// The disguise's breakpoints take the TTL of the client's next one, so a
// client caching for an hour, here only through the top-level breakpoint, never
// gets a five-minute breakpoint of Mainspring's in front of it.
func TestDisguiseBreakpointsFollowTheClientsTTL(t *testing.T) {
	for _, top := range []map[string]any{
		{"type": "ephemeral", "ttl": "1h"},
		{"type": "ephemeral", "ttl": "5m"},
		eph(),
	} {
		body := map[string]any{"model": "claude-sonnet-5", "max_tokens": 10,
			"cache_control": top,
			"system":        "You are pi.",
			"messages":      []any{map[string]any{"role": "user", "content": "hi"}}}
		for _, ttl := range []string{"", "1h"} {
			p := prepareUpstream(translate.CloneJSON(body), "tok", "cred", "", curl, false, false, "k", ttl)
			got := breakpointTTLs(p.Body)
			if len(got) < 2 || !ttlsOrdered(got) {
				t.Fatalf("top %v ttl %q: TTLs %v", top, ttl, got)
			}
			// The client's own top-level TTL is never changed.
			if want := translate.AsStr(top["ttl"]); want != "" && translate.AsMap(translate.AsMap(p.Body)["cache_control"])["ttl"] != want {
				t.Fatalf("top %v ttl %q: top-level %v", top, ttl, translate.AsMap(p.Body)["cache_control"])
			}
		}
	}
}

// Real Claude Code keeps its top-level breakpoint and the rest as sent.
func TestNativeTopLevelBreakpointIsNeverCapped(t *testing.T) {
	native := map[string]string{
		"User-Agent": "claude-cli/2.1.322 (external, cli)", "x-app": "cli",
		"anthropic-beta": "claude-code-20250219,oauth-2025-04-20",
	}
	body := map[string]any{"model": "claude-sonnet-5", "max_tokens": 10,
		"metadata":      map[string]any{"user_id": "{\"session_id\":\"s\"}"},
		"cache_control": eph(),
		"tools":         []any{map[string]any{"name": "t", "input_schema": map[string]any{"type": "object"}, "cache_control": eph()}},
		"system":        []any{map[string]any{"type": "text", "text": "x-anthropic-billing-header: cc_version=2.1.322.abc; cc_entrypoint=cli; cch=00000;"}, map[string]any{"type": "text", "text": "s", "cache_control": eph()}},
		"messages": []any{
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "1", "cache_control": eph()}}},
			map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": "2", "cache_control": eph()}}},
		}}
	p := PrepareUpstream(body, "tok", "cred", "", native, false, false, "k")
	if n := countBreakpoints(p.Body); n != 5 {
		t.Fatalf("%d breakpoints", n)
	}
}
