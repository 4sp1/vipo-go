package timer

import "time"

// Payload is the fact tuple mirrored into log_entries for every truth
// change. Self-contained by design: interpreters never need the sessions
// row (issue 33, Q3.4).
type Payload struct {
	StartedAt    time.Time  `json:"started_at"`
	AnnouncedEnd time.Time  `json:"announced_end"`
	DurationMS   uint64     `json:"duration_ms"`
	Tallied      bool       `json:"tallied"`
	ActualEnd    *time.Time `json:"actual_end,omitempty"`
}

// BuildPayload builds the fact tuple for a truth-change event against the
// resulting facts. Tallied is true only for stopped phases.
func BuildPayload(f Facts, ev Event) Payload {
	p := Payload{
		StartedAt:    f.StartedAt,
		AnnouncedEnd: f.StartedAt.Add(f.Duration),
		DurationMS:   uint64(f.Duration.Milliseconds()),
		Tallied:      ev.Kind == EventStopped,
	}
	if ev.Kind == EventStopped || ev.Kind == EventCancelled {
		at := ev.At
		p.ActualEnd = &at
	}
	return p
}
