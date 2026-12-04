package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/dy"
	"douyin/internal/hg"
	"douyin/internal/hub"
	"douyin/internal/media"
	"douyin/internal/yt"
	"github.com/beilunyang/openhongguo/sdk"
	"github.com/egoist/mygo"
)

func TestRound2HubLiveReplayAfterDelete(t *testing.T) {
	a := newHubApp(t)
	t.Cleanup(func() { a.ytStopPlayer(); _ = a.hub.Flush() })
	a.newYTService = func(yt.Config) yt.Service {
		return &stubYTService{watchFn: func(_ context.Context, id string) (*yt.WatchSession, error) {
			return &yt.WatchSession{VideoID: id, IsLive: true, HLSManifestURL: "https://cdn.example/live"}, nil
		}}
	}
	var opens atomic.Int32
	a.openYTStream = func(context.Context, string, media.StreamOptions, bool) (players, error) {
		opens.Add(1)
		return players{vp: &fakeHGVideoPlayer{}}, nil
	}
	a.switchMode(modeYouTube)
	tt := newTester(a)
	video := yt.Video{ID: "replay-live", IsLive: true}
	open := func() {
		a.ytOpenVideo(video)
		waitYTPost(t, a, tt, func() bool { return !a.yt.player.loading })
		if a.yt.player.pl.vp == nil {
			t.Fatalf("open failed: %s", a.yt.player.errMsg)
		}
		a.ytUpdatePlayback(a.yt.player, 0, 0)
		a.ytTogglePlay()
	}
	open()
	if len(a.hub.Recent(0)) != 1 {
		t.Fatal("first watch missing")
	}
	a.hub.Forget(hub.YouTube, video.ID)
	a.ytStopPlayer()
	if len(a.hub.Recent(0)) != 0 {
		t.Fatal("old stop resurrected history")
	}
	open()
	a.ytStopPlayer()
	got := a.hub.Recent(0)
	t.Logf("opens=%d replay history=%d", opens.Load(), len(got))
	if opens.Load() != 2 || len(got) != 1 || !got[0].Live || got[0].Progress != 0 {
		t.Fatalf("new live session missing: %+v", got)
	}
}

func TestRound2HubShortVideoReplayAfterDelete(t *testing.T) {
	for _, mode := range []appMode{modeDouyin, modeTikTok} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			a := newHubApp(t)
			t.Cleanup(func() { _ = a.hub.Flush() })
			a.mode = mode
			video := dy.Video{ID: "replay-short", Desc: "replay"}
			a.markWatched(video)
			if len(a.hub.Recent(0)) != 1 {
				t.Fatal("first watch missing")
			}
			a.hub.Forget(a.shortVideoSource(), video.ID)
			a.markWatched(video)
			t.Logf("new watch history=%d", len(a.hub.Recent(0)))
			if len(a.hub.Recent(0)) != 1 {
				t.Fatal("new short-video watch missing")
			}
		})
	}
}

