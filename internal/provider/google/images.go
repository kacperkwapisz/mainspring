package google

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // to read the size of the pictures Google makes
	_ "image/png"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kacperkwapisz/mainspring/internal/domain"
	"github.com/kacperkwapisz/mainspring/internal/httpx"
	"github.com/kacperkwapisz/mainspring/internal/provider"
	"github.com/kacperkwapisz/mainspring/internal/translate"
)

// maxAnswer bounds an answer: an 8K picture as base64 is tens of MB.
const maxAnswer = 128 << 20

// Images makes or edits a picture. body is an OpenAI Images API request, and
// the response is in that API's format too, errors included. In between it's
// Google's Interactions API.
func (e *Executor) Images(ctx context.Context, credential domain.Credential, edit bool, body map[string]any, _ map[string]string) (*http.Response, error) {
	request, err := interactionFor(edit, body)
	if err != nil {
		return refuse(http.StatusBadRequest, nil, err.Error()), nil
	}
	res, err := provider.PostJSON(ctx, api+"/interactions", request, map[string]string{keyHeader: credential.Tokens.AccessToken})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer+1))
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		status, message := readError(res.StatusCode, raw)
		return refuse(status, res.Header, message), nil
	}
	if len(raw) > maxAnswer {
		return refuse(http.StatusInsufficientStorage, nil, "the picture is larger than Mainspring passes on"), nil
	}
	var answer interaction
	if json.Unmarshal(raw, &answer) != nil {
		return refuse(http.StatusInternalServerError, nil, "Google answered with something Mainspring can't read"), nil
	}
	pictures, text := answer.output()
	if len(pictures) == 0 {
		// Google can answer 200 with a sentence instead of a picture. That's
		// not retried on another key, which would pay for the same answer.
		message := "Google made no picture"
		if text = httpx.CleanMessage(text); text != "" {
			message += ": " + text
		}
		return refuse(http.StatusBadRequest, nil, message), nil
	}
	return respond(http.StatusOK, nil, imagesAnswer(pictures, answer.Usage)), nil
}

// interactionFor translates an Images API request. A field Google has no
// counterpart for is an error rather than left out, so nobody pays for a
// picture they didn't ask for. "auto" asks for the default, so it's left out.
func interactionFor(edit bool, body map[string]any) (map[string]any, error) {
	prompt := translate.AsStr(body["prompt"])
	if strings.TrimSpace(prompt) == "" {
		return nil, errors.New("prompt is required")
	}
	input := []any{}
	format := map[string]any{"type": "image"}
	names := make([]string, 0, len(body))
	for name := range body {
		names = append(names, name)
	}
	sort.Strings(names) // so the same request always gets the same error
	for _, name := range names {
		value := body[name]
		if value == nil || value == "auto" {
			continue
		}
		switch name {
		case "model", "prompt":
		case "images":
			for i, v := range translate.AsArr(value) {
				picture, err := inputPicture(v)
				if err != nil {
					return nil, fmt.Errorf("image %d: %w", i+1, err)
				}
				input = append(input, picture)
			}
		case "size":
			ratio, tier, err := googleSize(translate.AsStr(value))
			if err != nil {
				return nil, err
			}
			format["aspect_ratio"], format["image_size"] = ratio, tier
		case "background":
			format["background"] = value
		case "output_format":
			if value != "png" && value != "jpeg" {
				return nil, fmt.Errorf("Google makes png and jpeg pictures, not output_format %v", value)
			}
			format["mime_type"] = fmt.Sprintf("image/%v", value)
		case "n":
			if n, ok := translate.AsNum(value); !ok || n != 1 {
				return nil, errors.New("Google makes one picture per request: leave out n and repeat the request for more")
			}
		case "response_format":
			if value != "b64_json" {
				return nil, fmt.Errorf("pictures come back as b64_json, not response_format %v", value)
			}
		case "stream":
			if value != false {
				return nil, errors.New("Google's pictures can't be streamed: leave out stream")
			}
		case "quality":
			return nil, errors.New("Google's models have no quality setting: leave out quality, and ask for a larger size for more detail")
		default:
			return nil, fmt.Errorf("Google's models don't support %s: leave it out", name)
		}
	}
	if edit && len(input) == 0 {
		return nil, errors.New("an edit needs at least one picture in images")
	}
	return map[string]any{
		"model": body["model"],
		"input": append(input, map[string]any{"type": "text", "text": prompt}),
		// Google otherwise keeps the prompt and pictures for up to 55 days, so
		// a later call can refer to them. The Images API has no such calls.
		"store":           false,
		"response_format": format,
	}, nil
}

// inputPicture translates {"image_url": …}: a data: URL is sent inline, and
// Google downloads a web address itself.
func inputPicture(v any) (map[string]any, error) {
	address := translate.AsStr(translate.AsMap(v)["image_url"])
	if strings.HasPrefix(address, "https://") || strings.HasPrefix(address, "http://") {
		return map[string]any{"type": "image", "uri": address}, nil
	}
	mediaType, data, ok := strings.Cut(strings.TrimPrefix(address, "data:"), ";base64,")
	if !ok || !strings.HasPrefix(mediaType, "image/") {
		return nil, errors.New("send it as image_url, with a data:image/…;base64,… URL or a web address")
	}
	return map[string]any{"type": "image", "mime_type": mediaType, "data": data}, nil
}

