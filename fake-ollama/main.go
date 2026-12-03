package main

import (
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
	}
	for _, m := range strings.Split(modelsRaw, ",") {
		m = strings.TrimSpace(m)
		if m == "" {
			continue
		}
		digest := fmt.Sprintf("sha256:fake-%s-%s", name, strings.ReplaceAll(m, ":", "-"))
		s.models = append(s.models, modelInfo{
			Name:       m,
			Model:      m,
			ModifiedAt: time.Now().UTC().Format(time.RFC3339),
			Size:       1_000_000_000,
			Digest:     digest,
		})
		s.byModel.Store(m, &atomic.Int64{})
		base := strings.Split(m, ":")[0]
		if base != m {
			s.byModel.Store(base, &atomic.Int64{})
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/tags", s.auth(s.handleTags))
	mux.HandleFunc("/api/show", s.auth(s.handleShow))
	mux.HandleFunc("/api/generate", s.auth(s.handleGenerate))
	mux.HandleFunc("/api/chat", s.auth(s.handleChat))
	mux.HandleFunc("/api/version", s.auth(s.handleVersion))
	mux.HandleFunc("/debug/stats", s.handleStats)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	log.Printf("%s listening on %s models=%v", name, addr, modelsRaw)
	log.Fatal(http.ListenAndServe(addr, mux))
}

func (s *server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		want := "Bearer " + s.token
		if auth != want {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (s *server) handleTags(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"models": s.models})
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
	for _, m := range s.models {
		if m.Name == name || strings.Split(m.Name, ":")[0] == name {
			writeJSON(w, map[string]any{
				"modelfile":  "# fake",
				"parameters":  "",
				"template":   "{{ .Prompt }}",
				"details":    map[string]any{"family": "fake"},
				"model_info": map[string]any{"general.basename": m.Name},
			})
			return
		}
	}
	http.Error(w, `{"error":"model not found"}`, http.StatusNotFound)
}

func (s *server) handleVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]string{"version": "0.0.0-fake"})
}

func (s *server) handleGenerate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Model  string `json:"model"`
		Prompt string `json:"prompt"`
		Stream *bool  `json:"stream"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
		return
	}
	stream := true
	if body.Stream != nil {
		stream = *body.Stream
	}
	s.serveGeneration(w, r, body.Model, stream, "generate")
}

func (s *server) handleChat(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Model    string `json:"model"`
		Stream   *bool  `json:"stream"`
		Messages []any  `json:"messages"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
		return
	}
	stream := true
	if body.Stream != nil {
		stream = *body.Stream
	}
	s.serveGeneration(w, r, body.Model, stream, "chat")
}

func (s *server) serveGeneration(w http.ResponseWriter, r *http.Request, model string, stream bool, kind string) {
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

	if !stream {
		payload := map[string]any{
			"model":      model,
			"created_at": time.Now().UTC().Format(time.RFC3339),
			"response":   fmt.Sprintf("[%s] réponse complète pour %s", s.name, model),
			"done":       true,
		}
		if kind == "chat" {
			payload["message"] = map[string]any{"role": "assistant", "content": payload["response"]}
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

	final := map[string]any{
		"model":            model,
		"created_at":       time.Now().UTC().Format(time.RFC3339),
		"done":             true,
		"done_reason":      "stop",
		"total_duration":   int64(s.chunkDelay) * int64(s.chunkCount),
		"eval_count":       s.chunkCount,
		"prompt_eval_count": 1,
	}
	if kind == "chat" {
		final["message"] = map[string]any{"role": "assistant", "content": ""}
	} else {
		final["response"] = ""
	}
	b, _ := json.Marshal(final)
	_, _ = w.Write(append(b, '\n'))
	flusher.Flush()
	_, _ = io.Copy(io.Discard, r.Body)
}

func (s *server) handleStats(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	active := s.active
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
	})
}

func (s *server) hasModel(name string) bool {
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