func TestRound2HongguoFallbackEdges(t *testing.T) {
	for _, scenario := range []string{"mirrors-expired", "mirrors-retry", "safety-window", "codec-error", "expired-refresh-fails"} {
		t.Run(scenario, func(t *testing.T) {
			var resolves atomic.Int32
			svc := &playerStubHGService{resolveFn: func(_ context.Context, id string) (hg.Playback, error) {
				count := resolves.Add(1)
				if count > 1 && (scenario == "safety-window" || scenario == "codec-error" || scenario == "expired-refresh-fails") {
					return hg.Playback{}, sdk.ErrRateLimited
				}
				suffix, backup := "old", "https://cdn.example/1080-backup"
				if count > 1 {
					suffix, backup = "fresh", ""
				}
				return hg.Playback{EpisodeID: id, ExpiresAt: time.Now().Add(time.Hour), Streams: []hg.Stream{
					{Definition: "1080p", Height: 1920, Codec: "bytevc1", URL: "https://cdn.example/1080-" + suffix, BackupURL: backup},
					{Definition: "540p", Height: 960, Codec: "bytevc1", URL: "https://cdn.example/540-" + suffix},
				}}, nil
			}}
			a, tt, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
			var mu sync.Mutex
			var attempts []string
			a.openHGStream = func(_ context.Context, address string, opts media.StreamOptions, _ bool) (players, error) {
				mu.Lock()
				attempts = append(attempts, address)
				mu.Unlock()
				if address == "https://cdn.example/540-old" {
					if scenario == "mirrors-retry" {
						return players{}, errors.New("CDN HTTP 403")
					}
					if scenario == "codec-error" {
						return players{}, errors.New("video: Media Foundation could not play the video (error 4, 0xc00d5212)")
					}
				}
				return players{vp: &fakeHGVideoPlayer{url: address, opts: opts, dur: time.Minute}}, nil
			}
			a.switchMode(modeHongguo)
			a.hgOpenPlayer(hg.Series{ID: "series"}, []hg.Episode{{ID: "episode", Index: 1}}, 0)
			waitUntil(t, a, tt, "first rendition", func() bool { return a.hg.player.pl.vp != nil && !a.hg.player.loading })
			hp := a.hg.player
			if scenario == "mirrors-expired" || scenario == "expired-refresh-fails" {
				hp.pb.ExpiresAt = time.Now().Add(-time.Minute)
			}
			if scenario == "safety-window" {
				hp.pb.ExpiresAt = time.Now().Add(20 * time.Second)
			}
			first := hp.pl.vp.(*fakeHGVideoPlayer)
			first.setPos(15 * time.Second)
			first.setErr(errors.New("video: Media Foundation could not play the video (error 4, 0xc00d36b4)"))
			tt.Frame()
			tt.Frame()
			waitUntil(t, a, tt, "fallback", func() bool { return !hp.loading && (hp.pl.vp != nil && hp.pl.vp != first || hp.errInfo.Message != "") })
			mu.Lock()
			got := slices.Clone(attempts)
			mu.Unlock()
			t.Logf("resolves=%d attempts=%v pos=%s CanInstallCodec=%v", resolves.Load(), got, hp.currentPos(), hp.errInfo.CanInstallCodec)
			if scenario == "codec-error" {
				if !hp.errInfo.CanInstallCodec || hp.errInfo.Code != 0xc00d5212 {
					t.Fatalf("lost decoder guidance: %+v", hp.errInfo)
				}
				return
			}
			if scenario == "expired-refresh-fails" {
				if len(got) != 1 || hp.pl.vp != nil {
					t.Fatal("tried expired cache")
				}
				return
			}
			want := []string{"https://cdn.example/1080-old", "https://cdn.example/540-fresh"}
			if scenario == "safety-window" {
				want[1] = "https://cdn.example/540-old"
			}
			if scenario == "mirrors-retry" {
				want = []string{want[0], "https://cdn.example/540-old", want[1]}
			}
			if resolves.Load() != 2 || !slices.Equal(got, want) || hp.pl.vp == nil || hp.currentPos() != 15*time.Second {
				t.Fatalf("fallback failed: got %v want %v, pos=%s", got, want, hp.currentPos())
			}
		})
	}
}

func TestRound2LivePollRoomIDChanges(t *testing.T) {
	requests := make(chan string, 16)
	client, _ := fakeDouyin(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/webcast/im/fetch/" {
			requests <- r.URL.Query().Get("room_id")
			_, _ = w.Write([]byte{0x12, 1, 'c'})
			return
		}
		fmt.Fprint(w, `{}`)
	})
	p := stub("直播", 1)
	p.liveOnly = true
	slot := p.list[0]
	slot.v.Live = &dy.Live{WebRID: "9001", RoomID: "123"}
	a := withRoots(&app{c: client, pages: []*page{p}, signedIn: true, posted: make(chan func(), 64), win: &mygo.Window{}})
	t.Cleanup(a.closeLiveRoom)
	request := func() string {
		select {
		case id := <-requests:
			return id
		case <-time.After(5 * time.Second):
			t.Fatal("no poll request")
			return ""
		}
	}
	a.syncLiveRoom(p)
	if got := request(); got != "123" {
		t.Fatalf("initial room=%s", got)
	}
	old := a.liveChat
	a.syncLiveRoom(p)
	if a.liveChat != old {
		t.Fatal("unchanged room restarted")
	}
	updateLiveInfo(slot, dy.Video{Live: &dy.Live{WebRID: "9001", RoomID: "456"}})
	a.syncLiveRoom(p)
	got := request()
	t.Logf("playback room=%s next poll=%s rebuilt=%v", slot.v.Live.RoomID, got, a.liveChat != old)
	if got != "456" || a.liveChat == old {
		t.Fatal("poll kept old room binding")
	}
}
