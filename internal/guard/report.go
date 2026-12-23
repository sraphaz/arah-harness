package guard

import (
	"time"

	"github.com/sraphaz/arah-harness/internal/core"
)

// Summary answers "did the guard help?" from the recorded events.
type Summary struct {
	Since     string         `json:"since"`
	Sessions  int            `json:"sessions"`
	Turns     int            `json:"evaluated_turns"`
	Risk      map[string]int `json:"by_risk"`
	Outcome   map[string]int `json:"by_outcome"`
	Recovered int            `json:"failures_fixed_after_warning"`
}

// Summarize reads events in any order.
func Summarize(events []core.Event, since time.Time) Summary {
	s := Summary{Since: since.Format("2006-01-02"), Risk: map[string]int{}, Outcome: map[string]int{}}
	type turn struct {
		at      time.Time
		outcome string
		failed  bool
	}
	sessions := map[string][]turn{}
	for _, e := range events {
		outcome, _ := e.Payload["outcome"].(string)
		at, err := time.Parse(time.RFC3339Nano, e.At)
		if err != nil || at.Before(since) || outcome == "" || e.Kind != "guard."+outcome {
			continue
		}
		risk, _ := e.Payload["risk"].(string)
		s.Turns++
		s.Risk[risk]++
		s.Outcome[outcome]++
		failed := false
		if list, ok := e.Payload["receipts"].([]any); ok {
			for _, r := range list {
				if m, ok := r.(map[string]any); ok && m["exit_code"] != float64(0) {
					failed = true
				}
			}
		}
		t := turn{at, outcome, failed}
		list := sessions[e.SessionID]
		i := len(list)
		for i > 0 && list[i-1].at.After(at) {
			i--
		}
		sessions[e.SessionID] = append(list[:i], append([]turn{t}, list[i:]...)...)
	}
	s.Sessions = len(sessions)
	for _, list := range sessions {
		pending := false
		for _, t := range list {
			switch {
			case t.outcome == OutcomeSentBack && t.failed:
				pending = true
			case pending && len(list) > 0 && !t.failed && t.outcome != OutcomeSentBack:
				s.Recovered++
				pending = false
			case t.outcome == OutcomeNeedsHuman:
				pending = false
			}
		}
	}
	return s
}
