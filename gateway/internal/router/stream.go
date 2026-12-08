package router

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"
)

var (
	// ErrSlowClient is returned when the downstream write exceeds the configured timeout.
	ErrSlowClient = errors.New("slow client: write timeout")
	// ErrStreamBufferFull is returned when the upstream reader cannot enqueue because the client lags.
	ErrStreamBufferFull = errors.New("slow client: stream buffer full")
)

// StreamPolicy controls gateway-side SSE/NDJSON coalescing and slow-client abort (lot 13).
type StreamPolicy struct {
	CoalesceMs       int // buffer window before flush; 0 = flush each read
	CoalesceMaxBytes int // flush when pending reaches this size
	WriteTimeoutMs   int // abort upstream if a client write blocks this long; 0 = no timeout
}

func normalizeStreamPolicy(p StreamPolicy) StreamPolicy {
	if p.CoalesceMs < 0 {
		p.CoalesceMs = 0
	}
	if p.CoalesceMaxBytes <= 0 {
		p.CoalesceMaxBytes = 4096
	}
	if p.WriteTimeoutMs < 0 {
		p.WriteTimeoutMs = 0
	}
	return p
}

func streamModeHeader(p StreamPolicy) string {
	p = normalizeStreamPolicy(p)
	if p.CoalesceMs == 0 && p.WriteTimeoutMs == 0 {
		return "passthrough"
	}
	if p.CoalesceMs > 0 {
		return "coalesce"
	}
	return "backpressure"
}

type streamPacket struct {
	b   []byte
	err error
}

// PipeUpstreamStream copies an Ollama NDJSON/byte stream to the client with coalescing
// and slow-client abort. cancel must cancel the upstream request context.
func PipeUpstreamStream(dst http.ResponseWriter, src io.Reader, cancel context.CancelFunc, policy StreamPolicy) error {
	policy = normalizeStreamPolicy(policy)
	flusher, _ := dst.(http.Flusher)

	queue := make(chan streamPacket, 32)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		buf := make([]byte, 4096)
		for {
			n, err := src.Read(buf)
			if n > 0 {
				cp := make([]byte, n)
				copy(cp, buf[:n])
				if !enqueueStream(queue, streamPacket{b: cp}, policy.WriteTimeoutMs, cancel) {
					return
				}
			}
			if err != nil {
				if err != io.EOF {
					_ = enqueueStream(queue, streamPacket{err: err}, policy.WriteTimeoutMs, cancel)
				}
				close(queue)
				return
			}
		}
	}()

	var pending []byte
	var timer *time.Timer
	var timerC <-chan time.Time
	stopTimer := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer = nil
			timerC = nil
		}
	}
	armTimer := func() {
		if policy.CoalesceMs <= 0 {
			return
		}
		stopTimer()
		timer = time.NewTimer(time.Duration(policy.CoalesceMs) * time.Millisecond)
		timerC = timer.C
	}
	flush := func() error {
		stopTimer()
		if len(pending) == 0 {
			return nil
		}
		err := writeClient(dst, flusher, pending, policy.WriteTimeoutMs, cancel)
		pending = pending[:0]
		return err
	}
	shouldFlushNow := func() bool {
		if len(pending) == 0 {
			return false
		}
		if policy.CoalesceMs <= 0 {
			return true
		}
		if len(pending) >= policy.CoalesceMaxBytes {
			return true
		}
		return bytes.Contains(pending, []byte{'\n'}) && len(pending) >= 256
	}

	defer func() {
		stopTimer()
		wg.Wait()
	}()

	for {
		select {
		case pkt, ok := <-queue:
			if !ok {
				return flush()
			}
			if pkt.err != nil {
				_ = flush()
				return pkt.err
			}
			pending = append(pending, pkt.b...)
			if shouldFlushNow() {
				if err := flush(); err != nil {
					return err
				}
			} else if len(pending) > 0 && timerC == nil {
				armTimer()
			}
		case <-timerC:
			if err := flush(); err != nil {
				return err
			}
		}
	}
}

