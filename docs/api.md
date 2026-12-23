---
title: API
summary: Every endpoint Mainspring answers, what it needs and what comes back, with the error format.
---

Mainspring speaks the OpenAI Chat Completions, OpenAI Responses and Anthropic Messages APIs, so most clients work by changing their base URL. Paths below are relative to the panel's address.

## Authentication

Send a Mainspring key as `Authorization: Bearer sk-ms-…` or `x-api-key: sk-ms-…`. Create keys under **Keys**. A missing or revoked key gets `401`.

## Errors

Errors come back in the format of the endpoint you called, with a message that says what happened and what to change.

OpenAI-style endpoints:

```json
{ "error": { "type": "rate_limit_exceeded", "code": "rate_limit_exceeded", "message": "every Claude account is resting …" } }
```

`/v1/messages` uses Anthropic's shape and types (`invalid_request_error`, `authentication_error`, `permission_error`, `not_found_error`, `rate_limit_error`, `api_error`):

```json
{ "error": { "type": "rate_limit_error", "message": "every Claude account is resting …" } }
```

| Status | Means |
|---|---|
| `400` | The request is malformed, or `model` is missing |
| `401` | No key, or a revoked one |
| `403` | The key isn't allowed this provider or model |
| `404` | Unknown or turned-off model |
| `429` | Every account of the provider is resting (`Retry-After` says until when), or the key's daily cap is used up |
| `502`, `503` | The provider failed, or no account of it is connected |

## POST /v1/messages

The Anthropic Messages API. Claude models go to your Claude accounts; other models are translated to their provider and back. `stream: true` returns Anthropic's server-sent events.

```sh
curl https://mainspring.your-tailnet.ts.net/v1/messages \
  -H "x-api-key: $MAINSPRING_KEY" \
  -H "content-type: application/json" \
  -d '{"model":"claude-sonnet-5-5","max_tokens":256,
       "messages":[{"role":"user","content":"Hi"}]}'
```

Session affinity follows Claude Code's session ID or `metadata.user_id`; see [How routing works](routing.md#sessions).

## POST /v1/messages/count_tokens

Counts a Messages request's input tokens without running it. Same body as `/v1/messages`. Only Claude models can count. Codex, Grok and Cursor have no count endpoint, so a count for one of their models gets `400` `invalid_request_error` (for example "Codex can't count tokens; only Claude models support /v1/messages/count_tokens") and nothing is sent upstream. Counts aren't recorded on the Meter.

## POST /v1/chat/completions

The OpenAI Chat Completions API, for every provider. `stream: true` returns OpenAI's server-sent events.

Claude, Grok and Cursor have no `developer` role, so a `developer` message becomes their system prompt. Codex and OpenAI-compatible APIs get it as sent. On a Claude model that lists `efforts`, `reasoning_effort` becomes Claude's adaptive thinking at that effort (the nearest one the model takes; `minimal` counts as `low`, `none` turns thinking off). Claude models without efforts get a thinking budget instead. The Responses API's `reasoning.effort` works the same way.

```sh
curl https://mainspring.your-tailnet.ts.net/v1/chat/completions \
  -H "Authorization: Bearer $MAINSPRING_KEY" \
  -H "content-type: application/json" \
  -d '{"model":"gpt-5.6-terra","messages":[{"role":"user","content":"Hi"}]}'
```

## POST /v1/responses

The OpenAI Responses API, which Codex uses. Codex headers such as its turn state pass through.

`GET /v1/responses` with a WebSocket upgrade serves the same API over WebSockets, as Codex does with `supports_websockets = true`. Turn it off under **Settings → Routing** if you need to.

## POST /v1/responses/compact

Codex's compaction endpoint, passed through to your Codex accounts.

## POST /v1/images/generations

