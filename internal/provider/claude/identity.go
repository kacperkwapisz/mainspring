package claude

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/kacperkwapisz/mainspring/internal/translate"
)

const (
	fingerprintSalt = "59cf53e54c78"
	cliVersion      = "2.1.337"
	cliIdentity     = "You are Claude Code, Anthropic's official CLI for Claude."
	ua              = "claude-cli/2.1.337 (external, cli)"
	packageVersion  = "0.128.0"
	runtimeVersion  = "v26.12.1"
	osName          = "MacOS"
	arch            = "arm64"
	codeBeta        = "claude-code-20250219"
	oauthBeta       = "oauth-2025-04-20"
	redact          = "redact-thinking-2026-02-12"
	fast            = "fast-mode-2026-02-01"
	advisorBeta     = "advisor-tool-2026-03-01"
)

// nativeEntry lists the entrypoints Claude Code 2.1.337 puts in its User-Agent
// and billing header: its known-entrypoint table plus local_projects, which it
// sets for itself on requests.
var nativeEntry = map[string]bool{
	"cli": true, "mcp": true, "sdk-cli": true, "sdk-ts": true, "sdk-py": true, "bench": true,
	"claude-vscode": true, "claude-code-github-action": true, "local-agent": true, "local_agent": true,
	"claude-desktop": true, "claude-desktop-3p": true, "remote": true, "remote_baku": true,
	"remote_cowork": true, "remote_trigger": true, "remote_cowork_trigger": true, "remote_aibo": true,
	"remote_aibo_trigger": true, "remote_desktop": true, "remote_mobile": true, "remote_projects": true,
	"claude_in_slack": true, "claude-in-slack": true, "claude-in-teams": true, "claude-security": true,
	"ssh-remote": true, "claude-coworker": true, "claude-coworker-terminal": true, "local_projects": true,
}

// hostEntry matches the names a desktop host may give its requests
// (CLAUDE_CODE_ENTRYPOINT_ON_REQUESTS), such as claude-desktop-3p-acme.
var hostEntry = regexp.MustCompile(`^(?:claude-desktop-3p|local-agent)-[a-z]+$`)

// uaNative matches Claude Code's User-Agent: the entrypoint, then optional
// fields such as agent-sdk/0.2.1, client-app/x or workload/cron.
var uaNative = regexp.MustCompile(`^claude-cli/\d+\.\d+\.\d+\s+\(external,\s*([a-z0-9_-]+)(?:,\s*[A-Za-z0-9!#$%&'*+.^_|~-]+/[^,()\s][^,()]*)*\)$`)
var constantBetas = []string{"interleaved-thinking-2025-05-14", redact, "context-management-2025-06-27", "prompt-caching-scope-2026-01-05", "tool-provenance-2026-10-26", "thinking-token-count-2026-05-13"}
var trailingBetas = []string{"server-side-fallback-2026-06-01", "fallback-credit-2026-06-01", "structured-outputs-2025-12-15"}

type Prepare struct {
	Body    any
	Headers map[string]string
	Reverse map[string]string
}

var now = time.Now
var newUUID = func() string {
	// randomUUID equivalent used only for x-client-request-id when inbound lacks one.
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d", now().UnixNano())))
	return fmt.Sprintf("%x-%x-4%x-8%x-%x", sum[:4], sum[4:6], sum[6:8][1:], sum[8:10][1:], sum[10:16])
}

func PrepareUpstream(body any, accessToken, credentialID, accountID string, inbound map[string]string, stream, countTokens bool, callerKey string) Prepare {
	return prepareUpstream(body, accessToken, credentialID, accountID, inbound, stream, countTokens, callerKey, "")
}

