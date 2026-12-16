package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
	xlate "github.com/4sp1/vipo-go/internal/port/oapi/http"
	"github.com/4sp1/vipo-go/internal/svc"
)

const timerHeartbeatInterval = 20 * time.Second

func sseNow() time.Time { return time.Now().UTC().Truncate(time.Second) }

func timerStateEvent(f domtimer.Facts, now time.Time) (string, []byte) {
	state, err := xlate.TimerStateFromDomain(f, now)
	if err != nil {
		return "", nil // impossible for machine-produced facts
	}
	b, err := json.Marshal(state)
	if err != nil {
		return "", nil
	}
	return "state", b
}

func writeSSE(w http.ResponseWriter, flush func(), event string, payload []byte) {
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, payload)
	flush()
}

func timerStreamHandler(s *svc.Service, hub *timerHub, heartbeat time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)

		facts, err := s.SnapshotTimerFacts(r.Context())
		if err != nil {
			return
		}
		if event, payload := timerStateEvent(facts, sseNow()); event != "" {
			writeSSE(w, flusher.Flush, event, payload)
		}

		events, cancelSub := hub.subscribe()
		defer cancelSub()

		ctx := r.Context()
		heartbeatTick := time.NewTicker(heartbeat)
		defer heartbeatTick.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case f, ok := <-events:
				if !ok {
					return
				}
				if event, payload := timerStateEvent(f, sseNow()); event != "" {
					writeSSE(w, flusher.Flush, event, payload)
				}
			case t := <-heartbeatTick.C:
				payload, _ := json.Marshal(map[string]any{"server_time": t.UTC().Truncate(time.Second).Format(time.RFC3339)})
				fmt.Fprintf(w, ": heartbeat\nevent: ping\ndata: %s\n\n", payload)
				flusher.Flush()
			}
		}
	})
}
