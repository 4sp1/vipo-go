package app

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	svc "github.com/4sp1/vipo-go/internal/svc"
)

func readSSE(t *testing.T, br *bufio.Reader) (string, []string) {
	t.Helper()
	event := ""
	var data []string
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return event, data
		}
		line = strings.TrimRight(line, "\n\r")
		if line == "" {
			if event != "" || len(data) > 0 {
				return event, data
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
}

func TestTimerStreamSendsCurrentStateThenPush(t *testing.T) {
	srv := setupTestServer(t)
	ts := httptest.NewServer(srv.Handler)
	defer ts.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/v2/timer/stream", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("stream connect: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type = %q", ct)
	}

	br := bufio.NewReader(resp.Body)
	event, data := readSSE(t, br)
	if event != "state" {
		t.Fatalf("first event = %q, want state", event)
	}
	if !strings.Contains(data[0], `"status":"idle"`) {
		t.Fatalf("first state = %s", data[0])
	}

	w, _ := doRequest(t, srv.Handler, http.MethodPost, "/v2/timer/start",
		map[string]any{"duration_ms": 60000})
	if w.Code != 200 {
		t.Fatalf("start: %d %s", w.Code, w.Body.Bytes())
	}

	deadline := time.After(3 * time.Second)
	for {
		ev, data := readSSE(t, br)
		if ev == "state" && strings.Contains(strings.Join(data, ""), `"status":"running"`) {
			return
		}
		select {
		case <-deadline:
			t.Fatal("never observed running state on the stream")
		default:
		}
	}
}

func TestTimerStreamHeartbeats(t *testing.T) {
	srv := setupTestServer(t)
	ts := httptest.NewServer(timerStreamHandler(
		svc.New(srv.DB.NoteStore(), srv.DB.EventLog(), &subscribingStore{base: srv.DB.SessionStore(), hub: srv.hub}),
		srv.hub,
		50*time.Millisecond,
	))
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer resp.Body.Close()

	br := bufio.NewReader(resp.Body)
	deadline := time.After(3 * time.Second)
	for {
		ev, data := readSSE(t, br)
		if ev == "ping" {
			if !strings.Contains(strings.Join(data, ""), "server_time") {
				t.Fatalf("ping payload: %s", strings.Join(data, ""))
			}
			return
		}
		select {
		case <-deadline:
			t.Fatal("no heartbeat within 3s")
		default:
		}
	}
}