var aspectRatios = []struct {
	name string
	w, h float64
}{
	{"1:1", 1, 1}, {"3:2", 3, 2}, {"2:3", 2, 3}, {"4:3", 4, 3}, {"3:4", 3, 4}, {"5:4", 5, 4}, {"4:5", 4, 5},
	{"16:9", 16, 9}, {"9:16", 9, 16}, {"21:9", 21, 9}, {"4:1", 4, 1}, {"1:4", 1, 4}, {"8:1", 8, 1}, {"1:8", 1, 8},
}

// sizeTiers each have four times the pixels of the one before: 512 is
// 512x512, 1K 1024x1024 and so on, or the same area in another shape.
var sizeTiers = []string{"512", "1K", "2K", "4K", "8K"}

// googleSize turns a size in pixels into Google's aspect ratio and size tier.
// Google rounds its own sizes (its 16:9 is 1376x768), so a ratio within 2%
// counts. The tier is the smallest that makes about the size asked for: at
// least 74% of its width, so OpenAI's 1536x1024 and 1792x1024 stay 1K, while
// 1920x1080 is 2K and 3840x2160 is 4K.
func googleSize(size string) (ratio, tier string, err error) {
	ws, hs, _ := strings.Cut(size, "x")
	w, werr := strconv.Atoi(ws)
	h, herr := strconv.Atoi(hs)
	if werr != nil || herr != nil || w <= 0 || h <= 0 {
		return "", "", errors.New("size must be width x height, like 1024x1024, or auto")
	}
	var names []string
	for _, r := range aspectRatios {
		if math.Abs(float64(w)/float64(h)*r.h/r.w-1) <= 0.02 {
			side, i := 512.0, 0
			for side < 0.74*math.Sqrt(float64(w)*float64(h)) && i < len(sizeTiers)-1 {
				side, i = side*2, i+1
			}
			return r.name, sizeTiers[i], nil
		}
		names = append(names, r.name)
	}
	return "", "", fmt.Errorf("Google can't make a %s picture: use a size with one of the ratios %s", size, strings.Join(names, ", "))
}

// interaction is the part of an Interactions API answer that's read.
type interaction struct {
	Steps []struct {
		Type    string `json:"type"`
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			Data     string `json:"data"`
			MimeType string `json:"mime_type"`
		} `json:"content"`
	} `json:"steps"`
	Usage usage `json:"usage"`
}

type usage struct {
	Input            int64 `json:"total_input_tokens"`
	Output           int64 `json:"total_output_tokens"`
	Thought          int64 `json:"total_thought_tokens"`
	OutputByModality []struct {
		Modality string `json:"modality"`
		Tokens   int64  `json:"tokens"`
	} `json:"output_tokens_by_modality"`
}

type picture struct{ data, mimeType string }

// output is what the model answered with. What it drew while thinking is in
// other steps and left out.
func (a interaction) output() (pictures []picture, text string) {
	for _, step := range a.Steps {
		if step.Type != "model_output" {
			continue
		}
		for _, c := range step.Content {
			switch {
			case c.Type == "image" && c.Data != "":
				pictures = append(pictures, picture{c.Data, c.MimeType})
			case c.Type == "text":
				text += c.Text
			}
		}
	}
	return pictures, text
}

func imagesAnswer(pictures []picture, u usage) map[string]any {
	data := make([]any, len(pictures))
	for i, p := range pictures {
		data[i] = map[string]any{"b64_json": p.data}
	}
	// Only pictures are asked for, so without a breakdown it's all pictures.
	drawn := u.Output
	if len(u.OutputByModality) > 0 {
		drawn = 0
		for _, m := range u.OutputByModality {
			if m.Modality == "image" {
				drawn += m.Tokens
			}
		}
	}
	// Google counts thinking apart from the output, OpenAI's format inside it.
	output := u.Output + u.Thought
	out := map[string]any{
		"created": time.Now().Unix(),
		"data":    data,
		"usage": map[string]any{
			"input_tokens": u.Input, "output_tokens": output, "total_tokens": u.Input + output,
			"output_tokens_details": map[string]any{"image_tokens": drawn, "text_tokens": output - drawn, "reasoning_tokens": u.Thought},
		},
	}
	if format, ok := strings.CutPrefix(pictures[0].mimeType, "image/"); ok {
		out["output_format"] = format
	}
	if c, _, err := image.DecodeConfig(base64.NewDecoder(base64.StdEncoding, strings.NewReader(pictures[0].data))); err == nil {
		out["size"] = fmt.Sprintf("%dx%d", c.Width, c.Height)
	}
	return out
}

func refuse(status int, upstream http.Header, message string) *http.Response {
	return respond(status, upstream, map[string]any{"error": map[string]any{"message": message}})
}

func respond(status int, upstream http.Header, body map[string]any) *http.Response {
	raw, _ := json.Marshal(body) // maps of strings and numbers always encode
	h := http.Header{"Content-Type": {"application/json"}}
	if v := upstream.Get("Retry-After"); v != "" {
		h.Set("Retry-After", v)
	}
	return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(bytes.NewReader(raw))}
}
