package router

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

// ChatMessage is a role/content pair used by truncation.
// Extra preserves OpenAI tool metadata (tool_calls, tool_call_id, name) through truncation.
// Images are base64 payloads for Ollama vision (lot 19); preserved across truncation.
type ChatMessage struct {
	Role    string         `json:"role"`
	Content string         `json:"content"`
	Images  []string       `json:"images,omitempty"`
	Extra   map[string]any `json:"-"`
}

// ContextResult describes truncation applied before upstream.
type ContextResult struct {
	Messages   []ChatMessage
	Mode       store.ContextMode
	Applied    bool
	Dropped    int
	OrigTokens int
	OutTokens  int
}

// EstimateTokens approximates token count (~4 runes per token).
func EstimateTokens(s string) int {
	n := utf8.RuneCountInString(s)
	if n <= 0 {
		return 0
	}
	return (n + 3) / 4
}

func messagesTokens(msgs []ChatMessage) int {
	total := 0
	for _, m := range msgs {
		total += EstimateTokens(m.Role) + EstimateTokens(m.Content) + 4
		// Rough vision budget so truncation does not ignore image-bearing turns.
		total += len(m.Images) * 256
	}
	return total
}

// TruncateMessages applies sliding-window or summary policy to cap upstream tokens.
func TruncateMessages(msgs []ChatMessage, mode store.ContextMode, maxTokens int) ContextResult {
	if maxTokens <= 0 {
		maxTokens = 8192
	}
	orig := messagesTokens(msgs)
	out := ContextResult{
		Messages:   append([]ChatMessage(nil), msgs...),
		Mode:       mode,
		OrigTokens: orig,
		OutTokens:  orig,
	}
	if mode == "" || mode == store.ContextOff || len(msgs) == 0 || orig <= maxTokens {
		return out
	}

	var system []ChatMessage
	var rest []ChatMessage
	for _, m := range msgs {
		if strings.EqualFold(m.Role, "system") {
			system = append(system, m)
		} else {
			rest = append(rest, m)
		}
	}

	build := func(extra []ChatMessage, tail []ChatMessage) []ChatMessage {
		combined := make([]ChatMessage, 0, len(system)+len(extra)+len(tail))
		combined = append(combined, system...)
		combined = append(combined, extra...)
		combined = append(combined, tail...)
		return combined
	}

	// Largest suffix of rest that fits with system messages.
	start := len(rest)
	for i := 0; i <= len(rest); i++ {
		if messagesTokens(build(nil, rest[i:])) <= maxTokens {
			start = i
			break
		}
	}
	dropped := rest[:start]
	tail := rest[start:]
	out.Dropped = len(dropped)
	out.Applied = out.Dropped > 0

	if mode == store.ContextSummary && len(dropped) > 0 {
		summaryBudget := maxTokens / 4
		if summaryBudget < 64 {
			summaryBudget = 64
		}
		extra := []ChatMessage{{
			Role:    "system",
			Content: "[uniflot context summary]\n" + summarizeDropped(dropped, summaryBudget),
		}}
		for messagesTokens(build(extra, tail)) > maxTokens && utf8.RuneCountInString(extra[0].Content) > 32 {
			extra[0].Content = trimRunes(extra[0].Content, utf8.RuneCountInString(extra[0].Content)*3/4)
		}
		if messagesTokens(build(extra, tail)) <= maxTokens {
			out.Messages = build(extra, tail)
		} else {
			out.Messages = build(nil, tail)
		}
	} else {
		out.Messages = build(nil, tail)
	}

	// Last resort: drop oldest non-system, then trim content.
	for messagesTokens(out.Messages) > maxTokens && len(out.Messages) > 1 {
		idx := -1
		for i, m := range out.Messages {
			if !strings.EqualFold(m.Role, "system") {
				idx = i
				break
			}
		}
		if idx < 0 {
			idx = 0
		}
		out.Messages = append(out.Messages[:idx], out.Messages[idx+1:]...)
		out.Dropped++
		out.Applied = true
	}
	if len(out.Messages) > 0 && messagesTokens(out.Messages) > maxTokens {
		out.Messages[len(out.Messages)-1].Content = trimRunes(out.Messages[len(out.Messages)-1].Content, maxTokens*4)
		out.Applied = true
	}
	out.OutTokens = messagesTokens(out.Messages)
	return out
}

func summarizeDropped(dropped []ChatMessage, budgetTokens int) string {
	var b strings.Builder
	for _, m := range dropped {
		line := strings.TrimSpace(m.Role) + ": " + strings.TrimSpace(m.Content)
		if line == ":" {
			continue
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return trimRunes(strings.TrimSpace(b.String()), budgetTokens*4)
}

func trimRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	if max > 3 {
		return string(runes[:max-3]) + "..."
	}
	return string(runes[:max])
}

// TruncatePrompt caps a generate prompt string.
func TruncatePrompt(prompt string, mode store.ContextMode, maxTokens int) (string, ContextResult) {
	msgs := []ChatMessage{{Role: "user", Content: prompt}}
	res := TruncateMessages(msgs, mode, maxTokens)
	out := prompt
	if len(res.Messages) > 0 {
		out = res.Messages[0].Content
	}
	return out, res
}

// ApplyContextToOllamaBody mutates chat/generate JSON bodies when context policy is active.
func ApplyContextToOllamaBody(body []byte, mode store.ContextMode, maxTokens int) ([]byte, ContextResult) {
	res := ContextResult{Mode: mode}
	if mode == "" || mode == store.ContextOff {
		return body, res
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return body, res
	}
	if msgsRaw, ok := raw["messages"].([]any); ok && len(msgsRaw) > 0 {
		msgs := make([]ChatMessage, 0, len(msgsRaw))
		for _, item := range msgsRaw {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			role, _ := m["role"].(string)
			cm := ChatMessage{Role: role, Content: stringifyContent(m["content"])}
			if imgs, ok := m["images"].([]any); ok && len(imgs) > 0 {
				for _, img := range imgs {
					if s, ok := img.(string); ok && s != "" {
						cm.Images = append(cm.Images, s)
					}
				}
			}
			msgs = append(msgs, cm)
		}
		res = TruncateMessages(msgs, mode, maxTokens)
		encoded := make([]map[string]any, 0, len(res.Messages))
		for _, m := range res.Messages {
			row := map[string]any{"role": m.Role, "content": m.Content}
			if len(m.Images) > 0 {
				row["images"] = m.Images
			}
			encoded = append(encoded, row)
		}
		raw["messages"] = encoded
		b, err := json.Marshal(raw)
		if err != nil {
			return body, res
		}
		return b, res
	}
	if prompt, ok := raw["prompt"].(string); ok && prompt != "" {
		trimmed, tres := TruncatePrompt(prompt, mode, maxTokens)
		raw["prompt"] = trimmed
		b, err := json.Marshal(raw)
		if err != nil {
			return body, tres
		}
		return b, tres
	}
	return body, res
}

func stringifyContent(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case nil:
		return ""
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return ""
		}
		return string(b)
	}
}

func contextHeaderValue(res ContextResult) string {
	if res.Mode == "" || res.Mode == store.ContextOff {
		return "off"
	}
	if !res.Applied {
		return string(res.Mode)
	}
	return string(res.Mode) + ":truncated"
}
