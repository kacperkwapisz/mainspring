---
title: MCP tools
summary: web_search, web_fetch and generate_image over MCP, running on the Claude or Codex account your session already uses.
---

Mainspring is an MCP server at `/mcp` with three tools. Any app that supports remote MCP servers can use them with a Mainspring key.

- **`web_search`**: searches the web and returns a short summary with its sources. Optional `allowed_domains` and `blocked_domains`.
- **`web_fetch`**: reads one public web page. With a `prompt`, a model on your subscription answers from the page; without one, you get the page's text.
- **`generate_image`**: makes a picture from a `prompt`, or edits the pictures you pass in `images`, on your ChatGPT plan or a Google API key. It answers with links. It's listed only when it can run: your pool has a Codex account or a [Google API key](providers.md#google), with an image model that isn't turned off under **Sources → Models** and that your key may use. If you add one later, reconnect the MCP server in your app to see the tool.

## Which account runs a call

The account your app's current Claude or Codex session uses, with the same model, so a search costs the same subscription as the work around it. To pick the right session when you run several at once, send the same session header on `/mcp` calls as on chat requests (the pi extension sends `X-Session-ID`); without one, calls follow your key's session. With no session to follow, the router picks the account, using a small model (Haiku on Claude). If that account is out, the call moves to the next one.

Claude searches the way Claude Code does, in its own small request with the `web_search` server tool. Codex uses its built-in `web_search`. Calls update limits, and they show on the [Meter](usage.md#the-meter) as the **Web search**, **Web fetch** and **Image tool** rows when you group by **App**; narrow to one of them to see it by account or model. Claude's cost estimate includes Anthropic's search fee of $10 per 1,000 searches.

`web_fetch` downloads the page from Mainspring itself and refuses addresses on your local network, loopback, link-local and Tailscale ranges.

## Images

`generate_image` runs on your Codex accounts the same way [`/v1/images/generations`](api.md#post-v1imagesgenerations) does, with GPT Image 2 unless you name another `model`. Image quota is separate from chat, so an account that's out of image quota passes the call to your next Codex account.

- `prompt` (required): what to make, or how to change the pictures in `images`.
- `model`: `gpt-image-2`, or one of [Google's image models](api.md#googles-image-models) when your pool has a Google API key. Left out, it's GPT Image 2 on your ChatGPT plan, and `gemini-nano-banana-3` only when there's no Codex account to use. Google bills its pictures to your key, so a call never moves from ChatGPT to Google by itself.
- `images`: pictures to edit or use as references. Each is a link `generate_image` gave, a public `http(s)` address, or a `data:image/…;base64,…` URL. Send up to 16, and up to 50 MB in all. With any, the call is an edit.
- `size` (like `1024x1024`, `1536x1024`, `1024x1536` or `auto`), `quality` (`low`, `medium`, `high`, `auto`) and `background` (`transparent`, `opaque`, `auto`) are passed on. ChatGPT may not honour them. Google's models have no `quality` and refuse it.

Mainspring downloads public addresses itself and refuses the same private ranges as `web_fetch`. Your app's local files don't reach Mainspring, so send those as `data:` URLs.

### Image links

The answer is a link per picture, not the picture itself, so it doesn't fill your app's context. Download it to use the picture:

```text
https://mainspring.your-tailnet.ts.net/images/3q2-7wEAAAABAgMEBQYHCA.png?exp=1797292800&sig=…
```

- **Signed.** The link carries its expiry (`exp`) and a signature over the picture's name and expiry, made with a key derived from Mainspring's `JWT_SECRET`. Changing anything in it, or changing `JWT_SECRET`, makes it stop working.
- **No key needed.** A browser or plain `curl` opens it, so anyone you give the link to can see the picture until it expires.
- **7 days.** The link stops working 7 days after the picture was made. Within the hour after that, Mainspring deletes the picture from its `images` folder, next to the database.
- **Same address you used.** The link uses the address your app reached `/mcp` on, such as your tailnet name. Behind a reverse proxy that changes the address, set `MAINSPRING_TRUST_PROXY=1` so Mainspring reads `X-Forwarded-Host` and `X-Forwarded-Proto`, as sign-in does.

## Setup

Set `MAINSPRING_KEY` to a key from **Keys**, then add the server. **Settings → MCP tools** shows these lines with your address filled in.

```sh
claude mcp add --transport http mainspring https://mainspring.your-tailnet.ts.net/mcp --header "Authorization: Bearer $MAINSPRING_KEY"
```

```toml
# ~/.codex/config.toml
[mcp_servers.mainspring]
url = "https://mainspring.your-tailnet.ts.net/mcp"
bearer_token_env_var = "MAINSPRING_KEY"
```

```sh
pi mcp add mainspring --url https://mainspring.your-tailnet.ts.net/mcp --bearer-token-env-var MAINSPRING_KEY
```

**Settings → MCP tools** has a switch for web search and fetch and one for image generation. Turning image generation off also stops its links from opening. With both off, `/mcp` answers `404`.