The OpenAI Images API, on the ChatGPT plans of your Codex accounts, or on a Google API key for [Google's models](#googles-image-models). Codex's own image tool uses the same plan, so its pictures cost no API credits. Each call goes to the Codex account your session uses (send the same session header as on chat requests), else to the one the router picks.

The body goes to ChatGPT as you sent it, and it answers in OpenAI's format with each picture as `b64_json`. If it answers `stream: true` with a stream, Mainspring passes the events on as they come.

- `model` is required. Send `gpt-image-2`, the model Codex's own image tool asks for. ChatGPT picks the image model itself, whatever `model` says: on Codex accounts that's GPT Image 2, not the Images 2.5 or 2.6 models the ChatGPT app uses.
- `size`, `quality`, `background`, `n` and `output_format` are passed on, but ChatGPT may not honour them. Check the `size` and `output_format` in its answer for what you got.

```sh
curl https://mainspring.your-tailnet.ts.net/v1/images/generations \
  -H "Authorization: Bearer $MAINSPRING_KEY" \
  -H "content-type: application/json" \
  -d '{"model":"gpt-image-2","prompt":"A red fox in the snow, watercolor","size":"1024x1024"}'
```

Image generation has its own quota on a ChatGPT plan, separate from chat:

- When an account answers `429` (out of image quota), or with a server error, the call moves to your next Codex account. The account keeps serving chat.
- An account resting because a chat limit ran out is still tried for images, after the others.
- Other errors, such as a `400` for a bad size or a `403` content refusal, come back to you as ChatGPT sent them, without trying another account.

Calls show on the Meter, with tokens when ChatGPT reports them.

### Google's image models

With a [Google API key](providers.md#google), a `model` that's one of Google's image models, such as `gemini-nano-banana-3`, runs on that key. [`/v1/models`](#get-v1models) lists the ones your key can use. Google bills each picture to the key.

```sh
curl https://mainspring.your-tailnet.ts.net/v1/images/generations \
  -H "Authorization: Bearer $MAINSPRING_KEY" \
  -H "content-type: application/json" \
  -d '{"model":"gemini-nano-banana-3","prompt":"A red fox in the snow, watercolor","size":"2048x2048"}'
```

Mainspring translates the request to Google's API and the answer back to OpenAI's format. What Google has no counterpart for gets a `400` that names the field, before anything is billed:

- `size` becomes one of Google's shapes (`1:1`, `3:2`, `2:3`, `4:3`, `3:4`, `5:4`, `4:5`, `16:9`, `9:16`, `21:9`, `4:1`, `1:4`, `8:1`, `1:8`) and sizes (512, 1K, 2K, 4K, 8K), so the picture is close to the size you asked for, not exactly it: `1536x1024` gives about 1248x832. The answer's `size` says what you got. Not every model makes every size; Nano Banana 2 Lite only makes 1K, and only Nano Banana 3 makes 8K.
- `background` and `output_format` (`png` or `jpeg`) are passed on. Only Nano Banana 3 makes transparent pictures.
- `quality`, `mask`, `stream` and `n` above 1 aren't supported.
- Mainspring asks Google not to store the request (`store: false`).

When Google refuses a key or answers `429`, the call moves to your next Google key.

## POST /v1/images/edits

Edits pictures or uses them as references. Same rules as `/v1/images/generations`, [Google's models](#googles-image-models) included. Send JSON with the pictures in `images` as `{"image_url": "data:image/png;base64,…"}` (or `{"file_id": …}`), or the multipart form OpenAI's SDKs send: Mainspring turns each `image` or `image[]` file, and a `mask` file, into a `data:` URL.

## GET /v1/models

Every model your accounts can serve, minus the ones you turned off, in OpenAI's list format with extra fields:

```json
{
  "object": "list",
  "data": [
    {
      "id": "claude-sonnet-5-5",
      "object": "model",
      "owned_by": "claude",
      "name": "Claude Sonnet 5.5",
      "context_length": 1000000,
      "max_output_tokens": 128000,
      "efforts": ["low", "medium", "high", "xhigh", "max"],
      "cost": {"input": 2, "output": 10, "cache_read": 0.1, "cache_write": 2.5},
      "api": "anthropic-messages"
    }
  ]
}
```

- `api` is the endpoint that keeps the model's own features, such as prompt caching and reasoning: `anthropic-messages` (`/v1/messages`), `openai-responses` (`/v1/responses`) or `openai-completions` (`/v1/chat/completions`). The other endpoints work too, translated. Image models have `openai-images` and work only at `/v1/images/*`; their `output_modalities` is `["image"]`.
- `cost` is the API list price in USD per million tokens, left out when Mainspring doesn't know it. `cost.tiers` lists higher rates that apply once a request's input passes `input_tokens_above` tokens. `cost.output_image` is the rate for a picture's output tokens. See [Prices](models.md#prices).

Needs a key.

## GET /v1/pool

The pool as a client sees it: every account with its status and limits, which one goes next, and the live sessions of the key you sent. The pi extension's `/mainspring` reads it. Needs a key, and answers `404` when **Share pool with keys** is off under **Settings → Keys**.

```json
{
  "now": 1794358764436,
  "groups": [
    {
      "provider": "claude",
      "name": "Claude",
      "next_up": "alex@example.com",
      "accounts": [
        {
          "label": "alex@example.com",
          "plan": "Max",
          "status": "next",
          "sessions": 2,
          "windows": [{ "label": "5 hours", "left": 62, "resets_at": 1794366000000, "period_ms": 18000000 }],
          "resets": { "left": 1, "expires_at": 1795219200000 }
        }
      ]
    }
  ],
  "others": [],
  "sessions": [{ "provider": "claude", "account": "alex@example.com", "model": "claude-sonnet-5-5", "client": "pi", "requests": 14, "last_at": 1794358700000 }],
  "incidents": []
}
```

`status` is `next`, `active`, `cooling`, `benched` or `needs_sign_in`.

`resets` is how many [resets](routing.md#resets) the account holds and when the first one expires. It's left out until Mainspring has read them, and for providers without resets.

`incidents` lists open incidents on a provider's status page that affect requests, newest first: `provider`, `company`, `name`, `impact`, `status`, `started_at` and `url`. It's empty when there are none. Anthropic's, OpenAI's and Cursor's status pages are followed.

## Token usage

Every answer reports its tokens the way the API you called does, whichever provider served it:

- **Messages**: `input_tokens` is the input that wasn't read from or written to the prompt cache. `cache_read_input_tokens` and `cache_creation_input_tokens` count the rest.
- **Chat Completions and Responses**: `prompt_tokens` (Chat) or `input_tokens` (Responses) counts all input. Its `cached_tokens` detail says how much was read from the cache, and `cache_write_tokens`, when present, how much was written to it.

To get usage in a Chat Completions stream, set `"stream_options": {"include_usage": true}`. It comes in the last chunks, before `data: [DONE]`. An OpenAI-compatible API gets your `stream_options` as sent.

## Response headers

With **Share pool with keys** on, every successful answer from `/v1/messages`, `/v1/chat/completions`, `/v1/responses` and `/v1/images/*` says which account served it:

| Header | Value |
|---|---|
| `X-Mainspring-Account` | The account's name, usually its email |
| `X-Mainspring-Provider` | `claude`, `codex`, … |
| `X-Mainspring-Limits` | JSON: `[{"label":"5 hours","left":62,"resets_at":1794366000000}]`, `left` in percent |
| `X-Mainspring-Moved-From` | Only when the session just moved: the account it left |
| `X-Mainspring-Moved-Reason` | Why, like `5-hour limit hit` |

## POST /mcp

An MCP server (Streamable HTTP, answered as plain JSON) with `web_search`, `web_fetch` and `generate_image`. Needs a key. See [MCP tools](web-tools.md).

## GET /images/{file}

A picture `generate_image` made. Only its signed link opens it: the `exp` and `sig` in the link are checked, and the link stops working 7 days after the picture was made. It needs no key, so anyone with the link can open it until then. A link that has expired, was changed or names no picture gets `404`, as does every link while **Image generation** is off. See [Image links](web-tools.md#image-links).

## /v0/management

A small management API for usage dashboards such as T3 Code. It's off until you create a management key under **Settings → Usage hub**, and it takes that key, not an `sk-ms-` key, as `Authorization: Bearer …` or `X-Management-Key`.

| Endpoint | Does |
|---|---|
| `GET /v0/management/auth-files` | Lists the Claude, Codex and Grok accounts. Grok's `provider` is `xai`, the name CLIProxyAPI gives it |
| `GET /v0/management/auth-files/models?name=<id>` | Lists the models one account serves, as `{"models": [{"id", "display_name", "owned_by", "type"}]}`. `name` is the account's `id` from `auth-files` (its label works too). Accounts with a live model list answer with it, others with the provider's catalog, and an account out of rotation gets an empty list. An unknown `name` gets `404` |
| `POST /v0/management/api-call` | Calls a provider's usage endpoint as one account. Body: `auth_index`, `method`, `url`, optional `header` and `data` |
| `POST /v0/management/reset-quota` | Clears an account's cooldown. Body: `auth_index` |

`api-call` reaches only these URLs; anything else gets `403`:

- `GET https://api.anthropic.com/api/oauth/usage`
- `GET https://chatgpt.com/backend-api/wham/usage`
- `GET https://chatgpt.com/backend-api/wham/rate-limit-reset-credits`
- `POST https://chatgpt.com/backend-api/wham/rate-limit-reset-credits/consume`, which spends one of the account's Codex reset credits
- `GET https://api.anthropic.com/api/oauth/usage?cedar_ember=1&skip_spend=1`, which lists the account's Claude limit resets in its `cedar_ember` field
- `POST https://api.anthropic.com/api/organizations/<organization id>/reset_rate_limits`, which spends one of the account's Claude limit resets
- `GET https://cli-chat-proxy.grok.com/v1/billing?format=credits`, which reads a Grok account's credit usage. Only Grok accounts reach it

## GET /health

Answers `{"ok":true}`. Needs nothing.

## Docs

These docs are public:

| Path | Returns |
|---|---|
| `/docs`, `/docs/<page>` | A page, rendered |
| `/docs/<page>.md` | The page as Markdown |
| `/llms.txt` | An index of every page with a summary and its Markdown link |
| `/llms-full.txt` | Every page in one Markdown file |
