package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/hg"
	"douyin/internal/hub"
	"douyin/internal/media"
	"douyin/internal/yt"
)

func TestVerifyYTStaleAccountAfterReloginUI(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	var hold atomic.Bool
	var logins atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/o/oauth2/device/code":
			fmt.Fprint(w, `{"device_code":"device-B","user_code":"BBBB","interval":1}`)
		case "/o/oauth2/" + "token":
			name := "A"
			if logins.Add(1) > 1 {
				name = "B"
			}
			fmt.Fprintf(w, `{"access_token":"access-%s","refresh_token":"refresh-%s","expires_in":3600}`, name, name)
		case "/youtubei/v1/account/accounts_list":
			name := "B"
			if r.Header.Get("Authorization") == "Bearer access-A" {
				name = "A"
				if hold.Load() {
					close(started)
					select {
					case <-release:
						http.Error(w, "old account gateway failure", http.StatusBadGateway)
					case <-r.Context().Done():
					}
					return
				}
			}
			fmt.Fprintf(w, `{"accountItem":{"accountName":{"simpleText":%q}}}`, name)
		case "/youtubei/v1/browse":
			http.Error(w, "no home follow-up callbacks", http.StatusBadGateway)
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	defer func() {
		releaseOnce.Do(func() { close(release) })
		srv.Close()
	}()
	cfg := yt.Config{ProfileDir: t.TempDir(), BaseURL: srv.URL, HTTPClient: srv.Client()}
	client := yt.New(cfg)
	if result, err := client.PollDeviceLogin(t.Context(), "device-A"); err != nil || result.Status != yt.DeviceAuthSuccess {
		t.Fatalf("login A: %+v, %v", result, err)
	}
	hold.Store(true)
	a := withRoots(&app{
		pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 64),
		newYTService: func(yt.Config) yt.Service { return client },
	})
	tt := newTester(a)
	t.Cleanup(func() { a.ytClose() })
	a.switchMode(modeYouTube)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("account A request did not start")
	}
	a.ytLogout()
	waitYTPost(t, a, tt, func() bool { return !a.yt.logoutBusy && !a.yt.signedIn })
	a.yt.authPollInterval = time.Millisecond
	a.ytOpenLogin()
	waitYTPost(t, a, tt, func() bool { return a.yt.signedIn && a.yt.account.Name == "B" && !a.yt.loginOpen && !a.yt.home.loading })
	releaseOnce.Do(func() { close(release) })
	drainPost(t, a)
	if !a.yt.signedIn || a.yt.account.Name != "B" {
		t.Errorf("old account callback changed UI: signedIn=%v account=%+v", a.yt.signedIn, a.yt.account)
	}
	for label, current := range map[string]*yt.Client{"memory": client, "disk": yt.New(cfg)} {
		if !current.HasSession() || current.CurrentAccount().Name != "B" {
			t.Errorf("%s session is not B: %+v", label, current.CurrentAccount())
		}
	}
	t.Logf("UI signedIn=%v account=%s; SDK memory/disk account=B", a.yt.signedIn, a.yt.account.Name)
}