func enqueueStream(queue chan streamPacket, pkt streamPacket, writeTimeoutMs int, cancel context.CancelFunc) bool {
	select {
	case queue <- pkt:
		return true
	default:
	}
	to := time.Duration(writeTimeoutMs) * time.Millisecond
	if to <= 0 {
		to = 5 * time.Second
	}
	timer := time.NewTimer(to)
	defer timer.Stop()
	select {
	case queue <- pkt:
		return true
	case <-timer.C:
		if cancel != nil {
			cancel()
		}
		select {
		case queue <- streamPacket{err: ErrStreamBufferFull}:
		default:
		}
		return false
	}
}

func writeClient(dst http.ResponseWriter, flusher http.Flusher, b []byte, writeTimeoutMs int, cancel context.CancelFunc) error {
	if len(b) == 0 {
		return nil
	}
	to := time.Duration(writeTimeoutMs) * time.Millisecond
	if to > 0 {
		if rc := http.NewResponseController(dst); rc != nil {
			_ = rc.SetWriteDeadline(time.Now().Add(to))
			defer func() { _ = rc.SetWriteDeadline(time.Time{}) }()
		}
	}
	done := make(chan error, 1)
	go func() {
		_, err := dst.Write(b)
		if err == nil && flusher != nil {
			flusher.Flush()
		}
		done <- err
	}()
	if to <= 0 {
		err := <-done
		if err != nil && cancel != nil {
			cancel()
		}
		return err
	}
	select {
	case err := <-done:
		if err != nil && cancel != nil {
			cancel()
		}
		return err
	case <-time.After(to):
		if cancel != nil {
			cancel()
		}
		return ErrSlowClient
	}
}

// OpenAISSEMeta carries identifiers for coalesced chat.completion.chunk events.
type OpenAISSEMeta struct {
	ID      string
	Created int64
	Model   string
}

// RewriteSSEModelReader wraps an OpenAI SSE byte stream and rewrites each
// data JSON object's "model" field to LogicalModel. Incomplete lines are
// buffered across Read calls. Non-opaque paths can keep using PipeUpstreamStream
// / PipeOpenAISSE unchanged; openai.go can wrap the upstream body with this
// reader before piping when client opacity is required.
type RewriteSSEModelReader struct {
	R            io.Reader
	LogicalModel string

	buf bytes.Buffer // unprocessed input
	out bytes.Buffer // bytes ready for the next Read
	eof bool
}

// NewRewriteSSEModelReader returns an io.Reader that rewrites OpenAI SSE model ids.
// If logicalModel is empty, the underlying reader is returned unchanged.
func NewRewriteSSEModelReader(r io.Reader, logicalModel string) io.Reader {
	if r == nil || logicalModel == "" {
		return r
	}
	return &RewriteSSEModelReader{R: r, LogicalModel: logicalModel}
}

func (rr *RewriteSSEModelReader) Read(p []byte) (int, error) {
	if rr == nil || rr.R == nil {
		return 0, io.EOF
	}
	for rr.out.Len() == 0 && !rr.eof {
		tmp := make([]byte, 4096)
		n, err := rr.R.Read(tmp)
		if n > 0 {
			_, _ = rr.buf.Write(tmp[:n])
			rr.drainLines(false)
		}
		if err != nil {
			if err == io.EOF {
				rr.eof = true
				rr.drainLines(true)
				if rr.out.Len() == 0 {
					return 0, io.EOF
				}
				break
			}
			if rr.out.Len() == 0 {
				return 0, err
			}
			break
		}
	}
	n, _ := rr.out.Read(p)
	if n > 0 {
		return n, nil
	}
	if rr.eof {
		return 0, io.EOF
	}
	return 0, nil
}

// drainLines rewrites complete lines (ending in \n). When flush is true, any
// trailing partial line is emitted as a final chunk.
func (rr *RewriteSSEModelReader) drainLines(flush bool) {
	for {
		data := rr.buf.Bytes()
		idx := bytes.IndexByte(data, '\n')
		if idx < 0 {
			if flush && len(data) > 0 {
				rr.out.Write(RewriteOpenAISSEModel(append([]byte(nil), data...), rr.LogicalModel))
				rr.buf.Reset()
			}
			return
		}
		line := append([]byte(nil), data[:idx+1]...)
		rr.buf.Next(idx + 1)
		rr.out.Write(RewriteOpenAISSEModel(line, rr.LogicalModel))
	}
}

