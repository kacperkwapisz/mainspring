package claude

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/provider"
	"github.com/kacperkwapisz/mainspring/internal/sub"
	"github.com/kacperkwapisz/mainspring/internal/translate"
)

const (
	usageURL   = "https://api.anthropic.com/api/oauth/usage"
	profileURL = "https://api.anthropic.com/api/oauth/profile"
)

func init() { sub.Register(domain.ProviderClaude, FetchSub) }

func FetchSub(ctx context.Context, credential domain.Credential) (sub.Snapshot, error) {
	headers := oauthHeaders(credential)
	var (
		usage    any
		usageErr error
		profile  any
		wg       sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		usage, usageErr = getJSON(ctx, usageURL, headers)
	}()
	go func() {
		defer wg.Done()
		profile, _ = getJSON(ctx, profileURL, headers)
	}()
	wg.Wait()
	if usageErr != nil {
		return sub.Snapshot{}, usageErr
	}
	return ParseSub(usage, profile), nil
}

func getJSON(ctx context.Context, rawURL string, headers map[string]string) (any, error) {
	res, err := provider.GetJSON(ctx, rawURL, headers)
	if err != nil {
		return nil, err
	}
	body, _, err := provider.ReadJSON(res)
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, sub.HTTPError("Anthropic", res)
	}
	return body, nil
}

func ParseSub(usage, profile any) sub.Snapshot {
	u := sub.AsMap(usage)
	account := sub.AsMap(sub.AsMap(profile)["account"])
	snap := sub.Snapshot{Plan: claudePlan(profile), Email: sub.AsStr(account["email"]), Account: sub.AsStr(account["uuid"])}
	if extra := sub.AsMap(u["extra_usage"]); extra["is_enabled"] == true {
		used, _ := sub.Num(extra["used_credits"])
		limit, _ := sub.Num(extra["monthly_limit"])
		snap.Note = fmt.Sprintf("$%.2f / $%.2f extra", used/100, limit/100)
	}
	seen := map[string]bool{}
	for _, w := range claudeWindows {
		raw := u[w.key]
		m := sub.AsMap(raw)
		if len(m) == 0 || seen[w.id] {
			continue
		}
		used, ok := percent(m, "utilization")
		if !ok {
			continue
		}
		seen[w.id] = true
		snap.Windows = append(snap.Windows, sub.Window{
			ID: w.id, Label: w.label, UsedPercent: sub.Ptr(used), ResetsAt: sub.UnixMaybe(m["resets_at"]),
		})
	}
	if fable := fableWindow(u); fable != nil {
		replaced := false
		for i, w := range snap.Windows {
			if w.ID == "seven-day-fable" {
				snap.Windows[i] = *fable
				replaced = true
				break
			}
		}
		if !replaced {
			snap.Windows = append(snap.Windows, *fable)
		}
	}
	snap.Windows = append(snap.Windows, promoWindows(u)...)
	return snap
}

// percent reads a usage row's percentage, preferring the precise value the
// endpoint sends next to the rounded one.
func percent(m map[string]any, key string) (float64, bool) {
	for _, k := range []string{"percent_precise", key + "_precise", key} {
		if v, ok := sub.Num(m[k]); ok {
			return sub.ClampPercent(v), true
		}
	}
	return 0, false
}

// fablePromo is the promo Claude Code leaves out of its promo credits list.
const fablePromo = "model_promo_fable"

// promoWindows turns live promo credits into windows, under the label Claude
// Code's /usage shows. Ended ones arrive in ended_promo_credits and are left
// out. The ids carry a promo- prefix, which marks them soft for routing.
func promoWindows(u map[string]any) []sub.Window {
	var out []sub.Window
	for _, raw := range translate.AsArr(u["promo_credits"]) {
		m := sub.AsMap(raw)
		id, label := sub.AsStr(m["program_id"]), strings.TrimSpace(sub.AsStr(m["label"]))
		used, ok := percent(m, "utilization")
		if id == "" || id == fablePromo || label == "" || !ok {
			continue
		}
		w := sub.Window{ID: "promo-" + id, Label: label, UsedPercent: sub.Ptr(used), ResetsAt: sub.UnixMaybe(m["resets_at"])}
		if limit, ok := sub.Num(m["limit_dollars"]); ok {
			spent, _ := sub.Num(m["used_dollars"])
			w.Detail = fmt.Sprintf("$%.2f / $%.2f", spent, limit)
		}
		out = append(out, w)
	}
	return out
}

// claudeWindows names the usage endpoint's limit keys. Claude Code calls
// seven_day_overage_included the "Fable limit" (header key 7d_oi), the same
// weekly limit iguana_necktie and the Fable row of limits[] report, so all
// three are one window. seven_day_omelette is Claude Design's weekly limit
// (Omelette is the Claude Design service); Claude Code names no label for it.
var claudeWindows = []struct{ key, id, label string }{
	{"five_hour", "five-hour", "5 hours"},
	{"seven_day", "seven-day", "7 days"},
	{"seven_day_overage_included", "seven-day-fable", "7-day Fable"},
	{"seven_day_oauth_apps", "seven-day-oauth-apps", "7-day OAuth apps"},
	{"seven_day_opus", "seven-day-opus", "7-day Opus"},
	{"seven_day_sonnet", "seven-day-sonnet", "7-day Sonnet"},
	{"seven_day_cowork", "seven-day-cowork", "7-day Cowork"},
	{"seven_day_omelette", "seven-day-omelette", "7-day Design"},
	{"iguana_necktie", "seven-day-fable", "7-day Fable"},
}

func fableWindow(u map[string]any) *sub.Window {
	var pick map[string]any
	for _, raw := range translate.AsArr(u["limits"]) {
		m := sub.AsMap(raw)
		kind := strings.ToLower(sub.AsStr(m["kind"]))
		model := strings.ToLower(sub.AsStr(sub.AsMap(sub.AsMap(m["scope"])["model"])["display_name"]))
		// "Fable", "Fable 5", "Fable 5.2": every Fable version shares the weekly Fable limit.
		if kind != "weekly_scoped" || !strings.HasPrefix(model, "fable") {
			continue
		}
		if _, ok := percent(m, "percent"); !ok {
			continue
		}
		if m["is_active"] == true || pick == nil {
			pick = m
			if m["is_active"] == true {
				break
			}
		}
	}
	if pick == nil {
		return nil
	}
	used, _ := percent(pick, "percent")
	return &sub.Window{ID: "seven-day-fable", Label: "7-day Fable", UsedPercent: sub.Ptr(used), ResetsAt: sub.UnixMaybe(pick["resets_at"])}
}

func claudePlan(profile any) string {
	p := sub.AsMap(profile)
	account := sub.AsMap(p["account"])
	org := sub.AsMap(p["organization"])
	if flag(account["has_claude_max"]) {
		return "Max"
	}
	if flag(account["has_claude_pro"]) {
		return "Pro"
	}
	if strings.EqualFold(sub.AsStr(org["organization_type"]), "claude_team") && strings.EqualFold(sub.AsStr(org["subscription_status"]), "active") {
		return "Team"
	}
	if account["has_claude_max"] == false && account["has_claude_pro"] == false {
		return "Free"
	}
	return ""
}

func flag(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		s := strings.ToLower(strings.TrimSpace(t))
		return s == "true" || s == "1" || s == "yes"
	case float64:
		return t != 0
	default:
		return false
	}
}
