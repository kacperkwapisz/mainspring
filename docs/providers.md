---
title: Accounts and providers
summary: What each provider needs to sign in, what Mainspring does with the account, and how to sign in again.
---

Add accounts from **Add account** on the Pool page. Each sign-in is stored encrypted, and Mainspring refreshes it in the background before it expires, one account at a time.

| Provider | How you sign in | Notes |
|---|---|---|
| Claude | Sign in with your Claude account in the browser | Each account's limits show live |
| Codex | Sign in with ChatGPT in the browser | Each account's limits show live |
| Grok | Enter a code at x.ai | |
| Cursor | Sign in with Cursor, or paste an API key | Backs up Claude and Codex unless prefixed |
| OpenCode Go | Paste the API key your plan covers | Each account's limits show live; models show as `opencode-go/<id>` |
| OpenCode Console | Paste a service account key | Models show as `opencode/<id>` |
| OpenAI-compatible | A base URL and an optional key | OpenRouter, Groq, a local llama.cpp; models show as `<source>/<id>` |

## Claude and Codex sign-in

Both open the provider's own sign-in page in a new tab. When Mainspring runs on the machine you're using, the tab hands the sign-in back by itself. When it runs elsewhere:

- **Claude** shows a code after you approve. Paste it into the panel.
- **Codex** ends on a page that can't load. Copy that page's whole address into the panel.

Signing in again with an account that's already in the pool updates it instead of adding a second copy.

## OpenCode Go

OpenCode Go is OpenCode's subscription. OpenCode Console is pay as you go, with its own models, so the two are separate accounts in Mainspring even when they use the same key.

Create the key in OpenCode Console, from the account menu under **API keys**. On Go and Go Plus, use the subscriber's own key or a service account key. On Go Teams, use a member's personal key, because service accounts aren't covered. Mainspring checks the key against your plan before it adds it.

- **Models**: Mainspring lists the text models OpenCode offers on Go. Some are off until you allow them in OpenCode Console under **Settings → Privacy**. Until then OpenCode refuses them, and its message reaches your tool.
- **Limits**: your paid models share one allowance with a 5-hour, a weekly and a monthly limit. When one runs out, Mainspring rests the account until it resets, free models included. It does this even with **Use balance** on in OpenCode Console. Mainspring reads these limits every 30 minutes, so with **Use balance** on, requests can use your balance until the next read.
- **Sessions**: OpenCode refuses Go requests that don't name their conversation. Mainspring passes on the session ID your tool sends. For a tool that sends none, it makes one from your key and the conversation's first message, so it stays the same on every turn.
- **Which tools**: OpenCode means Go for coding agents and [watches for abuse](https://opencode.ai/docs/console/go/#where-can-i-use-it). It sees your tool's own `User-Agent`, or `mainspring/<version>` when the tool sends none. In your own scripts, set one that names the script, like `my-agent/1.0`, not an HTTP library's default. OpenCode blocks some of those, such as `Python-urllib`.
- **Free models**: the contributor models on Go cost nothing, but their providers train on what you send. OpenCode refuses them until you allow that under **Settings → Privacy**.

## OpenCode Console free models

OpenCode Console has free models, like `opencode/big-pickle`. OpenCode serves them [only to its own app](https://opencode.ai/docs/console/api/inference/), so they work when you [connect OpenCode to Mainspring](connect.md#opencode), and it refuses them from other tools. A refusal rests only that model. The account's other models keep working.

## Names


Accounts are named by their email, or by their provider when a key doesn't say whose it is. Rename one from its detail panel; a name you choose stays.

## Signing in again

When a provider rejects an account's refresh token (a password change, a revoked session), the account shows **Needs sign-in** and stops taking requests. Choose **Sign in again** on its row.

## Out of rotation

Turn **In rotation** off on an account to keep it out of routing without removing it. Its limits still update.

## Removing

Removing an account deletes its stored sign-in. It doesn't sign the account out at the provider.
