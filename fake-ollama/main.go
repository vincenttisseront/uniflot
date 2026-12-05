package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type modelInfo struct {
	Name       string `json:"name"`
	Model      string `json:"model"`
	ModifiedAt string `json:"modified_at"`
	Size       int64  `json:"size"`
	Digest     string `json:"digest"`
}

type loadedModel struct {
	Name      string
	KeepUntil time.Time
	Forever   bool
}

type server struct {
	name          string
	token         string
	models        []modelInfo
	chunkDelay    time.Duration
	chunkCount    int
	mu            sync.Mutex
	active        int
	totalRequests atomic.Int64
	byModel       sync.Map // model -> *atomic.Int64
	forceStatus   int      // optional override for next tags (0 = normal)
	rejectAuth    bool
	loaded        map[string]loadedModel // warm pool residency
	lastHeaders   map[string]string      // inbound headers from last generation/embed (lot 18)
	lastPath      string
	lastChatBody  map[string]any // last /api/chat JSON (lot 19 vision/tools)
}

func main() {
	addr := envOr("LISTEN_ADDR", ":11434")
	name := envOr("FAKE_NAME", "ollama-fake")
	token := envOr("FAKE_TOKEN", "fake-token")
	modelsRaw := envOr("FAKE_MODELS", "code:latest")
	chunkDelayMs, _ := strconv.Atoi(envOr("CHUNK_DELAY_MS", "200"))
	chunkCount, _ := strconv.Atoi(envOr("CHUNK_COUNT", "15"))

	s := &server{
		name:       name,
		token:      token,
		chunkDelay: time.Duration(chunkDelayMs) * time.Millisecond,
		chunkCount: chunkCount,
		loaded:     map[string]loadedModel{},
	}
	for _, m := range strings.Split(modelsRaw, ",") {
		m = strings.TrimSpace(m)
		if m == "" {
			continue
		}
		// Digest stable per model name so replica identity matches across fake hosts
		// (override via /debug/set-digest for divergence tests).
		s.addModelLocked(m, fmt.Sprintf("sha256:fake-%s", strings.ReplaceAll(m, ":", "-")))
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/tags", s.auth(s.handleTags))
	mux.HandleFunc("/api/show", s.auth(s.handleShow))
	mux.HandleFunc("/api/ps", s.auth(s.handlePS))
	mux.HandleFunc("/api/generate", s.auth(s.handleGenerate))
	mux.HandleFunc("/api/chat", s.auth(s.handleChat))
	mux.HandleFunc("/api/embed", s.auth(s.handleEmbed))
	mux.HandleFunc("/api/embeddings", s.auth(s.handleEmbed))
	mux.HandleFunc("/api/version", s.auth(s.handleVersion))
	mux.HandleFunc("/debug/stats", s.handleStats)
	mux.HandleFunc("/debug/last-headers", s.handleLastHeaders)
	mux.HandleFunc("/debug/last-chat", s.handleLastChat)
	mux.HandleFunc("/debug/loaded", s.handleLoaded)
	mux.HandleFunc("/debug/add-model", s.handleAddModel)
	mux.HandleFunc("/debug/set-digest", s.handleSetDigest)
	mux.HandleFunc("/debug/set-token", s.handleSetToken)
	mux.HandleFunc("/debug/force-status", s.handleForceStatus)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	log.Printf("%s listening on %s models=%v", name, addr, modelsRaw)
	log.Fatal(http.ListenAndServe(addr, mux))
}

func (s *server) addModelLocked(name, digest string) {
	s.models = append(s.models, modelInfo{
		Name:       name,
		Model:      name,
		ModifiedAt: time.Now().UTC().Format(time.RFC3339),
		Size:       1_000_000_000,
		Digest:     digest,
	})
	s.byModel.Store(name, &atomic.Int64{})
	base := strings.Split(name, ":")[0]
	if base != name {
		s.byModel.Store(base, &atomic.Int64{})
	}
}

func (s *server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		reject := s.rejectAuth
		token := s.token
		force := s.forceStatus
		s.mu.Unlock()
		if force != 0 && strings.HasSuffix(r.URL.Path, "/api/tags") {
			if force == http.StatusTooManyRequests {
				w.Header().Set("Retry-After", "3")
			}
			http.Error(w, fmt.Sprintf(`{"error":"forced %d"}`, force), force)
			return
		}
		auth := r.Header.Get("Authorization")
		want := "Bearer " + token
		if reject || auth != want {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		s.captureHeaders(r)
		next(w, r)
	}
}

func (s *server) captureHeaders(r *http.Request) {
	path := r.URL.Path
	if !(strings.HasSuffix(path, "/api/chat") || strings.HasSuffix(path, "/api/generate") ||
		strings.HasSuffix(path, "/api/embed") || strings.HasSuffix(path, "/api/embeddings") ||
		strings.HasSuffix(path, "/api/show")) {
		return
	}
	keep := []string{"X-Request-Id", "X-Request-ID", "traceparent", "tracestate", "Authorization", "Content-Type"}
	out := map[string]string{}
	for _, k := range keep {
		if v := r.Header.Get(k); v != "" {
			out[k] = v
		}
	}
	s.mu.Lock()
	s.lastHeaders = out
	s.lastPath = path
	s.mu.Unlock()
}

func (s *server) handleLastHeaders(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	hdrs := map[string]string{}
	for k, v := range s.lastHeaders {
		hdrs[k] = v
	}
	writeJSON(w, map[string]any{
		"path":    s.lastPath,
		"headers": hdrs,
	})
}

func (s *server) handleLastChat(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastChatBody == nil {
		writeJSON(w, map[string]any{"body": nil})
		return
	}
	writeJSON(w, map[string]any{"body": s.lastChatBody})
}

func (s *server) handleTags(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	models := append([]modelInfo{}, s.models...)
	s.mu.Unlock()
	writeJSON(w, map[string]any{"models": models})
}

func (s *server) handleShow(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name  string `json:"name"`
		Model string `json:"model"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	name := body.Name
	if name == "" {
		name = body.Model
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.models {
		if m.Name == name || strings.Split(m.Name, ":")[0] == name {
			caps := []string{"completion"}
			family := "fake"
			families := []string{"fake"}
			modelInfo := map[string]any{"general.basename": m.Name}
			if modelLooksVision(m.Name) {
				caps = append(caps, "vision")
				family = "llava"
				families = []string{"llava", "clip"}
				modelInfo["llava.vision.block_count"] = 1
			}
			writeJSON(w, map[string]any{
				"modelfile":    "# fake",
				"parameters":    "",
				"template":     "{{ .Prompt }}",
				"details":      map[string]any{"family": family, "families": families},
				"model_info":   modelInfo,
				"capabilities": caps,
			})
			return
		}
	}
	http.Error(w, `{"error":"model not found"}`, http.StatusNotFound)
}

func modelLooksVision(name string) bool {
	n := strings.ToLower(name)
	for _, hint := range []string{"llava", "bakllava", "vision", "moondream", "minicpm-v", "qwen2-vl"} {
		if strings.Contains(n, hint) {
			return true
		}
	}
	return false
}

func (s *server) handleVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]string{"version": "0.0.0-fake"})
}

func (s *server) handlePS(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLoadedLocked()
	out := make([]map[string]any, 0, len(s.loaded))
	for _, m := range s.loaded {
		out = append(out, map[string]any{
			"name":  m.Name,
			"model": m.Name,
		})
	}
	writeJSON(w, map[string]any{"models": out})
}

func (s *server) handleLoaded(w http.ResponseWriter, _ *http.Request) {
	s.handlePS(w, nil)
}

func (s *server) expireLoadedLocked() {
	now := time.Now()
	for k, m := range s.loaded {
		if m.Forever {
			continue
		}
		if !m.KeepUntil.IsZero() && now.After(m.KeepUntil) {
			delete(s.loaded, k)
		}
	}
}

func (s *server) markLoaded(model string, keepAlive any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if model == "" {
		return
	}
	entry := loadedModel{Name: model}
	switch v := keepAlive.(type) {
	case float64:
		if v < 0 {
			entry.Forever = true
		} else if v == 0 {
			delete(s.loaded, model)
			return
		} else {
			entry.KeepUntil = time.Now().Add(time.Duration(v) * time.Second)
		}
	case string:
		sec := parseKeepAlive(v)
		if sec < 0 {
			entry.Forever = true
		} else if sec == 0 {
			delete(s.loaded, model)
			return
		} else {
			entry.KeepUntil = time.Now().Add(time.Duration(sec) * time.Second)
		}
	default:
		entry.KeepUntil = time.Now().Add(5 * time.Minute)
	}
	s.loaded[model] = entry
}

func parseKeepAlive(v string) int {
	v = strings.TrimSpace(strings.ToLower(v))
	if v == "" {
		return 300
	}
	if v == "-1" {
		return -1
	}
	mult := 1
	if strings.HasSuffix(v, "h") {
		mult = 3600
		v = strings.TrimSuffix(v, "h")
	} else if strings.HasSuffix(v, "m") {
		mult = 60
		v = strings.TrimSuffix(v, "m")
	} else if strings.HasSuffix(v, "s") {
		v = strings.TrimSuffix(v, "s")
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 300
	}
	return n * mult
}

func (s *server) handleGenerate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Model     string `json:"model"`
		Prompt    string `json:"prompt"`
		Stream    *bool  `json:"stream"`
		KeepAlive any    `json:"keep_alive"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
		return
	}
	s.markLoaded(body.Model, body.KeepAlive)
	stream := true
	if body.Stream != nil {
		stream = *body.Stream
	}
	s.serveGeneration(w, r, body.Model, stream, "generate", chatOpts{})
}

