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
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
	Sender string    `json:"sender,omitempty"`
	Video  string    `json:"video,omitempty"`
}

type shareKey struct {
	sender, video, recipient string
}

type shareHistory struct {
	file   string
	events []shareEvent
	sent   map[shareKey]bool
}

func loadShareHistory(file string) shareHistory {
	history := shareHistory{file: file}
	data, err := os.ReadFile(file)
	if err == nil {
		var events []shareEvent
		if err = json.Unmarshal(data, &events); err == nil {
			history.events = events
			for _, event := range events {
				history.confirm(shareKey{sender: event.Sender, video: event.Video, recipient: event.ID})
			}
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("douyin: read share history: %v", err)
	}
	return history
}

func (h *shareHistory) confirm(key shareKey) {
	if key.sender == "" || key.video == "" || key.recipient == "" {
		return
	}
	if h.sent == nil {
		h.sent = make(map[shareKey]bool)
	}
	h.sent[key] = true
}

func (h *shareHistory) record(key shareKey, at time.Time) error {
	if key.sender == "" || key.recipient == "" {
		return nil
	}
	h.confirm(key)
	h.events = append(h.events, shareEvent{ID: key.recipient, At: at.UTC(), Sender: key.sender, Video: key.video})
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

func (h *shareHistory) rank(sender string, users []dy.Sharee, now time.Time) []dy.Sharee {
	if sender == "" {
		return users
	}
	const halfLife = 14 * 24 * time.Hour
	const lookback = 90 * 24 * time.Hour
	scores := make(map[string]float64)
	for _, event := range h.events {
		age := max(0, now.Sub(event.At))
		if event.Sender == sender && event.ID != "" && age <= lookback {
			scores[event.ID] += math.Exp2(-float64(age) / float64(halfLife))
		}
	}
	if len(scores) == 0 {
		return users
	}
	ranked := slices.Clone(users)
	slices.SortStableFunc(ranked, func(left, right dy.Sharee) int {
		return cmp.Compare(scores[shareRecipientKey(right)], scores[shareRecipientKey(left)])
	})
	return ranked
}

func shareRecipientKey(recipient dy.Sharee) string {
	if recipient.Group {
		return "group:" + recipient.ID
	}
	return recipient.ID
}
