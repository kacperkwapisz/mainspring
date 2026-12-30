//go:build ignore

// Regenerates api.json from models.dev and opencode-go.json from OpenCode:
// go generate ./internal/prices
package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"

	"github.com/kacperkwapisz/mainspring/internal/prices"
)

func main() {
	trimmed, err := prices.Trim(get("https://models.dev/api.json"))
	if err != nil {
		panic(err)
	}
	write("api.json", trimmed)
	write("opencode-go.json", trimGo(get("https://opencode.ai/inference/go/v1/models")))
}

// trimGo keeps the text models and the fields the opencode provider reads.
func trimGo(raw []byte) []byte {
	type row struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		Type       string `json:"type"`
		Modalities struct {
			Input []string `json:"input"`
		} `json:"modalities"`
		Capabilities struct {
			Reasoning json.RawMessage `json:"reasoning"`
		} `json:"capabilities"`
		Limit json.RawMessage `json:"limit"`
		Cost  struct {
			Text json.RawMessage `json:"text"`
		} `json:"cost"`
		RecommendedAPI string `json:"recommended_api"`
	}
	var list, kept struct {
		Data []row `json:"data"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		panic(err)
	}
	for _, r := range list.Data {
		if r.Type == "chat" {
			kept.Data = append(kept.Data, r)
		}
	}
	out, err := json.Marshal(kept)
	if err != nil {
		panic(err)
	}
	return out
}

func get(url string) []byte {
	res, err := http.Get(url)
	if err != nil {
		panic(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		panic(url + " answered " + res.Status)
	}
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		panic(err)
	}
	return raw
}

func write(name string, raw []byte) {
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		panic(err)
	}
	out.WriteString("\n")
	if err := os.WriteFile(name, out.Bytes(), 0o644); err != nil {
		panic(err)
	}
}
