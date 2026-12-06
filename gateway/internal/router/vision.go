package router

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/httputil"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
	"github.com/vincenttisseront/uniflot/gateway/internal/trace"
)

const (
	visionFetchTimeout = 15 * time.Second
	visionMaxBytes     = 20 << 20 // 20 MiB
)

// VisionPart describes one image extracted from an OpenAI multimodal message.
type VisionPart struct {
	// Base64 is raw base64 (no data: prefix) ready for Ollama `images`.
	Base64 string
	// Source is "base64" or "url" for diagnostics.
	Source string
}

// MessageImages holds text content plus optional images for one chat message.
type MessageImages struct {
	Text   string
	Images []VisionPart
}

// ExtractOpenAIImages parses OpenAI message content (string or multimodal array).
// Returns hasImages when any image_url / image part is present.
func ExtractOpenAIImages(content json.RawMessage) (MessageImages, bool, error) {
	out := MessageImages{}
	raw := bytesTrimSpace(content)
	if len(raw) == 0 || string(raw) == "null" {
		return out, false, nil
	}
	var asStr string
	if err := json.Unmarshal(raw, &asStr); err == nil {
		out.Text = asStr
		return out, false, nil
	}
	var parts []map[string]any
	if err := json.Unmarshal(raw, &parts); err != nil {
		out.Text = stringifyContentRaw(raw)
		return out, false, nil
	}
	var textBits []string
	hasImages := false
	for _, p := range parts {
		typ, _ := p["type"].(string)
		switch strings.ToLower(strings.TrimSpace(typ)) {
		case "text":
			if t, ok := p["text"].(string); ok {
				textBits = append(textBits, t)
			}
		case "image_url":
			hasImages = true
			url, _ := imageURLFromPart(p)
			if url == "" {
				return out, true, fmt.Errorf("image_url manquant ou invalide")
			}
			b64, src, err := resolveImageURL(url)
			if err != nil {
				return out, true, err
			}
			out.Images = append(out.Images, VisionPart{Base64: b64, Source: src})
		case "image":
			hasImages = true
			if b64, ok := p["b64_json"].(string); ok && b64 != "" {
				out.Images = append(out.Images, VisionPart{Base64: stripDataURL(b64), Source: "base64"})
				continue
			}
			if data, ok := p["data"].(string); ok && data != "" {
				out.Images = append(out.Images, VisionPart{Base64: stripDataURL(data), Source: "base64"})
				continue
			}
			return out, true, fmt.Errorf("partie image sans données")
		}
	}
	out.Text = strings.Join(textBits, "\n")
	return out, hasImages, nil
}

func imageURLFromPart(p map[string]any) (url, detail string) {
	switch v := p["image_url"].(type) {
	case string:
		return v, ""
	case map[string]any:
		u, _ := v["url"].(string)
		d, _ := v["detail"].(string)
		return u, d
	default:
		return "", ""
	}
}

func resolveImageURL(url string) (b64, source string, err error) {
	url = strings.TrimSpace(url)
	if url == "" {
		return "", "", fmt.Errorf("URL image vide")
	}
	if strings.HasPrefix(strings.ToLower(url), "data:") {
		payload := stripDataURL(url)
		if payload == "" {
			return "", "", fmt.Errorf("data URL image invalide")
		}
		if _, err := base64.StdEncoding.DecodeString(payload); err != nil {
			if _, err2 := base64.RawStdEncoding.DecodeString(payload); err2 != nil {
				return "", "", fmt.Errorf("base64 image invalide: %w", err)
			}
		}
		return payload, "base64", nil
	}
	if strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") {
		data, err := fetchImageBytes(url)
		if err != nil {
			return "", "", err
		}
		return base64.StdEncoding.EncodeToString(data), "url", nil
	}
	if looksLikeBase64(url) {
		return stripDataURL(url), "base64", nil
	}
	return "", "", fmt.Errorf("schéma image non supporté (attendu data: ou http(s):)")
}

func stripDataURL(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, ","); i >= 0 && strings.HasPrefix(strings.ToLower(s), "data:") {
		return strings.TrimSpace(s[i+1:])
	}
	return s
}

func looksLikeBase64(s string) bool {
	if len(s) < 32 {
		return false
	}
	n := 64
	if len(s) < n {
		n = len(s)
	}
	for _, c := range s[:n] {
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '+' || c == '/' || c == '=' || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}

func fetchImageBytes(url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), visionFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("fetch image: %w", err)
	}
	req.Header.Set("User-Agent", "uniflot-gateway/vision")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch image URL: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("fetch image URL: HTTP %d", resp.StatusCode)
	}
	limited := io.LimitReader(resp.Body, visionMaxBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("lecture image: %w", err)
	}
	if len(data) > visionMaxBytes {
		return nil, fmt.Errorf("image trop volumineuse (>%d octets)", visionMaxBytes)
	}
	return data, nil
}

