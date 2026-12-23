package google

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/provider"
	"github.com/kacperkwapisz/mainspring/internal/translate"
)

// DefaultModel makes the picture when a caller of generate_image names no
// model and only Google can.
const DefaultModel = "gemini-nano-banana-3"

type knownModel struct {
	id, name        string
	context, output int
	// USD per million tokens. A picture's tokens cost more than the text and
	// thinking around it.
	input, text, image float64
}

// known has Google's image models with the prices on its pricing page.
// models.dev gives only the text rate for output, which is 4 to 20 times less
// than a picture costs. It's also the list to show when Google can't be asked.
var known = []knownModel{
	{"gemini-nano-banana-3", "Nano Banana 3", 131072, 65536, 1.5, 7.5, 30},
	{"gemini-nano-banana-2.1", "Nano Banana 2.1", 0, 0, 1.5, 7.5, 30},
	{"gemini-3.1-flash-lite-image", "Nano Banana 2 Lite", 65536, 4096, 0.25, 1.5, 30},
	{"gemini-3.1-flash-image", "Nano Banana 2", 131072, 32768, 0.5, 3, 60},
	{"gemini-3-pro-image", "Nano Banana Pro", 65536, 32768, 2, 12, 120},
	{"gemini-2.5-flash-image", "Nano Banana", 65536, 32768, 0.3, 2.5, 30},
}

func knownByID(id string) (knownModel, bool) {
	id = strings.TrimSuffix(id, "-preview")
	for _, m := range known {
		if m.id == id {
			return m, true
		}
	}
	return knownModel{}, false
}

// IsImageModel tells Google's image models from its chat models by their ids.
// Google's model list doesn't say what a model makes.
func IsImageModel(id string) bool {
	if strings.Contains(id, "/") {
		return false
	}
	return strings.Contains(id, "nano-banana") || strings.HasPrefix(id, "gemini-") && strings.Contains(id, "-image")
}

// Cost prices one request in USD, or 0 for a model whose price isn't known.
func Cost(model string, u translate.Usage) float64 {
	m, ok := knownByID(model)
	if !ok {
		return 0
	}
	pictures := min(u.ImageOutput, u.Output)
	return (float64(u.AllInput())*m.input + float64(u.Output-pictures)*m.text + float64(pictures)*m.image) / 1e6
}

func modelInfo(id, name string, contextLength, output int) domain.ModelInfo {
	info := domain.ModelInfo{
		ID: id, Object: "model", OwnedBy: string(domain.ProviderGoogle), Name: name, DisplayName: name,
		ContextLength: contextLength, MaxOutputTokens: output,
		Input: []string{"text", "image"}, InputModalities: []string{"text", "image"}, OutputModalities: []string{"image"},
	}
	if m, ok := knownByID(id); ok {
		info.Cost = &domain.ModelCostJSON{Input: &m.input, Output: &m.text, OutputImage: &m.image}
	}
	return info
}

// Models is the list to show when Google can't be asked.
func (e *Executor) Models() []domain.ModelInfo {
	out := make([]domain.ModelInfo, 0, len(known))
	for _, m := range known {
		out = append(out, modelInfo(m.id, m.name, m.context, m.output))
	}
	return out
}

// ModelsFor is the image models this key can use, or nil when Google can't be
// asked.
func (e *Executor) ModelsFor(ctx context.Context, credential domain.Credential) []domain.ModelInfo {
	return e.models.Get(ctx, credential.ID, func(ctx context.Context) ([]domain.ModelInfo, error) {
		return listModels(ctx, credential.Tokens.AccessToken)
	})
}

// ValidateKey asks Google for its model list, which costs nothing.
func ValidateKey(ctx context.Context, key string) error {
	models, err := listModels(ctx, key)
	if err == nil && len(models) == 0 {
		err = errors.New("this key's project has no image models")
	}
	return err
}

func listModels(ctx context.Context, key string) ([]domain.ModelInfo, error) {
	var out []domain.ModelInfo
	query := url.Values{"pageSize": {"1000"}}
	for {
		res, err := provider.GetJSON(ctx, api+"/models?"+query.Encode(), map[string]string{keyHeader: key})
		if err != nil {
			return nil, err
		}
		body, raw, err := provider.ReadJSON(res)
		if err != nil {
			return nil, err
		}
		if res.StatusCode != http.StatusOK {
			_, message := readError(res.StatusCode, raw)
			return nil, errors.New(message)
		}
		list := translate.AsMap(body)
		for _, row := range translate.AsArr(list["models"]) {
			m := translate.AsMap(row)
			id := strings.TrimPrefix(translate.AsStr(m["name"]), "models/")
			if !IsImageModel(id) {
				continue
			}
			contextLength, _ := translate.AsNum(m["inputTokenLimit"])
			output, _ := translate.AsNum(m["outputTokenLimit"])
			out = append(out, modelInfo(id, translate.AsStr(m["displayName"], id), int(contextLength), int(output)))
		}
		next := translate.AsStr(list["nextPageToken"])
		if next == "" {
			return out, nil
		}
		query.Set("pageToken", next)
	}
}
