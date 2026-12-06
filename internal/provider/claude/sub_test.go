package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/kacperkwapisz/mainspring/internal/sub"
)

func TestParseClaudeSub(t *testing.T) {
	g := readGolden(t, "sub-claude.json")
	snap := ParseSub(g["usage"], g["profile"])
	if snap.Plan != "Max" {
		t.Fatalf("plan %s", snap.Plan)
	}
	if snap.Note != "$12.34 / $50.00 extra" {
		t.Fatalf("note %s", snap.Note)
	}
	if len(snap.Windows) < 2 {
		t.Fatalf("windows %+v", snap.Windows)
	}
	if snap.Windows[0].ID != "five-hour" || snap.Windows[0].UsedPercent == nil || *snap.Windows[0].UsedPercent != 42.5 {
		t.Fatalf("%+v", snap.Windows[0])
	}
	if snap.Windows[0].ResetsAt == nil {
		t.Fatal("missing reset")
	}
	byID := map[string]sub.Window{}
	for _, w := range snap.Windows {
		if _, dup := byID[w.ID]; dup {
			t.Fatalf("window %s twice: %+v", w.ID, snap.Windows)
		}
		byID[w.ID] = w
	}
	if f := byID["seven-day-fable"]; f.Label != "7-day Fable" || f.UsedPercent == nil || *f.UsedPercent != 63.4 {
		t.Fatalf("seven_day_overage_included is the Fable week, read precisely: %+v", f)
	}
	if d := byID["seven-day-omelette"]; d.Label != "7-day Design" || d.UsedPercent == nil || *d.UsedPercent != 5 {
		t.Fatalf("omelette %+v", d)
	}
	promo := byID["promo-spring_code_credit"]
	if promo.Label != "Claude Code spring credit" || promo.Detail != "$3.04 / $20.00" || promo.UsedPercent == nil || *promo.UsedPercent != 15.2 || promo.ResetsAt == nil {
		t.Fatalf("promo %+v", promo)
	}
	for _, id := range []string{"promo-model_promo_fable", "promo-summer_credit"} {
		if _, ok := byID[id]; ok {
			t.Fatalf("%s must be left out, as Claude Code does", id)
		}
	}
}

func TestFableWindowPrefersPrecisePercent(t *testing.T) {
	usage := map[string]any{
		"iguana_necktie": map[string]any{"utilization": 10.0},
		"limits": []any{map[string]any{
			"kind": "weekly_scoped", "percent": 71.0, "percent_precise": 71.6, "is_active": true,
			"resets_at": "2026-09-06T12:00:00Z", "scope": map[string]any{"model": map[string]any{"display_name": "Fable 5.2"}},
		}},
	}
	snap := ParseSub(usage, nil)
	var fable []sub.Window
	for _, w := range snap.Windows {
		if w.ID == "seven-day-fable" {
			fable = append(fable, w)
		}
	}
	if len(fable) != 1 || *fable[0].UsedPercent != 71.6 {
		t.Fatalf("fable %+v", fable)
	}
}

func readGolden(t *testing.T, name string) map[string]any {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "..", "testdata", "golden", name))
	if err != nil {
		t.Fatal(err)
	}
	var g map[string]any
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	return g
}
