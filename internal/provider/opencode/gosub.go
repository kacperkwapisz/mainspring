package opencode

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/httpx"
	"github.com/kacperkwapisz/mainspring/internal/provider"
	"github.com/kacperkwapisz/mainspring/internal/sub"
	"github.com/kacperkwapisz/mainspring/internal/translate"
)

// OpenCode Go is OpenCode's subscription. It has its own address, model list
// and limits, apart from OpenCode Console's pay-as-you-go models.

const goPrefix = "opencode-go/"

func init() { sub.Register(domain.ProviderOpenCodeGo, FetchGoUsage) }

func goRoot() string { return inferenceRoot + "/go" }

// GoExecutor serves OpenCode Go.
type GoExecutor struct {
	mu       sync.Mutex
	lists    map[string]modelsCache // by account
	families map[string]Family      // every model a list has named, by bare id
}

func NewGoExecutor() *GoExecutor {
	e := &GoExecutor{lists: map[string]modelsCache{}, families: map[string]Family{}}
	for _, m := range goSeed() {
		e.families[stripGoPrefix(m.info.ID)] = m.family
	}
	return e
}

func (e *GoExecutor) ID() domain.ProviderID { return domain.ProviderOpenCodeGo }

func (e *GoExecutor) Format() domain.ExecutorFormat { return domain.FormatOpenAI }

func (e *GoExecutor) FormatFor(model string) domain.ExecutorFormat {
	return FormatForFamily(e.familyOf(stripGoPrefix(model)))
}

// familyOf is the API a model speaks natively. OpenCode serves every text model
// on every API, so one no list has named yet works as a chat model.
func (e *GoExecutor) familyOf(id string) Family {
	e.mu.Lock()
	defer e.mu.Unlock()
	if f, ok := e.families[id]; ok {
		return f
	}
	return FamilyChat
}

func (e *GoExecutor) Models() []domain.ModelInfo { return goModelInfos(goSeed()) }

// ModelsFor lists the account's models, or the built-in list while OpenCode's
// can't be read.
func (e *GoExecutor) ModelsFor(ctx context.Context, credential domain.Credential) []domain.ModelInfo {
	key := credential.ID + "|" + credential.Tokens.AccessToken
	e.mu.Lock()
	hit := e.lists[key]
	e.mu.Unlock()
	if time.Now().Before(hit.until) {
		return hit.models
	}
	live, err := fetchGoModels(ctx, credential.Tokens.AccessToken)
	if err != nil || len(live) == 0 {
		if len(hit.models) > 0 {
			return hit.models
		}
		return e.Models()
	}
	models := goModelInfos(live)
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, m := range live {
		e.families[stripGoPrefix(m.info.ID)] = m.family
	}
	e.lists[key] = modelsCache{models: models, until: time.Now().Add(modelsCacheTTL)}
	return models
}

func (e *GoExecutor) Execute(ctx context.Context, credential domain.Credential, body any, opts provider.ExecuteOptions) (provider.ExecuteResult, error) {
	wire := stripGoPrefix(translate.AsStr(translate.AsMap(body)["model"]))
	if wire == "" {
		return badRequest("model is required"), nil
	}
	if opts.CountTokens {
		return badRequest("count_tokens is not supported for OpenCode Go"), nil
	}
	family := e.familyOf(wire)
	headers := map[string]string{
		// Go asks clients to name themselves, so it sees the tool, not Mainspring.
		"User-Agent": httpx.Header(opts.InboundHeaders, "User-Agent"),
		// Go refuses requests that don't say which conversation they belong to.
		sessionHeader: httpx.Header(opts.InboundHeaders, sessionHeader),
	}
	if headers[sessionHeader] == "" {
		headers[sessionHeader] = opts.SessionID
	}
	if family == FamilyMessages {
		for _, name := range []string{"anthropic-version", "anthropic-beta"} {
			headers[name] = httpx.Header(opts.InboundHeaders, name)
		}
	}
	res, err := call(ctx, goRoot(), credential.Tokens.AccessToken, wire, family, body, headers, opts.Stream)
	// 402 is an account past its limits with no balance to fall back on.
	if res.Status == http.StatusPaymentRequired || (res.Status == http.StatusForbidden && planRefused(res.Raw)) {
		res.Retryable = true // another account can still serve
	}
	return res, err
}

