//go:build windows

package app

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestWindowsLivePhotoEndsWithoutWrapping(t *testing.T) {
	path, err := filepath.Abs("../../testdata/silent.mp4")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, path)
	}))
	defer server.Close()
	for _, metadata := range []struct {
		name     string
		duration time.Duration
	}{{"missing", 0}, {"overstated", 3 * time.Second}} {
		t.Run(metadata.name, func(t *testing.T) {
			post := liveAlbum("p", 1, "", map[int]time.Duration{0: metadata.duration})
			post.Album.Photos[0].LiveVideoURL = server.URL + "/clip.mp4"
			a, tt, _ := newAlbumAppWith(t, func(a *app) {
				a.openLivePhoto = a.openLiveClip
				t.Cleanup(a.closeClip)
			}, post)
			observe := func(label string) {
				t.Helper()
				waitFor(t, a, tt, func() bool { return a.clip != nil && a.clip.pl.vp != nil })
				clip := a.clip
				stream := clip.pl.vp.(*streamPlayer)
				if stream.engine == nil {
					t.Fatal("expected Media Foundation player")
				}
				start := time.Now()
				previous := start
				var last, furthest time.Duration
				wraps := 0
				for time.Since(start) < 4*time.Second {
					now := time.Now()
					tt.Advance(now.Sub(previous))
					tt.Frame()
					previous = now
					at := stream.live.Position()
					if last-at > 500*time.Millisecond {
						wraps++
					}
					last, furthest = at, max(furthest, at)
					if clip.done {
						break
					}
					time.Sleep(20 * time.Millisecond)
				}
				still := a.clipPlayer(clip.s) == nil
				t.Logf("%s elapsed=%v maximum_position=%v wraps=%d still=%v", label, time.Since(start).Round(time.Millisecond), furthest.Round(time.Millisecond), wraps, still)
				if wraps != 0 || !still || !clip.done || furthest < 1800*time.Millisecond || stream.engine.Loop() {
					t.Errorf("%s: expected one complete non-looping playback followed by the still image", label)
				}
			}
			observe("autoplay")
			a.toggle()
			a.replayClip()
			observe("replay while paused")
			if a.cur().list[0].clock.running() {
				t.Fatal("replay resumed the slideshow")
			}
		})
	}
}

// MyGo holds a silent clip at its first picture for less motion. The clip
// still gives way after its metadata length, for a single picture and replay.
func TestWindowsLivePhotoReduceMotionCompletes(t *testing.T) {
	path, err := filepath.Abs("../../testdata/silent.mp4")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, path)
	}))
	defer server.Close()
	post := liveAlbum("p", 1, "https://x.test/m.mp3", map[int]time.Duration{0: 2 * time.Second})
	post.Album.Photos[0].LiveVideoURL = server.URL + "/clip.mp4"
	a, tt, _ := newAlbumAppWith(t, func(a *app) {
		a.openLivePhoto = a.openLiveClip
		t.Cleanup(a.closeClip)
	}, post)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	observe := func(label string) {
		t.Helper()
		waitFor(t, a, tt, func() bool { return a.clip != nil && a.clip.pl.vp != nil })
		clip := a.clip
		stream := clip.pl.vp.(*streamPlayer)
		start := time.Now()
		previous := start
		for time.Since(start) < 4*time.Second {
			now := time.Now()
			tt.Advance(now.Sub(previous))
			tt.Frame()
			previous = now
			if clip.done {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		still := a.clipPlayer(clip.s) == nil
		t.Logf("%s elapsed=%v still=%v done=%v", label, time.Since(start).Round(time.Millisecond), still, clip.done)
		if !still || !clip.done || stream.engine.Loop() {
			t.Errorf("%s: expected the held clip to finish after its metadata length", label)
		}
	}
	observe("single picture")
	a.toggle()
	a.replayClip()
	observe("replay while paused")
	if a.cur().list[0].clock.running() {
		t.Fatal("replay resumed the slideshow")
	}
}

func TestWindowsCaptionButtonsKeepNotificationsClear(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	tt := newTester(a)
	for _, name := range []string{"私信", "通知"} {
		box, ok := tt.Find(name)
		if !ok {
			t.Fatalf("missing %s", name)
		}
		if box.X+box.W > 1100-138 {
			t.Fatalf("%s overlaps caption buttons: %+v", name, box)
		}
	}
}