// PipeOpenAISSE reads Ollama NDJSON chat chunks and emits coalesced OpenAI SSE events.
func PipeOpenAISSE(dst http.ResponseWriter, src io.Reader, cancel context.CancelFunc, policy StreamPolicy, meta OpenAISSEMeta) error {
	policy = normalizeStreamPolicy(policy)
	flusher, _ := dst.(http.Flusher)

	type ollamaChunk struct {
		Message  OllamaMessage `json:"message"`
		Response string        `json:"response"`
		Done     bool          `json:"done"`
	}

	type readResult struct {
		chunk ollamaChunk
		err   error
		eof   bool
	}
	reads := make(chan readResult, 16)
	go func() {
		defer close(reads)
		dec := json.NewDecoder(src)
		for {
			var chunk ollamaChunk
			if err := dec.Decode(&chunk); err != nil {
				if err == io.EOF {
					reads <- readResult{eof: true}
					return
				}
				reads <- readResult{err: err}
				return
			}
			reads <- readResult{chunk: chunk}
			if chunk.Done {
				return
			}
		}
	}()

	var contentBuf bytes.Buffer
	var lastToolCalls OllamaMessage
	flushEvent := func(done bool) error {
		piece := contentBuf.String()
		contentBuf.Reset()
		openaiMsg, finish := MapOllamaAssistantToOpenAI(lastToolCalls, "")
		hasTools := finish == "tool_calls"
		if piece == "" && !done && !hasTools {
			return nil
		}
		delta := map[string]any{
			"role": "assistant",
		}
		if piece != "" {
			delta["content"] = piece
		} else if done && !hasTools {
			delta["content"] = ""
		}
		if done && hasTools {
			if tc, ok := openaiMsg["tool_calls"]; ok {
				delta["tool_calls"] = tc
			}
			if piece == "" {
				delta["content"] = nil
			}
		}
		var finishReason any
		if done {
			finishReason = finish
			if !hasTools {
				finishReason = "stop"
			}
		}
		event := map[string]any{
			"id":      meta.ID,
			"object":  "chat.completion.chunk",
			"created": meta.Created,
			"model":   meta.Model,
			"choices": []map[string]any{{
				"index":         0,
				"delta":         delta,
				"finish_reason": finishReason,
			}},
		}
		b, _ := json.Marshal(event)
		line := append([]byte("data: "), b...)
		line = append(line, '\n', '\n')
		if err := writeClient(dst, flusher, line, policy.WriteTimeoutMs, cancel); err != nil {
			return err
		}
		if done {
			return writeClient(dst, flusher, []byte("data: [DONE]\n\n"), policy.WriteTimeoutMs, cancel)
		}
		return nil
	}

	var timer *time.Timer
	var timerC <-chan time.Time
	stopTimer := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer = nil
			timerC = nil
		}
	}
	armTimer := func() {
		if policy.CoalesceMs <= 0 {
			return
		}
		stopTimer()
		timer = time.NewTimer(time.Duration(policy.CoalesceMs) * time.Millisecond)
		timerC = timer.C
	}
	defer stopTimer()

	for {
		select {
		case rr, ok := <-reads:
			if !ok || rr.eof {
				if contentBuf.Len() > 0 || len(lastToolCalls.ToolCalls) > 0 {
					return flushEvent(true)
				}
				return writeClient(dst, flusher, []byte("data: [DONE]\n\n"), policy.WriteTimeoutMs, cancel)
			}
			if rr.err != nil {
				_ = flushEvent(false)
				return rr.err
			}
			piece := rr.chunk.Message.Content
			if piece == "" {
				piece = rr.chunk.Response
			}
			if piece != "" {
				_, _ = contentBuf.WriteString(piece)
			}
			if len(rr.chunk.Message.ToolCalls) > 0 {
				lastToolCalls = rr.chunk.Message
			}
			if rr.chunk.Done {
				stopTimer()
				return flushEvent(true)
			}
			if policy.CoalesceMs <= 0 || contentBuf.Len() >= policy.CoalesceMaxBytes {
				stopTimer()
				if err := flushEvent(false); err != nil {
					return err
				}
			} else if contentBuf.Len() > 0 && timerC == nil {
				armTimer()
			}
		case <-timerC:
			timer = nil
			timerC = nil
			if err := flushEvent(false); err != nil {
				return err
			}
		}
	}
}
