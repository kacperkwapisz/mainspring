package claude

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/cespare/xxhash/v2"

	"github.com/kacperkwapisz/mainspring/internal/translate"
)

func TestCchGoldens(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "..", "testdata", "golden", "cch.json"))
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		Simple struct {
			Input  string `json:"input"`
			Output string `json:"output"`
		} `json:"simple"`
		InjectFallback struct {
			Input  string `json:"input"`
			Output string `json:"output"`
		} `json:"injectFallback"`
		XXHash struct {
			InputUTF8 string `json:"inputUtf8"`
			HashHex   string `json:"hashHex"`
		} `json:"xxhashSeedKnown"`
		Captured struct {
			Body string `json:"body"`
		} `json:"captured"`
	}
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	h := xxhash.NewWithSeed(cchSeed)
	_, _ = h.Write([]byte(g.XXHash.InputUTF8))
	got := fmt.Sprintf("%x", h.Sum64())
	if got != g.XXHash.HashHex {
		t.Fatalf("xxhash %s want %s", got, g.XXHash.HashHex)
	}
	if out := SignCch(g.Simple.Input, ""); out != g.Simple.Output {
		t.Fatalf("simple\ngot  %s\nwant %s", out, g.Simple.Output)
	}
	billing := "x-anthropic-billing-header: cc_version=2.1.220.abc; cc_entrypoint=cli; cch=00000;"
	if out := SignCch(g.InjectFallback.Input, billing); out != g.InjectFallback.Output {
		t.Fatalf("inject\ngot  %s\nwant %s", out, g.InjectFallback.Output)
	}
	// A body Claude Code 2.1.337 signed itself signs to the same cch.
	if out := SignCch(g.Captured.Body, ""); out != g.Captured.Body {
		t.Fatalf("captured body re-signed differently\ngot  %s\nwant %s", out, g.Captured.Body)
	}
}

// A request without the billing header gets one in front of its system
// prompt; the blocks it sent keep their cache_control, and the cch matches
// the body that is sent.
func TestBillingAddedBeforeTheSystemPromptKeepsItsBlocks(t *testing.T) {
	inbound := claudeCodeHeaders("claude-cli/2.1.337 (external, cli)", "cli")
	body := claudeCodeBody()
	body["system"] = []any{map[string]any{"type": "text", "text": "You are Claude Code.", "cache_control": map[string]any{"type": "ephemeral", "ttl": "1h"}}}
	p := PrepareUpstream(body, "tok", "cred-1", "", inbound, false, false, "k")
	system := translate.AsArr(translate.AsMap(p.Body)["system"])
	if len(system) != 2 || !strings.HasPrefix(translate.AsStr(translate.AsMap(system[0])["text"]), "x-anthropic-billing-header:") {
		t.Fatalf("system %v", system)
	}
	kept := translate.AsMap(system[1])
	if translate.AsStr(kept["text"]) != "You are Claude Code." || translate.AsStr(translate.AsMap(kept["cache_control"])["ttl"]) != "1h" {
		t.Fatalf("system block changed: %v", kept)
	}
	sent, _ := json.Marshal(p.Body)
	if SignCch(string(sent), "") != string(sent) {
		t.Fatalf("cch does not match the body sent: %s", sent)
	}
}
