package claude

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/provider"
	"github.com/kacperkwapisz/mainspring/internal/sub"
	"github.com/kacperkwapisz/mainspring/internal/translate"
)

// Claude limit resets: the ones under claude.ai's Settings → Usage, which
// Claude Code spends with /limit-reset. The usage endpoint lists them when
// asked for its "cedar_ember" block, and only for the Claude Code surface
// (the claude-cli user agent Mainspring already sends). Spending one is a
// claim on the organization.
const (
	resetsURL     = usageURL + "?cedar_ember=1&skip_spend=1"
	resetsProgram = "cedar_ember"
)

// claimURL is where a reset is spent.
func claimURL(orgID string) string {
	return "https://api.anthropic.com/api/organizations/" + orgID + "/reset_rate_limits"
}

var (
	grantIDPattern = regexp.MustCompile(`^[a-z0-9_-]{1,40}$`)
	orgIDPattern   = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
)

func init() {
	sub.RegisterResets(domain.ProviderClaude, sub.ResetAPI{Read: ReadResets, Use: UseReset, Verdict: parseClaim})
}

func oauthHeaders(credential domain.Credential) map[string]string {
	return map[string]string{
		"Authorization":  "Bearer " + credential.Tokens.AccessToken,
		"Content-Type":   "application/json",
		"anthropic-beta": oauthBeta,
		"Accept":         "application/json, text/plain, */*",
		"User-Agent":     ua,
		"Cache-Control":  "no-cache",
	}
}

func ReadResets(ctx context.Context, credential domain.Credential) (domain.Resets, error) {
	body, err := getJSON(ctx, resetsURL, oauthHeaders(credential))
	if err != nil {
		return domain.Resets{}, err
	}
	return ParseResets(sub.AsMap(body)["cedar_ember"]), nil
}

// ParseResets reads the cedar_ember block. An account that isn't offered
// resets holds none.
func ParseResets(raw any) domain.Resets {
	out := domain.Resets{Grants: []domain.Reset{}}
	m := sub.AsMap(raw)
	if m["eligible"] != true {
		return out
	}
	for _, item := range translate.AsArr(m["grants"]) {
		g := sub.AsMap(item)
		id := sub.AsStr(g["id"])
		left, _ := sub.Num(g["resets_left"])
		if !grantIDPattern.MatchString(id) || left < 1 {
			continue
		}
		r := domain.Reset{
			ID:        id,
			Label:     grantLabel(g),
			Left:      int(left),
			ExpiresAt: sub.UnixMaybe(g["ends_at"]),
			Clears:    limitLabels(g["clears"]),
			Usable:    g["usable_now"] == true && g["paused"] != true,
		}
		if !r.Usable {
			r.Blocked = blockedReason(g)
		}
		out.Grants = append(out.Grants, r)
	}
	return out
}

func grantLabel(g map[string]any) string {
	if l := strings.TrimSpace(sub.AsStr(g["label"])); l != "" {
		return l
	}
	switch sub.AsStr(g["type"]) {
	case "session":
		return "5-hour reset"
	case "weekly":
		return "Weekly reset"
	case "full":
		return "Full reset"
	}
	return "Reset"
}

// limitLabels names Claude's limit keys the way the Limits list does.
func limitLabels(v any) []string {
	var out []string
	for _, item := range translate.AsArr(v) {
		key := sub.AsStr(item)
		for _, w := range claudeWindows {
			if w.key == key {
				out = append(out, w.label)
				break
			}
		}
	}
	return out
}

var countedLabel = regexp.MustCompile(`^(\d+) (day|hour|minute)s?(.*)$`)

// limitNoun turns a limit's label into the form that goes before "limit":
// "5 hours" becomes "5-hour".
func limitNoun(label string) string {
	return countedLabel.ReplaceAllString(label, "$1-$2$3")
}

func blockedReason(g map[string]any) string {
	if g["paused"] == true {
		return "Anthropic has paused it"
	}
	switch reason := sub.AsStr(g["unavailable_reason"]); {
	case reason == "cooldown":
		return "A reset was used recently, so this one has to wait"
	case reason == "needs_limit":
		return "It can be used once the account hits a limit"
	case reason == "cannot_clear":
		return "It doesn't refill the limit that's out"
	case strings.HasPrefix(reason, "blocked_"):
		if names := limitLabels(g["blocking"]); len(names) > 0 {
			for i, n := range names {
				names[i] = limitNoun(n)
			}
			return "It doesn't refill the " + strings.Join(names, " and ") + " limit, which is out"
		}
		return "It doesn't refill the limit that's out"
	}
	if g["use_requires_limit"] == true {
		return "It can be used once the account hits a limit"
	}
	return "Anthropic doesn't offer it right now"
}

func UseReset(ctx context.Context, credential domain.Credential, resetID, requestID string) (sub.Used, error) {
	if !grantIDPattern.MatchString(resetID) {
		return sub.Used{}, &sub.UseError{Code: "bad_request", Message: "Pick which reset to use"}
	}
	headers := oauthHeaders(credential)
	profile, err := getJSON(ctx, profileURL, headers)
	if err != nil {
		return sub.Used{}, &sub.NotSentError{Err: fmt.Errorf("couldn't read which organization the account belongs to: %w", err)}
	}
	org := sub.AsStr(sub.AsMap(sub.AsMap(profile)["organization"])["uuid"])
	if !orgIDPattern.MatchString(org) {
		return sub.Used{}, &sub.NotSentError{Err: fmt.Errorf("Anthropic didn't say which organization the account belongs to")}
	}
	body := map[string]any{"program": resetsProgram, "grant_id": resetID, "request_id": requestID}
	res, err := provider.PostJSON(ctx, claimURL(org), body, headers)
	if err != nil {
		return sub.Used{}, err
	}
	out, raw, err := provider.ReadJSON(res)
	if err != nil {
		return sub.Used{}, err
	}
	if res.StatusCode == 429 {
		return sub.Used{}, &sub.UseError{Code: "not_now", Message: "Anthropic is limiting how often resets can be used. Try again in a few minutes"}
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return sub.Used{}, fmt.Errorf("Anthropic answered %d: %s", res.StatusCode, snippetOf(raw))
	}
	return parseClaim(out)
}

func parseClaim(raw any) (sub.Used, error) {
	m := sub.AsMap(raw)
	switch result := sub.AsStr(m["result"]); result {
	case "reset":
		return sub.Used{Cleared: limitLabels(m["cleared"])}, nil
	case "not_limited":
		return sub.Used{}, &sub.UseError{Code: "nothing_to_reset", Message: "Anthropic says none of its limits are used, so nothing was reset"}
	case "already_used":
		return sub.Used{}, &sub.UseError{Code: "no_reset", Message: "Anthropic says that reset was already used"}
	case "cooldown":
		return sub.Used{}, &sub.UseError{Code: "not_now", Message: "Anthropic says a reset was used too recently. Try again later"}
	case "ineligible":
		return sub.Used{}, &sub.UseError{Code: "ineligible", Message: "Anthropic says this account can't use that reset"}
	case "unavailable":
		return sub.Used{}, &sub.UseError{Code: "unavailable", Message: "Anthropic couldn't use the reset right now. Try again later"}
	default:
		// Not a refusal: the reset may be used.
		return sub.Used{}, fmt.Errorf("Anthropic answered with %q, which Mainspring doesn't know", result)
	}
}

func snippetOf(raw []byte) string {
	s := strings.TrimSpace(string(raw))
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}
