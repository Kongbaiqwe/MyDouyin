package app

import (
	"context"
	"io"
	"testing"
	"time"

	"douyin/internal/hg"
)

// #330: in 清屏, auto-next to the next episode brings neither the bar nor
// the title strip back; without it the bar still shows for the new episode.
func TestHGAutoNextKeepsClearScreen(t *testing.T) {
	t.Parallel()
	for _, clear := range []bool{false, true} {
		svc := &playerStubHGService{
			resolveFn: func(_ context.Context, epID string) (hg.Playback, error) {
				return hg.Playback{EpisodeID: epID, Duration: time.Minute, ExpiresAt: time.Now().Add(10 * time.Minute),
					Streams: []hg.Stream{{Definition: "720p", Codec: "h264", URL: "https://cdn.example/" + epID + ".mp4", Height: 720}}}, nil
			},
		}
		a, tt, opened, mu := newHGPlayerTestEnv(t, svc, time.Minute)
		a.switchMode(modeHongguo)
		a.setClear(clear)
		tt.Frame()
		a.hgOpenPlayer(hg.Series{ID: "ser-clear", Title: "沉浸连播剧", EpisodeCount: 2},
			[]hg.Episode{{ID: "ep-1", Index: 1, Duration: time.Minute}, {ID: "ep-2", Index: 2, Duration: time.Minute}}, 0)
		waitUntil(t, a, tt, "ep-1 ready", func() bool { return a.hg.player != nil && a.hg.player.pl.vp != nil && !a.hg.player.loading })
		tt.Advance(controlsHideAfter + 500*time.Millisecond)
		tt.Frame()
		tt.Advance(250 * time.Millisecond)
		tt.Frame()
		if _, ok := tt.Find("进度"); ok {
			t.Fatalf("clear=%v: controls still up before the episode ends", clear)
		}

		mu.Lock()
		vp1 := (*opened)[0].player
		mu.Unlock()
		vp1.setErr(io.EOF)
		barShown := false
		tt.Frame()
		waitUntil(t, a, tt, "auto-next to ep-2", func() bool {
			if _, ok := tt.Find("进度"); ok {
				barShown = true
			}
			return a.hg.player.epIdx == 1 && a.hg.player.pl.vp != nil && !a.hg.player.loading
		})
		tt.Frame()
		if _, ok := tt.Find("进度"); ok {
			barShown = true
		}
		if a.hg.player.epIdx != 1 {
			t.Fatalf("clear=%v: did not auto-advance to ep-2", clear)
		}
		if clear && barShown {
			t.Fatal("清屏: auto-next popped the controls up")
		}
		if !clear && !barShown {
			t.Fatal("without 清屏 the new episode no longer shows the controls")
		}
	}
}
