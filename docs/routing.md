---
title: How routing works
summary: How Mainspring picks a provider and an account for each request, keeps sessions on one account, rests accounts that run out, and falls back.
---

## Provider

The model ID picks the provider:

| Model ID | Goes to |
|---|---|
| `claude-…` | Claude, then Cursor on retryable errors |
| `gpt-…`, `o1…`, `o3…`, `o4…` | Codex, then Cursor on retryable errors |
| `grok-…` | Grok (and Cursor's Grok, when Grok fallback is on) |
| `composer-…`, `gemini-…`, `kimi-…`, `…-fast`, `cursor/…` | Cursor |
| `opencode-go/…` | OpenCode Go |
| `opencode/…` | OpenCode Console |
| `<source>/…` | That OpenAI-compatible source |

With **Prefix models with cursor/** on (**Settings → Cursor**), Cursor answers only to `cursor/…` IDs and stops backing up Claude and Codex. A model you [turn off](models.md) is refused, fallback included.

## Account

Within a provider, Mainspring picks an account in this order:

1. **The account the session already uses**, while the session has sent a request within the last hour. Staying on one account keeps the provider's prompt cache warm, which makes long sessions faster and cheaper on your limits. Change the hour under **Settings → Routing**.
2. **Otherwise the account whose longest limit resets soonest** and still has reserve left, so quota you've paid for gets used before it resets.
3. **Accounts whose limits Mainspring hasn't read yet**, oldest first.

Accounts that are out of rotation, waiting for you to sign in again, or resting after a limit are skipped.

### Sessions

Mainspring recognises a session from what the tool sends: Claude Code's session ID, Codex's thread ID, a `session_id`, `prompt_cache_key` or `conversation_id` in the body, or an `X-Session-ID` or `x-opencode-session` header. Requests without any of these are routed one by one.

On Claude, Mainspring keeps the prompt cache for an hour when the tool sets no cache time itself. Claude's default is five minutes, and Claude Code asks for an hour only when it signs in to Claude itself, so a pause of more than five minutes would otherwise write the whole prompt again. An hour-long write costs 2× the input price instead of 1.25×, so it pays off once the cache is read about twice. This applies to every Claude request except one-off ones, like a single message without tools, which keep five minutes. A tool that sets its own cache time keeps it, on a block or on the whole request (automatic caching). Turn it off with **Keep Claude's prompt cache for an hour** under **Settings → Routing**.

## Limits

Claude and Codex report each account's limits (a 5-hour window, a weekly one, sometimes per-model ones) with every response. Mainspring reads them as they come, and for accounts that haven't served a request in 30 minutes it asks the provider's usage endpoint instead. If that endpoint answers 429, Mainspring leaves it alone for 30 minutes. Providers add and rename windows over time; Mainspring follows whatever they report.

When an account hits a limit, the provider answers `429` with the time the window resets. Mainspring rests the account until then, moves the session to another account and records it in the activity log. When the window resets, the account comes back on its own.

OpenCode Go reports its limits only through its usage endpoint, so Mainspring reads them there every 30 minutes. When a request hits one first, OpenCode names the limit and its reset time, and Mainspring rests the account until then. A limit on a single model, such as a free one, rests only that model.

Some Claude limits cover only some models, such as the weekly Fable limit. When one of those runs out while the account's own weekly limit still has room, Mainspring rests only the model that was refused on that account, and the account keeps serving other models. The account's page lists each resting model and when it's back.

Claude's advisor results only work on the account that produced them. When Claude refuses a moved session's request because of them, Mainspring sends it again once, on the same account, without the advisor calls and results. Claude Code does this itself, so its requests come back to it as Claude answered.

If every account of a provider is resting, or resting for the model asked for, clients get `429` with `Retry-After` set to when the first one is back. Accounts waiting for you to sign in again have no time to wait for, so the message counts them, and when they're all that's left clients get `503` instead.

Live promo credits on a Claude account show up as extra rows under its limits. They never stop the account from serving.

## Resets

Some Claude and Codex accounts hold resets: Claude's limit resets (under **Settings → Usage** on claude.ai) and Codex's rate-limit reset credits. Spending one refills some or all of the account's limits early. Resets expire on a date the provider sets.

An account's page in the panel lists its resets, what each refills and when it expires. **Use** spends one after you confirm. A resting account also offers the reset that refills the limit that ran out. When a reset refills the limit an account ran out of, the account serves again straight away. Either way, Mainspring then reads its new limits. The [management key](usage.md#t3-code) can spend resets too.

Mainspring reads an account's resets every 6 hours, after you use one, and when you choose **Check now** if they're more than 10 minutes old. It also reads a Codex account's resets when its usage shows a different count. Anthropic answers only a few reads in a row before refusing for a while, so after a refusal Mainspring waits 30 minutes. Claude offers resets only to some accounts, and an account that isn't offered any shows none.

## Fallback

On a retryable error before any output has streamed, Mainspring tries the next account, then the fallback provider. Once a response has started streaming, it can't switch without the tool seeing a broken answer, so the error goes to the tool.
