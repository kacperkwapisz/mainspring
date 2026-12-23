---
title: Your usage
summary: See what your tools used on the Meter, and your accounts' limits in pi, in T3 Code or in your own scripts.
---

## The Meter

The **Meter** page in the panel shows what went through Mainspring: requests, tokens, cache reads, failed requests and latency. Cost is what the tokens would cost at each provider's API list price, not what your subscriptions cost.

- Pick a range (today, 7, 30 or 90 days, or everything), or drag across the chart to pick days. Days start at midnight in the instance's [timezone](configuration.md).
- The chart splits each day by model. The table under it groups usage by model, account, key, app or day. Click a row to narrow the page to it; Back undoes that.
- Each number is compared with a span of the same length just before the range, which ends at the same time of day while the range includes today. In the Day grouping each row is compared with the hour, day or week before it. **CSV** downloads the table as shown.
- **Share** makes a picture of your usage to post: a calendar of the last 30 days, 90 days or year, shaded by tokens, cost or requests. Copy it or download it as a PNG. It counts all your usage, whatever the page is filtered to, and leaves out your accounts, keys and address. You can also hide the cost and the model names. Copying needs HTTPS; downloading works anywhere.
- The page address keeps the range, filters and grouping, so a view can be bookmarked or shared.

**Sources** shows each model's and each source's requests over the last 30 days, linking to the Meter. Usage is kept until you choose otherwise under **Settings → Usage history**.

## Limits in other tools

The panel shows every account's limits. Three ways show them elsewhere, each with its own credential.

| Way | Credential | Shows |
|---|---|---|
| [pi extension](#pi) | An `sk-ms-` key | Every provider |
| [T3 Code](#t3-code) | The management key | Claude, Codex and Grok accounts |
| [`/v1/pool` and response headers](#your-own-tools) | An `sk-ms-` key | Every provider |

The `sk-ms-` ways need **Share pool with keys** on, under **Settings → Keys**. It's on by default.

### pi

With the [Mainspring extension](connect.md#pi), `/mainspring` shows the pool: each account, its limits and when they reset, and which one goes next. When Mainspring moves your session to another account, pi tells you which one and why, like `5-hour limit hit`.

### T3 Code

T3 Code reads limits from hubs that speak CLIProxyAPI's management API, which Mainspring answers at `/v0/management`.

1. In Mainspring, open **Settings → Usage hub**, turn it on and choose **Create management key**. Copy the key; the panel shows it once.
2. In T3 Code, open **Settings → Providers → Usage providers** and choose **Add hub**.
3. Pick **CLI Proxy**, enter Mainspring's address without a path, like `https://mainspring.your-tailnet.ts.net`, and paste the management key.

The accounts then show under **Usage → Limits**, each with the models it serves. Only Claude, Codex and Grok accounts appear, because T3 Code reads those providers' own usage formats. Cursor, OpenCode, Google and OpenAI-compatible accounts don't.

The management key can read limits, clear an account's cooldown and spend one of an account's [resets](routing.md#resets). It can't send prompts. **Replace key** under **Settings → Usage hub** stops the old one working.

### Your own tools

`GET /v1/pool` returns every account with its status, its limit windows and when each resets, how many [resets](routing.md#resets) it holds, the next account per provider, and your key's live sessions. Every answer from the chat endpoints also says which account served it, in `X-Mainspring-*` headers. See [`/v1/pool`](api.md#get-v1pool) and [response headers](api.md#response-headers) for the fields.

```sh
curl -s https://mainspring.your-tailnet.ts.net/v1/pool -H "Authorization: Bearer $MAINSPRING_KEY"
```

Windows come from the provider and change over time, so read their `label` and `period_ms` rather than expecting a fixed set.
