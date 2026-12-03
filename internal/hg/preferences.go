package hg

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

type FeedPreferences struct {
	Strength      string   `json:"strength"`
	Bias          string   `json:"bias"`
	Liked         []string `json:"liked,omitempty"`
	Disliked      []string `json:"disliked,omitempty"`
	BlockedSeries []string `json:"blocked_series,omitempty"`
	AutoPlay      bool     `json:"auto_play"`
	RecommendOff  bool     `json:"recommendOff"`
}

type LearnedGenre struct {
	Name   string  `json:"name"`
	Weight float64 `json:"weight"`
	Count  int     `json:"count"`
}

type FeedLearning struct {
	ClearedAt time.Time  `json:"cleared_at"`
	Skips     []FeedSkip `json:"skips,omitempty"`
}

type FeedSkip struct {
	SeriesID string   `json:"series_id"`
	Category string   `json:"category,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	Labels   []string `json:"labels,omitempty"`
}

func DefaultFeedPreferences() FeedPreferences {
	return FeedPreferences{Strength: "light", Bias: "balanced", AutoPlay: true}
}

func ReadFeedPreferences(dir string) (FeedPreferences, error) {
	prefs := DefaultFeedPreferences()
	err := readFeedJSON(dir, "hongguo-preferences.json", &prefs)
	return prefs, err
}

func WriteFeedPreferences(dir string, prefs FeedPreferences) error {
	return writeFeedJSON(dir, "hongguo-preferences.json", prefs)
}

func ReadFeedLearning(dir string) (FeedLearning, error) {
	var learning FeedLearning
	err := readFeedJSON(dir, "hongguo-learning.json", &learning)
	return learning, err
}

func WriteFeedLearning(dir string, learning FeedLearning) error {
	return writeFeedJSON(dir, "hongguo-learning.json", learning)
}

func ClearFeedLearning(dir string) error {
	return WriteFeedLearning(dir, FeedLearning{ClearedAt: time.Now()})
}

func readFeedJSON(dir, name string, target any) error {
	if dir == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, target)
}

func writeFeedJSON(dir, name string, value any) error {
	if dir == "" {
		return nil
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".hongguo-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, name))
}
