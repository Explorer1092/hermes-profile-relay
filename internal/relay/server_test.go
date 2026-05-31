package relay

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestModelsListsEnabledProfiles(t *testing.T) {
	cfg := Config{
		Listen: ListenConfig{Host: "127.0.0.1", Port: 18080, Key: "relay-key"},
		Profiles: []ProfileConfig{
			{Name: "alpha", Port: 10001, Key: "alpha-key", Enabled: boolPtr(true)},
			{Name: "disabled", Port: 10002, Key: "disabled-key", Enabled: boolPtr(false)},
			{Name: "beta", Port: 10003, Key: "beta-key"},
		},
	}

	server := httptest.NewServer(NewServer(cfg))
	defer server.Close()

	req, err := http.NewRequest(http.MethodGet, server.URL+"/v1/models", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer relay-key")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	var payload struct {
		Object string `json:"object"`
		Data   []struct {
			ID     string `json:"id"`
			Object string `json:"object"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}

	got := []string{}
	for _, model := range payload.Data {
		got = append(got, model.ID)
		if model.Object != "model" {
			t.Fatalf("model object = %q, want model", model.Object)
		}
	}

	want := []string{"alpha", "beta"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("models = %v, want %v", got, want)
	}
}

func TestChatCompletionsRoutesByModelAndSetsProfileAuthorization(t *testing.T) {
	type upstreamRequest struct {
		auth string
		body string
	}
	requests := make(chan upstreamRequest, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("upstream path = %q", r.URL.Path)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		requests <- upstreamRequest{auth: r.Header.Get("Authorization"), body: string(body)}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"chatcmpl-1","model":"beta"}`)
	}))
	defer upstream.Close()

	cfg := Config{
		Profiles: []ProfileConfig{
			{Name: "alpha", Port: 1, Key: "alpha-key", Enabled: boolPtr(true)},
			{Name: "beta", Port: mustPort(t, upstream.URL), Key: "beta-key", Enabled: boolPtr(true)},
		},
	}
	server := httptest.NewServer(NewServer(cfg))
	defer server.Close()

	body := `{"model":"beta","messages":[{"role":"user","content":"hi"}]}`
	req, err := http.NewRequest(http.MethodPost, server.URL+"/v1/chat/completions", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer relay-key")
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	got := <-requests
	if got.auth != "Bearer beta-key" {
		t.Fatalf("upstream auth = %q, want Bearer beta-key", got.auth)
	}
	if got.body != body {
		t.Fatalf("upstream body = %q, want %q", got.body, body)
	}
}

func TestChatCompletionsRejectsUnknownModel(t *testing.T) {
	cfg := Config{Profiles: []ProfileConfig{{Name: "alpha", Port: 10001, Key: "alpha-key"}}}
	server := httptest.NewServer(NewServer(cfg))
	defer server.Close()

	resp, err := http.Post(server.URL+"/v1/chat/completions", "application/json", strings.NewReader(`{"model":"missing"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

func TestStreamProxyFlushesUpstreamChunks(t *testing.T) {
	firstChunkSeen := make(chan struct{})
	releaseSecondChunk := make(chan struct{})

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer stream-key" {
			t.Fatalf("upstream auth = %q, want Bearer stream-key", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)

		_, _ = io.WriteString(w, "data: first\n\n")
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		close(firstChunkSeen)

		<-releaseSecondChunk
		_, _ = io.WriteString(w, "data: second\n\n")
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
	}))
	defer upstream.Close()

	cfg := Config{Profiles: []ProfileConfig{{Name: "stream", Port: mustPort(t, upstream.URL), Key: "stream-key"}}}
	server := httptest.NewServer(NewServer(cfg))
	defer server.Close()

	req, err := http.NewRequest(http.MethodPost, server.URL+"/v1/chat/completions", strings.NewReader(`{"model":"stream","stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	reader := bufio.NewReader(resp.Body)
	lineCh := make(chan string, 1)
	errCh := make(chan error, 1)
	go func() {
		line, err := reader.ReadString('\n')
		if err != nil {
			errCh <- err
			return
		}
		lineCh <- line
	}()

	select {
	case <-firstChunkSeen:
	case <-time.After(time.Second):
		t.Fatal("upstream did not write first chunk")
	}

	select {
	case line := <-lineCh:
		if line != "data: first\n" {
			t.Fatalf("first streamed line = %q", line)
		}
	case err := <-errCh:
		t.Fatalf("reading first streamed line: %v", err)
	case <-time.After(time.Second):
		t.Fatal("first streamed line was not flushed before upstream completed")
	}

	close(releaseSecondChunk)
	line, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("reading separator after first event: %v", err)
	}
	if line != "\n" {
		t.Fatalf("separator = %q, want blank line", line)
	}
	line, err = reader.ReadString('\n')
	if err != nil {
		t.Fatalf("reading second streamed line: %v", err)
	}
	if line != "data: second\n" {
		t.Fatalf("second streamed line = %q", line)
	}
}

func TestListenAndServeReturnsNilOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := ListenAndServe(ctx, Config{Listen: ListenConfig{Port: 0}}, nil)
	if err != nil {
		t.Fatalf("ListenAndServe returned %v, want nil", err)
	}
}

func boolPtr(v bool) *bool {
	return &v
}

func mustPort(t *testing.T, rawURL string) int {
	t.Helper()

	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	_, portValue, err := net.SplitHostPort(parsed.Host)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portValue)
	if err != nil {
		t.Fatal(err)
	}
	return port
}