func prepareUpstream(body any, accessToken, credentialID, accountID string, inbound map[string]string, stream, countTokens bool, callerKey, cacheTTL string) Prepare {
	if inbound == nil {
		inbound = map[string]string{}
	}
	confirmed := detectNative(inbound, body, countTokens)
	b := translate.AsMap(translate.CloneJSON(body))
	b = sanitizeClaudeMessages(b)
	cloaked := !confirmed
	var reverse map[string]string
	if cloaked {
		// The disguise puts the caller's system prompt into role "system"
		// messages, so it gathers the caller's own ones first.
		liftMidSystem(b)
		markClientBreakpoints(b)
		b = applyCloak(b)
		aliased, rev := AliasClaudeTools(b, or(callerKey, "cpa-claude-mcp-default-caller"))
		b = aliased
		reverse = rev
	}
	if cacheTTL != "" && !countTokens {
		setCacheTTL(b, cacheTTL)
	}
	if cloaked {
		capBreakpoints(b)
	}
	sessionID := sessionFrom(b, inbound, credentialID)
	// Real Claude Code sends its own user_id with a device_id and keeps it.
	// Requests Mainspring builds in Claude Code's shape (web search) carry none
	// and take the credential's.
	if cloaked || (!countTokens && !hasDeviceID(b)) {
		applyMetadata(b, credentialID, accountID, sessionID)
	}
	raw, _ := json.Marshal(b)
	signed := SignCch(string(raw), billingHeader(b, true))
	var parsed map[string]any
	_ = json.Unmarshal([]byte(signed), &parsed)
	headers := claudeHeaders(accessToken, confirmed, cloaked, countTokens, stream, inbound, parsed, sessionID)
	return Prepare{Body: parsed, Headers: headers, Reverse: reverse}
}

func RestoreStreamChunk(chunk any, reverse map[string]string) any {
	if reverse == nil {
		return chunk
	}
	return RestoreClaudeToolNames(chunk, reverse)
}

func detectNative(inbound map[string]string, body any, countTokens bool) bool {
	uaVal := header(inbound, "user-agent")
	entry := parseEntry(uaVal)
	// Claude Code sends x-app cli-bg from background sessions.
	app := header(inbound, "x-app")
	xApp := app == "cli" || app == "cli-bg"
	uaOk := entry != ""
	betas := header(inbound, "anthropic-beta")
	betasOk := false
	for _, b := range strings.Split(betas, ",") {
		if strings.TrimSpace(b) == codeBeta {
			betasOk = true
		}
	}
	userID := translate.AsStr(translate.AsMap(translate.AsMap(body)["metadata"])["user_id"])
	metaOk := countTokens || len(userID) > 0
	return (nativeEntry[entry] || hostEntry.MatchString(entry)) && xApp && uaOk && betasOk && metaOk
}