func (s *server) handleChat(w http.ResponseWriter, r *http.Request) {
	rawBody, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
		return
	}
	var body struct {
		Model      string          `json:"model"`
		Stream     *bool           `json:"stream"`
		Messages   []any           `json:"messages"`
		KeepAlive  any             `json:"keep_alive"`
		Tools      []any           `json:"tools"`
		ToolChoice any             `json:"tool_choice"`
		Format     json.RawMessage `json:"format"`
	}
	if err := json.Unmarshal(rawBody, &body); err != nil {
		http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
		return
	}
	var asMap map[string]any
	_ = json.Unmarshal(rawBody, &asMap)
	s.mu.Lock()
	s.lastChatBody = asMap
	s.mu.Unlock()

	s.markLoaded(body.Model, body.KeepAlive)
	// Warm-pool load: empty messages + keep_alive, no generation needed.
	if len(body.Messages) == 0 && body.KeepAlive != nil {
		if !s.hasModel(body.Model) {
			http.Error(w, `{"error":"model not found"}`, http.StatusNotFound)
			return
		}
		s.totalRequests.Add(1)
		s.incModel(body.Model)
		writeJSON(w, map[string]any{
			"model":   body.Model,
			"message": map[string]any{"role": "assistant", "content": ""},
			"done":    true,
		})
		return
	}
	stream := true
	if body.Stream != nil {
		stream = *body.Stream
	}
	opts := chatOpts{
		tools:           body.Tools,
		format:          body.Format,
		hasToolResults:  messagesHaveToolRole(body.Messages),
		hasImages:       messagesHaveImages(body.Messages),
	}
	s.serveGeneration(w, r, body.Model, stream, "chat", opts)
}

