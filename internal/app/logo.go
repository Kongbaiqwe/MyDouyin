package app

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
)

// logo.png is the app icon's rounded square alone, without the room Apple's
// grid leaves around it, drawn from resources/icon.svg at 128 pixels.
//
//go:embed logo.png
var logoPNG []byte

// logo is the app's icon, at the top left beside its name.
var logo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(logoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()

// hongguo_logo.png is the MyHongguo rounded-square badge at 128 pixels.
//
//go:embed hongguo_logo.png
var hongguoLogoPNG []byte

// hongguoLogo is the MyHongguo mode icon, shown in the top-left brand switcher
// and MyHongguo views.
var hongguoLogo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(hongguoLogoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()

// tiktok_logo.png is the MyTikTok rounded-square badge at 128 pixels, drawn
// from resources/tiktok-icon.svg.
//
//go:embed tiktok_logo.png
var tiktokLogoPNG []byte

// tiktokLogo is the MyTikTok mode icon, shown in the top-left brand switcher
// and brand menu.
var tiktokLogo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(tiktokLogoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()

// bili_logo.png is the MyBili rounded-square badge at 128 pixels, drawn from
// resources/bilibili-icon.svg.
//
//go:embed bili_logo.png
var biliLogoPNG []byte

// biliLogo is the MyBili mode icon, shown in the top-left brand switcher and
// brand menu.
var biliLogo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(biliLogoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()

// youtube_logo.png is the MyYouTube rounded-square badge at 128 pixels, drawn
// from resources/youtube-icon.svg.
//
//go:embed youtube_logo.png
var youtubeLogoPNG []byte

// youtubeLogo is the MyYouTube mode icon, shown in the top-left brand switcher
// and brand menu.
var youtubeLogo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(youtubeLogoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()

// fanqie_logo.png is the MyFanqie rounded-square badge at 128 pixels, drawn
// from resources/fanqie-icon.svg.
//
//go:embed fanqie_logo.png
var fanqieLogoPNG []byte

// fanqieLogo is the MyFanqie mode icon, shown in the top-left brand switcher
// and brand menu.
var fanqieLogo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(fanqieLogoPNG)
	if err != nil {
		panic(err)
	}
	return b
}()
