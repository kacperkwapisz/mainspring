package claude

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/kacperkwapisz/mainspring/internal/translate"
)

type prepareGolden struct {
	Headers  map[string]string `json:"headers"`
	Reverse  map[string]string `json:"reverse"`
	System0  string            `json:"system0"`
	System1  string            `json:"system1"`
	UserID   string            `json:"userID"`
	FirstMsg []any             `json:"firstMessage"`
	ToolName string            `json:"toolName"`
}

// preparedGolden runs the disguise on the golden request: an unrecognised
// client with one tool, on 2026-12-06.
func preparedGolden(t *testing.T) prepareGolden {
	t.Helper()
	was := now
	now = func() time.Time { return time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC) }
	defer func() { now = was }()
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
	got := prepareGolden{Headers: map[string]string{}, Reverse: prepared.Reverse}
	for k, v := range prepared.Headers {
		if k != "x-client-request-id" {
			got.Headers[k] = v
		}
	}
	body := translate.AsMap(prepared.Body)
	system := translate.AsArr(body["system"])
	got.System0 = translate.AsStr(translate.AsMap(system[0])["text"])
	got.System1 = translate.AsStr(translate.AsMap(system[1])["text"])
	got.UserID = translate.AsStr(translate.AsMap(body["metadata"])["user_id"])
	got.FirstMsg = translate.AsArr(translate.AsMap(translate.AsArr(body["messages"])[0])["content"])
	got.ToolName = translate.AsStr(translate.AsMap(translate.AsArr(body["tools"])[0])["name"])
	return got
}

func TestPrepareGolden(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	path := filepath.Join(filepath.Dir(file), "..", "..", "..", "testdata", "golden", "claude-prepare.json")
	got := preparedGolden(t)
	if os.Getenv("MAINSPRING_UPDATE_GOLDEN") != "" {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		_ = enc.Encode(got)
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var want prepareGolden
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	// Round-trip so both sides hold the same JSON types.
	gotRaw, _ := json.Marshal(got)
	var gotRound prepareGolden
	_ = json.Unmarshal(gotRaw, &gotRound)
	if !reflect.DeepEqual(gotRound.Headers, want.Headers) {
		t.Errorf("headers\ngot  %v\nwant %v", gotRound.Headers, want.Headers)
	}
	if !reflect.DeepEqual(gotRound.Reverse, want.Reverse) {
		t.Errorf("reverse\ngot  %v\nwant %v", gotRound.Reverse, want.Reverse)
	}
	for name, pair := range map[string][2]string{
		"system0": {gotRound.System0, want.System0}, "system1": {gotRound.System1, want.System1},
		"userID": {gotRound.UserID, want.UserID}, "toolName": {gotRound.ToolName, want.ToolName},
	} {
		if pair[0] != pair[1] {
			t.Errorf("%s\ngot  %q\nwant %q", name, pair[0], pair[1])
		}
	}
	if !reflect.DeepEqual(gotRound.FirstMsg, want.FirstMsg) {
		t.Errorf("first message\ngot  %v\nwant %v", gotRound.FirstMsg, want.FirstMsg)
	}
}
