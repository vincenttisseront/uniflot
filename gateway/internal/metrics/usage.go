package metrics

import (
	"bytes"
	"encoding/json"
	"io"
	"sync"
	"time"
)

// ObservedReader wraps an upstream body to capture TTFT and Ollama eval stats.
type ObservedReader struct {
	r       io.Reader
	started time.Time

	mu        sync.Mutex
	firstByte time.Duration
	sawFirst  bool
	buf       bytes.Buffer
}

// NewObservedReader starts timing from now.
func NewObservedReader(r io.Reader) *ObservedReader {
	return &ObservedReader{r: r, started: time.Now()}
}

func (o *ObservedReader) Read(p []byte) (int, error) {
	n, err := o.r.Read(p)
	if n > 0 {
		o.mu.Lock()
		if !o.sawFirst {
			o.sawFirst = true
			o.firstByte = time.Since(o.started)
		}
		// Cap buffered bytes used for trailing JSON scan.
		if o.buf.Len() < 256*1024 {
			_, _ = o.buf.Write(p[:n])
		} else {
			// Keep a sliding tail so final NDJSON line remains parseable.
			o.buf.Reset()
			_, _ = o.buf.Write(p[:n])
		}
		o.mu.Unlock()
	}
	return n, err
}

// TTFTMs returns milliseconds to first upstream byte (0 if none).
func (o *ObservedReader) TTFTMs() float64 {
	if o == nil {
		return 0
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.sawFirst {
		return 0
	}
	ms := float64(o.firstByte) / float64(time.Millisecond)
	if ms <= 0 {
		// Sub-millisecond responses still count as a sample.
		return 0.001
	}
	return ms
}

// TokensPerSec parses Ollama eval_count / eval_duration from buffered body.
func (o *ObservedReader) TokensPerSec() float64 {
	if o == nil {
		return 0
	}
	o.mu.Lock()
	raw := append([]byte(nil), o.buf.Bytes()...)
	o.mu.Unlock()
	return ParseTokensPerSec(raw)
}

// ParseTokensPerSec extracts throughput from Ollama NDJSON/JSON payloads.
func ParseTokensPerSec(raw []byte) float64 {
	if len(raw) == 0 {
		return 0
	}
	// Prefer last complete JSON object (final done chunk).
	lines := bytes.Split(raw, []byte{'\n'})
	for i := len(lines) - 1; i >= 0; i-- {
		line := bytes.TrimSpace(lines[i])
		if len(line) == 0 {
			continue
		}
		if tps := tokensFromJSON(line); tps > 0 {
			return tps
		}
	}
	return tokensFromJSON(bytes.TrimSpace(raw))
}

func tokensFromJSON(b []byte) float64 {
	var meta struct {
		EvalCount        int64 `json:"eval_count"`
		EvalDuration     int64 `json:"eval_duration"` // nanoseconds
		PromptEvalCount  int64 `json:"prompt_eval_count"`
		TotalDuration    int64 `json:"total_duration"`
		Usage            *struct {
			CompletionTokens int64 `json:"completion_tokens"`
			TotalTokens      int64 `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(b, &meta); err != nil {
		return 0
	}
	if meta.EvalCount > 0 && meta.EvalDuration > 0 {
		sec := float64(meta.EvalDuration) / 1e9
		if sec > 0 {
			return float64(meta.EvalCount) / sec
		}
	}
	if meta.EvalCount > 0 && meta.TotalDuration > 0 {
		sec := float64(meta.TotalDuration) / 1e9
		if sec > 0 {
			return float64(meta.EvalCount) / sec
		}
	}
	if meta.Usage != nil && meta.Usage.CompletionTokens > 0 && meta.TotalDuration > 0 {
		sec := float64(meta.TotalDuration) / 1e9
		if sec > 0 {
			return float64(meta.Usage.CompletionTokens) / sec
		}
	}
	return 0
}

// FallbackTokensPerSec estimates tokens/s from token count and wall duration.
func FallbackTokensPerSec(evalCount int, elapsed time.Duration) float64 {
	if evalCount <= 0 || elapsed <= 0 {
		return 0
	}
	sec := elapsed.Seconds()
	if sec <= 0 {
		return 0
	}
	return float64(evalCount) / sec
}
