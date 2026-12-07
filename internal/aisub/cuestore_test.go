package aisub

import (
	"testing"
	"time"
)

func TestCueStoreActiveOrdersOverlappingCues(t *testing.T) {
	s := NewCueStore()
	s.Append(
		Cue{Start: 3 * time.Second, End: 6 * time.Second, Text: "last"},
		Cue{Start: time.Second, End: 5 * time.Second, Text: "middle"},
		Cue{Start: time.Second, End: 4 * time.Second, Text: "first"},
	)
	got, ok := s.Active(3 * time.Second)
	want := Cue{Start: time.Second, End: 6 * time.Second, Text: "first\nmiddle\nlast"}
	if !ok || got != want {
		t.Fatalf("Active returned (%+v, %t), want (%+v, true)", got, ok, want)
	}
}

func TestCueStoreAppendNearDuplicateAtWindowBoundary(t *testing.T) {
	for _, outOfOrder := range []bool{false, true} {
		s := NewCueStore()
		s.Append(Cue{Start: 10 * time.Second, End: 12 * time.Second, Text: "line"})
		other := Cue{Start: time.Second, End: 2 * time.Second, Text: "other"}
		duplicate := Cue{Start: 10*time.Second + 350*time.Millisecond, Text: "line", Translated: "translated"}
		var inserted int
		if outOfOrder {
			inserted = s.Append(other, duplicate)
		} else {
			inserted = s.Append(other)
			inserted += s.Append(duplicate)
		}
		want := Cue{Start: 10 * time.Second, End: 12 * time.Second, Text: "line", Translated: "translated"}
		if cues := s.Cues(); inserted != 1 || len(cues) != 2 || cues[0] != other || cues[1] != want {
			t.Fatalf("outOfOrder=%t: inserted=%d, cues=%+v", outOfOrder, inserted, cues)
		}
	}
}
