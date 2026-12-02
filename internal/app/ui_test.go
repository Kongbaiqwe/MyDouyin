package app

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/dy"
)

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
