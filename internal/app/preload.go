package app

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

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
	if a.paused || !p.plays() || !a.hasAutoNext(p) {
		a.preload.close()
		return
	}
	current, next := p.list[p.idx], p.list[p.idx+a.autoStep(p)]
	if current.v.Live != nil || !current.opened() || current.vp != nil && current.vp.Err() != nil || next.v.Live != nil || next.opened() {
		a.preload.close()
		return
	}
	if ps := next.photos(); len(ps) > 0 { // a 图文 post has no stream: its first picture
		a.preload.close()
		a.photo(ps[0])
		return
	}
	if a.win == nil { // no player to warm a stream for
		a.preload.close()
		return
	}
	url := videoQuality(next.v, a.douyinQuality(next.v, a.quality)).URL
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
	if a.mode == modeDouyin {
		opts.OnThroughput = a.dyBandwidth.record
	}
	opts.Loudness, opts.LoudnessNorm = v.Loudness, loudnessNormNow.Load()
	return opts
}

type douyinBandwidth struct {
	mu      sync.Mutex
	budget  float64
	updated time.Time
}

func (b *douyinBandwidth) record(bytesPerSecond float64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	if b.updated.IsZero() || now.Sub(b.updated) > time.Minute {
		b.budget = bytesPerSecond
	} else if now.Sub(b.updated) < 3*time.Second {
		return
	} else if bytesPerSecond < b.budget*0.85 {
		b.budget = (b.budget + bytesPerSecond) / 2
	} else if bytesPerSecond > b.budget*1.25 {
		b.budget = 0.75*b.budget + 0.25*bytesPerSecond
	}
	b.updated = now
}

func (a *app) douyinQuality(v dy.Video, quality string) string {
	if a.mode != modeDouyin || (quality != "" && quality != "智能") || v.Duration <= 0 {
		return quality
	}
	b := &a.dyBandwidth
	b.mu.Lock()
	budget, updated := b.budget, b.updated
	b.mu.Unlock()
	if time.Since(updated) > time.Minute {
		return quality
	}
	var lowest string
	for _, candidate := range v.Qualities {
		if candidate.URL == "" || candidate.Size <= 0 {
			continue
		}
		lowest = candidate.Name
		if float64(candidate.Size)/v.Duration.Seconds() <= budget*0.65 {
			return candidate.Name
		}
	}
	if lowest != "" {
		return lowest
	}
	return quality
}
