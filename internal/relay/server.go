package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Server struct {
	cfg    Config
	client *http.Client
}

func NewServer(cfg Config) http.Handler {
	return NewServerWithClient(cfg, http.DefaultClient)
}

func NewServerWithClient(cfg Config, client *http.Client) http.Handler {
	cfg.ApplyDefaults()
	if client == nil {
		client = http.DefaultClient
	}
	return &Server{cfg: cfg, client: client}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/health":
		s.handleHealth(w, r)
	case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
		s.handleModels(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions":
		s.handleChatCompletions(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		writeError(w, http.StatusUnauthorized, ErrUnauthorized.Error())
		return
	}

	models := make([]map[string]string, 0, len(s.cfg.Profiles))
	for _, profile := range s.cfg.Profiles {
		if !profile.IsEnabled() {
			continue
		}
		models = append(models, map[string]string{
			"id":       profile.Name,
			"object":   "model",
			"owned_by": "hermes-profile-relay",
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"object": "list",
		"data":   models,
	})
}

func (s *Server) handleChatCompletions(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		writeError(w, http.StatusUnauthorized, ErrUnauthorized.Error())
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read request body")
		return
	}

	var payload struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON request body")
		return
	}
	if payload.Model == "" {
		writeError(w, http.StatusBadRequest, "model is required")
		return
	}

	profile, ok := s.profileForModel(payload.Model)
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("profile %q not found", payload.Model))
		return
	}

	upstreamReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, profile.BackendURL(), bytes.NewReader(body))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create upstream request")
		return
	}
	copyRequestHeaders(upstreamReq.Header, r.Header)
	upstreamReq.Header.Set("Authorization", "Bearer "+profile.Key)
	upstreamReq.ContentLength = int64(len(body))

	resp, err := s.client.Do(upstreamReq)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	defer resp.Body.Close()

	copyResponseHeaders(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	if err := copyStreaming(w, resp.Body); err != nil && !errors.Is(err, context.Canceled) {
		return
	}
}

func (s *Server) authorized(r *http.Request) bool {
	if s.cfg.Listen.Key == "" {
		return true
	}
	return r.Header.Get("Authorization") == "Bearer "+s.cfg.Listen.Key
}

func (s *Server) profileForModel(model string) (ProfileConfig, bool) {
	for _, profile := range s.cfg.Profiles {
		if profile.Name == model && profile.IsEnabled() {
			return profile, true
		}
	}
	return ProfileConfig{}, false
}

func copyRequestHeaders(dst, src http.Header) {
	for key, values := range src {
		if strings.EqualFold(key, "Host") || strings.EqualFold(key, "Content-Length") {
			continue
		}
		for _, value := range values {
			dst.Add(key, value)
		}
	}
}

func copyResponseHeaders(dst, src http.Header) {
	for key, values := range src {
		if hopByHopHeader(key) {
			continue
		}
		for _, value := range values {
			dst.Add(key, value)
		}
	}
}

func hopByHopHeader(key string) bool {
	switch strings.ToLower(key) {
	case "connection", "keep-alive", "proxy-authenticate", "proxy-authorization", "te", "trailer", "transfer-encoding", "upgrade":
		return true
	default:
		return false
	}
}

func copyStreaming(w http.ResponseWriter, r io.Reader) error {
	buf := make([]byte, 32*1024)
	for {
		n, readErr := r.Read(buf)
		if n > 0 {
			if _, err := w.Write(buf[:n]); err != nil {
				return err
			}
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return nil
			}
			return readErr
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{
			"message": message,
		},
	})
}

func ListenAndServe(ctx context.Context, cfg Config, supervisor *Supervisor) error {
	cfg.ApplyDefaults()
	srv := &http.Server{
		Addr:              cfg.Listen.Address(),
		Handler:           NewServer(cfg),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if supervisor != nil {
			_ = supervisor.Stop()
		}
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return err
		}
		return nil
	case err := <-supervisorDone(supervisor):
		if supervisor != nil {
			_ = supervisor.Stop()
		}
		_ = srv.Shutdown(context.Background())
		if err != nil {
			return err
		}
		return fmt.Errorf("supervised profile command exited")
	case err := <-errCh:
		if supervisor != nil {
			_ = supervisor.Stop()
		}
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func supervisorDone(supervisor *Supervisor) <-chan error {
	if supervisor == nil {
		return nil
	}
	return supervisor.Done()
}