// planRefused reports whether a 403 is about the account's plan (none, lapsed,
// paused) rather than a model its workspace doesn't allow.
func planRefused(raw []byte) bool {
	var body struct {
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
		Metadata struct {
			Reason string `json:"reason"`
		} `json:"metadata"`
	}
	_ = json.Unmarshal(raw, &body)
	return body.Error.Type == "EntitlementError" || body.Metadata.Reason != ""
}

func (e *GoExecutor) Refresh(_ context.Context, credential domain.Credential) (domain.Credential, error) {
	return credential, nil
}

func stripGoPrefix(id string) string { return strings.TrimPrefix(strings.TrimSpace(id), goPrefix) }

// GoTokens is what the vault stores for a Go key. A key names no account, so a
// fingerprint of it tells one subscription from another.
func GoTokens(key string) domain.CredentialTokens {
	sum := sha256.Sum256([]byte(key))
	return domain.CredentialTokens{AccessToken: key, AccountID: "key-" + hex.EncodeToString(sum[:])[:16], Extra: CredentialExtra()}
}

// ValidateGoKey checks that OpenCode accepts key and that a Go plan covers it.
// It reads the usage endpoint, because the model list answers without a key.
func ValidateGoKey(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	_, err := FetchGoUsage(ctx, domain.Credential{Tokens: domain.CredentialTokens{AccessToken: key}})
	return err
}

// goWindows pairs the usage endpoint's meters with window ids and labels.
var goWindows = []struct{ meter, id, label string }{
	{"rolling", "five-hour", "5 hours"},
	{"weekly", "weekly", "7 days"},
	{"monthly", "monthly", "Monthly"},
}

// FetchGoUsage reads how much of the account's plan is used.
func FetchGoUsage(ctx context.Context, credential domain.Credential) (sub.Snapshot, error) {
	res, err := provider.GetJSON(ctx, goRoot()+"/v1/usage", map[string]string{
		"Accept": "application/json", "Authorization": "Bearer " + credential.Tokens.AccessToken,
	})
	if err != nil {
		return sub.Snapshot{}, err
	}
	_, raw, err := provider.ReadJSON(res)
	if err != nil {
		return sub.Snapshot{}, err
	}
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return sub.Snapshot{}, fmt.Errorf("OpenCode didn't accept the key")
	case http.StatusForbidden:
		if msg, _ := httpx.SanitizeUpstream(res.StatusCode, raw); msg != "" {
			return sub.Snapshot{}, errors.New(msg)
		}
		return sub.Snapshot{}, fmt.Errorf("the key isn't covered by an OpenCode Go plan")
	default:
		return sub.Snapshot{}, sub.HTTPError("OpenCode", res)
	}
	var body struct {
		Usage map[string]struct {
			Status   string   `json:"status"`
			Percent  *float64 `json:"percent"`
			ResetsAt string   `json:"resetsAt"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return sub.Snapshot{}, fmt.Errorf("reading OpenCode Go usage: %w", err)
	}
	var snap sub.Snapshot
	for _, w := range goWindows {
		m, ok := body.Usage[w.meter]
		if !ok || (m.Percent == nil && m.Status != "rate-limited") {
			continue
		}
		used := 100.0
		if m.Status != "rate-limited" {
			used = sub.ClampPercent(*m.Percent)
		}
		snap.Windows = append(snap.Windows, sub.Window{ID: w.id, Label: w.label, UsedPercent: sub.Ptr(used), ResetsAt: sub.UnixMaybe(m.ResetsAt)})
	}
	if len(snap.Windows) == 0 {
		return sub.Snapshot{}, fmt.Errorf("OpenCode reported no Go limits")
	}
	return snap, nil
}