type chatOpts struct {
	tools          []any
	format         json.RawMessage
	hasToolResults bool
	hasImages      bool
}

func messagesHaveToolRole(msgs []any) bool {
	for _, item := range msgs {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		role, _ := m["role"].(string)
		if strings.EqualFold(role, "tool") {
			return true
		}
	}
	return false
}

func messagesHaveImages(msgs []any) bool {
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

func (s *server) handleEmbed(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Model  string `json:"model"`
		Input  any    `json:"input"`
		Prompt string `json:"prompt"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
		return
	}
	if !s.hasModel(body.Model) {
		http.Error(w, `{"error":"model not found"}`, http.StatusNotFound)
		return
	}
	s.totalRequests.Add(1)
	s.incModel(body.Model)

	inputs := expandEmbedInputs(body.Input, body.Prompt)
	embeddings := make([][]float64, 0, len(inputs))
	for i, in := range inputs {
		embeddings = append(embeddings, []float64{
			float64(i) * 0.01,
			float64(len(in)) * 0.001,
			0.3,
		})
	}
	if len(embeddings) == 0 {
		embeddings = [][]float64{{0.1, 0.2, 0.3}}
	}
	writeJSON(w, map[string]any{
		"model":      body.Model,
		"embeddings": embeddings,
	})
}

func expandEmbedInputs(input any, prompt string) []string {
	switch v := input.(type) {
	case string:
		if v != "" {
			return []string{v}
		}
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			switch s := item.(type) {
			case string:
				out = append(out, s)
			default:
				b, _ := json.Marshal(s)
				out = append(out, string(b))
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	if prompt != "" {
		return []string{prompt}
	}
	return nil
}

func (s *server) serveGeneration(w http.ResponseWriter, r *http.Request, model string, stream bool, kind string, opts chatOpts) {
	if !s.hasModel(model) {
		http.Error(w, `{"error":"model not found"}`, http.StatusNotFound)
		return
	}

	s.mu.Lock()
	s.active++
	s.mu.Unlock()
	s.totalRequests.Add(1)
	s.incModel(model)
	defer func() {
		s.mu.Lock()
		s.active--
		s.mu.Unlock()
	}()

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("X-Fake-Ollama", s.name)
	w.WriteHeader(http.StatusOK)

	content := fmt.Sprintf("[%s] réponse complète pour %s", s.name, model)
	if opts.hasImages {
		content = fmt.Sprintf("[%s] vision ok for %s (images seen)", s.name, model)
	}
	if opts.hasToolResults {
		content = fmt.Sprintf("[%s] after tool results for %s", s.name, model)
	}
	if len(bytes.TrimSpace(opts.format)) > 0 && string(opts.format) != "null" {
		var asStr string
		if err := json.Unmarshal(opts.format, &asStr); err == nil && asStr == "json" {
			content = `{"ok":true,"source":"fake-ollama","model":"` + model + `"}`
		} else {
			content = `{"ok":true,"schema":true,"model":"` + model + `"}`
		}
	}

	// When tools are provided (non-stream) and there are no prior tool results yet,
	// emit a single tool_call like a tool-capable Ollama model.
	wantTools := kind == "chat" && len(opts.tools) > 0 && !stream && !opts.hasToolResults
	toolName := firstToolName(opts.tools)

	if !stream {
		evalDur := int64(s.chunkDelay) * int64(s.chunkCount)
		if evalDur <= 0 {
			evalDur = int64(50 * time.Millisecond)
		}
		payload := map[string]any{
			"model":             model,
			"created_at":        time.Now().UTC().Format(time.RFC3339),
			"response":          content,
			"done":              true,
			"eval_count":        s.chunkCount,
			"eval_duration":     evalDur,
			"prompt_eval_count": 1,
			"total_duration":    evalDur,
		}
		if kind == "chat" {
			msg := map[string]any{"role": "assistant", "content": content}
			if wantTools && toolName != "" {
				msg["content"] = ""
				msg["tool_calls"] = []map[string]any{{
					"function": map[string]any{
						"name":      toolName,
						"arguments": map[string]any{"query": "fake", "source": s.name},
					},
				}}
			}
			payload["message"] = msg
			delete(payload, "response")
		}
		b, _ := json.Marshal(payload)
		_, _ = w.Write(append(b, '\n'))
		flusher.Flush()
		return
	}

	for i := 0; i < s.chunkCount; i++ {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(s.chunkDelay):
		}
		chunk := map[string]any{
			"model":      model,
			"created_at": time.Now().UTC().Format(time.RFC3339),
			"done":       false,
		}
		piece := fmt.Sprintf("mot%d ", i+1)
		if kind == "chat" {
			chunk["message"] = map[string]any{"role": "assistant", "content": piece}
		} else {
			chunk["response"] = piece
		}
		b, _ := json.Marshal(chunk)
		if _, err := w.Write(append(b, '\n')); err != nil {
			return
		}
		flusher.Flush()
	}

	evalDur := int64(s.chunkDelay) * int64(s.chunkCount)
	if evalDur <= 0 {
		evalDur = int64(50 * time.Millisecond)
	}
	final := map[string]any{
		"model":             model,
		"created_at":        time.Now().UTC().Format(time.RFC3339),
		"done":              true,
		"done_reason":       "stop",
		"total_duration":    evalDur,
		"eval_count":        s.chunkCount,
		"eval_duration":     evalDur,
		"prompt_eval_count": 1,
	}
	if kind == "chat" {
		msg := map[string]any{"role": "assistant", "content": ""}
		if len(opts.tools) > 0 && toolName != "" {
			msg["tool_calls"] = []map[string]any{{
				"function": map[string]any{
					"name":      toolName,
					"arguments": map[string]any{"query": "fake", "source": s.name},
				},
			}}
			final["done_reason"] = "tool_calls"
		}
		final["message"] = msg
	} else {
		final["response"] = ""
	}
	b, _ := json.Marshal(final)
	_, _ = w.Write(append(b, '\n'))
	flusher.Flush()
	_, _ = io.Copy(io.Discard, r.Body)
}

func firstToolName(tools []any) string {
	for _, t := range tools {
		m, ok := t.(map[string]any)
		if !ok {
			continue
		}
		fn, _ := m["function"].(map[string]any)
		if fn == nil {
			continue
		}
		name, _ := fn["name"].(string)
		if name != "" {
			return name
		}
	}
	return ""
}

func (s *server) handleStats(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	active := s.active
	models := append([]modelInfo{}, s.models...)
	s.mu.Unlock()
	byModel := map[string]int64{}
	s.byModel.Range(func(k, v any) bool {
		byModel[k.(string)] = v.(*atomic.Int64).Load()
		return true
	})
	writeJSON(w, map[string]any{
		"name":           s.name,
		"active":         active,
		"total_requests": s.totalRequests.Load(),
		"by_model":       byModel,
		"models":         models,
	})
}

func (s *server) handleAddModel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Name   string `json:"name"`
		Digest string `json:"digest"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name == "" {
		http.Error(w, `{"error":"name required"}`, http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.models {
		if m.Name == body.Name {
			writeJSON(w, map[string]any{"ok": true, "exists": true})
			return
		}
	}
	digest := body.Digest
	if digest == "" {
		digest = fmt.Sprintf("sha256:fake-%s", strings.ReplaceAll(body.Name, ":", "-"))
	}
	s.addModelLocked(body.Name, digest)
	writeJSON(w, map[string]any{"ok": true, "name": body.Name, "digest": digest})
}

func (s *server) handleSetDigest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Name   string `json:"name"`
		Digest string `json:"digest"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name == "" || body.Digest == "" {
		http.Error(w, `{"error":"name and digest required"}`, http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, m := range s.models {
		if m.Name == body.Name {
			s.models[i].Digest = body.Digest
			writeJSON(w, map[string]any{"ok": true})
			return
		}
	}
	http.Error(w, `{"error":"model not found"}`, http.StatusNotFound)
}

func (s *server) handleSetToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Token      string `json:"token"`
		RejectAuth *bool  `json:"reject_auth"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if body.Token != "" {
		s.token = body.Token
	}
	if body.RejectAuth != nil {
		s.rejectAuth = *body.RejectAuth
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (s *server) handleForceStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Status int `json:"status"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	s.mu.Lock()
	s.forceStatus = body.Status
	s.mu.Unlock()
	writeJSON(w, map[string]any{"ok": true, "status": body.Status})
}

func (s *server) hasModel(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.models {
		if m.Name == name || strings.Split(m.Name, ":")[0] == name {
			return true
		}
	}
	return false
}

func (s *server) incModel(name string) {
	if v, ok := s.byModel.Load(name); ok {
		v.(*atomic.Int64).Add(1)
		return
	}
	base := strings.Split(name, ":")[0]
	if v, ok := s.byModel.Load(base); ok {
		v.(*atomic.Int64).Add(1)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
