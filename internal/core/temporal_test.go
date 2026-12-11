package core

import (
	"testing"
	"time"
)

func TestParseState(t *testing.T) {
	for _, state := range []State{StateCaptured, StateResting, StateTended, StateEvolved, StateArchived} {
		got, ok := ParseState(string(state))
		if !ok || got != state {
			t.Fatalf("ParseState(%q) = %q/%v, want %q/true", state, got, ok, state)
		}
	}
	if got, ok := ParseState("unknown"); ok || got != "" {
		t.Fatalf("ParseState(unknown) = %q/%v, want empty/false", got, ok)
	}
}

func TestEligibleToSurface(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		thought Thought
		want    bool
	}{
		{name: "captured eligible", thought: Thought{CurrentState: StateCaptured, EligibilityAt: now.Add(-time.Minute)}, want: true},
		{name: "resting eligible", thought: Thought{CurrentState: StateResting, EligibilityAt: now}, want: true},
		{name: "captured not yet", thought: Thought{CurrentState: StateCaptured, EligibilityAt: now.Add(time.Minute)}, want: false},
		{name: "zero eligibility", thought: Thought{CurrentState: StateCaptured}, want: false},
		{name: "tended", thought: Thought{CurrentState: StateTended, EligibilityAt: now.Add(-time.Minute)}, want: false},
		{name: "evolved", thought: Thought{CurrentState: StateEvolved, EligibilityAt: now.Add(-time.Minute)}, want: false},
		{name: "archived", thought: Thought{CurrentState: StateArchived, EligibilityAt: now.Add(-time.Minute)}, want: false},
		{name: "unknown", thought: Thought{CurrentState: State("unknown"), EligibilityAt: now.Add(-time.Minute)}, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := EligibleToSurface(tt.thought, now); got != tt.want {
				t.Fatalf("EligibleToSurface() = %v, want %v", got, tt.want)
			}
		})
	}
}
