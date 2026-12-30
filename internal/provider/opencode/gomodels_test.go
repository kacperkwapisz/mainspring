package opencode

import (
	"testing"

	"github.com/kacperkwapisz/mainspring/internal/domain"
)

func TestGoBuiltInList(t *testing.T) {
	models := map[string]domain.ModelInfo{}
	for _, m := range NewGoExecutor().Models() {
		models[m.ID] = m
	}
	if len(models) < 20 {
		t.Fatalf("only %d models", len(models))
	}
	luna := models["opencode-go/gpt-6-luna"]
	if luna.ContextLength != 1050000 || !luna.Reasoning || luna.OwnedBy != "opencode-go" {
		t.Fatalf("%+v", luna)
	}
	// Cache writes are priced per lifetime, and long prompts cost more.
	c := luna.Cost
	if *c.Input != 0.1 || *c.Output != 0.5 || *c.CacheRead != 0.01 || *c.CacheWrite != 0.125 {
		t.Fatalf("%+v", c)
	}
	if len(c.Tiers) != 1 || c.Tiers[0].InputTokensAbove != 272000 || *c.Tiers[0].Input != 0.2 || *c.Tiers[0].Output != 0.75 || *c.Tiers[0].CacheWrite != 0.25 {
		t.Fatalf("%+v", c.Tiers)
	}
}

func TestGoModelsUseTheirOwnAPI(t *testing.T) {
	ex := NewGoExecutor()
	for model, want := range map[string]domain.ExecutorFormat{
		"opencode-go/kimi-k3":          domain.FormatOpenAI,
		"opencode-go/gpt-6-luna":       domain.FormatCodex,
		"opencode-go/claude-haiku-5-5": domain.FormatClaude,
		"opencode-go/gemini-4-argon":   domain.FormatOpenAI, // OpenCode translates
		"opencode-go/not-listed-yet":   domain.FormatOpenAI,
	} {
		if got := ex.FormatFor(model); got != want {
			t.Errorf("%s: %s, want %s", model, got, want)
		}
	}
}
