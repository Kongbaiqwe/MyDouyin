package app

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"douyin/internal/dy"
	"douyin/internal/media"
)

func shortVideoURLRejected(err error) bool {
	var status media.HTTPStatusError
	return errors.As(err, &status) && (status == http.StatusForbidden || status == http.StatusNotFound)
}

func openShortVideo(ctx context.Context, video dy.Video, quality string, open func(context.Context, string) (*media.Live, error)) (*media.Live, error) {
	primary := videoQuality(video, quality).URL
	stream, err := open(ctx, primary)
	if !shortVideoURLRejected(err) {
		return stream, err
	}
	candidates := []string{video.PlayURL}
	for _, alternative := range video.Qualities {
		candidates = append(candidates, alternative.URL)
	}
	candidates = append(candidates, video.PlayAlternates...)
	seen := map[string]bool{"": true, primary: true}
	for _, candidate := range candidates {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if seen[candidate] {
			continue
		}
		seen[candidate] = true
		if stream, candidateErr := open(ctx, candidate); candidateErr == nil {
			return stream, nil
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, err
}

var videoHeaders = map[string]string{
	"Referer":    "https://www.douyin.com/",
	"User-Agent": "Mozilla/5.0",
}

var liveHeaders = map[string]string{
	"Referer":    "https://live.douyin.com/",
	"User-Agent": "Mozilla/5.0",
}

type nextVideo struct {
	slot  *slot
	url   string
	asset *media.WarmVideo
}

func (n *nextVideo) close() {
	if n.asset != nil {
		n.asset.Close()
	}
	*n = nextVideo{}
}

func (a *app) preloadNextVideo(p *page) {
	if a.win == nil || a.paused || !p.plays() || p.idx+1 >= len(p.list) {
		a.preload.close()
		return
	}
	current, next := p.list[p.idx], p.list[p.idx+1]
	if current.v.Live != nil || current.vp == nil || current.vp.Err() != nil || next.v.Live != nil || next.vp != nil {
		a.preload.close()
		return
	}
	url := videoQuality(next.v, a.quality).URL
	if a.preload.slot == next && a.preload.url == url {
		return
	}
	a.preload.close()
	if strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "http://") {
		a.preload = nextVideo{slot: next, url: url, asset: media.PreloadStream(context.Background(), url, a.vodOptions(next.v))}
	}
}

// vodOptions is videoOptions with the loudness v was measured at and 音量均衡.
func (a *app) vodOptions(v dy.Video) media.StreamOptions {
	opts := a.videoOptions(v)
	opts.Loudness, opts.LoudnessNorm = v.Loudness, loudnessNormNow.Load()
	return opts
}
