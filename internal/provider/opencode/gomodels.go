package opencode

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/prices"
	"github.com/kacperkwapisz/mainspring/internal/provider"
)

// goModel is one text model on Go's list and the API it speaks natively.
type goModel struct {
	info   domain.ModelInfo
	family Family
}

// goSeed is the list built into the binary, for when OpenCode's can't be read.
var goSeed = sync.OnceValue(func() []goModel {
	models, _ := parseGoModels(prices.OpenCodeGoJSON)
	return models
})

func goModelInfos(models []goModel) []domain.ModelInfo {
	out := make([]domain.ModelInfo, len(models))
	for i, m := range models {
		out[i] = m.info
	}
	return out
}

func fetchGoModels(ctx context.Context, key string) ([]goModel, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	res, err := provider.GetJSON(ctx, goRoot()+"/v1/models", map[string]string{
		"Accept": "application/json", "User-Agent": Agent, "Authorization": "Bearer " + key,
	})
	if err != nil {
		return nil, err
	}
	_, raw, err := provider.ReadJSON(res)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("models %d", res.StatusCode)
	}
	return parseGoModels(raw)
}

type goRow struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	Modalities struct {
		Input []string `json:"input"`
	} `json:"modalities"`
	Capabilities struct {
		Reasoning struct {
			Supported bool     `json:"supported"`
			Effort    []string `json:"effort"`
		} `json:"reasoning"`
	} `json:"capabilities"`
	Limit catalogLimit `json:"limit"`
	Cost  struct {
		Text goCost `json:"text"`
	} `json:"cost"`
	RecommendedAPI string `json:"recommended_api"`
}

// parseGoModels reads Go's model list, skipping what isn't a text model and any
// row that doesn't fit, so one odd entry doesn't cost the rest.
func parseGoModels(raw []byte) ([]goModel, error) {
	var list struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	var out []goModel
	for _, item := range list.Data {
		var r goRow
		if json.Unmarshal(item, &r) != nil || r.ID == "" || r.Type != "chat" {
			continue
		}
		if r.Name == "" {
			r.Name = r.ID
		}
		input := inputKinds(r.Modalities.Input)
		family := FamilyChat
		switch r.RecommendedAPI {
		case "responses":
			family = FamilyResponses
		case "messages":
			family = FamilyMessages
		}
		out = append(out, goModel{family: family, info: domain.ModelInfo{
			ID: goPrefix + r.ID, Object: "model", OwnedBy: string(domain.ProviderOpenCodeGo),
			Name: r.Name, DisplayName: r.Name,
			ContextLength: r.Limit.Context, MaxOutputTokens: r.Limit.Output,
			Input: input, InputModalities: input,
			Reasoning: r.Capabilities.Reasoning.Supported, Efforts: r.Capabilities.Reasoning.Effort,
			Cost: r.Cost.Text.json(),
		}})
	}
	return out, nil
}

// inputKinds turns media types into the kinds model lists use: "image/png"
// becomes "image", "application/pdf" becomes "pdf".
func inputKinds(types []string) []string {
	out := []string{}
	for _, t := range types {
		kind, rest, _ := strings.Cut(t, "/")
		if kind == "application" {
			kind = rest
		}
		if !slices.Contains(out, kind) {
			out = append(out, kind)
		}
	}
	if len(out) == 0 {
		return []string{"text"}
	}
	return out
}

// goCost is a price per million tokens, with overrides for long contexts.
type goCost struct {
	Input  goRate `json:"input"`
	Output goRate `json:"output"`
}

type goRate struct {
	Price     *float64 `json:"price"`
	Cache     goCache  `json:"cache"`
	Overrides []struct {
		When struct {
			Context struct {
				Above int `json:"gt"`
			} `json:"context"`
		} `json:"when"`
		Price *float64 `json:"price"`
		Cache goCache  `json:"cache"`
	} `json:"overrides"`
}

type goCache struct {
	Read  *float64     `json:"read"`
	Write goCacheWrite `json:"write"`
}

// goCacheWrite is one price, or one per cache lifetime. The shortest lifetime,
// which is what a request gets unless it asks for more, is the cheapest.
type goCacheWrite struct{ price *float64 }

func (w *goCacheWrite) UnmarshalJSON(b []byte) error {
	var one float64
	if json.Unmarshal(b, &one) == nil {
		w.price = &one
		return nil
	}
	var byLifetime map[string]float64
	if err := json.Unmarshal(b, &byLifetime); err != nil {
		return err
	}
	for _, p := range byLifetime {
		if w.price == nil || p < *w.price {
			w.price = &p
		}
	}
	return nil
}

func (c goCost) json() *domain.ModelCostJSON {
	if c.Input.Price == nil && c.Output.Price == nil {
		return nil
	}
	out := &domain.ModelCostJSON{Input: c.Input.Price, Output: c.Output.Price, CacheRead: c.Input.Cache.Read, CacheWrite: c.Input.Cache.Write.price}
	for _, o := range c.Input.Overrides {
		if o.When.Context.Above <= 0 {
			continue
		}
		tier := domain.ModelCostTier{InputTokensAbove: o.When.Context.Above, Input: o.Price, CacheRead: o.Cache.Read, CacheWrite: o.Cache.Write.price}
		for _, oo := range c.Output.Overrides {
			if oo.When.Context.Above == tier.InputTokensAbove {
				tier.Output = oo.Price
			}
		}
		out.Tiers = append(out.Tiers, tier)
	}
	return out
}
