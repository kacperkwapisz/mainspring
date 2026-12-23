package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	fcrypto "github.com/kacperkwapisz/mainspring/internal/crypto"
	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/httpx"
	"github.com/kacperkwapisz/mainspring/internal/provider/google"
	"github.com/kacperkwapisz/mainspring/internal/proxy"
	"github.com/kacperkwapisz/mainspring/internal/store"
)

// generate_image makes and edits pictures on the pool's Codex accounts and
// Google API keys, the same way /v1/images does, and answers with signed links instead of base64:
// a picture is megabytes an agent's context shouldn't carry. Pictures are
// kept for ImageLife and their links stop working when it ends.

// SettingImageTool turns the MCP image tool on (default) or off. Off also
// stops its links from serving.
const SettingImageTool = "mcp.imageTool"

// ImageLife is how long a picture is kept and how long its link works.
const ImageLife = 7 * 24 * time.Hour

// inboundImageTool names the tool's calls on the Meter.
const inboundImageTool domain.InboundFormat = "mcp.generate_image"

// imageModel is the model Codex's own image tool asks for; ChatGPT serves
// GPT Image 2 on Codex accounts whatever the request names.
const imageModel = "gpt-image-2"

// maxToolImages bounds the pictures one edit takes, as OpenAI's edits do.
const maxToolImages = 16

// maxToolInputBytes bounds the pictures one call sends, all together, so a
// call can't hold hundreds of megabytes while it's sent on.
const maxToolInputBytes = 50 << 20

func imageToolOn(hub *proxy.Hub) bool { return settingOn(hub, SettingImageTool, true) }

// imageToolModels lists the models key can make pictures with: the pool has an
// account for them, they aren't turned off and the key may use them. The first
// is the default. That's GPT Image 2 when there's a Codex account, because the
// ChatGPT plan already pays for it and Google charges for each picture.
func imageToolModels(hub *proxy.Hub, key domain.LocalKey) []string {
	var out []string
	creds, _ := hub.Vault.List(domain.ProviderCodex)
	if len(creds) > 0 && !proxy.DisabledModels(hub)[imageModel] && hub.Keys.Allows(key, domain.ProviderCodex, imageModel) == nil {
		out = append(out, imageModel)
	}
	first := len(out)
	for _, m := range proxy.ProviderModels(hub, domain.ProviderGoogle) {
		if hub.Keys.Allows(key, domain.ProviderGoogle, m.ID) != nil {
			continue
		}
		if m.ID == google.DefaultModel {
			out = slices.Insert(out, first, m.ID)
		} else {
			out = append(out, m.ID)
		}
	}
	return out
}

// imageToolDef describes the tool for the models it can run.
func imageToolDef(models []string) map[string]any {
	runs := "Runs " + models[0] + " through Mainspring by default. "
	if models[0] == imageModel {
		runs = "Runs GPT Image 2 on your ChatGPT plan through Mainspring by default. "
	}
	if models[len(models)-1] != imageModel {
		runs += "Google's models (gemini-…) are billed per picture to your Google API key. "
	}
	return map[string]any{
		"name":  "generate_image",
		"title": "Generate an image",
		"description": "Generate a picture from a prompt, or edit pictures when you pass images. " + runs +
			"Answers with links that work for 7 days; download one to use the picture. To change a picture you made, pass its link in images.",
		"inputSchema": map[string]any{
			"type": "object", "required": []string{"prompt"},
			"properties": map[string]any{
				"prompt": map[string]any{"type": "string", "description": "What to make, or how to change the pictures in images"},
				"images": map[string]any{
					"type": "array", "maxItems": maxToolImages, "items": map[string]any{"type": "string"},
					"description": "Pictures to edit or use as references: links this tool gave, public http(s) addresses, or data:image/…;base64 URLs. Leave it out to make a new picture",
				},
				"model":      map[string]any{"type": "string", "enum": models, "description": "Leave it out for " + models[0]},
				"size":       map[string]any{"type": "string", "description": "Width x height, like 1024x1024, 1536x1024 or 1024x1536, or auto"},
				"quality":    map[string]any{"type": "string", "enum": []string{"low", "medium", "high", "auto"}, "description": "Only for gpt-image-2. Google's models have no quality setting; ask for a larger size instead"},
				"background": map[string]any{"type": "string", "enum": []string{"transparent", "opaque", "auto"}},
			},
		},
		"outputSchema": map[string]any{
			"type": "object", "required": []string{"images"},
			"properties": map[string]any{
				"images": map[string]any{"type": "array", "items": map[string]any{
					"type": "object", "required": []string{"url", "expires_at"},
					"properties": map[string]any{
						"url":        map[string]any{"type": "string", "description": "The picture's signed link"},
						"expires_at": map[string]any{"type": "integer", "description": "When the link stops working, in Unix milliseconds"},
					},
				}},
			},
		},
		"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false, "openWorldHint": true},
	}
}

