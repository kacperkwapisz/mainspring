package codex

import (
	"context"
	"fmt"
	"strings"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/provider"
	"github.com/kacperkwapisz/mainspring/internal/sub"
	"github.com/kacperkwapisz/mainspring/internal/translate"
)

// Codex rate-limit reset credits: the ones under ChatGPT's Settings → Usage →
// Usage limit resets. The list says how many the account holds and when each
// expires; consuming one refills the account's limits.
const (
	resetCreditsURL = "https://chatgpt.com/backend-api/wham/rate-limit-reset-credits"
	consumeURL      = resetCreditsURL + "/consume"
)

func init() {
	sub.RegisterResets(domain.ProviderCodex, sub.ResetAPI{Read: ReadResets, Use: UseReset, Verdict: parseConsume})
}

func backendHeaders(credential domain.Credential) map[string]string {
	headers := map[string]string{
		"Authorization": "Bearer " + credential.Tokens.AccessToken,
		"Accept":        "application/json",
		"Originator":    Originator,
		"User-Agent":    UserAgent,
	}
	if id := accountID(credential); id != "" {
		headers["ChatGPT-Account-Id"] = id
	}
	return headers
}

func ReadResets(ctx context.Context, credential domain.Credential) (domain.Resets, error) {
	res, err := provider.GetJSON(ctx, resetCreditsURL, backendHeaders(credential))
	if err != nil {
		return domain.Resets{}, err
	}
	body, _, err := provider.ReadJSON(res)
	if err != nil {
		return domain.Resets{}, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return domain.Resets{}, sub.HTTPError("OpenAI", res)
	}
	return ParseResets(body, nowMs()), nil
}

// ParseResets reads the credit list. Codex spends whichever credit it picks,
// so the credits show as one kind: how many there are and when the first of
// them expires.
func ParseResets(raw any, now int64) domain.Resets {
	m := sub.AsMap(raw)
	var first *int64
	supported := 0
	listed := translate.AsArr(m["credits"])
	for _, item := range listed {
		c := sub.AsMap(item)
		if c["is_supported_by_plan"] == false || spentCredit(sub.AsStr(c["status"])) {
			continue
		}
		exp := sub.UnixMaybe(c["expires_at"])
		if exp != nil && *exp <= now {
			continue
		}
		supported++
		if exp != nil && (first == nil || *exp < *first) {
			first = exp
		}
	}
	left := supported
	if n, ok := sub.Num(m["available_count"]); ok && (len(listed) == 0 || int(n) < left) {
		left = int(n)
	}
	if left <= 0 {
		return domain.Resets{Grants: []domain.Reset{}}
	}
	return domain.Resets{Grants: []domain.Reset{{Label: "Reset", Left: left, ExpiresAt: first, Usable: true}}}
}

// spentCredit reports whether a credit's status says it can't be spent any more.
func spentCredit(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "redeemed", "consumed", "used", "expired", "revoked":
		return true
	}
	return false
}

func UseReset(ctx context.Context, credential domain.Credential, resetID, requestID string) (sub.Used, error) {
	body := map[string]any{"redeem_request_id": requestID}
	if resetID != "" {
		body["credit_id"] = resetID
	}
	res, err := provider.PostJSON(ctx, consumeURL, body, backendHeaders(credential))
	if err != nil {
		return sub.Used{}, err
	}
	out, raw, err := provider.ReadJSON(res)
	if err != nil {
		return sub.Used{}, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return sub.Used{}, fmt.Errorf("OpenAI answered %d: %s", res.StatusCode, snippet(raw))
	}
	return parseConsume(out)
}

// parseConsume reads the verdict from the body: Codex answers 200 when it
// refuses too.
func parseConsume(raw any) (sub.Used, error) {
	m := sub.AsMap(raw)
	switch code := sub.AsStr(m["code"]); code {
	case "reset":
		return sub.Used{Cleared: resetWindows(m["windows_reset"])}, nil
	case "already_redeemed":
		return sub.Used{Cleared: resetWindows(m["windows_reset"]), Replayed: true}, nil
	case "nothing_to_reset":
		return sub.Used{}, &sub.UseError{Code: "nothing_to_reset", Message: "None of its limits are used, so there was nothing to reset. The credit wasn't spent"}
	case "no_credit":
		return sub.Used{}, &sub.UseError{Code: "no_reset", Message: "It has no reset credits left"}
	default:
		// Not a refusal: the credit may be spent.
		return sub.Used{}, fmt.Errorf("OpenAI answered with %q, which Mainspring doesn't know", code)
	}
}

// resetWindows names the windows a consume refilled. Its shape isn't
// documented, so it takes names from strings or objects alike.
func resetWindows(v any) []string {
	var out []string
	for _, item := range translate.AsArr(v) {
		name := sub.AsStr(item)
		if name == "" {
			m := sub.AsMap(item)
			name = sub.AsStr(sub.FirstMap(m, "label", "name", "window", "limit_name"))
		}
		if name != "" {
			out = append(out, windowLabel(name))
		}
	}
	return out
}

func windowLabel(name string) string {
	switch strings.ToLower(name) {
	case "primary", "primary_window", "five_hour", "5h":
		return "5 hours"
	case "secondary", "secondary_window", "weekly", "seven_day", "7d":
		return "7 days"
	}
	return name
}

func snippet(raw []byte) string {
	s := strings.TrimSpace(string(raw))
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}
