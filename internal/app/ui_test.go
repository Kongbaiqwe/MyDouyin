package app

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

func TestChatShareCoverFallsBackToWork(t *testing.T) {
	const expired, cover = "https://p.test/expired.jpg", "https://p.test/work.png"
	ink := color.RGBA{G: 255, B: 255, A: 255}
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	draw.Draw(img, img.Bounds(), image.NewUniform(ink), image.Point{}, draw.Src)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"work", "comment"} {
		t.Run(kind, func(t *testing.T) {
			client, asked := fakeDouyin(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/aweme/v1/web/aweme/detail/" {
					http.NotFound(w, r)
					return
				}
				fmt.Fprintf(w, `{"status_code":0,"aweme_detail":{"aweme_id":"123","video":{"play_addr":{"url_list":["https://p.test/aweme/v1/play/?id=123"]},"cover":{"url_list":[%q]}}}}`, cover)
			})
			share := dy.Share{ID: "123", Cover: expired}
			if kind == "comment" {
				share.Comment = "shared comment"
			}
			d := &dms{open: -1, chats: []dy.Chat{{ID: "chat", Peer: dy.User{Name: "cover-peer"}, Msgs: []dy.Message{{Share: share, Text: "cover-card"}}}}}
			a := withRoots(&app{pages: []*page{stub("推荐", 1)}, c: client, dms: d, posted: make(chan func(), 8)})
			requests := make(chan string, 8)
			a.img = newImages(func(url string) ([]byte, error) {
				requests <- url
				if url == cover {
					return encoded.Bytes(), nil
				}
				return nil, fmt.Errorf("cover request failed: %s", url)
			}, a.post)
			tt := newTester(a)
			if err := tt.Click("cover-peer"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			drain(t, a, func() bool { return a.img.failedAt(expired) && d.works[share.ID].Cover == cover })
			tt.Frame()
			timeout := time.NewTimer(time.Second)
			defer timeout.Stop()
			for a.img.m[cover] != nil && a.img.m[cover].loading {
				select {
				case fn := <-a.posted:
					fn()
				case <-timeout.C:
					t.Fatal("detail cover load timed out")
				}
			}
			tt.Frame()
			tt.Advance(500 * time.Millisecond)
			rendered := tt.Image()
			pixels := 0
			for y := 0; y < rendered.Bounds().Dy(); y++ {
				for x := 0; x < rendered.Bounds().Dx(); x++ {
					if rendered.RGBAAt(x, y) == ink {
						pixels++
					}
				}
			}
			covers := map[string]int{}
			for len(requests) > 0 {
				covers[<-requests]++
			}
			details := len(asked())
			t.Logf("detail_requests=%d expired_cover_requests=%d fallback_cover_requests=%d cover_pixels=%d", details, covers[expired], covers[cover], pixels)
			if details != 1 || covers[expired] != 1 || covers[cover] != 1 || pixels == 0 {
				t.Fatal("share card did not render the detail cover after the share cover failed")
			}

			for len(a.img.m) <= keepPictures {
				a.img.m[fmt.Sprintf("overflow-%d", len(a.img.m))] = &picture{used: -1}
			}
			tt.Frame()
			tt.Frame()
			timeout = time.NewTimer(300 * time.Millisecond)
			for len(requests) == 0 {
				select {
				case <-timeout.C:
					timeout.Stop()
					goto counted
				case <-time.After(5 * time.Millisecond):
				}
			}
		counted:
			rendered = tt.Image()
			pixels = 0
			for y := 0; y < rendered.Bounds().Dy(); y++ {
				for x := 0; x < rendered.Bounds().Dx(); x++ {
					if rendered.RGBAAt(x, y) == ink {
						pixels++
					}
				}
			}
			covers = map[string]int{}
			for len(requests) > 0 {
				covers[<-requests]++
			}
			t.Logf("after sweep: expired_cover_requests=%d fallback_cover_requests=%d cover_pixels=%d cached=%d",
				covers[expired], covers[cover], pixels, len(a.img.m))
			if covers[expired] != 0 || covers[cover] != 0 || pixels == 0 {
				t.Fatal("a visible failed cover was evicted and requested again")
			}
		})
	}
}

func TestCommentEmojiDrawsInRuneOrderAfterLoading(t *testing.T) {
	red, green := color.RGBA{R: 255, A: 255}, color.RGBA{G: 255, A: 255}
	bitmap := func(clr color.RGBA) *ui.Bitmap {
		img := image.NewRGBA(image.Rect(0, 0, 16, 16))
		draw.Draw(img, img.Bounds(), image.NewUniform(clr), image.Point{}, draw.Src)
		return ui.NewBitmap(img)
	}
	pending := &picture{loading: true}
	a := &app{
		emoji: map[string]string{"[赞]": "red", "[笑]": "green"},
		img:   &images{m: map[string]*picture{"red": {bmp: bitmap(red)}, "green": pending}},
	}
	sh := &sheet{}
	cm := dy.Comment{Text: "好看[赞][不知道]啊[笑]"}
	tt := ui.NewTester(func(c *ui.Context) { a.commentBody(c, sh, cm, cmText) }, 400, 120)
	firstX := func(img *image.RGBA, clr color.RGBA) int {
		for x := 0; x < img.Bounds().Dx(); x++ {
			for y := 0; y < img.Bounds().Dy(); y++ {
				if img.RGBAAt(x, y) == clr {
					return x
				}
			}
		}
		return -1
	}
	tt.Frame()
	if img := tt.Image(); firstX(img, red) < 0 || firstX(img, green) >= 0 {
		t.Fatal("only the loaded red emoji should be visible")
	}
	pending.bmp, pending.loading = bitmap(green), false
	tt.Frame()
	img := tt.Image()
	if left, right := firstX(img, red), firstX(img, green); left < 0 || right <= left {
		t.Fatalf("expected the red emoji before the green one, got x=%d and x=%d", left, right)
	}
}

func BenchmarkCommentEmojiFrame(b *testing.B) {
	bmp, err := ui.DecodeBitmap(makeJPEG(48, 48))
	if err != nil {
		b.Fatal(err)
	}
	a := &app{
		emoji: map[string]string{"[微笑]": "smile", "[捂脸]": "facepalm"},
		img: &images{m: map[string]*picture{
			"smile":    {bmp: bmp},
			"facepalm": {bmp: bmp},
		}},
	}
	sh := &sheet{}
	cm := dy.Comment{Text: "这是一条测试评论 [微笑] 说得太好了 [捂脸]"}
	tt := ui.NewTester(func(c *ui.Context) { a.commentBody(c, sh, cm, cmText) }, 400, 120)
	tt.Frame()
	b.ReportAllocs()
	for b.Loop() {
		tt.Frame()
	}
}