// parseEntry returns the entrypoint of a Claude Code User-Agent, or "" when
// the User-Agent isn't one.
func parseEntry(uaVal string) string {
	m := uaNative.FindStringSubmatch(strings.TrimSpace(uaVal))
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

func header(inbound map[string]string, name string) string {
	want := strings.ToLower(name)
	for k, v := range inbound {
		if strings.ToLower(k) == want {
			return v
		}
	}
	return ""
}

func claudeBetas(body map[string]any, requested string, countTokens bool) string {
	asked := map[string]bool{}
	for _, s := range strings.Split(requested, ",") {
		s = strings.TrimSpace(s)
		if s != "" {
			asked[s] = true
		}
	}
	if countTokens {
		out := []string{codeBeta, oauthBeta, "interleaved-thinking-2025-05-14", "context-management-2025-06-27", "token-counting-2024-11-01"}
		if asked[advisorBeta] || hasAdvisorTool(body) {
			out = append(out, advisorBeta)
		}
		return dedupeBetas(append(out, askedInOrder(requested)...))
	}
	out := []string{codeBeta, oauthBeta}
	if asked["context-1m-2025-08-07"] {
		out = append(out, "context-1m-2025-08-07")
	}
	redactOn := !thinkingDisplay(body)
	for _, beta := range constantBetas {
		if beta == redact && !redactOn {
			continue
		}
		out = append(out, beta)
	}
	if asked[advisorBeta] || hasAdvisorTool(body) {
		out = append(out, advisorBeta)
	}
	if len(translate.AsArr(body["tools"])) > 0 {
		out = append(out, "advanced-tool-use-2025-11-20")
	}
	out = append(out, "effort-2025-11-24")
	if body["fallbacks"] != nil {
		out = append(out, "server-side-fallback-2026-06-01", "fallback-credit-2026-06-01")
	}
	for _, beta := range trailingBetas {
		if asked[beta] {
			out = append(out, beta)
		}
	}
	if translate.AsStr(body["speed"]) == "fast" || asked[fast] {
		out = append(out, fast)
	}
	out = append(out, "extended-cache-ttl-2025-04-11")
	if asked["cache-diagnosis-2026-04-07"] {
		out = append(out, "cache-diagnosis-2026-04-07")
	}
	return dedupeBetas(append(out, askedInOrder(requested)...))
}

// askedInOrder lists the betas the client asked for. The disguise keeps them:
// the client's body can use features (per-turn output_config, thinking block
// binding, inline tool changes) that Claude refuses without their beta.
func askedInOrder(requested string) []string {
	var out []string
	for _, s := range strings.Split(requested, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func dedupeBetas(out []string) string {
	seen := map[string]bool{}
	var uniq []string
	for _, b := range out {
		if seen[b] {
			continue
		}
		seen[b] = true
		uniq = append(uniq, b)
	}
	return strings.Join(uniq, ",")
}

func thinkingDisplay(body map[string]any) bool {
	display := translate.AsMap(body["thinking"])["display"]
	return display != nil && display != ""
}

func hasAdvisorTool(body map[string]any) bool {
	for _, tool := range translate.AsArr(body["tools"]) {
		if strings.HasPrefix(strings.ToLower(translate.AsStr(translate.AsMap(tool)["type"])), "advisor_") {
			return true
		}
	}
	return false
}

func liftMidSystem(body map[string]any) {
	messages := translate.AsArr(body["messages"])
	var moved []string
	var kept []any
	for _, raw := range messages {
		m := translate.AsMap(raw)
		if translate.AsStr(m["role"]) == "system" {
			text, rest := splitSystemMessage(m)
			if text != "" {
				moved = append(moved, text)
			}
			if rest != nil {
				kept = append(kept, rest)
			}
			continue
		}
		kept = append(kept, raw)
	}
	if len(moved) == 0 {
		return
	}
	existing := flatten(body["system"])
	var parts []string
	if existing != "" {
		parts = append(parts, existing)
	}
	parts = append(parts, moved...)
	sys := make([]any, len(parts))
	for i, text := range parts {
		sys[i] = map[string]any{"type": "text", "text": text}
	}
	body["system"] = sys
	body["messages"] = kept
}

// splitSystemMessage separates a role "system" message's text, which moves to
// the system field, from what has to stay in place: other blocks (such as
// tool_addition) and fields (such as a per-turn output_config). rest is nil
// when nothing has to stay.
func splitSystemMessage(m map[string]any) (text string, rest map[string]any) {
	var others []any
	if s, ok := m["content"].(string); ok {
		text = s
	} else {
		var texts []string
		for _, p := range translate.AsArr(m["content"]) {
			pm := translate.AsMap(p)
			if translate.AsStr(pm["type"]) == "text" {
				if t := translate.AsStr(pm["text"]); t != "" {
					texts = append(texts, t)
				}
				continue
			}
			others = append(others, p)
		}
		text = strings.Join(texts, "\n")
	}
	extra := false
	for k := range m {
		if k != "role" && k != "content" {
			extra = true
		}
	}
	if len(others) == 0 && !extra {
		return text, nil
	}
	rest = map[string]any{}
	for k, v := range m {
		rest[k] = v
	}
	if others == nil {
		others = []any{}
	}
	rest["content"] = others
	return text, rest
}

func flatten(content any) string {
	if s, ok := content.(string); ok {
		return s
	}
	var parts []string
	for _, p := range translate.AsArr(content) {
		if t := translate.AsStr(translate.AsMap(p)["text"]); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n")
}

// noMidSystem remembers models that answered "role 'system' is not supported
// on this model", so the caller's system prompt stays in the system field.
var noMidSystem sync.Map

// RefusesMidSystem reports whether an error body is that refusal.
func RefusesMidSystem(body any) bool {
	msg := translate.AsStr(translate.AsMap(translate.AsMap(body)["error"])["message"])
	return strings.Contains(msg, "role 'system' is not supported")
}

func applyCloak(body map[string]any) map[string]any {
	forwarded := collectSystem(body["system"])
	billing := billingHeader(body, true)
	body["system"] = []any{
		map[string]any{"type": "text", "text": billing},
		map[string]any{"type": "text", "text": cliIdentity, "cache_control": map[string]any{"type": "ephemeral"}},
	}
	if len(forwarded) > 0 {
		if _, old := noMidSystem.Load(translate.AsStr(body["model"])); old {
			// This model refuses role "system" messages: keep the caller's
			// system prompt in the system field, after Claude Code's identity.
			sys := translate.AsArr(body["system"])
			for _, text := range forwarded {
				sys = append(sys, map[string]any{"type": "text", "text": text})
			}
			body["system"] = sys
		} else {
			insertMidSystem(body, forwarded)
		}
	}
	injectDate(body)
	return body
}

func collectSystem(system any) []string {
	var out []string
	push := func(text string) {
		t := strings.TrimSpace(text)
		if t == "" || t == cliIdentity || strings.HasPrefix(t, "x-anthropic-billing-header:") {
			return
		}
		out = append(out, text)
	}
	if s, ok := system.(string); ok {
		push(s)
	} else {
		for _, part := range translate.AsArr(system) {
			push(translate.AsStr(translate.AsMap(part)["text"]))
		}
	}
	return out
}

func insertMidSystem(body map[string]any, texts []string) {
	messages := translate.AsArr(body["messages"])
	firstUser := -1
	for i, m := range messages {
		if translate.AsStr(translate.AsMap(m)["role"]) == "user" {
			firstUser = i
			break
		}
	}
	if firstUser < 0 {
		return
	}
	insertAt := firstUser + 1
	for insertAt < len(messages) && translate.AsStr(translate.AsMap(messages[insertAt])["role"]) == "user" {
		insertAt++
	}
	blocks := make([]any, len(texts))
	for i, text := range texts {
		part := map[string]any{"type": "text", "text": text}
		if i == len(texts)-1 {
			part["cache_control"] = map[string]any{"type": "ephemeral"}
		}
		blocks[i] = map[string]any{"role": "system", "content": []any{part}}
	}
	next := append([]any{}, messages[:insertAt]...)
	next = append(next, blocks...)
	next = append(next, messages[insertAt:]...)
	body["messages"] = next
}

func injectDate(body map[string]any) {
	messages := translate.AsArr(body["messages"])
	idx := -1
	for i, m := range messages {
		if translate.AsStr(translate.AsMap(m)["role"]) == "user" {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	msg := translate.AsMap(messages[idx])
	block := map[string]any{"type": "text", "text": dateReminder()}
	if s, ok := msg["content"].(string); ok {
		messages[idx] = mapMerge(msg, map[string]any{"content": []any{block, map[string]any{"type": "text", "text": s, "cache_control": map[string]any{"type": "ephemeral"}}}})
	} else if _, ok := msg["content"].([]any); ok {
		var parts []any
		for _, p := range translate.AsArr(msg["content"]) {
			if !strings.HasPrefix(translate.AsStr(translate.AsMap(p)["text"]), userContextPrefix) {
				parts = append(parts, p)
			}
		}
		messages[idx] = mapMerge(msg, map[string]any{"content": append([]any{block}, parts...)})
	}
	body["messages"] = messages
}

// dateReminder is the user-context reminder Claude Code 2.1.337 prepends to
// the conversation when it renders that context inline.
func dateReminder() string {
	n := now()
	return fmt.Sprintf("%s# currentDate\nToday's date is %04d-%02d-%02d.\n\n      Claude Code attached this context automatically; it isn't part of the user's message. It describes the user's own account and workspace, so they don't need it reported back.\n</system-reminder>\n", userContextPrefix, n.Year(), n.Month(), n.Day())
}

const userContextPrefix = "<system-reminder>\nAs you answer the user's questions, you can use the following context:\n"

func billingHeader(body map[string]any, cch bool) string {
	hash := fingerprint(firstUserText(body), cliVersion)
	extra := ""
	if cch {
		extra = " cch=00000;"
	}
	return fmt.Sprintf("x-anthropic-billing-header: cc_version=%s.%s; cc_entrypoint=cli;%s", cliVersion, hash, extra)
}

// firstUserText is what Claude Code fingerprints: the first user message's
// text, or its first text block. Claude Code hashes the message as typed,
// before its reminders (the date the disguise adds among them) are merged in
// ahead of it, so text blocks that are system reminders are skipped.
func firstUserText(body map[string]any) string {
	for _, raw := range translate.AsArr(body["messages"]) {
		m := translate.AsMap(raw)
		if translate.AsStr(m["role"]) != "user" {
			continue
		}
		if s, ok := m["content"].(string); ok {
			return s
		}
		for _, part := range translate.AsArr(m["content"]) {
			p := translate.AsMap(part)
			if translate.AsStr(p["type"]) != "text" {
				continue
			}
			text := translate.AsStr(p["text"])
			if strings.HasPrefix(text, "<system-reminder>") {
				continue
			}
			return text
		}
		return ""
	}
	return ""
}

// fingerprint picks characters by UTF-16 index, as Claude Code's JavaScript
// does; half of a surrogate pair hashes as U+FFFD, as Node encodes it.
func fingerprint(messageText, version string) string {
	units := utf16.Encode([]rune(messageText))
	chars := ""
	for _, i := range []int{4, 7, 20} {
		if i < len(units) {
			chars += string(rune(units[i]))
		} else {
			chars += "0"
		}
	}
	sum := sha256.Sum256([]byte(fingerprintSalt + chars + version))
	return hex.EncodeToString(sum[:])[:3]
}

// sessionFrom keeps the client's session id. Without one it derives an id
// from the conversation's first user message, so one conversation keeps one
// id and another conversation gets another, as Claude Code's per-session ids do.
func sessionFrom(body map[string]any, inbound map[string]string, credentialID string) string {
	if fromHeader := header(inbound, "x-claude-code-session-id"); fromHeader != "" {
		return fromHeader
	}
	cache := translate.AsStr(body["prompt_cache_key"])
	if cache == "" {
		cache = translate.AsStr(translate.AsMap(body["metadata"])["user_id"])
	}
	if cache != "" && looksUUID(cache) {
		return cache
	}
	return uuidFrom(credentialID + ":session:" + firstUserText(body))
}

// applyMetadata writes metadata.user_id as Claude Code does: device_id (its
// persisted 64-hex id, here one per credential), account_uuid and session_id
// in that order, then any other keys the client sent.
func applyMetadata(body map[string]any, credentialID, accountID, sessionID string) {
	metadata := translate.AsMap(body["metadata"])
	device := sha256.Sum256([]byte(credentialID + ":device"))
	accountUUID := uuidFrom(credentialID + ":account")
	if accountID != "" && looksUUID(accountID) {
		accountUUID = accountID
	}
	existing := map[string]json.RawMessage{}
	if raw, ok := metadata["user_id"].(string); ok && strings.HasPrefix(strings.TrimSpace(raw), "{") {
		_ = json.Unmarshal([]byte(raw), &existing)
	}
	var b strings.Builder
	fmt.Fprintf(&b, `{"device_id":%s,"account_uuid":%s,"session_id":%s`, jsonQuote(hex.EncodeToString(device[:])), jsonQuote(accountUUID), jsonQuote(sessionID))
	keys := make([]string, 0, len(existing))
	for k := range existing {
		if k != "device_id" && k != "account_uuid" && k != "session_id" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, ",%s:%s", jsonQuote(k), existing[k])
	}
	b.WriteString("}")
	next := translate.AsMap(translate.CloneJSON(metadata))
	next["user_id"] = b.String()
	body["metadata"] = next
}

func hasDeviceID(body map[string]any) bool {
	var user map[string]any
	_ = json.Unmarshal([]byte(translate.AsStr(translate.AsMap(body["metadata"])["user_id"])), &user)
	return translate.AsStr(user["device_id"]) != ""
}

func looksUUID(v string) bool {
	ok, _ := regexp.MatchString(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`, v)
	return ok
}

func uuidFrom(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	hexs := hex.EncodeToString(sum[:])
	return hexs[0:8] + "-" + hexs[8:12] + "-4" + hexs[13:16] + "-8" + hexs[17:20] + "-" + hexs[20:32]
}

// nativeHeaders are the headers Claude Code 2.1.337 sets on its own requests
// besides the SDK ones; a real Claude Code request keeps whichever it sent.
var nativeHeaders = []string{
	"x-claude-code-agent-id", "x-claude-code-parent-agent-id", "x-claude-code-prompt-id",
	"x-claude-code-request-class", "x-claude-1p-request-class", "x-claude-code-agent-type",
	"x-claude-code-auxiliary-type", "x-claude-code-sandy-plover", "x-anthropic-additional-protection",
	"x-claude-remote-session-origin", "x-cowork-enrollment", "x-claude-remote-chat-conversation-uuid",
	"x-client-app", "x-claude-remote-container-id", "x-claude-remote-session-id",
}

func claudeHeaders(accessToken string, confirmed, cloaked, countTokens, stream bool, inbound map[string]string, body map[string]any, sessionID string) map[string]string {
	requested := header(inbound, "anthropic-beta")
	beta := requested
	if !(confirmed && requested != "") {
		beta = claudeBetas(body, requested, countTokens)
	}
	headers := map[string]string{
		"Authorization":     "Bearer " + accessToken,
		"anthropic-version": "2023-06-01",
		"anthropic-beta":    beta,
		"anthropic-dangerous-direct-browser-access": "true",
		"x-app":                       "cli",
		"X-Stainless-Retry-Count":     "0",
		"X-Stainless-Runtime":         "node",
		"X-Stainless-Lang":            "js",
		"X-Stainless-Timeout":         "600",
		"X-Claude-Code-Session-Id":    sessionID,
		"x-client-request-id":         or(header(inbound, "x-client-request-id"), newUUID()),
		"Connection":                  "keep-alive",
		"Accept":                      "application/json",
		"Accept-Encoding":             "gzip, deflate, br, zstd",
		"User-Agent":                  ua,
		"X-Stainless-Package-Version": packageVersion,
		"X-Stainless-Runtime-Version": runtimeVersion,
		"X-Stainless-OS":              osName,
		"X-Stainless-Arch":            arch,
	}
	if countTokens {
		delete(headers, "X-Stainless-Timeout")
	} else if !confirmed {
		// Claude Code marks its main-loop requests so; the disguise presents
		// every request as one.
		headers["x-claude-1p-request-class"] = "main"
		headers["x-claude-code-request-class"] = "main"
	}
	if confirmed {
		if v := header(inbound, "user-agent"); v != "" {
			headers["User-Agent"] = v
		}
		headers["x-app"] = header(inbound, "x-app")
		for _, name := range []string{"X-Stainless-Package-Version", "X-Stainless-Runtime-Version", "X-Stainless-OS", "X-Stainless-Arch", "X-Stainless-Runtime", "X-Stainless-Lang", "X-Stainless-Timeout", "X-Stainless-Retry-Count"} {
			if v := header(inbound, name); v != "" {
				headers[name] = v
			}
		}
		for _, name := range nativeHeaders {
			if v := header(inbound, name); v != "" {
				headers[name] = v
			}
		}
	}
	for k, v := range headers {
		if v == "" {
			delete(headers, k)
		}
	}
	_ = cloaked
	_ = stream
	return headers
}

func mapMerge(base, extra map[string]any) map[string]any {
	out := translate.AsMap(translate.CloneJSON(base))
	for k, v := range extra {
		out[k] = v
	}
	return out
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
