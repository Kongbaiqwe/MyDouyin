package app

import (
	"cmp"
	"encoding/json"
	"errors"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"time"

	"douyin/internal/dy"
)

type shareEvent struct {
	ID string    `json:"id"`
	At time.Time `json:"at"`
}

type shareHistory struct {
	file   string
	events []shareEvent
}

func loadShareHistory(file string) shareHistory {
	history := shareHistory{file: file}
	data, err := os.ReadFile(file)
	if err == nil {
		var events []shareEvent
		if err = json.Unmarshal(data, &events); err == nil {
			history.events = events
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("douyin: read share history: %v", err)
	}
	return history
}

func (h *shareHistory) record(id string, at time.Time) error {
	if id == "" {
		return nil
	}
	h.events = append(h.events, shareEvent{ID: id, At: at.UTC()})
	if h.file == "" {
		return nil
	}
	data, err := json.Marshal(h.events)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(h.file), 0o700); err != nil {
		return err
	}
	temp := h.file + ".tmp"
	defer os.Remove(temp)
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, h.file)
}

func (h *shareHistory) rank(users []dy.User, now time.Time) []dy.User {
	const halfLife = 14 * 24 * time.Hour
	const lookback = 90 * 24 * time.Hour
	scores := make(map[string]float64)
	for _, event := range h.events {
		age := max(0, now.Sub(event.At))
		if event.ID != "" && age <= lookback {
			scores[event.ID] += math.Exp2(-float64(age) / float64(halfLife))
		}
	}
	if len(scores) == 0 {
		return users
	}
	ranked := slices.Clone(users)
	slices.SortStableFunc(ranked, func(left, right dy.User) int {
		return cmp.Compare(scores[right.ID], scores[left.ID])
	})
	return ranked
}
