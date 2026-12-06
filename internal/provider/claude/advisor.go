package claude

import (
	"strings"

	"github.com/kacperkwapisz/mainspring/internal/translate"
)

// refusesAdvisorResults reports whether Claude refused a request because its
// history holds advisor results it can't read. They are tied to the account
// that produced them, so a session that moved to another account gets this.
// The wording is what Claude Code 2.1.337 matches before it strips them.
func refusesAdvisorResults(body any) bool {
	msg := translate.AsStr(translate.AsMap(translate.AsMap(body)["error"])["message"])
	return strings.Contains(msg, "Advisor tool result content could not be processed") ||
		strings.Contains(msg, "found in advisor_tool_result blocks")
}

// isAdvisorBlock reports whether a content block is advisor state: a result,
// or the advisor call it answers. Claude Code strips the two together.
func isAdvisorBlock(block any) bool {
	b := translate.AsMap(block)
	switch translate.AsStr(b["type"]) {
	case "advisor_tool_result":
		return true
	case "server_tool_use":
		return translate.AsStr(b["name"]) == "advisor"
	}
	return false
}

// withoutAdvisorBlocks returns a copy of body with the advisor blocks removed
// from its messages, and whether there were any. A message left with no
// content goes too, since Claude refuses an empty one.
func withoutAdvisorBlocks(body any) (any, bool) {
	found := false
	for _, m := range translate.AsArr(translate.AsMap(body)["messages"]) {
		for _, c := range translate.AsArr(translate.AsMap(m)["content"]) {
			if isAdvisorBlock(c) {
				found = true
			}
		}
	}
	if !found {
		return body, false
	}
	out := translate.AsMap(translate.CloneJSON(body))
	var messages []any
	for _, raw := range translate.AsArr(out["messages"]) {
		m := translate.AsMap(raw)
		content, ok := m["content"].([]any)
		if !ok {
			messages = append(messages, raw)
			continue
		}
		var kept []any
		for _, c := range content {
			if !isAdvisorBlock(c) {
				kept = append(kept, c)
			}
		}
		if len(kept) == 0 && len(content) > 0 {
			continue
		}
		m["content"] = kept
		messages = append(messages, m)
	}
	out["messages"] = messages
	return out, true
}
