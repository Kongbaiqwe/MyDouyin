package yt

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"douyin/internal/media"
)

func TestWatchRateLimit(t *testing.T) {
	t.Run("player retries with its request body", func(t *testing.T) {
		calls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			var body map[string]any
			if r.URL.Path != "/youtubei/v1/player" || json.NewDecoder(r.Body).Decode(&body) != nil || body["videoId"] != "M7lc1UVf-VE" {
				t.Errorf("unexpected request to %s", r.URL.Path)
			}
			if calls == 1 {
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			_, _ = w.Write([]byte(`{"playabilityStatus":{"status":"OK"},"streamingData":{"serverAbrStreamingUrl":"https://example.com/v"}}`))
		}))
		defer srv.Close()
		c := New(Config{HTTPClient: srv.Client(), BaseURL: srv.URL})
		c.SetSigning("https://example.com/base.js", 1)
		started := time.Now()
		if ws, err := c.Watch(t.Context(), "M7lc1UVf-VE"); err != nil || ws == nil || calls != 2 || time.Since(started) < time.Second {
			t.Fatalf("session=%v err=%v calls=%d elapsed=%s", ws, err, calls, time.Since(started))
		}
	})
	t.Run("verification redirect stops retries", func(t *testing.T) {
		calls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			if r.URL.Path == "/watch" {
				http.Redirect(w, r, "/sorry/index", http.StatusFound)
				return
			}
			w.WriteHeader(http.StatusTooManyRequests)
		}))
		defer srv.Close()
		c := New(Config{HTTPClient: srv.Client(), BaseURL: srv.URL})
		if _, err := c.Watch(t.Context(), "M7lc1UVf-VE"); !errors.Is(err, ErrVerification) || calls != 2 {
			t.Fatalf("err=%v calls=%d", err, calls)
		}
	})
	t.Run("long server cooldown applies to other watches", func(t *testing.T) {
		calls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.Header().Set("Retry-After", time.Now().Add(time.Minute).UTC().Format(http.TimeFormat))
			w.WriteHeader(http.StatusTooManyRequests)
		}))
		defer srv.Close()
		c := New(Config{HTTPClient: srv.Client(), BaseURL: srv.URL})
		for _, id := range []string{"M7lc1UVf-VE", "fZbHTdq4LbE"} {
			var limit *watchRateLimit
			if _, err := c.Watch(t.Context(), id); !errors.As(err, &limit) || time.Until(limit.retryAt) < 50*time.Second {
				t.Fatalf("unexpected error: %v", err)
			}
		}
		if calls != 1 {
			t.Fatalf("got %d upstream requests", calls)
		}
	})
}

func TestWatchLoudnessFromAudioConfig(t *testing.T) {
	for _, tc := range []struct {
		name, audioConfig string
		want              media.LoudnessMeta
	}{
		// As a watch page has it: loudnessDb is relative to -14 LUFS, perceptualLoudnessDb absolute.
		{"both", `{"loudnessDb":0.98999977,"perceptualLoudnessDb":-13.01,"loudnessTargetLkfs":-14}`, media.LoudnessMeta{Valid: true, LUFS: -14 + 0.98999977}},
		{"louder than the target", `{"loudnessDb":3.5}`, media.LoudnessMeta{Valid: true, LUFS: -10.5}},
		{"quieter than the target", `{"loudnessDb":-4}`, media.LoudnessMeta{Valid: true, LUFS: -18}},
		{"perceptualLoudnessDb only", `{"perceptualLoudnessDb":-13.01}`, media.LoudnessMeta{Valid: true, LUFS: -13.01}},
		{"absent", `{"enablePerFormatLoudness":true}`, media.LoudnessMeta{}},
		{"no audioConfig", `null`, media.LoudnessMeta{}},
	} {
		var player map[string]any
		if err := json.Unmarshal([]byte(`{"playabilityStatus":{"status":"OK"},"playerConfig":{"audioConfig":`+tc.audioConfig+`}}`), &player); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		sess := &WatchSession{VideoID: "dQw4w9WgXcQ"}
		populateWatchFromPlayer(sess, player)
		if sess.Loudness != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, sess.Loudness, tc.want)
		}
	}
}