// OllamaBodyHasImages reports whether a native Ollama chat/generate body includes images.
func OllamaBodyHasImages(body []byte) bool {
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return false
	}
	if imgs, ok := raw["images"].([]any); ok && len(imgs) > 0 {
		return true
	}
	msgs, ok := raw["messages"].([]any)
	if !ok {
		return false
	}
	for _, item := range msgs {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if imgs, ok := m["images"].([]any); ok && len(imgs) > 0 {
			return true
		}
	}
	return false
}

// ShowResponseVision is the subset of Ollama /api/show used for vision detection.
type ShowResponseVision struct {
	Capabilities []string `json:"capabilities"`
	Details      struct {
		Family   string   `json:"family"`
		Families []string `json:"families"`
	} `json:"details"`
	ModelInfo map[string]any `json:"model_info"`
}

// ModelSupportsVision inspects an /api/show payload (and optional model name) for vision.
func ModelSupportsVision(showJSON []byte, modelName string) bool {
	var show ShowResponseVision
	_ = json.Unmarshal(showJSON, &show)
	for _, c := range show.Capabilities {
		if strings.EqualFold(strings.TrimSpace(c), "vision") {
			return true
		}
	}
	for _, f := range show.Details.Families {
		if strings.EqualFold(f, "clip") || strings.Contains(strings.ToLower(f), "vision") {
			return true
		}
	}
	if strings.EqualFold(show.Details.Family, "clip") || strings.Contains(strings.ToLower(show.Details.Family), "vision") {
		return true
	}
	for k := range show.ModelInfo {
		lk := strings.ToLower(k)
		if strings.Contains(lk, "vision.") || strings.HasSuffix(lk, "vision.block_count") || strings.Contains(lk, "projector") {
			return true
		}
	}
	return modelNameSuggestsVision(modelName)
}

func modelNameSuggestsVision(name string) bool {
	n := strings.ToLower(name)
	for _, hint := range []string{"llava", "bakllava", "vision", "moondream", "minicpm-v", "qwen2-vl", "qwen2.5-vl"} {
		if strings.Contains(n, hint) {
			return true
		}
	}
	return false
}

// ProbeVisionCapability calls upstream /api/show and reports vision support.
// OpenAI-compat upstreams have no /api/show — fall back to name heuristics.
func (p *Proxy) ProbeVisionCapability(ctx context.Context, svc store.Service, upstreamModel string) (bool, error) {
	if p == nil || IsOpenAICompatKind(svc.Kind) {
		return modelNameSuggestsVision(upstreamModel), nil
	}
	base := p.HTTP
	if base == nil {
		base = http.DefaultClient
	}
	client, err := httputil.ClientForService(base, svc.TLSSkipVerify)
	if err != nil {
		return false, err
	}
	payload, _ := json.Marshal(map[string]string{"name": upstreamModel, "model": upstreamModel})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(svc.BaseURL, "/")+"/api/show", bytes.NewReader(payload))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	if svc.UpstreamToken != "" {
		req.Header.Set(svc.AuthHeaderName, authValue(svc))
	}
	trace.ApplyUpstreamFromContext(ctx, req.Header)
	resp, err := client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		return modelNameSuggestsVision(upstreamModel), nil
	}
	return ModelSupportsVision(body, upstreamModel), nil
}

// VisionUnsupportedError is returned when the selected model cannot accept images.
type VisionUnsupportedError struct {
	Model string
}

func (e VisionUnsupportedError) Error() string {
	return fmt.Sprintf("modèle %q ne gère pas la vision / multimodal (pas de capacité vision sur le nœud)", e.Model)
}

func writeVisionRejectOpenAI(w http.ResponseWriter, publicModel string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Uniflot-Vision", "unsupported")
	w.WriteHeader(http.StatusBadRequest)
	msg := fmt.Sprintf("model %q does not support vision/multimodal images", publicModel)
	_, _ = w.Write([]byte(fmt.Sprintf(`{"error":{"message":%q,"type":"invalid_request_error","code":"vision_unsupported","param":"messages"}}`, msg)))
}

func writeVisionRejectOllama(w http.ResponseWriter, publicModel string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Uniflot-Vision", "unsupported")
	w.WriteHeader(http.StatusBadRequest)
	_, _ = w.Write([]byte(fmt.Sprintf(`{"error":%q}`, VisionUnsupportedError{Model: publicModel}.Error())))
}
