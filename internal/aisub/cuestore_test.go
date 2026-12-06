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