func TestHGExpiredPlaybackRefreshesLowerRendition(t *testing.T) {
	for _, audio := range []string{"", "https://cdn.example/audio.mp4"} {
		t.Run(onOff(audio == "", "MP4", "DASH"), func(t *testing.T) {
			var resolves atomic.Int32
			svc := &playerStubHGService{resolveFn: func(_ context.Context, id string) (hg.Playback, error) {
				suffix := "old"
				if resolves.Add(1) > 1 {
					suffix = "fresh"
				}
				return hg.Playback{EpisodeID: id, AudioURL: audio, ExpiresAt: time.Now().Add(time.Hour), Streams: []hg.Stream{
					{Definition: "1080p", Height: 1920, Codec: "bytevc1", URL: "https://cdn.example/1080-" + suffix},
					{Definition: "540p", Height: 960, Codec: "bytevc1", URL: "https://cdn.example/540-" + suffix},
				}}, nil
			}}
			a, tt, _, _ := newHGPlayerTestEnv(t, svc, time.Minute)
			var attemptsMu sync.Mutex
			var attempts []string
			a.openHGStream = func(_ context.Context, address string, opts media.StreamOptions, _ bool) (players, error) {
				attemptsMu.Lock()
				attempts = append(attempts, address)
				attemptsMu.Unlock()
				if address == "https://cdn.example/540-old" {
					return players{}, errors.New("CDN HTTP 403: expired signature")
				}
				return players{vp: &fakeHGVideoPlayer{url: address, opts: opts, dur: time.Minute}}, nil
			}
			a.switchMode(modeHongguo)
			a.hgOpenPlayer(hg.Series{ID: "series", Title: "过期降档"}, []hg.Episode{{ID: "episode", Index: 1}}, 0)
			waitUntil(t, a, tt, "first rendition", func() bool { return a.hg.player.pl.vp != nil && !a.hg.player.loading })
			hp := a.hg.player
			hp.pb.ExpiresAt = time.Now().Add(-time.Minute)
			first := hp.pl.vp.(*fakeHGVideoPlayer)
			first.setPos(15 * time.Second)
			first.setErr(errors.New("video: Media Foundation could not play the video (error 4, 0xc00d36b4)"))
			tt.Frame()
			tt.Frame()
			waitUntil(t, a, tt, "lower rendition attempt", func() bool { return !hp.loading && (hp.pl.vp != nil && hp.pl.vp != first || hp.errInfo.Message != "") })
			attemptsMu.Lock()
			got := slices.Clone(attempts)
			attemptsMu.Unlock()
			if resolves.Load() != 2 || !slices.Equal(got, []string{"https://cdn.example/1080-old", "https://cdn.example/540-fresh"}) {
				t.Errorf("resolves=%d attempts=%v, want 2 resolves and fresh lower URL", resolves.Load(), got)
			}
			if hp.pl.vp == nil || hp.pl.vp == first || hp.currentPos() != 15*time.Second {
				t.Errorf("lower rendition did not resume at 15s: player=%v pos=%s", hp.pl.vp, hp.currentPos())
			}
			t.Logf("resolves=%d attempts=%v", resolves.Load(), got)
		})
	}
}

func TestHubForgetZeroProgressYouTubeLiveDoesNotResurrectOnStop(t *testing.T) {
	a := newHubApp(t)
	t.Cleanup(func() {
		if err := a.hub.Flush(); err != nil {
			t.Error(err)
		}
	})
	a.switchMode(modeYouTube)
	a.yt.player = &ytPlayer{
		video: yt.Video{ID: "live-zero", Title: "零进度直播", IsLive: true},
		pl:    players{vp: &fakeHGVideoPlayer{playing: true}},
	}
	a.ytTogglePlay()
	before := a.hub.Recent(0)
	if len(before) != 1 || !before[0].Live || before[0].Progress != 0 {
		t.Fatalf("paused live history = %+v", before)
	}
	if !a.hub.Forget(hub.YouTube, "live-zero") || len(a.hub.Recent(0)) != 0 {
		t.Fatal("Forget did not delete live history")
	}
	a.ytStopPlayer()
	if got := a.hub.Recent(0); len(got) != 0 {
		t.Errorf("stop resurrected live history: %+v", got)
	}
	if got := a.hub.Visible(before); len(got) != 0 {
		t.Errorf("stop removed tombstone: %+v", got)
	}
	if err := a.hub.Flush(); err != nil {
		t.Fatal(err)
	}
	persisted, err := hub.OpenLog(filepath.Join(filepath.Dir(a.settingsFile), "hub.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(persisted.Recent(0)) != 0 || len(persisted.Visible(before)) != 0 {
		t.Errorf("deleted live history did not stay hidden on disk: %+v", persisted.Recent(0))
	}
	t.Logf("history counts: before=%d deleted=0 stopped=%d persisted=%d", len(before), len(a.hub.Recent(0)), len(persisted.Recent(0)))
}
