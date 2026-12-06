package aisub

import (
	"fmt"
	"testing"
	"time"
)

func BenchmarkCueStoreActive(b *testing.B) {
	for _, overlap := range []bool{false, true} {
		b.Run(fmt.Sprintf("overlap=%t", overlap), func(b *testing.B) {
			s := NewCueStore()
			for i := range 1800 {
				start := time.Duration(i) * 2 * time.Second
				end := start + 2*time.Second
				if overlap {
					end += time.Second
				}
				s.Append(Cue{Start: start, End: end, Text: "subtitle", Translated: "translation"})
			}
			b.ReportAllocs()
			for b.Loop() {
				s.Active(1799 * 2 * time.Second)
			}
		})
	}
}

func BenchmarkCueStoreAppend(b *testing.B) {
	for b.Loop() {
		s := NewCueStore()
		for i := range 1800 {
			start := time.Duration(i) * 2 * time.Second
			s.Append(Cue{Start: start, End: start + 2*time.Second, Text: "subtitle"})
		}
	}
	b.ReportAllocs()
}