// generateImage runs one generate_image call.
func generateImage(ctx context.Context, hub *proxy.Hub, key domain.LocalKey, headers map[string]string, origin string, args map[string]any) map[string]any {
	str := func(k string) string { s, _ := args[k].(string); return strings.TrimSpace(s) }
	prompt := str("prompt")
	if prompt == "" {
		return toolError("Give a prompt that says what to make")
	}
	model := str("model")
	models := imageToolModels(hub, key)
	switch {
	case model != "" && len(models) > 0 && !slices.Contains(models, model):
		return toolError("model must be one of " + strings.Join(models, ", "))
	case model == "" && len(models) > 0:
		model = models[0]
	case model == "":
		model = imageModel // can't run either; the error says what's missing
	}
	body := map[string]any{"model": model, "prompt": prompt}
	for _, k := range []string{"size", "quality", "background"} {
		if v := str(k); v != "" {
			body[k] = v
		}
	}
	inputs := asList(args["images"])
	if len(inputs) > maxToolImages {
		return toolError(fmt.Sprintf("Pass at most %d images", maxToolImages))
	}
	var refs []any
	total := 0
	for i, v := range inputs {
		s, _ := v.(string)
		data, err := imageInput(ctx, hub, origin, strings.TrimSpace(s))
		if err != nil {
			return toolError(fmt.Sprintf("Image %d: %v", i+1, err))
		}
		if total += len(data); total > maxToolInputBytes*4/3 {
			return toolError(fmt.Sprintf("The images add up to more than %d MB; send fewer or smaller ones", maxToolInputBytes>>20))
		}
		refs = append(refs, map[string]any{"image_url": data})
	}
	edit := len(refs) > 0
	if edit {
		body["images"] = refs
	}
	res, err := proxy.ImagesFrom(ctx, hub, key, headers, inboundImageTool, edit, body)
	if err != nil {
		return toolError("Couldn't make the picture: " + err.Error())
	}
	if res.Stream != nil {
		for range res.Stream { // not asked for; drain it so the meter records it
		}
		return toolError("Couldn't make the picture: the provider answered with a stream")
	}
	if !res.OK {
		msg := httpx.ExtractErrorMessage(res.Body)
		if msg == "" {
			msg = "request failed (" + strconv.Itoa(res.Status) + ")"
		}
		return toolError("Couldn't make the picture: " + msg)
	}
	var answer struct {
		Data []struct {
			B64 string `json:"b64_json"`
		} `json:"data"`
	}
	if json.Unmarshal(res.Raw, &answer) != nil || len(answer.Data) == 0 {
		return toolError("Couldn't make the picture: the provider answered without one")
	}
	expires := time.Now().Add(ImageLife)
	var links []string
	var out []any
	for _, d := range answer.Data {
		raw, err := base64.StdEncoding.DecodeString(d.B64)
		if err != nil {
			return toolError("Couldn't read the picture the provider sent")
		}
		name, err := hub.Images.Save(raw)
		if err != nil {
			return toolError("Couldn't keep the picture: " + err.Error())
		}
		link := imageLink(hub, origin, name, expires)
		links = append(links, link)
		out = append(out, map[string]any{"url": link, "expires_at": expires.UnixMilli()})
	}
	work := "The link works"
	if len(links) > 1 {
		work = "The links work"
	}
	text := work + " until " + expires.UTC().Format("2 January 2006 15:04 UTC") + ":\n" + strings.Join(links, "\n")
	return map[string]any{
		"content":           []any{map[string]any{"type": "text", "text": text}},
		"structuredContent": map[string]any{"images": out},
	}
}

