// Package google makes pictures with Google's Gemini API (the Nano Banana
// models), on an API key from Google AI Studio.
package google

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/httpx"
	"github.com/kacperkwapisz/mainspring/internal/provider"
	"github.com/kacperkwapisz/mainspring/internal/translate"
)

const keyHeader = "x-goog-api-key"

var api = "https://generativelanguage.googleapis.com/v1beta"

// SetAPIForTest points the package at another address and returns a func that
// puts the real one back.
func SetAPIForTest(root string) func() {
	old := api
	api = root
	return func() { api = old }
}

type Executor struct{ models *provider.ModelCache }

func NewExecutor() *Executor { return &Executor{models: provider.NewModelCache(time.Hour)} }

func (e *Executor) ID() domain.ProviderID         { return domain.ProviderGoogle }
func (e *Executor) Format() domain.ExecutorFormat { return domain.FormatOpenAI }

// Execute refuses chat: only Google's image models are served.
func (e *Executor) Execute(_ context.Context, _ domain.Credential, body any, _ provider.ExecuteOptions) (provider.ExecuteResult, error) {
	message := translate.AsStr(translate.AsMap(body)["model"]) + " makes pictures: call it at /v1/images/generations or /v1/images/edits"
	return provider.ExecuteResult{Status: http.StatusBadRequest, Message: message}, nil
}

// Refresh has nothing to do: an API key doesn't expire.
func (e *Executor) Refresh(_ context.Context, credential domain.Credential) (domain.Credential, error) {
	return credential, nil
}

type apiError struct {
	Error struct {
		Message string `json:"message"`
		Details []struct {
			Reason string `json:"reason"`
		} `json:"details"`
	} `json:"error"`
}

// readError reads a Google error, which the Interactions API wraps in a list.
// Google answers 400 for an invalid key and 403 for one whose project is
// blocked. Both mean the key can't be used, so they become a 401, which moves
// the call to the next key.
func readError(status int, raw []byte) (int, string) {
	var e apiError
	if json.Unmarshal(raw, &e) != nil {
		var list []apiError
		if json.Unmarshal(raw, &list) == nil && len(list) > 0 {
			e = list[0]
		}
	}
	message := httpx.CleanMessage(e.Error.Message)
	if message == "" {
		message = "Google answered " + strconv.Itoa(status)
	}
	for _, d := range e.Error.Details {
		if strings.HasPrefix(d.Reason, "API_KEY_") {
			return http.StatusUnauthorized, message
		}
	}
	if status == http.StatusForbidden {
		status = http.StatusUnauthorized
	}
	return status, message
}
