# Mainspring (formerly fob)

## Design

Paper file: `Mainspring` (`01M72YS3C4QBEB5E0SK99BPHYG`). Page `02 Pool + System` holds the component sheet (`System`) and the reference Pool screen. Page `03 Screens` holds every other screen. Superseded work lives on the `Archive` pages.

Base style: `dense-neutral` (dark values), adapted below. Rules come from the `design-principles` skill.

- **Layout:** 216px left sidebar (wordmark, nav, endpoint, Lock), main area with 32px side padding.
- **Type:** the system face on Apple devices (SF Pro) and self-hosted Inter everywhere else: `-apple-system, BlinkMacSystemFont, "Inter", sans-serif`. No webfont download on Apple. SF Pro is only for the interface on Apple platforms, so graphics (README, gallery) are screenshots of the panel, not set type.
  - Interface: 400/500. 13/20 body, 12/16 meta, 15/20 group titles.
  - Page titles (24/32) and hero numbers (32/40): 600, letter-spacing -0.01em (SF sets its own optical tracking). 600 is the one third weight, for this role only.
  - Geist Mono only for real data: keys, URLs, model IDs, timestamps.
- **Colour:**
  - Use the file's tokens.
  - One accent, `#3B9BFF` (`--color-accent`), and only for the Claude next-up row.
  - Primary buttons are ink (`--color-ink`).
  - Warning `#FBBF24` is for Needs sign-in only. Danger `#F87171` is for destructive actions.
- **Highlighted row (next up):** accent wash background (`--color-accent-wash`) plus the accent label and bars. No leading-edge stripe.
- **Notices:** plain card with an icon. No coloured side stripe.
- **Radii:** 6 badges, 8 small controls, 10 buttons/inputs, 14 cards, 18 modals.
- **Rows:** 40px data rows, 44px settings rows.
- **Icons:** Lucide (real icons, not redrawn), 16px, 1.2px stroke. Provider marks are the real logos from LobeHub Icons, monochrome. Both are inlined in `app.js`.
- **Confirms:** destructive actions always use a modal, never a popover.
- **Toasts:** Ding (`@yusufceng1z/ding`, plain-DOM build), pinned and vendored like Alpine.
  - Top centre, one toast at a time, changing in place.
  - `--tst-radius: 14px`, `--tst-bg: var(--color-surface-hover)`, `--tst-fg: var(--color-text-strong)`.
  - Sound off.
  - Used only for one-off actions finishing or failing.
- **Meter:** a time chart leads (bars stacked by the top 4 models in greys, drag to pick a span, click a bar for one day), with the stat strip under it and one sortable table you drill into (group by model, account, key, app or day). Chosen over a calendar/heatmap page and per-account small multiples (December 2026 prototypes). The calendar is a shareable image, not a panel page.
- **Share image** (Meter, Share): `Meter.Picture` in `app.js` draws the PNG on the canvas the dialog previews.
  - 1200×675 at 2×, always dark, in the panel's tokens. Always Inter and Geist Mono, never SF Pro.
  - Days are shaded from `--color-series-5` to `--color-ink`, no accent. 30 days is a wall calendar with dates; 90 days and a year have weeks as columns.
  - It never names accounts, keys or addresses, and ignores the page's filters.
- **Screenshot mode:** sensitive text (emails, keys, addresses, tailnet, IPs) is blurred with made-up text of the same shape underneath. Not `example.com` stand-ins: those make screenshots look fake.
- **Panel sign-in:** WebAuthn only, with no password.
  - Security keys are registered as non-discoverable FIDO2 credentials (`residentKey: discouraged`, `cross-platform`, hint `security-key`), so they don't use a YubiKey passkey slot.
  - Passkeys are the secondary option.
  - Multiple keys are allowed. Setup recommends adding a second (backup) key, and the last key can't be removed.
  - Recovery: run `mainspring auth reset` on the hub.

## Development

- `make test` runs everything; CI also runs `gofmt -l`, `go vet` and `go test -race`.
- `go run ./cmd/mainspring demo` serves the panel with made-up data at http://127.0.0.1:8318 (in memory, proxy sign-in). `-sign-in` exercises the security-key screens.
- The panel is static: `internal/panel/web` (index.html, app.js, app.css, vendored Alpine and Ding, fonts). No build step; `{{VERSION}}` in index.html is replaced with a content hash.
- Forward requests as the client sent them. Change a request only when the provider would otherwise refuse it or can't read it: translating between API formats, and the Claude Code identity subscription accounts need. Don't add, drop, rewrite or guess anything on the client's behalf, such as fields, betas, domains, roles or answers made up instead of calling the provider. When a provider can't do what was asked, return its error or a clear one of ours.
- Routing lives in `internal/route`; the proxy loop in `internal/proxy/proxy.go` calls it. Quota windows are dynamic: never hardcode window ids or counts.
- Docs live in `docs/*.md` (front matter: `title`, `summary`), shown at `/docs`, `/docs/<page>.md` and `/llms.txt`. Sidebar order is `docs.Order` in `internal/docs/docs.go`; a test fails when a page is missing from it or a link or anchor doesn't resolve. Link between pages as `page.md#anchor`. Examples use `https://mainspring.your-tailnet.ts.net`, which each request sees as its own address. Update the docs in the same change as the behaviour they describe.
- Every release needs a `CHANGELOG.md` entry (`## [X.Y.Z] - date`, user-facing bullets): the panel's What's new shows it and the release workflow fails without it.
- Releases: tag `vX.Y.Z`; GitHub Actions builds binaries (goreleaser) and the multi-arch image `ghcr.io/kacperkwapisz/mainspring`. The Umbrel store lives in its own repo (`mainspring-umbrel`); bump its `version` and image tag per release.