// imageInput turns one of the tool's images into a data: URL: a link this
// tool gave is read from the store, a data: URL passes as is, and a public
// address is downloaded.
func imageInput(ctx context.Context, hub *proxy.Hub, origin, s string) (string, error) {
	switch {
	case s == "":
		return "", fmt.Errorf("it's empty")
	case strings.HasPrefix(s, "data:"):
		if !strings.HasPrefix(s, "data:image/") || !strings.Contains(s, ";base64,") {
			return "", fmt.Errorf("send a data:image/…;base64,… URL")
		}
		return s, nil
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("give a link this tool made, a public http(s) address or a data:image URL")
	}
	// One of our links: read from the store whatever address it names (the
	// tailnet name can't be downloaded from here). A link of ours that no
	// longer verifies says so; anything else with this shape, such as a
	// storage service's signed URL, is downloaded like any address.
	q := u.Query()
	if name, ok := strings.CutPrefix(u.Path, "/images/"); ok && store.ValidImageName(name) && q.Get("exp") != "" && q.Get("sig") != "" {
		if imageLinkValid(hub, name, q.Get("exp"), q.Get("sig")) {
			raw, ct, err := hub.Images.Open(name)
			if err != nil {
				return "", fmt.Errorf("that picture has been deleted")
			}
			return dataURL(ct, raw), nil
		}
		if o, err := url.Parse(origin); err == nil && strings.EqualFold(o.Host, u.Host) {
			return "", fmt.Errorf("that Mainspring image link has expired or isn't valid")
		}
	}
	raw, err := proxy.FetchImage(ctx, s)
	if err != nil {
		return "", fmt.Errorf("couldn't download %s: %v", s, err)
	}
	return dataURL("", raw), nil
}

// imageLink is a picture's signed address. The signature covers the name and
// the expiry, with a key derived from JWT_SECRET (its own, so nothing signed
// for panel sessions can pass as a link), so changing JWT_SECRET ends every
// link.
func imageLink(hub *proxy.Hub, origin, name string, expires time.Time) string {
	exp := strconv.FormatInt(expires.Unix(), 10)
	return origin + "/images/" + name + "?exp=" + exp + "&sig=" + fcrypto.HMACSign(imageLinkKey(hub), imageLinkPayload(name, exp))
}

func imageLinkKey(hub *proxy.Hub) []byte {
	return []byte(fcrypto.HMACSign(hub.Env.JWTKey, "mainspring/image-links"))
}

func imageLinkPayload(name, exp string) string { return "image:" + name + "." + exp }

func imageLinkValid(hub *proxy.Hub, name, exp, sig string) bool {
	n, err := strconv.ParseInt(exp, 10, 64)
	if err != nil || time.Now().Unix() > n {
		return false
	}
	return fcrypto.HMACVerify(imageLinkKey(hub), imageLinkPayload(name, exp), sig)
}

// registerImageLinks serves pictures to anyone with a valid link. Every
// refusal is the same 404, so a link that expired, was changed or never
// existed can't be told apart.
func registerImageLinks(mux *httpx.Mux, hub *proxy.Hub) {
	serve := func(w http.ResponseWriter, r *http.Request) {
		name := httpx.Param(r, "file")
		q := r.URL.Query()
		if !imageToolOn(hub) || !imageLinkValid(hub, name, q.Get("exp"), q.Get("sig")) {
			http.NotFound(w, r)
			return
		}
		raw, ct, err := hub.Images.Open(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		exp, _ := strconv.ParseInt(q.Get("exp"), 10, 64)
		h := w.Header()
		h.Set("Content-Type", ct)
		h.Set("Cache-Control", "private, max-age="+strconv.FormatInt(max(0, exp-time.Now().Unix()), 10))
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
		h.Set("Referrer-Policy", "no-referrer")
		// ServeContent answers HEAD and Range requests too.
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(raw))
	}
	mux.Handle(http.MethodGet, "/images/{file}", serve)
	mux.Handle(http.MethodHead, "/images/{file}", serve)
}

// PurgeImages deletes pictures past ImageLife.
func PurgeImages(hub *proxy.Hub) (int, error) {
	return hub.Images.Purge(ImageLife)
}
