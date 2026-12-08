package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/aisub"
	"douyin/internal/dy"
	"douyin/internal/hg"
	"douyin/internal/media"
)

const (
	hgCheckpointInterval = 2 * time.Second
	hgHUDIdle            = 3 * time.Second
	hgDrawerDefaultMinW  = 1060
	hgDrawerWidth        = 340
)

// hgClockPlayer is an optional interface implemented by test doubles for
// videoPlayer so hgPlayer can drive position, duration, seek, volume, mute,
// and speed without instantiating a real AVPlayer or Media Foundation engine.
type hgClockPlayer interface {
	Position() time.Duration
	Duration() time.Duration
	Seeking() bool
	Seek(time.Duration)
	SetVolume(float64)
	SetMuted(bool)
	SetSpeed(float64)
}

// hgStageHUD tracks auto-hide state for the Hongguo player overlays and cursor.
type hgStageHUD struct {
	key            string
	activeAt       time.Time
	pointerX       float32
	pointerY       float32
	wasOver        bool
	overlayHovered bool
}

func (h *hgStageHUD) want(key string, now time.Time, px, py float32, over, pinned bool) (show bool, hideIn time.Duration) {
	return h.wantClear(key, now, px, py, over, pinned, false)
}

// wantClear is want for a player that keeps 清屏 as Douyin does (#247):
// with clear on, a new episode does not wake the controls, so auto-next
// stays picture-only until the pointer moves (#330). Hongguo passes it for
// 全屏 too (#357).
func (h *hgStageHUD) wantClear(key string, now time.Time, px, py float32, over, pinned, clear bool) (show bool, hideIn time.Duration) {
	if h.key != key {
		h.key = key
		if !clear {
			h.activeAt = now
		}
	}
	switch {
	case over && (!h.wasOver || px != h.pointerX || py != h.pointerY):
		h.activeAt = now
		h.pointerX, h.pointerY = px, py
	case !over && h.wasOver:
		h.activeAt = time.Time{}
	}
	h.wasOver = over
	if pinned {
		return true, 0
	}
	if h.activeAt.IsZero() {
		return false, 0
	}
	elapsed := now.Sub(h.activeAt)
	if elapsed < controlsHideAfter {
		return true, controlsHideAfter - elapsed
	}
	return false, 0
}

// hongguo follows the stage pointer even when playback is paused. A new
// episode gets a brief reveal, but a pointer leaving the stage clears it.
func (h *hgStageHUD) hongguo(key string, now time.Time, px, py float32, over bool) (bool, time.Duration) {
	switch {
	case over && (h.key != key || !h.wasOver || px != h.pointerX || py != h.pointerY):
		h.activeAt = now
	case !over && h.wasOver:
		h.activeAt = time.Time{}
	case h.key == "":
		h.activeAt = now
	}
	h.key, h.wasOver, h.pointerX, h.pointerY = key, over, px, py
	if !h.activeAt.IsZero() {
		if left := hgHUDIdle - now.Sub(h.activeAt); left > 0 {
			return true, left
		}
	}
	return false, 0
}

// hgPlayer manages active episode playback, 75% next-episode pre-resolution,
// per-series progress checkpointing, danmaku playback, and the episode drawer.
type hgPlayer struct {
	drawerFull      theaterDrawer
	feed            *hgFeedState
	feedWarm        *hgFeedWarm
	viewing         bool
	skipUnavailable bool
	feedWatch       time.Duration
	feedResultGen   int
	feedPendingGen  int
	feedPlayingGen  int
	pictureTrace    bool
	seriesCancel    context.CancelFunc
	seriesCtx       context.Context
	seasonsLoading  bool
	seasonsErr      error
	seasonAdvance   bool
	seasonAutoPlay  bool
	series          hg.Series
	episodes        []hg.Episode
	seasons         []hg.Season
	epIdx           int
	epGroup         int
	drawerOpen      bool
	drawerInit      bool
	drawerOutsideAt time.Time
	drawerTab       int // 0 = 选集, 1 = 评论, 2 = 弹幕, 3 = 简介
	commentTab      int // 0 = 本集评论, 1 = 剧评
	introExpanded   bool

	picking   bool // the 选集 key opened the drawer: the arrows move pick, Enter plays it (pickingEpisodes)
	pick      int
	pickMoved bool // pick moved since the drawer last showed it
	pickCols  int  // episodes in a row of 选集's grid as last laid out: wider under the video (#325)

	listLoading bool
	listLoaded  bool
	listErr     hg.ErrorInfo
	listGen     int
	fromStart   bool // the list, once loaded, plays from its first episode, not where history left off

	pb                hg.Playback
	quality           string
	pl                players
	loading           bool
	cancel            context.CancelFunc
	loadGen           int
	errInfo           hg.ErrorInfo
	autoRetried       bool
	asyncRetryPending bool
	nextRendition     int // zero after the last encode; mirrors share an encode

	paused     bool
	resume     time.Duration
	lastAt     time.Duration
	seekTarget time.Duration
	seeking    bool
	seekWait   seekWait
	savedAt    time.Time
	finished   bool

	dragging bool
	dragAt   float32

	hud     hgStageHUD
	hudSize [2]float32
	swipeAt time.Time
	lastNav time.Time

	qualityOpen    bool
	speedOpen      bool
	volumeOpen     bool
	subtitleOpen   bool
	dmSettingsOpen bool

	// 75% next-episode pre-resolve & stream pre-warm cache (never populated from browse grids).
	prefetchEpID   string
	prefetchPB     *hg.Playback
	prefetchURL    string
	prefetchWarm   *media.WarmVideo
	prefetchBusy   bool
	prefetchGen    int
	prefetchCancel context.CancelFunc

	// Danmaku playback state.
	danmaku   []hg.Danmaku
	dm        dmField // where they fly
	dmCursor  string
	dmHasMore bool
	dmTotal   int
	dmLoaded  bool
	dmLoading bool
	dmGen     int
	dmList    ui.ListState
	dmDraft   string // the 弹幕 being written in the bar
	dmBox     ui.Handle
	dmSending bool

	// Comments & series reviews state.
	epComments     *hgCommentFeed
	seriesComments *hgCommentFeed
}

func (hp *hgPlayer) currentEpisode() (hg.Episode, bool) {
	if hp == nil || hp.epIdx < 0 || hp.epIdx >= len(hp.episodes) {
		return hg.Episode{}, false
	}
	return hp.episodes[hp.epIdx], true
}

// coverOf is episode idx's cover, else the series'.
func (hp *hgPlayer) coverOf(idx int) string {
	if idx >= 0 && idx < len(hp.episodes) && hp.episodes[idx].CoverURL != "" {
		return hp.episodes[idx].CoverURL
	}
	return hp.series.CoverURL
}

// epKey tells episode idx of the series apart from others, as a slide's end.
func (hp *hgPlayer) epKey(idx int) string { return fmt.Sprintf("%s:%d", hp.series.ID, idx) }

func (hp *hgPlayer) episodeNumber(idx int) int {
	if hp != nil && idx >= 0 && idx < len(hp.episodes) && hp.episodes[idx].Index > 0 {
		return hp.episodes[idx].Index
	}
	return idx + 1
}

func (hp *hgPlayer) releasePlayer() {
	if hp == nil {
		return
	}
	if hp.cancel != nil {
		hp.cancel()
		hp.cancel = nil
	}
	hp.loading = false
	hp.asyncRetryPending = false
	hp.loadGen++
	hp.pl.close()
	hp.pl = players{}
	hp.seeking = false
}

func (hp *hgPlayer) closePrefetch() {
	if hp == nil {
		return
	}
	if hp.prefetchCancel != nil {
		hp.prefetchCancel()
		hp.prefetchCancel = nil
	}
	if hp.prefetchWarm != nil {
		hp.prefetchWarm.Close()
		hp.prefetchWarm = nil
	}
	hp.prefetchEpID = ""
	hp.prefetchPB = nil
	hp.prefetchURL = ""
	hp.prefetchBusy = false
	hp.prefetchGen++
}

func hgNonEmptyURLs(urls ...string) []string {
	var out []string
	for _, raw := range urls {
		u := strings.TrimSpace(raw)
		if u == "" || slices.Contains(out, u) {
			continue
		}
		out = append(out, u)
	}
	return out
}

type hgCandidate struct {
	url           string
	dash          *media.DASHSource
	nextRendition int
	rendition     hg.Stream
}

func hgCandidates(pb hg.Playback, quality string, key []byte) []hgCandidate {
	var out []hgCandidate
	seen := make(map[string]bool)
	audioURLs := hgNonEmptyURLs(pb.AudioURL, pb.AudioBackupURL)
	for _, st := range hg.OrderedStreams(pb, quality, media.PreferH264) {
		urls := hgNonEmptyURLs(st.URL, st.BackupURL)
		start := len(out)
		if len(audioURLs) > 0 && len(urls) > 0 {
			dash := &media.DASHSource{
				Video: media.DASHTrack{
					URLs: urls, InitRange: st.InitRange, IndexRange: st.IndexRange,
					Bandwidth: int(st.Bitrate), Codecs: st.Codec, Width: st.Width, Height: st.Height, DecryptKey: key,
				},
				Audio:    &media.DASHTrack{URLs: audioURLs, InitRange: pb.AudioInitRange, IndexRange: pb.AudioIndexRange, DecryptKey: key},
				Duration: pb.Duration,
			}
			out = append(out, hgCandidate{url: urls[0], dash: dash})
		} else {
			for _, u := range urls {
				if !seen[u] {
					seen[u] = true
					out = append(out, hgCandidate{url: u})
				}
			}
		}
		for i := start; i < len(out); i++ {
			out[i].nextRendition = len(out)
			out[i].rendition = st
		}
	}
	return out
}

func hgStartPrewarm(pb hg.Playback, quality string, client *http.Client) (string, *media.WarmVideo) {
	if strings.TrimSpace(pb.AudioURL) != "" {
		return "", nil
	}
	opts := media.StreamOptions{Client: client, LoudnessNorm: loudnessNormNow.Load(), SplitMP4Audio: true}
	if pb.Protected {
		key, err := hg.DecodeKeyHex(pb.KeyHex)
		if err != nil {
			return "", nil
		}
		opts.DecryptKey = key
	}
	_, candidates := hg.SelectStream(pb, quality, media.PreferH264)
	if len(candidates) == 0 {
		return "", nil
	}
	start := time.Now()
	warm := media.PreloadStream(context.Background(), candidates[0], opts)
	hgTracef("stage=stream-prewarm dur=%s ok=%v url=%s", hgTraceDur(start), warm != nil, hgTraceTargetURL(candidates[0]))
	if warm == nil {
		return "", nil
	}
	return candidates[0], warm
}

func hgTraceTargetURL(raw string) string {
	if i := strings.IndexByte(raw, '?'); i >= 0 {
		return raw[:i]
	}
	return raw
}

func hgPlaybackTrace(pb hg.Playback, quality string) (kind, codec, definition string) {
	if strings.TrimSpace(pb.AudioURL) != "" {
		if candidates := hgCandidates(pb, quality, nil); len(candidates) > 0 && candidates[0].dash != nil {
			d := candidates[0].dash
			return "dash", d.Video.Codecs, fmt.Sprintf("%dx%d", d.Video.Width, d.Video.Height)
		}
		return "dash", "", ""
	}
	chosen, _ := hg.SelectStream(pb, quality, media.PreferH264)
	return "flat", chosen.Codec, chosen.Definition
}

func (hp *hgPlayer) clearDanmaku() {
	if hp == nil {
		return
	}
	hp.danmaku = nil
	hp.dm = dmField{}
	hp.dmCursor = ""
	hp.dmHasMore = false
	hp.dmTotal = 0
	hp.dmLoaded = false
	hp.dmLoading = false
	hp.dmList = ui.ListState{}
}

func (hp *hgPlayer) resetDanmakuLayout() {
	if hp == nil {
		return
	}
	hp.dm = dmField{}
}

func (hp *hgPlayer) isSeeking() bool {
	if hp == nil {
		return false
	}
	if hp.pl.live != nil {
		return hp.pl.live.Seeking()
	}
	if cp, ok := hp.pl.vp.(hgClockPlayer); ok {
		return cp.Seeking()
	}
	return false
}

func (hp *hgPlayer) at() time.Duration {
	if hp == nil {
		return 0
	}
	switch {
	case hp.pl.live != nil:
		if p, ok := hp.pl.vp.(*streamPlayer); ok {
			p.update()
		}
		return hp.pl.live.Position()
	case hp.pl.vp != nil:
		if cp, ok := hp.pl.vp.(hgClockPlayer); ok {
			return cp.Position()
		}
	case hp.pl.dec != nil:
		return time.Duration(hp.pl.dec.done.Load())
	}
	return hp.resume
}

func (hp *hgPlayer) currentPos() time.Duration {
	if hp == nil {
		return 0
	}
	if hp.seeking && hp.isSeeking() {
		return hp.seekTarget
	}
	return hp.at()
}

func (hp *hgPlayer) duration() time.Duration {
	if hp == nil {
		return 0
	}
	if hp.pl.vp != nil {
		if sp, ok := hp.pl.vp.(*streamPlayer); ok && sp.engine != nil && sp.engine.Duration() > 0 {
			return sp.engine.Duration()
		}
		if cp, ok := hp.pl.vp.(hgClockPlayer); ok && cp.Duration() > 0 {
			return cp.Duration()
		}
	}
	if hp.pb.Duration > 0 {
		return hp.pb.Duration
	}
	if ep, ok := hp.currentEpisode(); ok && ep.Duration > 0 {
		return ep.Duration
	}
	if hp.pl.live != nil {
		if rem := hp.pl.live.UntilEnd(); rem > 0 && rem < time.Hour {
			return hp.pl.live.Position() + rem
		}
	}
	return 0
}

func (hp *hgPlayer) ended(at, dur time.Duration) bool {
	if hp == nil || hp.pl.vp == nil || hp.paused || hp.finished {
		return false
	}
	if hp.seeking && hp.isSeeking() {
		return false
	}
	if errors.Is(hp.pl.vp.Err(), io.EOF) {
		return true
	}
	if sp, ok := hp.pl.vp.(*streamPlayer); ok && sp.engine != nil && sp.engine.Ended() {
		return true
	}
	if dur > 2*time.Second && at >= dur-300*time.Millisecond {
		return true
	}
	if dur > 5*time.Second && at+time.Second < hp.lastAt && hp.lastAt > dur-5*time.Second {
		return true
	}
	return false
}

func (hp *hgPlayer) applyVolume(gain float64, muted bool) {
	if hp == nil {
		return
	}
	if hp.pl.live != nil {
		hp.pl.live.SetLoudnessNorm(loudnessNormNow.Load())
		hp.pl.live.SetMuted(muted)
		hp.pl.live.SetVolume(gain)
	}
	if cp, ok := hp.pl.vp.(hgClockPlayer); ok {
		cp.SetMuted(muted)
		cp.SetVolume(gain)
	}
}

func (hp *hgPlayer) applySpeed(speed float64) {
	if hp == nil || speed <= 0 {
		return
	}
	if hp.pl.live != nil {
		hp.pl.live.SetSpeed(speed)
	}
	if cp, ok := hp.pl.vp.(hgClockPlayer); ok {
		cp.SetSpeed(speed)
	}
}

func (hp *hgPlayer) playMedia(gain float64, muted bool) {
	if hp == nil || hp.pl.vp == nil {
		return
	}
	hp.pl.vp.Play()
	hp.applyVolume(gain, muted)
	if hp.pl.live != nil {
		hp.pl.live.Play()
	}
}

func (hp *hgPlayer) pauseMedia() {
	if hp == nil || hp.pl.vp == nil {
		return
	}
	hp.pl.vp.Pause()
	if hp.pl.live != nil {
		hp.pl.live.Pause()
	}
}

// jump is a seek the user asked for: the stage shows when it waits for data.
func (hp *hgPlayer) jump(t time.Duration) {
	hp.seekMedia(t)
	hp.seekWait.start()
}

func (hp *hgPlayer) seekMedia(t time.Duration) {
	if hp == nil {
		return
	}
	if hp.pl.live != nil {
		hp.pl.live.Seek(t)
	}
	if cp, ok := hp.pl.vp.(hgClockPlayer); ok {
		cp.Seek(t)
	}
	hp.seekTarget = t
	hp.seeking = true
	hp.lastAt = t
	hp.resume = t
	hp.finished = false
}

func (hp *hgPlayer) qualityOptions() []string {
	out := []string{"智能"}
	seen := map[string]bool{"智能": true}
	if hp == nil {
		return out
	}
	for _, st := range hg.PlayableStreams(hp.pb) {
		label := strings.TrimSpace(hgFirstNonEmpty(st.Definition, st.Quality))
		if label == "" {
			continue
		}
		key := strings.ToLower(label)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, label)
	}
	return out
}

func (h *hgApp) savedPosition(seriesID string, ep hg.Episode) time.Duration {
	if h == nil || h.hist == nil || seriesID == "" {
		return 0
	}
	entry, ok := hgMergedProgress(h, seriesID)
	if !ok {
		return 0
	}
	if ep.ID != "" {
		if pos, exists := entry.Positions[ep.ID]; exists && pos > 0 {
			return pos
		}
	}
	if (ep.ID != "" && entry.EpisodeID == ep.ID) || (ep.Index > 0 && entry.EpisodeIndex == ep.Index) {
		if entry.Position > 0 {
			return entry.Position
		}
	}
	return 0
}

// hgPlaying reports whether MyHongguo currently shows the episode player page.
func (a *app) hgPlaying() bool {
	if a.mode != modeHongguo || a.hg == nil {
		return false
	}
	top := a.hg.top()
	return top != nil && top.kind == hgPagePlayer
}

func (a *app) hgApplyVolume(gain float64, muted bool) {
	if a.hg != nil && a.hg.player != nil {
		a.hg.player.applyVolume(gain, muted)
	}
}

func (a *app) hgApplySpeed(speed float64) {
	if a.hg != nil && a.hg.player != nil {
		a.hg.player.applySpeed(speed)
	}
}

// hgOpenPlayer pushes hgPagePlayer, initializes hgPlayer, and starts playback
// (fetching episodes first when launched directly from a 追剧 card).
func (a *app) hgOpenPlayer(series hg.Series, episodes []hg.Episode, epIndex int) {
	h := a.ensureHG()
	a.hgStopPlayer()

	var seasons []hg.Season
	var (
		preEpID string
		prePB   *hg.Playback
		preURL  string
		preWarm *media.WarmVideo
	)
	if top := h.top(); top != nil && top.kind == hgPageDetail && top.seriesID == series.ID {
		if len(top.seasons) > 0 {
			seasons = slices.Clone(top.seasons)
		}
		if top.prefetchEpID != "" && top.prefetchPB != nil {
			preEpID = top.prefetchEpID
			prePB = top.prefetchPB
			preURL = top.prefetchURL
			preWarm = top.prefetchWarm
			top.prefetchWarm = nil
			top.prefetchPB = nil
			top.prefetchEpID = ""
			top.prefetchURL = ""
		}
	}

	p := &hgPage{}
	hp := a.hgInitPlayer(p, series, episodes, epIndex, a.quality, nil)
	hp.seasons = seasons
	hp.prefetchEpID, hp.prefetchPB, hp.prefetchURL, hp.prefetchWarm = preEpID, prePB, preURL, preWarm
	h.stack = append(h.stack, p)
	a.hgStartPlayer(hp)
}

func (a *app) hgInitPlayer(p *hgPage, series hg.Series, episodes []hg.Episode, epIndex int, quality string, feed *hgFeedState) *hgPlayer {
	eps := slices.Clone(episodes)
	if len(eps) > 0 {
		epIndex = max(0, min(epIndex, len(eps)-1))
	} else {
		epIndex = 0
	}

	hp := &hgPlayer{series: series, episodes: eps, epIdx: epIndex, epGroup: epIndex / hgEpisodeGroupSize,
		quality: quality, feed: feed}
	hp.requestContext()
	*p = hgPage{
		kind:     hgPagePlayer,
		title:    hgFirstNonEmpty(series.Title, "播放"),
		seriesID: series.ID,
		series:   series,
		episodes: eps,
		epIdx:    epIndex,
	}
	a.hg.player = hp
	return hp
}

func (a *app) hgStartPlayer(hp *hgPlayer) {
	if len(hp.seasons) == 0 && hp.series.ID != "" && !hp.series.IsUpcoming() {
		a.hgFetchPlayerSeasons(hp)
	}
	a.hgFetchPlayerDetail(hp)
	if len(hp.episodes) == 0 {
		if hp.series.IsUpcoming() {
			hp.listLoaded = true
			a.hgReportForeground(hp, "episodes", nil)
			return
		}
		a.hgFetchPlayerEpisodes(hp)
		return
	}
	hp.listLoaded = true
	a.hgStartEpisode(hp.epIdx, false)
}

func (hp *hgPlayer) requestContext() context.Context {
	if hp.seriesCtx == nil || hp.seriesCtx.Err() != nil {
		parent := context.Background()
		if hp.feed != nil {
			parent = hp.feed.ctx
		}
		hp.seriesCtx, hp.seriesCancel = context.WithCancel(parent)
	}
	return hp.seriesCtx
}

func (a *app) hgReportForeground(hp *hgPlayer, stage string, err error) {
	if hp.feed == nil || hp.feedPendingGen == hp.loadGen+1 || errors.Is(err, context.Canceled) {
		return
	}
	hp.feedPendingGen = hp.loadGen + 1
	ep, _ := hp.currentEpisode()
	result := hgForegroundResult{stage: stage, series: hp.series.ID, episode: ep.ID,
		generation: hp.feed.generation, loadGen: hp.loadGen, err: err}
	a.post(func() { a.hgConsumeForeground(hp, result) })
}

func (a *app) hgFetchPlayerSeasons(hp *hgPlayer) {
	h := a.hg
	if h == nil || h.svc == nil || hp == nil || hp.series.ID == "" {
		return
	}
	id, svc := hp.series.ID, h.svc
	hp.seasonsLoading = true
	parent := hp.requestContext()
	go func() {
		ctx, cancel := context.WithTimeout(parent, hgRequestTimeout)
		seasons, err := svc.Seasons(ctx, id)
		cancel()
		a.post(func() {
			if a.hg != h || h.player != hp || hp.series.ID != id || parent.Err() != nil {
				return
			}
			hp.seasonsLoading, hp.seasonsErr = false, err
			if err == nil && len(seasons) > 0 {
				hp.seasons = seasons
			}
			if hp.seasonAdvance {
				a.hgFinishFeedSeason(hp)
			}
		})
	}()
}

// hgFetchPlayerDetail gets what only series detail carries for a drama the
// player opened without it (刷剧, a card, another season): the 追剧 count
// the stage's bar shows (#337) and the score, synopsis, tags and cast of
// 简介 (#356).
func (a *app) hgFetchPlayerDetail(hp *hgPlayer) {
	h := a.hg
	if h == nil || h.svc == nil || hp == nil || hp.series.ID == "" || (hp.series.FollowCount > 0 && hp.series.Abstract != "") {
		return
	}
	id, svc := hp.series.ID, h.svc
	if e := h.detailCache[id]; e != nil && time.Since(e.savedAt) < hgDetailCacheTTL {
		hgFillSeriesInfo(&hp.series, e.series)
		return
	}
	parent := hp.requestContext()
	go func() {
		ctx, cancel := context.WithTimeout(parent, hgRequestTimeout)
		s, err := svc.GetSeries(ctx, id)
		cancel()
		if err != nil || (s.FollowCount <= 0 && s.Abstract == "" && s.Score == "" && s.Category == "" && len(s.Tags) == 0 && len(s.Actors) == 0) {
			return
		}
		a.post(func() {
			if a.hg == h && h.player == hp && hp.series.ID == id && parent.Err() == nil {
				hgFillSeriesInfo(&hp.series, s)
			}
		})
	}()
}

// hgFillSeriesInfo puts on s what detail says of the series itself, its
// episodes and release state staying the player's.
func hgFillSeriesInfo(s *hg.Series, detail hg.Series) {
	s.FollowCount = cmp.Or(detail.FollowCount, s.FollowCount)
	s.Abstract = cmp.Or(detail.Abstract, s.Abstract)
	s.Score = cmp.Or(detail.Score, s.Score)
	s.Category = cmp.Or(detail.Category, s.Category)
	if len(detail.Tags) > 0 {
		s.Tags = detail.Tags
	}
	if len(detail.Actors) > 0 {
		s.Actors = detail.Actors
	}
}

func (a *app) hgFetchPlayerEpisodes(hp *hgPlayer) {
	h := a.hg
	if h == nil || h.svc == nil || hp == nil || hp.series.ID == "" || hp.listLoading {
		return
	}
	hp.listGen++
	hp.loadGen++
	hp.listLoading = true
	hp.listLoaded = false
	hp.listErr = hg.ErrorInfo{}
	gen, id, svc := hp.listGen, hp.series.ID, h.svc
	parent := hp.requestContext()
	start := time.Now()
	go func() {
		ctx, cancel := context.WithTimeout(parent, hgRequestTimeout)
		eps, err := svc.ListEpisodes(ctx, id)
		cancel()
		a.post(func() {
			hgTracef("stage=player-episodes elapsed=%s series=%s dur=%s count=%d err=%v",
				hgTraceElapsed(hp), hp.series.ID, hgTraceDur(start), len(eps), err)
			if a.hg != h || h.player != hp || hp.listGen != gen || parent.Err() != nil {
				return
			}
			hp.listLoading = false
			if err != nil {
				log.Printf("hongguo: episodes of %s: %v", hp.series.ID, err)
				hp.listErr = hg.ClassifyError(err)
				a.hgReportForeground(hp, "episodes", err)
				return
			}
			hp.listLoaded = true
			hp.listErr = hg.ErrorInfo{}
			hp.episodes = eps
			if len(eps) > 0 {
				if hp.series.EpisodeCount == 0 {
					hp.series.EpisodeCount = len(eps)
				}
				if hp.series.IsUpcoming() || hp.series.ReleaseStatus == hg.ReleaseUnknown {
					hp.series.ReleaseStatus = hg.ReleaseReleased
				}
			} else if hp.series.ReleaseStatus == hg.ReleaseUnknown {
				hp.series.ReleaseStatus = hg.ReleaseUpcoming
			}
			if top := h.top(); top != nil && top.kind == hgPagePlayer {
				top.episodes = eps
				top.series = hp.series
			}
			if len(eps) == 0 {
				hp.errInfo = hg.ErrorInfo{}
				a.hgReportForeground(hp, "episodes", nil)
				return
			}
			idx := 0
			if hp.feed != nil && !hp.fromStart {
				idx = hgFeedResumeIndex(h, id, eps)
			} else if !hp.fromStart && h.hist != nil {
				if entry, ok := hgMergedProgress(h, id); ok {
					idx = hgResumeEpisodeIndex(eps, entry)
				}
			}
			a.hgStartEpisode(idx, false)
		})
	}()
}

func (a *app) hgPlayEpisode(idx int) {
	a.hgStartEpisode(idx, true)
}

// hgStartEpisode checkpoints the outgoing episode, releases its media player,
// and resolves + starts playback of episodes[idx] (reusing a fresh 75% prefetch
// cache entry when available).
func (a *app) hgStartEpisode(idx int, manual bool) {
	h := a.hg
	if h == nil || h.player == nil {
		return
	}
	hp := h.player
	if idx < 0 || idx >= len(hp.episodes) {
		return
	}
	if manual {
		hp.skipUnavailable = false
	}

	// Checkpoint the outgoing episode before switching away.
	if hp.pl.vp != nil && !hp.finished {
		a.hgCheckpoint(true)
	}
	hp.releasePlayer()

	hp.epIdx = idx
	hp.epGroup = idx / hgEpisodeGroupSize
	if top := h.top(); top != nil && top.kind == hgPagePlayer {
		top.epIdx = idx
	}

	ep := hp.episodes[idx]
	resume := h.savedPosition(hp.series.ID, ep)
	if hp.fromStart {
		resume = 0
		hp.fromStart = false
	}
	hp.seasonAdvance = false

	hp.pb = hg.Playback{}
	hp.errInfo = hg.ErrorInfo{}
	hp.autoRetried = false
	hp.finished = false
	hp.paused = false
	hp.dragging = false
	hp.resume = resume
	hp.lastAt = resume
	hp.savedAt = time.Time{}

	// Consume matching non-expired prefetch entry (from detail page or 75% next-episode pre-resolve).
	var cachedPB *hg.Playback
	var warm *media.WarmVideo
	var warmURL string
	if hp.prefetchEpID == ep.ID && hp.prefetchPB != nil && !hg.IsExpired(*hp.prefetchPB, time.Now()) {
		cp := *hp.prefetchPB
		cachedPB = &cp
		warm = hp.prefetchWarm
		warmURL = hp.prefetchURL
		hp.prefetchWarm = nil
	}
	hp.closePrefetch()

	hp.clearDanmaku()
	hp.dmGen++
	hp.epComments = newHGCommentFeed(hp.series.ID, ep.ID)
	if hp.seriesComments == nil || hp.seriesComments.seriesID != hp.series.ID {
		hp.seriesComments = newHGCommentFeed(hp.series.ID, "")
	}
	a.ensureEmojis()

	a.hgLoadEpisodeStream(hp, ep, cachedPB, warm, warmURL, resume, 0)
	a.hgLoadCommentFeed(hp.epComments, false)
	if hp.drawerOpen && hp.drawerTab == hgDrawerTabComments && hp.commentTab == hgCommentTabSeries {
		a.hgEnsureActiveComments(hp)
	}
	if !a.dmOff || (hp.drawerOpen && hp.drawerTab == hgDrawerTabDanmaku) {
		a.hgLoadDanmaku(hp, ep, 0, "")
	}
}

func (a *app) hgRetryPlayback() {
	h := a.hg
	if h == nil || h.player == nil {
		return
	}
	hp := h.player
	hp.skipUnavailable = false
	if hp.feed != nil {
		hp.feed.stopped, hp.feed.advance, hp.feed.failures = false, false, 0
		hp.feed.manualGeneration = 0
		hp.feedResultGen = 0
	}
	if hp.listErr.Kind != hg.ErrKindNone || len(hp.episodes) == 0 {
		a.hgFetchPlayerEpisodes(hp)
		return
	}
	ep, ok := hp.currentEpisode()
	if !ok {
		return
	}
	pos := hp.resume
	if hp.pl.vp != nil {
		pos = hp.currentPos()
	}
	hp.releasePlayer()
	hp.errInfo = hg.ErrorInfo{}
	hp.autoRetried = false
	hp.finished = false
	a.hgLoadEpisodeStream(hp, ep, nil, nil, "", pos, 0)
}

func (a *app) hgSetQuality(q string) {
	h := a.hg
	if h == nil || h.player == nil {
		return
	}
	hp := h.player
	if q == "" {
		q = "智能"
	}
	cur := hp.quality
	if cur == "" {
		cur = "智能"
	}
	if q == cur {
		return
	}
	hp.skipUnavailable = false
	hp.quality = q
	if hp.feed != nil {
		hp.feed.clearWarm()
		hp.feed.stopped, hp.feed.advance = false, false
	}
	hp.closePrefetch()
	a.toast = "清晰度：" + q
	ep, ok := hp.currentEpisode()
	if !ok {
		return
	}
	pos := hp.resume
	if hp.pl.vp != nil {
		pos = hp.currentPos()
		a.hgCheckpoint(true)
	}
	var cachedPB *hg.Playback
	if hp.pb.EpisodeID == ep.ID && len(hp.pb.Streams) > 0 && !hg.IsExpired(hp.pb, time.Now()) {
		cp := hp.pb
		cachedPB = &cp
	}
	hp.releasePlayer()
	hp.errInfo = hg.ErrorInfo{}
	hp.autoRetried = false
	a.hgLoadEpisodeStream(hp, ep, cachedPB, nil, "", pos, 0)
}

// hgPlayerSwitchSeason plays season sn in the player: the episode history
// left off at, or with fromStart its first, as the season before ending does.
func (a *app) hgPlayerSwitchSeason(sn hg.Season, fromStart bool) {
	h := a.hg
	if h == nil || h.player == nil || sn.SeriesID == "" || sn.SeriesID == h.player.series.ID {
		return
	}
	if sn.IsUpcoming() {
		a.toast = hgSeasonBaseLabel(sn, 0) + "暂未上线"
		return
	}
	hp := h.player
	hp.skipUnavailable = false
	if hp.pl.vp != nil && !hp.finished {
		a.hgCheckpoint(true)
	}
	hp.releasePlayer()
	if hp.seriesCancel != nil {
		hp.seriesCancel()
	}
	hp.listLoading = false
	hp.seasonsLoading = false
	hp.seasonsErr = nil
	hp.feedWatch = 0
	hp.seasonAdvance = false
	hp.introExpanded = false
	hp.series = hg.Series{
		ID:            sn.SeriesID,
		Title:         hgFirstNonEmpty(sn.Title, hp.series.Title),
		CoverURL:      hgFirstNonEmpty(sn.CoverURL, hp.series.CoverURL),
		EpisodeCount:  sn.EpisodeCount,
		ReleaseStatus: sn.ReleaseStatus,
		StatusText:    sn.StatusText,
	}
	for i := range hp.seasons {
		hp.seasons[i].Current = hp.seasons[i].SeriesID == sn.SeriesID
	}
	hp.episodes = nil
	hp.listLoaded = false
	hp.listErr = hg.ErrorInfo{}
	hp.fromStart = fromStart
	hp.epIdx = 0
	hp.epGroup = 0
	hp.pb = hg.Playback{}
	hp.errInfo = hg.ErrorInfo{}
	hp.autoRetried = false
	hp.finished = false
	hp.resume = 0
	hp.lastAt = 0
	hp.closePrefetch()
	hp.clearDanmaku()
	hp.dmGen++
	hp.epComments = nil
	hp.seriesComments = newHGCommentFeed(hp.series.ID, "")
	if top := h.top(); top != nil && top.kind == hgPagePlayer {
		top.title = hgFirstNonEmpty(hp.series.Title, "播放")
		top.seriesID = hp.series.ID
		top.series = hp.series
		top.episodes = nil
		top.epIdx = 0
	}
	a.hgSaveFeedSnapshot(hp.feed)
	a.hgFetchPlayerEpisodes(hp)
	a.hgFetchPlayerDetail(hp)
}

// hgNextSeason is the season after the one playing (seriesID) in the
// player's list, which the SDK orders by season number, and its index there;
// false at the last season, or when the one playing is not in the list.
func hgNextSeason(seasons []hg.Season, seriesID string) (hg.Season, int, bool) {
	i := slices.IndexFunc(seasons, func(s hg.Season) bool { return s.SeriesID == seriesID })
	if i < 0 {
		return hg.Season{}, 0, false
	}
	for j := i + 1; j < len(seasons); j++ {
		if s := seasons[j]; s.SeriesID != "" && s.SeriesID != seriesID {
			return s, j, true
		}
	}
	return hg.Season{}, 0, false
}

func (a *app) openHGStreamDefault(ctx context.Context, rawURL string, opts media.StreamOptions, native bool) (players, error) {
	return openStreamPlayers(ctx, rawURL, opts, native, true)
}

// openStreamPlayers opens rawURL paused: natively where the platform can, a
// VOD (seekable) or a live stream as vod says.
func openStreamPlayers(ctx context.Context, rawURL string, opts media.StreamOptions, native, vod bool) (players, error) {
	var pl players
	var err error
	opts.LoudnessNorm = loudnessNormNow.Load()
	if native {
		pl.live, err = media.OpenNativeWithOptions(ctx, rawURL, opts, vod)
	} else if vod {
		pl.live, err = media.OpenVideoWithOptions(ctx, rawURL, opts)
	} else {
		pl.live, err = media.OpenLiveWithOptions(ctx, rawURL, opts)
	}
	if err != nil {
		return players{}, err
	}
	stream := pl.live
	stop := context.AfterFunc(ctx, func() { stream.Close() })
	newPlayer := newStreamPlayer
	if native {
		newPlayer = newNativePlayer
	}
	vp, err := newPlayer(stream, false)
	stop()
	if err == nil {
		pl.vp = vp
		err = ctx.Err()
	} else if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		pl.close()
		return players{}, err
	}
	pl.vp.Pause()
	stream.Pause()
	return pl, nil
}

func (a *app) openHGStreamFromWarm(ctx context.Context, warm *media.WarmVideo, native bool) (players, error) {
	if warm == nil {
		return players{}, errors.New("media: nil warm video")
	}
	live, err := warm.OpenContext(ctx, native)
	if err != nil {
		return players{}, err
	}
	pl := players{live: live}
	stop := context.AfterFunc(ctx, func() { live.Close() })
	newPlayer := newStreamPlayer
	if native {
		newPlayer = newNativePlayer
	}
	vp, err := newPlayer(live, false)
	stop()
	if err == nil {
		pl.vp = vp
		err = ctx.Err()
	} else if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		pl.close()
		return players{}, err
	}
	pl.vp.Pause()
	live.Pause()
	return pl, nil
}

func (a *app) hgLoadEpisodeStream(hp *hgPlayer, ep hg.Episode, cachedPB *hg.Playback, warm *media.WarmVideo, warmURL string, resume time.Duration, first int) {
	h := a.hg
	if h == nil || h.svc == nil || hp == nil {
		warm.Close()
		return
	}
	if hp.cancel != nil {
		hp.cancel()
		hp.cancel = nil
	}
	loadCtx, cancel := context.WithCancel(hp.requestContext())
	hp.cancel = cancel
	hp.loading = true
	hp.loadGen++
	hp.errInfo = hg.ErrorInfo{}

	gen := hp.loadGen
	pauseOnOpen := a.pauseOnOpen()
	svc := h.svc
	quality := hp.quality
	var rejected []hg.Stream
	if first > 0 && cachedPB != nil {
		previous := hgCandidates(*cachedPB, quality, nil)
		for _, candidate := range previous[:min(first, len(previous))] {
			rejected = append(rejected, candidate.rendition)
		}
	}
	feedWarm := hp.feedWarm
	hp.feedWarm = nil
	native := a.win != nil && media.NativeAvailable
	readerFirst := a.hgSourceReader
	customOpen := a.openHGStream != nil
	feed := hp.feed != nil
	openFn := a.openHGStream
	if openFn == nil {
		openFn = a.openHGStreamDefault
	}

	go func() {
		defer warm.Close()
		streamStart := time.Now()
		var nextRendition int
		ctx := loadCtx
		if feed {
			var cancelBudget context.CancelFunc
			ctx, cancelBudget = context.WithTimeout(loadCtx, 30*time.Second)
			defer cancelBudget()
		}
		openFromPlayback := func(pb hg.Playback) (players, error) {
			var key []byte
			if pb.Protected {
				var err error
				key, err = hg.DecodeKeyHex(pb.KeyHex)
				if err != nil {
					return players{}, err
				}
			}
			candidates := hgCandidates(pb, quality, key)
			var lastErr error = hgNoFeedSource
			for i := 0; i < len(candidates); i++ {
				cand := candidates[i]
				if slices.ContainsFunc(rejected, func(previous hg.Stream) bool {
					current := cand.rendition
					return previous.Definition == current.Definition && previous.Quality == current.Quality && previous.Codec == current.Codec && previous.Width == current.Width && previous.Height == current.Height && previous.Dash == current.Dash
				}) {
					continue
				}
				u := cand.url
				// SplitAudio, SplitMP4Audio: Windows plays the sound apart, which
				// keeps its pitch at any speed (#223), encrypted single MP4s
				// too, which most episodes are; a stream it cannot split plays
				// with its sound as before.
				opts := media.StreamOptions{Client: svc.MediaClient(), DASH: cand.dash, SplitAudio: cand.dash != nil}
				if cand.dash == nil {
					opts.DecryptKey = key
					opts.SplitMP4Audio = true
				}
				if err := ctx.Err(); err != nil {
					return players{}, err
				}
				var pl players
				var err error
				openReader := func() bool {
					ro := opts
					ro.SourceReader = true
					reader, readerErr := openFn(ctx, u, ro, native)
					if readerErr != nil {
						log.Printf("hongguo: Source Reader could not open stream %d: %v", i, readerErr)
						return false
					}
					pl, err = reader, nil
					return true
				}
				if !(readerFirst && openReader()) {
					attemptCtx := ctx
					var cancel context.CancelFunc
					if i < len(candidates)-1 {
						attemptCtx, cancel = context.WithTimeout(ctx, 12*time.Second)
					}
					if cand.dash == nil && warm != nil && !customOpen && warmURL == u {
						w := warm
						warm = nil
						pl, err = a.openHGStreamFromWarm(attemptCtx, w, native)
						if err != nil {
							w.Close()
						}
					}
					if pl.vp == nil {
						pl, err = openFn(attemptCtx, u, opts, native)
					}
					if cancel != nil {
						cancel()
					}
					if !readerFirst && runtime.GOOS == "windows" && (hg.ClassifyError(err).Code == 0xc00d5212 || hg.ClassifyError(err).Code == 0xc00d36b4) {
						log.Printf("hongguo: Media Engine rejected stream %d (%v), opening it with Source Reader", i, err)
						if openReader() {
							a.post(func() { a.hgSourceReader = true; a.saveSettings() })
						}
					}
				}
				if err == nil {
					if cand.nextRendition < len(candidates) {
						nextRendition = cand.nextRendition
					}
					return pl, nil
				}
				if feed && hgFeedTerminal(err) {
					return players{}, err
				}
				lastErr = err
				if ctx.Err() != nil {
					return players{}, ctx.Err()
				}
			}
			return players{}, lastErr
		}

		resolveFresh := func() (hg.Playback, error) {
			rctx, rcancel := context.WithTimeout(ctx, hgRequestTimeout)
			defer rcancel()
			return svc.ResolvePlayback(rctx, ep.ID)
		}

		var (
			pb  hg.Playback
			pl  players
			err error
		)
		resolveStart := time.Now()
		if feedWarm != nil {
			grace := time.NewTimer(100 * time.Millisecond)
			select {
			case <-feedWarm.resolved:
				cachedPB = feedWarm.readyPlayback()
			case <-grace.C:
			case <-ctx.Done():
				err = ctx.Err()
			}
			grace.Stop()
			feedWarm.cancel()
		}
		cached := cachedPB != nil && !hg.IsExpired(*cachedPB, time.Now())
		if cached {
			pb = *cachedPB
		} else if err == nil {
			pb, err = resolveFresh()
			if err != nil && ctx.Err() == nil && cachedPB != nil && (cachedPB.ExpiresAt.IsZero() || time.Now().Before(cachedPB.ExpiresAt)) {
				pb, err, cached = *cachedPB, nil, true
			}
		}
		if cached {
			hgTracef("stage=stream-resolve elapsed=%s series=%s episode=%s cached=true dur=%s err=%v",
				hgTraceElapsed(hp), hp.series.ID, ep.ID, hgTraceDur(resolveStart), err)
		} else {
			hgTracef("stage=stream-resolve elapsed=%s series=%s episode=%s cached=false dur=%s err=%v",
				hgTraceElapsed(hp), hp.series.ID, ep.ID, hgTraceDur(resolveStart), err)
		}
		stage := "resolve"
		if err == nil {
			stage = "open"
			openStart := time.Now()
			pl, err = openFromPlayback(pb)
			kind, codec, definition := "", "", ""
			if hgTraceEnabled() {
				kind, codec, definition = hgPlaybackTrace(pb, quality)
				hgTracef("stage=stream-open elapsed=%s series=%s episode=%s dur=%s source=%s codec=%s definition=%s err=%v",
					hgTraceElapsed(hp), hp.series.ID, ep.ID, hgTraceDur(openStart), kind, codec, definition, err)
			}
			// If opening every candidate failed (e.g. cached or signed URL expired),
			// do one fresh ResolvePlayback retry before surfacing the error.
			if err != nil && ctx.Err() == nil && (!feed || !hgFeedTerminal(err)) {
				retryStart := time.Now()
				if freshPB, ferr := resolveFresh(); ferr == nil {
					pb = freshPB
					retryResolveDur := hgTraceDur(retryStart)
					openStart = time.Now()
					pl, err = openFromPlayback(pb)
					if hgTraceEnabled() {
						kind, codec, definition = hgPlaybackTrace(pb, quality)
						hgTracef("stage=stream-retry elapsed=%s series=%s episode=%s resolve=%s open=%s source=%s codec=%s definition=%s err=%v",
							hgTraceElapsed(hp), hp.series.ID, ep.ID, retryResolveDur, hgTraceDur(openStart), kind, codec, definition, err)
					}
				} else {
					if hg.ClassifyError(err).Kind != hg.ErrKindCodecUnsupported {
						err = ferr
						stage = "resolve"
					}
					hgTracef("stage=stream-retry elapsed=%s series=%s episode=%s dur=%s err=%v",
						hgTraceElapsed(hp), hp.series.ID, ep.ID, hgTraceDur(retryStart), err)
				}
			}
		}

		a.post(func() {
			hgTracef("stage=stream-ready elapsed=%s series=%s episode=%s worker=%s stage=%s err=%v",
				hgTraceElapsed(hp), hp.series.ID, ep.ID, hgTraceDur(streamStart), stage, err)
			if a.hg != h || h.player != hp || hp.loadGen != gen || loadCtx.Err() != nil {
				pl.close()
				cancel()
				return
			}
			hp.loading = false
			hp.cancel = nil
			cancel()
			hp.pb, hp.nextRendition = pb, nextRendition
			if err != nil {
				pl.close()
				log.Printf("hongguo: play %s: %v", hp.series.ID, err)
				hp.errInfo = hg.ClassifyError(err)
				a.hgReportForeground(hp, stage, err)
				return
			}
			hp.pl = pl
			hp.errInfo = hg.ErrorInfo{}
			hp.finished = false
			hp.skipUnavailable = false

			startPos := resume
			if dur := hp.duration(); dur > 2*time.Second && startPos >= dur-time.Second {
				startPos = 0
			}
			hp.applySpeed(a.rateOf(modeHongguo))
			if startPos > 0 {
				hp.seekMedia(startPos)
			} else {
				hp.lastAt = 0
				hp.resume = 0
			}
			volumeNow.Store(a.loudness())
			hp.paused = pauseOnOpen()
			if hp.paused {
				hp.pauseMedia()
			} else {
				hp.playMedia(a.sound(modeHongguo))
			}
			if h.hist != nil && hp.series.ID != "" {
				dur := hp.duration()
				if dur > 0 && ep.Duration <= 0 {
					ep.Duration = dur
				}
				_ = h.hist.RecordProgressAsync(hp.series, ep, startPos)
				h.trackRev++
				hp.savedAt = time.Now()
				a.hgRecordWatch(hp.series, ep, startPos, dur)
			}
		})
	}()
}

// hgEnsurePlayerResumed reopens the active Hongguo episode when returning to
// modeHongguo after a suspend that kept hgPagePlayer on the navigation stack.
func (a *app) hgEnsurePlayerResumed() {
	h := a.hg
	if h == nil || h.player == nil {
		return
	}
	hp := h.player
	if hp.feed != nil && hp.seriesCtx != nil && hp.seriesCtx.Err() != nil {
		hp.dmGen++
		hp.dmLoading = false
		if hp.seasonsLoading {
			a.hgFetchPlayerSeasons(hp)
		}
	}
	if hp.pl.vp != nil || hp.loading || hp.listLoading || hp.errInfo.Kind != hg.ErrKindNone || hp.finished {
		return
	}
	ep, ok := hp.currentEpisode()
	if !ok {
		if len(hp.episodes) == 0 && hp.series.ID != "" && !hp.listLoaded && hp.listErr.Kind == hg.ErrKindNone && !hp.series.IsUpcoming() {
			a.hgFetchPlayerEpisodes(hp)
		}
		return
	}
	resume := hp.resume
	if resume <= 0 {
		resume = h.savedPosition(hp.series.ID, ep)
	}
	a.hgLoadEpisodeStream(hp, ep, nil, nil, "", resume, 0)
	if !a.dmOff && !hp.dmLoaded && !hp.dmLoading {
		a.hgLoadDanmaku(hp, ep, 0, "")
	}
}

// hgCheckpoint saves the current episode playback position to HistoryStore.
func (a *app) hgCheckpoint(force bool) {
	h := a.hg
	if h == nil || h.player == nil || h.hist == nil {
		return
	}
	hp := h.player
	if hp.pl.vp == nil || hp.finished || hp.series.ID == "" {
		return
	}
	ep, ok := hp.currentEpisode()
	if !ok {
		return
	}
	now := time.Now()
	if !force && !hp.savedAt.IsZero() && now.Sub(hp.savedAt) < hgCheckpointInterval {
		return
	}
	pos := hp.currentPos()
	dur := hp.duration()
	if dur > 0 && ep.Duration <= 0 {
		ep.Duration = dur
	}
	hp.resume = pos
	hp.savedAt = now
	_ = h.hist.RecordProgressAsync(hp.series, ep, pos)
	h.trackRev++
	a.hgRecordWatch(hp.series, ep, pos, dur)
	a.hgSyncProgress(hp.series, ep, pos, dur, force)
}

// hgStopPlayer checkpoints progress, releases active media, clears hp, and exits theater.
func (a *app) hgStopPlayer() {
	if f := a.hgActiveFeed(); f != nil {
		f.cancel()
		f.clearWarm()
		f.clearPagePrefetch()
	}
	a.hgReleaseActivePlayer()
	if a.theater || a.fullScreen() {
		a.setFullScreen(false)
	}
}

func (a *app) hgReleaseActivePlayer() {
	if a.hg != nil && a.hg.player != nil {
		hp := a.hg.player
		a.hgCheckpoint(true)
		if hp.seriesCancel != nil {
			hp.seriesCancel()
		}
		hp.releasePlayer()
		hp.listGen++
		hp.closePrefetch()
		hp.dmGen++
		a.hg.player = nil
	}
	a.clearDanmakuCanvases()
	a.dropPicture(modeHongguo)
}

func (a *app) hgTogglePlay() {
	if a.hg == nil || a.hg.player == nil {
		return
	}
	hp := a.hg.player
	if hp.pl.vp == nil {
		return
	}
	if hp.finished {
		// Replay current episode from start when user clicks play after ending.
		hp.finished = false
		hp.seasonAdvance = false
		a.hgSeek(hp, 0)
		hp.paused = false
		hp.playMedia(a.sound(modeHongguo))
		return
	}
	hp.paused = !hp.paused
	if hp.paused {
		hp.pauseMedia()
		a.hgCheckpoint(true)
	} else {
		volumeNow.Store(a.loudness())
		hp.playMedia(a.sound(modeHongguo))
	}
}

func (a *app) hgStepEpisode(delta int) {
	a.hgAdvanceEpisode(delta, false)
}

func (hp *hgPlayer) canContinueUnavailableFeed() bool {
	return len(hp.episodes) == 0 && hp.viewing && hp.feed != nil && hp.feed.stopped &&
		hp.errInfo.Kind == hg.ErrKindContentUnavailable
}

func (a *app) hgAdvanceEpisode(delta int, autoPlay bool) {
	if a.hg == nil || a.hg.player == nil || delta == 0 {
		return
	}
	hp := a.hg.player
	now := time.Now()
	if now.Sub(hp.lastNav) < 400*time.Millisecond {
		return
	}
	next := hp.epIdx + delta
	if next < 0 {
		return
	}
	if len(hp.episodes) == 0 {
		if autoPlay && delta > 0 && hp.canContinueUnavailableFeed() {
			hp.lastNav = now
			hp.feed.stopped, hp.feed.failures = false, 0
			hp.feed.advance = true
			a.hgContinueFeed(hp.feed)
		}
		return
	}
	if next >= len(hp.episodes) {
		if autoPlay && !a.hgNextSeasonOff && hp.viewing && !hp.seasonAdvance && !hp.feed.advance {
			hp.lastNav = now
			hp.seasonAdvance, hp.seasonAutoPlay = true, autoPlay
			a.hgFinishFeedSeason(hp)
		}
		return
	}
	if hp.viewing {
		hp.feed.advance = false
	}
	hp.lastNav = now
	a.slides++ // as the feed's step slides
	a.slide = &slide{n: a.slides, from: hp.coverOf(hp.epIdx), to: hp.epKey(next), dir: delta}
	a.hgStartEpisode(next, !autoPlay)
}

// pickingEpisodes reports whether the arrows and Enter pick an episode in
// 选集: from the 选集 key until the drawer closes or shows another tab.
func (hp *hgPlayer) pickingEpisodes() bool {
	return hp.picking && hp.drawerOpen && hp.drawerTab == hgDrawerTabEpisodes && len(hp.episodes) > 0
}

// togglePicker is the 选集 key (#194): the drawer opens on 选集 with the
// episode playing picked, for a remote's arrows; pressed again, it closes.
func (hp *hgPlayer) togglePicker() {
	if hp.pickingEpisodes() {
		hp.drawerOpen, hp.picking = false, false
		return
	}
	hp.showEpisodes()
	hp.picking, hp.pick = true, hp.epIdx
	hp.movePick(0)
}

func (hp *hgPlayer) showEpisodes() {
	hp.drawerOpen, hp.drawerInit, hp.drawerTab = true, true, hgDrawerTabEpisodes
}

const (
	hgDrawerPadX   = 14
	hgEpisodeCellW = 50
	hgEpisodeGap   = 8
	// hgPickCols is how many episodes a row of 选集's grid holds beside the
	// video, which ↑ and ↓ move the pick by until the grid is laid out.
	hgPickCols = (hgDrawerWidth - 2*hgDrawerPadX + hgEpisodeGap) / (hgEpisodeCellW + hgEpisodeGap)
)

// movePick moves 选集's pick by d episodes, within the list, showing its
// group of episodes.
func (hp *hgPlayer) movePick(d int) {
	hp.pick = min(len(hp.episodes)-1, max(0, hp.pick+d))
	hp.epGroup = hp.pick / hgEpisodeGroupSize
	hp.pickMoved = true
}

// hgPickerKeys registers 选集's keys while it picks: the arrows move the
// pick, Enter plays it, Escape closes the drawer. Registered before the
// player's own, they take the keys from them meanwhile.
func (a *app) hgPickerKeys(c *ui.Context) {
	hp := a.hg.player
	if !hp.pickingEpisodes() {
		return
	}
	cols := cmp.Or(hp.pickCols, hgPickCols)
	for key, d := range map[ui.Key]int{ui.KeyLeft: -1, ui.KeyRight: 1, ui.KeyUp: -cols, ui.KeyDown: cols} {
		c.OnShortcut(0, key, func() { hp.movePick(d) })
	}
	c.OnShortcut(0, ui.KeyEnter, func() {
		hp.picking = false
		if hp.movePick(0); hp.pick != hp.epIdx {
			a.hgPlayEpisode(hp.pick)
		}
	})
	c.OnShortcut(0, ui.KeyEscape, func() { hp.drawerOpen, hp.picking = false, false })
}

// hgNextSeason is 选季 (#194): the next season out, after the last the
// first, with the drawer open on 选集 to show it.
func (a *app) hgNextSeason(hp *hgPlayer) {
	cur := slices.IndexFunc(hp.seasons, func(sn hg.Season) bool { return sn.SeriesID == hp.series.ID })
	for n := 1; n < len(hp.seasons); n++ {
		i := (cur + n) % len(hp.seasons)
		if sn := hp.seasons[i]; !sn.IsUpcoming() && sn.SeriesID != hp.series.ID {
			hp.showEpisodes()
			a.hgPlayerSwitchSeason(sn, false)
			a.indicate("选季", a.hgSeasonLabel(sn, i))
			return
		}
	}
	a.indicate(onOff(len(hp.seasons) > 1, "没有别的已上线的季", "这部剧只有一季"), "")
}

// hgToggleComments opens the drawer on the episode's comments, or closes it.
func (a *app) hgToggleComments(hp *hgPlayer) {
	if hp.drawerOpen && hp.drawerTab == hgDrawerTabComments {
		hp.drawerOpen = false
		return
	}
	hp.drawerOpen = true
	hp.drawerTab = hgDrawerTabComments
	a.hgEnsureActiveComments(hp)
}

func (a *app) hgSeek(hp *hgPlayer, target time.Duration) {
	if hp == nil || hp.pl.vp == nil {
		return
	}
	dur := hp.duration()
	if hp.feed != nil && dur > 0 && target >= dur {
		hp.seekMedia(dur)
		a.hgCompleteEpisode(hp, dur, dur)
		return
	}
	if dur > time.Second {
		target = max(0, min(target, dur-time.Second))
	} else {
		target = max(0, target)
	}
	hp.jump(target)
	hp.resetDanmakuLayout()
	a.hgCheckpoint(true)
}

func (a *app) hgPrefetchEpisode(hp *hgPlayer, ep hg.Episode) {
	h := a.hg
	if h == nil || h.svc == nil || hp == nil || ep.ID == "" {
		return
	}
	hp.closePrefetch()
	hp.prefetchBusy = true
	hp.prefetchEpID = ep.ID
	gen, epID, svc, quality := hp.prefetchGen, ep.ID, h.svc, hp.quality
	prewarm := a.win != nil && a.openHGStream == nil
	ctx, cancel := context.WithTimeout(hp.requestContext(), hgRequestTimeout)
	hp.prefetchCancel = cancel
	go func() {
		start := time.Now()
		resolveDur := time.Duration(0)
		pb, err := svc.ResolvePlayback(ctx, epID)
		resolveDur = hgTraceDur(start)
		if err == nil {
			err = ctx.Err()
		}
		cancel()
		var (
			warmURL string
			warm    *media.WarmVideo
		)
		warmStart := time.Now()
		if err == nil && prewarm {
			warmURL, warm = hgStartPrewarm(pb, quality, svc.MediaClient())
		}
		warmDur := time.Duration(0)
		if !warmStart.IsZero() {
			warmDur = hgTraceDur(warmStart)
		}
		hgTracef("stage=episode-prefetch episode=%s resolve=%s prewarm=%s total=%s err=%v warm=%v",
			epID, resolveDur, warmDur, hgTraceDur(start), err, warm != nil)
		a.post(func() {
			if a.hg != h || h.player != hp || hp.prefetchGen != gen {
				warm.Close()
				return
			}
			hp.prefetchBusy = false
			if err == nil {
				cp := pb
				hp.prefetchPB = &cp
				hp.prefetchURL = warmURL
				hp.prefetchWarm = warm
			} else {
				warm.Close()
			}
		})
	}()
}

// hgTick advances playback housekeeping once per frame: seek settling,
// periodic checkpointing, 75% next-episode pre-resolve, danmaku paging,
// and EOF auto-next.
func (a *app) hgTick(hp *hgPlayer, at, dur time.Duration) {
	h := a.hg
	if h == nil || hp == nil || h.player != hp || hp.pl.vp == nil {
		return
	}
	if hp.finished {
		return
	}
	if perr := hp.pl.vp.Err(); !hp.loading && perr != nil && !errors.Is(perr, io.EOF) {
		if hp.asyncRetryPending {
			return
		}
		info := hg.ClassifyError(perr)
		var cached *hg.Playback
		first := hp.nextRendition
		switch {
		case info.Code == 0xc00d36b4 && first > 0: // MF_E_INVALIDMEDIATYPE
			pb := hp.pb
			cached = &pb
			hp.nextRendition = 0
		case !hp.autoRetried && info.Kind == hg.ErrKindNetwork:
			hp.autoRetried = true
			first = 0
		default:
			if hp.feed != nil && hp.feedResultGen != hp.loadGen+1 {
				hp.pauseMedia()
				a.hgReportForeground(hp, "decode", perr)
			}
			return
		}
		hp.asyncRetryPending = true
		gen, pos := hp.loadGen, hp.resume
		if cur := hp.currentPos(); cur > 0 {
			pos = cur
		}
		a.post(func() {
			if a.hg != h || h.player != hp || hp.loadGen != gen || hp.loading {
				return
			}
			ep, ok := hp.currentEpisode()
			if !ok {
				return
			}
			hp.releasePlayer()
			hp.errInfo = hg.ErrorInfo{}
			hp.finished = false
			a.hgLoadEpisodeStream(hp, ep, cached, nil, "", pos, first)
		})
		return
	}
	if hgTraceEnabled() && hp.feed != nil && !hp.pictureTrace && videoPictureReady(hp.pl.vp) {
		hp.pictureTrace = true
		kind, codec, definition := hgPlaybackTrace(hp.pb, hp.quality)
		episode := ""
		if ep, ok := hp.currentEpisode(); ok {
			episode = ep.ID
		}
		hgTracef("stage=first-picture elapsed=%s series=%s episode=%s position=%s source=%s codec=%s definition=%s",
			hgTraceElapsed(hp), hp.series.ID, episode, at, kind, codec, definition)
	}
	if hp.seeking {
		if hp.isSeeking() {
			return
		}
		hp.seeking = false
		hp.lastAt = at
		return
	}
	if hp.paused {
		return
	}

	// EOF / episode completion detection.
	if hp.ended(at, dur) {
		a.hgCompleteEpisode(hp, at, dur)
		return
	}

	if hp.feed != nil && videoPictureReady(hp.pl.vp) && at > hp.lastAt && at-hp.lastAt <= 2*time.Second {
		hp.feedWatch += at - hp.lastAt
		if hp.feedPlayingGen != hp.loadGen+1 {
			hp.feedPlayingGen = hp.loadGen + 1
			hp.feed.failures = 0
			a.hgPrewarmFeed(hp.feed)
		}
	}
	hp.lastAt = at
	hp.resume = at

	// Periodic progress checkpointing every 2s.
	a.hgCheckpoint(false)

	// 75% pre-resolve for the next episode (at most once per next episode).
	if dur > 0 && at >= dur*3/4 && hp.epIdx+1 < len(hp.episodes) {
		nextEp := hp.episodes[hp.epIdx+1]
		if nextEp.ID != "" && !hp.prefetchBusy && hp.prefetchEpID != nextEp.ID {
			a.hgPrefetchEpisode(hp, nextEp)
		}
	}

	// Load more danmaku if paginated and playhead nears the end of loaded bullets.
	if !a.dmOff && !hp.dmLoading {
		if ep, ok := hp.currentEpisode(); ok {
			if !hp.dmLoaded {
				a.hgLoadDanmaku(hp, ep, at.Milliseconds(), "")
			} else if hp.dmHasMore {
				var maxAt time.Duration
				if len(hp.danmaku) > 0 {
					maxAt = hp.danmaku[len(hp.danmaku)-1].At
				}
				if at+15*time.Second >= maxAt {
					a.hgLoadDanmaku(hp, ep, at.Milliseconds(), hp.dmCursor)
				}
			}
		}
	}
}

func (a *app) hgCompleteEpisode(hp *hgPlayer, at, dur time.Duration) {
	h := a.hg
	if h == nil || h.player != hp || hp.finished {
		return
	}
	hp.finished, hp.paused = true, true
	hp.pauseMedia()
	if ep, ok := hp.currentEpisode(); ok && hp.series.ID != "" {
		if donePos := max(at, dur); donePos > 0 {
			a.hgRecordWatch(hp.series, ep, donePos, dur)
			if hp.epIdx+1 >= len(hp.episodes) {
				a.hgSyncProgress(hp.series, ep, donePos, dur, true)
			}
		}
		if h.hist != nil {
			if hp.epIdx+1 >= len(hp.episodes) {
				h.hist.FinishSeriesAsync(hp.series.ID, ep.ID)
			} else {
				h.hist.ClearEpisodePositionAsync(hp.series.ID, ep.ID)
			}
			h.trackRev++
		}
	}
	if hp.feed != nil && !a.hgReadFeedPreferences().AutoPlay {
		a.toast = "本集播放完毕"
	} else if hp.feed == nil && hp.epIdx+1 >= len(hp.episodes) {
		a.toast = tl("全剧播放完毕")
		if !a.hgNextSeasonOff {
			if next, index, ok := hgNextSeason(hp.seasons, hp.series.ID); ok {
				if next.IsUpcoming() {
					a.toast = tl("下一季尚未上线")
				} else {
					gen := hp.loadGen
					a.post(func() {
						if a.hg == h && h.player == hp && hp.loadGen == gen && hp.finished {
							a.hgPlayerSwitchSeason(next, true)
							a.toast = fmt.Sprintf(tl("已自动连播下一季：第%d季"), index+1)
						}
					})
				}
			}
		}
	} else {
		loadGen := hp.loadGen
		a.post(func() {
			if a.hg != h || h.player != hp || hp.loadGen != loadGen || !hp.finished || hp.feed != nil && !hp.viewing {
				return
			}
			hp.lastNav = time.Time{}
			a.hgAdvanceEpisode(1, true)
		})
	}
	a.hgEnterViewing(hp)
}

func (a *app) hgLoadDanmaku(hp *hgPlayer, ep hg.Episode, startMs int64, cursor string) {
	h := a.hg
	if h == nil || h.svc == nil || hp == nil || hp.dmLoading || ep.ID == "" {
		return
	}
	hp.dmLoading = true
	gen, seriesID, epID, svc := hp.dmGen, hp.series.ID, ep.ID, h.svc
	parent := hp.requestContext()
	go func() {
		ctx, cancel := context.WithTimeout(parent, hgRequestTimeout)
		page, err := svc.ListDanmaku(ctx, seriesID, epID, startMs, cursor)
		cancel()
		a.post(func() {
			if a.hg != h || h.player != hp || hp.dmGen != gen {
				return
			}
			hp.dmLoading = false
			hp.dmLoaded = true
			if err != nil {
				hp.dmHasMore = false
				return
			}
			if len(page.Items) > 0 {
				// By id: the one the user sent is in the list as it was sent,
				// without the likes and time the service lists it with.
				key := func(d hg.Danmaku) any {
					if d.ID != "" {
						return d.ID
					}
					return d
				}
				existing := make(map[any]struct{}, len(hp.danmaku))
				for _, d := range hp.danmaku {
					existing[key(d)] = struct{}{}
				}
				for _, d := range page.Items {
					if strings.TrimSpace(d.Text) == "" {
						continue
					}
					if _, dup := existing[key(d)]; dup {
						continue
					}
					existing[key(d)] = struct{}{}
					hp.danmaku = append(hp.danmaku, d)
				}
				sort.SliceStable(hp.danmaku, func(i, j int) bool {
					return hp.danmaku[i].At < hp.danmaku[j].At
				})
			}
			if page.Total > hp.dmTotal {
				hp.dmTotal = page.Total
			}
			nextCursor := page.Cursor
			hp.dmHasMore = page.HasMore && nextCursor != "" && nextCursor != cursor
			hp.dmCursor = nextCursor
		})
	}()
}

// hgSendDanmaku posts what is written in the bar as a 弹幕 of the episode
// playing, where it plays (#120): it flies at once, and goes back off it,
// its text back in the bar, if 红果 refused it. It needs the 红果 account.
func (a *app) hgSendDanmaku(hp *hgPlayer) {
	h := a.hg
	text := strings.TrimSpace(hp.dmDraft)
	ep, ok := hp.currentEpisode()
	if h == nil || text == "" || hp.dmSending || !ok {
		return
	}
	if h.auth.api == nil || !h.auth.signedIn {
		a.toast = "登录红果账号后才能发弹幕"
		a.hgOpenLogin()
		return
	}
	if n := len([]rune(text)); n > hg.MaxDanmakuRunes {
		a.toast = fmt.Sprintf("弹幕最多 %d 个字，现在 %d 个", hg.MaxDanmakuRunes, n)
		return
	}
	at := hp.at()
	d := hg.Danmaku{At: at + 300*time.Millisecond, Text: text}
	hp.danmaku = slices.Insert(hp.danmaku, sort.Search(len(hp.danmaku), func(i int) bool { return hp.danmaku[i].At > d.At }), d)
	hp.dm.own = dy.Danmaku{At: d.At, Text: d.Text}
	hp.dmDraft, hp.dmSending, a.dmOff = "", true, false
	api, gen, seriesID := h.auth.api, hp.dmGen, hp.series.ID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
		posted, err := api.SendDanmaku(ctx, seriesID, ep.ID, at, text)
		cancel()
		a.post(func() {
			if a.hg != h || h.player != hp {
				return
			}
			hp.dmSending = false
			j := -1
			if hp.dmGen == gen { // still the episode it was sent on
				j = slices.Index(hp.danmaku, d)
			}
			if err != nil {
				if j >= 0 {
					hp.danmaku = slices.Delete(hp.danmaku, j, j+1)
				}
				if hp.dmDraft == "" {
					hp.dmDraft = text
				}
				a.toast = "弹幕没发出去：" + err.Error()
				return
			}
			if j >= 0 {
				hp.danmaku[j].ID = posted.ID
			}
			a.toast = "弹幕已发送"
		})
	}()
}

// hgPlayerView renders the Hongguo native playback stage beside a collapsible
// episode drawer (and supports full-window theater mode).
func (a *app) hgPlayerView(c *ui.Context, h *hgApp, p *hgPage) {
	hp := h.player
	if hp == nil {
		// Recover cleanly if a page stack entry exists without an active player controller.
		hp = &hgPlayer{
			series:   p.series,
			episodes: slices.Clone(p.episodes),
			epIdx:    p.epIdx,
			epGroup:  p.epIdx / hgEpisodeGroupSize,
			quality:  a.quality,
		}
		h.player = hp
	}
	if !hp.drawerInit {
		winW, _ := a.roomSize(c)
		hp.drawerOpen = hp.drawerFull.start(a.theater, winW >= hgDrawerDefaultMinW)
		hp.drawerInit = true
	}
	hp.drawerFull.follow(a.theater, &hp.drawerOpen)

	if a.commentsBelow && hp.drawerOpen { // 互动面板位置 下方: the panel under the video (#325)
		stage, panel := func() { a.hgStage(c, h, hp) }, func() { a.hgEpisodeDrawer(c, h, hp) }
		if a.theater {
			a.theaterBelow(c, "hg-theater-below", stage, panel)
			return
		}
		ui.Column(c.Key("hg-player-below")).Grow(1).MinHeight(0).Padding(0, 16, 16, 0).Children(func() {
			a.belowSplit(c, "hg-below", 240, stage, panel)
		})
		return
	}
	row := ui.Row(c.Key("hg-player-row")).Grow(1).AlignItems(ui.Stretch)
	if !a.theater && !hp.viewing {
		row.Padding(0, 16, 16, 0).Gap(16)
	}
	row.Children(func() {
		showHUD := a.hgStage(c, h, hp)
		if !hp.drawerOpen {
			hp.drawerOutsideAt = time.Time{}
			return
		}
		var overDrawer bool
		if a.theater {
			a.theaterSide(c, "hg-theater-drawer", hgDrawerWidth, func() { overDrawer = a.hgEpisodeDrawer(c, h, hp) })
		} else {
			overDrawer = a.hgEpisodeDrawer(c, h, hp)
		}
		if showHUD || overDrawer {
			hp.drawerOutsideAt = time.Time{}
			return
		}
		if hp.drawerOutsideAt.IsZero() {
			hp.drawerOutsideAt = c.Now()
		}
		// Give the pointer time to cross the gap between the video and drawer.
		const drawerCrossing = 250 * time.Millisecond
		if left := drawerCrossing - c.Now().Sub(hp.drawerOutsideAt); !hp.hud.wasOver && left > 0 {
			c.After(left)
			return
		}
		hp.drawerOpen = false
		c.After(0)
	})
}

func (a *app) hgStage(c *ui.Context, h *hgApp, hp *hgPlayer) bool {
	radius := float32(12)
	if (a.theater || hp.viewing) && !hp.drawerOpen {
		radius = 0
	}
	box := ui.Box(c.Key("hg-stage")).Grow(1).MinWidth(0).MinHeight(0).Radius(radius).Clip().Background(ui.RGB(0, 0, 0))
	if nativePlayer(hp.pl.vp) {
		box.Background(ui.Color{})
	}
	box.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind != ui.InputScroll || ev.Momentum || ev.DY == 0 {
			return false
		}
		if ev.Precise {
			same := ev.Time.Sub(hp.swipeAt) < 200*time.Millisecond
			hp.swipeAt = ev.Time
			if same {
				return true
			}
		}
		if ev.DY > 0 {
			a.hgNavigatePlayer(1)
		} else {
			a.hgNavigatePlayer(-1)
		}
		return true
	})

	var wantControls bool
	box.Children(func() {
		picture := ui.Box(c.Key("hg-picture")).Absolute().Top(0).Left(0).Right(0).Bottom(0)
		if !a.pipOn {
			input := a.videoInput(a.hgTogglePlay)
			picture.HandleInput(func(ev ui.InputEvent) bool {
				return ev.Kind != ui.InputScroll && input(ev)
			})
		}

		bounds := box.Bounds()
		now := c.Now()
		px, py, over := box.PointerPosition()
		epKey := hp.epKey(hp.epIdx)
		winW, winH := c.Size()
		if size := [2]float32{winW, winH}; hp.hudSize != size {
			// Fitting the window can relocate the stage under a stationary pointer.
			if !a.clear && hp.hud.wasOver && now.Sub(hp.hud.activeAt) < hgHUDIdle {
				hp.hud.wasOver, hp.hud.activeAt = false, now
			}
			hp.hudSize = size
		}
		var hideIn time.Duration
		quiet := a.clear || a.fullScreen()
		if quiet {
			overBar := over && bounds.H > 0 && (py >= bounds.H-72 || a.overVideoRotation(px, py, bounds, rotationVODBottom))
			// In 清屏 the next episode's load shows no bars: the cover and
			// status overlay say it is loading (#330).
			pinned := (hp.paused && !hp.finished && !hp.loading && !hp.listLoading) || hp.dragging ||
				(len(hp.episodes) == 0 && (hp.series.IsUpcoming() || hp.listLoaded)) ||
				hp.errInfo.Kind != hg.ErrKindNone || hp.listErr.Kind != hg.ErrKindNone ||
				hp.qualityOpen || hp.speedOpen || hp.volumeOpen || hp.subtitleOpen || hp.dmSettingsOpen || overBar
			wantControls, hideIn = hp.hud.wantClear(epKey, now, px, py, over, pinned, true)
		} else {
			wantControls, hideIn = hp.hud.hongguo(epKey, now, px, py, over)
		}
		a.clearStage = true
		if hideIn > 0 {
			c.After(hideIn)
		}
		// Keep a captured seek drag mounted until its pointer-up or cancellation.
		wantControls = wantControls || hp.dragging
		if !wantControls {
			hp.qualityOpen, hp.speedOpen, hp.volumeOpen, hp.dmSettingsOpen = false, false, false, false
			if over {
				box.Cursor(ui.CursorNone)
				picture.Cursor(ui.CursorNone)
			}
		}

		picture.Children(func() {
			if hp.pl.vp != nil && a.pipOn { // playing in 小窗 (#150): a player shows in one place at a time
				a.inPip(c, h.img.get(hp.coverOf(hp.epIdx)))
				return
			}
			if hp.pl.vp != nil {
				a.mainVideo.video(c, hp.pl.vp, false, ui.Element{}, radius).Fill().Fit(ui.Contain)
			}
			if !videoPictureReady(hp.pl.vp) {
				a.hgPlaybackCover(c, h, hp.coverOf(hp.epIdx))
			}
			a.slideIn(c, epKey, hp.coverOf(hp.epIdx), h.img, bounds.H)
			if wantControls && hp.paused && hp.pl.vp != nil && hp.errInfo.Kind == hg.ErrKindNone {
				ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().Children(func() {
					hgStageIcon(c, iconPlay, 60, white.Alpha(0.85))
				})
			}
		})

		at := hp.at()
		dur := hp.duration()
		a.hgTick(hp, at, dur)

		if hp.pl.vp != nil && !hp.paused {
			c.After(500 * time.Millisecond)
		}

		// Bullet comments are content, not chrome: the HUD auto-hiding and 清屏
		// take away the buttons and text but leave the comments flying.
		left, right := a.windowButtonsInset(c, 12)
		if hp.viewing && !a.theater {
			bar := c.TitleBar()
			left, right = bar.Left+12, bar.Right+12
		}
		stacked := hgStageTopStacked(bounds.W, left, right)
		pictureBounds := hgStagePictureBounds(bounds.W, bounds.H, hp.pl.vp)
		top := max(pictureBounds.Y, onOff(stacked, float32(88), 68))
		area := videoIntersection(pictureBounds, ui.Rect{
			Y: top, W: bounds.W, H: max(0, bounds.H-top-hgProgressHeight-hgControlsRowHeight),
		})
		ui.Box(c.Key("hg-danmaku-area")).Absolute().Left(area.X).Top(area.Y).
			Width(area.W).Height(area.H).Clip().PassThrough().Children(func() {
			a.danmakuLayer(c, "hg-danmaku-layer", !hp.paused, func(w, h float32, late time.Duration, pt dmPointer) ([]dmFlying, time.Duration) {
				if py >= bounds.H-72 || px >= bounds.W-80 || py < 74 || hp.hud.overlayHovered { // the bar and the controls over the comments take the pointer
					pt = dmPointer{}
				}
				return a.hgFly(hp, w, h, late, pt)
			})
		})
		a.hgStageStatusOverlay(c, hp, wantControls)
		if hp.pl.vp != nil && !hp.paused {
			c.After(500 * time.Millisecond)
		}
		a.stageIndicator(c)
		subBottom := onOff(wantControls || hp.paused, float32(76), 28)
		a.syncAndDrawAISubtitle(c, "hg", hp.aiSubSource(), at, hp.paused, false, subBottom, bounds.H)

		// 网页全屏 draws no top bar: the stage's top edge moves the window.
		if (a.theater || hp.viewing) && !a.fullScreen() {
			ui.Box(c.Key("hg-theater-drag")).Absolute().Top(0).Left(0).Right(0).Height(theaterDragH).DragWindow()
		}
		ui.Box(c.Key("hg-stage-header")).Absolute().Top(0).Left(0).Right(0).Height(top).PassThrough().Children(func() {
			if wantControls && !a.clear {
				a.hgStageTopOverlay(c, h, hp, bounds.W, left, right, stacked)
			}
			a.hgStageCounter(c, hp, wantControls, right)
		})
		if wantControls {
			if !a.clear {
				a.hgStageIntro(c, hp, bounds.W, bounds.H)
				a.hgStageActions(c, h, hp, bounds.H)
			}
		}
		if wantControls || hp.paused && !quiet {
			a.hgControls(c, hp, at, dur, bounds.W)
			a.boostBadge(c)
		}
	})
	return wantControls
}

const hgProgressHeight = 18
const hgControlsRowHeight = 44

func hgStagePictureBounds(width, height float32, vp videoPlayer) ui.Rect {
	picture := ui.Rect{W: width, H: height}
	if vp != nil {
		vw, vh := vp.Size()
		if vw > 0 && vh > 0 {
			scale := min(width/float32(vw), height/float32(vh))
			picture.W, picture.H = float32(vw)*scale, float32(vh)*scale
			picture.X, picture.Y = (width-picture.W)/2, (height-picture.H)/2
		}
	}
	return picture
}

func (a *app) hgPlaybackCover(c *ui.Context, h *hgApp, url string) {
	ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(ui.RGB(0, 0, 0)).PassThrough().Children(func() {
		if h != nil && h.img != nil && url != "" {
			if bmp := h.img.get(url); bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Contain).PassThrough()
			}
		}
	})
}

const hgStageStrokeWidth = 2.5 // Half of the stroke shows outside the glyphs.

var hgStageOutline = ui.RGB(0, 0, 0)

func hgStageIcon(c *ui.Context, icon *ui.SVG, size float32, color ui.Color) ui.Element {
	return ui.Box(c).Size(size, size).PassThrough().Draw(func(p *ui.Painter, r ui.Rect) {
		// Paint the SVG mask around its foreground to follow both filled and line icons.
		for _, d := range [...]ui.Point{
			{X: -1}, {X: 1}, {Y: -1}, {Y: 1},
			{X: -0.75, Y: -0.75}, {X: 0.75, Y: -0.75},
			{X: -0.75, Y: 0.75}, {X: 0.75, Y: 0.75},
		} {
			edge := r
			edge.X += d.X
			edge.Y += d.Y
			p.Icon(icon, edge, hgStageOutline)
		}
		p.Icon(icon, r, color)
	})
}

func hgStageIconButton(c *ui.Context, icon *ui.SVG, size float32, color ui.Color, label string) ui.Element {
	b := ui.ButtonBase(c).Size(size+16, size+16).Center().Radius(999).Label(label).FocusRing(false)
	return b.Children(func() {
		pose := ui.Pose{Scale: onOff(b.Pressed(), float32(0.88), 1)}
		hgStageIcon(c, icon, size, color).AnimatePose(pose, ui.Snappy)
	})
}

func hgStageChip(c *ui.Context, label string, on bool) ui.Element {
	b := ui.ButtonBase(c).Height(28).PaddingX(10).Radius(8).Center().FocusRing(false).Label(label)
	return b.Children(func() {
		ui.Text(c, label).FontSize(hgStageChipFontSize).FontWeight(600).TextColor(onOff(on, white, white.Alpha(0.55)))
	})
}

func (a *app) hgStageCounter(c *ui.Context, hp *hgPlayer, showHUD bool, right float32) {
	index, total := hp.episodeNumber(hp.epIdx), max(len(hp.episodes), hp.series.EpisodeCount)
	more := ""
	if f := hp.feed; f != nil && f.index >= 0 && !hp.viewing {
		index, total = f.offset+f.index+1, f.offset+len(f.items)
		if f.hasMore || f.refresh != nil {
			more = "+"
		}
	}
	ui.Column(c.Key("hg-stage-counter")).Absolute().Top(10).Right(right).Padding(4, 8).Gap(3).Radius(8).
		AlignItems(ui.End).TextStroke(hgStageStrokeWidth, hgStageOutline).PassThrough().Children(func() {
		if total > 0 {
			ui.Text(c, fmt.Sprintf("%d / %d%s", index, total, more)).FontSize(12).TextColor(vid.text).PassThrough()
		}
		if !hp.viewing {
			ui.Text(c, tl("滚轮 / ↑↓ 切换")).FontSize(11).TextColor(vid.muted).PassThrough()
		}
		if f := hp.feed; showHUD && f != nil {
			switch {
			case f.refresh != nil:
				ui.Text(c, tl("正在刷新…")).FontSize(11).TextColor(vid.muted).PassThrough()
			case f.loading:
				label := "正在预载后续…"
				if f.index+1 >= len(f.items) {
					label = "正在加载下一部…"
				}
				ui.Text(c, label).FontSize(11).TextColor(vid.muted).PassThrough()
			case !f.hasMore && f.index+1 >= len(f.items):
				ui.Text(c, tl("本频道没有更多了")).FontSize(11).TextColor(vid.muted).PassThrough()
			}
		}
	})
}

const hgStageChipFontSize = 13.5

func hgStageTopStacked(width, left, right float32) bool {
	return width > 0 && width-left-right < 680
}

func (a *app) hgStageTopOverlay(c *ui.Context, h *hgApp, hp *hgPlayer, w, left, right float32, stacked bool) {
	ui.Column(c.Key("hg-stage-top")).Absolute().Top(10).Left(left).Right(right).Gap(6).
		TextStroke(hgStageStrokeWidth, hgStageOutline).PassThrough().Children(func() {
		ui.Row(c).PaddingEnd(104).Gap(8).AlignItems(ui.Center).PassThrough().Children(func() {
			if hp.viewing {
				if hgStageIconButton(c.Key("hg-viewing-back"), iconBack, 18, white, "退出观看，返回推荐").Clicked() {
					a.hgExitViewing()
				}
			} else if a.theater && hgStageIconButton(c.Key("hg-theater-back"), iconBack, 18, white, "退出沉浸播放").Clicked() {
				a.setFullScreen(false)
			}
			ui.Column(c).Grow(1).MinWidth(0).MaxWidth(onOff(stacked, w, max(120, w/2-190-left))).Gap(2).PassThrough().Children(func() {
				title := hgFirstNonEmpty(hp.series.Title, "剧集播放")
				titleText := func() {
					ui.Text(c, title).FontSize(15).FontWeight(700).TextColor(white).SingleLine().Shrink(1).MinWidth(0).PassThrough()
				}
				titleText()
				if hp.feed != nil && !hp.viewing {
					whole := ui.ButtonBase(c.Key("hg-feed-whole")).Height(26).PaddingX(10).Radius(12).
						FocusRing(false).Label(tl("看完整")).Tooltip(tl("剧集详情"))
					whole.Background(onOff(whole.Hovered(), ui.RGBA(255, 255, 255, 0.22), ui.RGBA(255, 255, 255, 0.12)))
					if whole.Children(func() { ui.Text(c, tl("看完整")).FontSize(12).TextColor(white) }).Clicked() {
						a.hgOpenDetail(hp.series)
					}
				}
				if len(hp.episodes) > 0 {
					ui.Text(c, fmt.Sprintf("第 %d 集", hp.episodeNumber(hp.epIdx))).FontSize(12).TextColor(vid.muted).SingleLine().PassThrough()
				}
			})
		})
	})
	if !hp.viewing {
		ui.Row(c.Key("hg-stage-channel-row")).Absolute().Top(onOff(stacked, float32(52), 12)).Left(0).Right(0).
			Justify(ui.Center).PassThrough().Children(func() { a.hgStageChannels(c, h, hp.feed) })
	}
}

func (a *app) hgStageIntro(c *ui.Context, hp *hgPlayer, w, height float32) {
	s := hp.series
	ui.Column(c.Key("hg-stage-intro")).Absolute().Left(12).Bottom(66).MaxWidth(min(540, max(120, w-105))).
		Padding(8, 10).Gap(4).Radius(10).TextStroke(hgStageStrokeWidth, hgStageOutline).PassThrough().Children(func() {
		if s.Title != "" {
			ui.Text(c, s.Title).FontSize(15).FontWeight(700).TextColor(white).SingleLine().PassThrough()
		}
		if len(s.Actors) > 0 && height >= 340 {
			ui.Text(c, "主演 "+strings.Join(s.Actors, "、")).FontSize(12).TextColor(vid.text).SingleLine().PassThrough()
		}
		tags := s.Tags
		if s.Category != "" && !slices.Contains(tags, s.Category) {
			tags = append([]string{s.Category}, tags...)
		}
		if len(tags) > 0 && height >= 340 {
			ui.Text(c, strings.Join(tags, " · ")).FontSize(12).TextColor(vid.muted).SingleLine().PassThrough()
		}
		if n := max(s.EpisodeCount, len(hp.episodes)); n > 0 {
			ui.Text(c, tl(fmt.Sprintf("第 %d 集 · 共 %d 集", hp.episodeNumber(hp.epIdx), n))).FontSize(12).TextColor(vid.text).PassThrough()
		}
		if f := hp.feed; f != nil && height >= 340 && !hgFeedPersonalizationOff(a.hgUIPreferences()) {
			if reason := f.reasons[s.ID]; reason != "" {
				ui.Text(c, tl(reason)).FontSize(12).TextColor(vid.muted).SingleLine().PassThrough()
			}
		}
		if s.Abstract != "" && height >= 300 {
			lines := onOff(hp.introExpanded, max(2, min(10, int(height-244)/18)), 2)
			ui.Text(c, s.Abstract).FontSize(12).TextColor(vid.text).MaxLines(lines).PassThrough()
			label := onOff(hp.introExpanded, "收起", "展开")
			if ui.ButtonBase(c.Key("hg-intro-expand")).AlignSelf(ui.Start).Padding(2, 4).FocusRing(false).Label(label).
				Children(func() { ui.Text(c, label).FontSize(12).FontWeight(700).TextColor(white) }).Clicked() {
				hp.introExpanded = !hp.introExpanded
			}
		}
	})
}

var hgNotInterestedIcon = strokeIcon(`<circle cx="12" cy="12" r="8"/><path d="m6.3 17.7 11.4-11.4"/>`)

func (a *app) hgStageActions(c *ui.Context, h *hgApp, hp *hgPlayer, height float32) {
	if hp.series.ID == "" {
		return
	}
	compact := height > 0 && height < 340
	buttonH := float32(56)
	if compact {
		buttonH = min(40, max(18, (height-118)/5))
	}
	bottom := min(110, max(64, height-110-5*buttonH))
	ui.Column(c.Key("hg-stage-actions")).Absolute().Right(8).Bottom(bottom).Gap(2).
		TextStroke(hgStageStrokeWidth, hgStageOutline).PassThrough().Children(func() {
		action := func(key, label, text string, icon *ui.SVG, color ui.Color, available bool) bool {
			button := ui.ButtonBase(c.Key("hg-action:"+key)).Column().Size(62, buttonH).Center().Gap(2).Radius(12).
				FocusRing(false).Label(label).Tooltip(label).Disabled(!available)
			button.Children(func() {
				size := onOff(compact, float32(15), 22)
				hgStageIcon(c, icon, size, color)
				if buttonH >= 32 {
					ui.Text(c, text).FontSize(11).FontWeight(700).TextColor(onOff(available, white, vid.muted)).SingleLine()
				}
			})
			return button.Clicked()
		}
		ep, hasEpisode := hp.currentEpisode()
		countText := func(label string, total int64) string {
			if total > 0 {
				return count(int(total))
			}
			return label
		}
		action("like", "点赞（当前红果接口不可用）", countText("点赞", ep.LikeCount), iconHeart, vid.muted, false)
		commentText := "评论"
		if hasEpisode && hp.epComments != nil && hp.epComments.episodeID == ep.ID {
			commentText = countText(commentText, hp.epComments.total)
		}
		if action("comments", "评论", commentText, iconComment, onOff(hp.drawerOpen && hp.drawerTab == hgDrawerTabComments, vid.accent, white), len(hp.episodes) > 0) {
			a.hgToggleComments(hp)
		}
		fav := hgIsFavorited(h, hp.series.ID)
		favoriteText := countText(onOff(fav, "已收藏", "收藏"), ep.SeriesFavoriteCount)
		if action("favorite", onOff(fav, "取消收藏", "收藏"), favoriteText, onOff(fav, iconStar, iconStarOutline), onOff(fav, vid.accent, white), h.hist != nil) {
			a.hgToggleFavorite(hp.series)
		}
		hgFollowCount(c, hp.series.FollowCount, 12, ui.RGBA(255, 255, 255, 0.78))
		if action("share", "分享", "分享", iconShare, white, true) {
			link := "https://hongguoduanju.com/detail?series_id=" + url.QueryEscape(hp.series.ID)
			if err := copyText(link); err != nil {
				a.toast = "复制红果分享链接失败：" + err.Error()
			} else {
				a.toast = "已复制红果剧集链接"
			}
		}
		blocked := a.hgUIBlockedSeries(hp.series.ID)
		if action("hide", onOff(blocked, "撤销不感兴趣", "不感兴趣"), onOff(blocked, "已标记", "不感兴趣"), hgNotInterestedIcon, white, true) {
			a.hgStageNotInterested(hp, blocked)
		}
	})
}

func (a *app) hgStageNotInterested(hp *hgPlayer, blocked bool) {
	a.hgUISetBlockedSeries(hp.series.ID, !blocked)
	if blocked || hp.viewing || !a.hgUIBlockedSeries(hp.series.ID) {
		return
	}
	f := hp.feed
	if f == nil {
		a.hgSelectRoot(hgRootDiscover)
		a.hgStartFeed(hgDiscoverChannels[0], true)
		return
	}
	a.hgPruneBlockedQueue(f)
	if f.index+1 >= len(f.items) && (!f.hasMore || f.stopped) {
		a.toast = "已在本机标记不想看，当前频道暂无下一部"
		return
	}
	f.lastNav = time.Time{}
	a.hgStepSeries(1)
	if active := a.hgActiveFeed(); active != nil {
		a.hgPruneBlockedQueue(active)
	}
}

// Previously shown recommendations can be reached with Up even after a block.
// Keep the playing slot until navigation succeeds so pagination, refresh and
// the saved position still refer to the actual current video.
func (a *app) hgPruneBlockedQueue(f *hgFeedState) {
	blocked := a.hgUIPreferences().BlockedSeries
	if len(blocked) == 0 {
		return
	}
	changed := false
	for i := len(f.items) - 1; i >= 0; i-- {
		id := f.items[i].ID
		if i == f.index || !slices.Contains(blocked, id) {
			continue
		}
		delete(f.reasons, id)
		f.items = slices.Delete(f.items, i, i+1)
		if i < f.index {
			f.index--
		}
		if i <= f.shown {
			f.shown--
		}
		if i < f.retained {
			f.retained--
		}
		f.dropWarm(id)
		changed = true
	}
	if changed {
		a.hgSaveFeedSnapshot(f)
	}
}

// hgFollowCount is how many people 追剧 the drama, beside its 追剧 button as
// 红果 shows it by the heart; nothing when unknown (#337).
func hgFollowCount(c *ui.Context, n int64, size float32, col ui.Color) {
	if n > 0 {
		ui.Text(c, tl(biliCount(n))).FontSize(size).FontWeight(600).TextColor(col).SingleLine().Shrink(0)
	}
}

func (a *app) hgStageStatusOverlay(c *ui.Context, hp *hgPlayer, showHUD bool) {
	var errInfo hg.ErrorInfo
	var onRetry func()
	switch {
	case hp.listErr.Kind != hg.ErrKindNone:
		errInfo = hp.listErr
		onRetry = func() { a.hgFetchPlayerEpisodes(hp) }
	case hp.errInfo.Kind != hg.ErrKindNone:
		errInfo = hp.errInfo
		onRetry = a.hgRetryPlayback
	case hp.pl.vp != nil && hp.pl.vp.Err() != nil && !errors.Is(hp.pl.vp.Err(), io.EOF):
		hp.pl.logShown("hongguo", hp.series.ID, hp.pl.vp.Err().Error())
		errInfo = hg.ClassifyError(hp.pl.vp.Err())
		onRetry = a.hgRetryPlayback
	}
	if hp.feed != nil && errInfo.Kind != hg.ErrKindNone {
		if hp.errInfo.Kind != hg.ErrKindNone {
			errInfo = hp.errInfo
		} else if errInfo.Kind == hg.ErrKindOther {
			errInfo.Message = "红果请求或播放失败，请重试"
		}
		onRetry = a.hgRetryFeed
	}
	if errInfo.Kind == hg.ErrKindNone && hp.feed != nil && (showHUD || hp.pl.vp == nil) {
		errInfo = hp.feed.err
		onRetry = a.hgRetryFeed
	}
	if errInfo.Kind != hg.ErrKindNone {
		ui.Column(c.Key("hg-player-err")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Padding(24).PassThrough().Children(func() {
			a.hgErrorBanner(c, "player", errInfo, onRetry)
		})
		return
	}

	if len(hp.episodes) == 0 && (hp.series.IsUpcoming() || (hp.listLoaded && !hp.listLoading)) {
		msg := hgEmptyEpisodesNotice(hp.series, len(hp.seasons) > 1)
		ui.Column(c.Key("hg-player-empty")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Padding(24).Children(func() {
			ui.Column(c).MaxWidth(420).Padding(20, 24).Gap(12).Radius(14).AlignItems(ui.Center).Children(func() {
				ui.Text(c, msg).FontSize(14).FontWeight(600).TextColor(white).TextAlign(ui.Center).
					TextStroke(hgStageStrokeWidth, hgStageOutline)
				if ui.Button(c.Key("hg-empty-back"), "返回").Clicked() {
					a.hgPop()
				}
			})
		})
		return
	}

	if hp.seekWait.spinning(c, hp.pl.vp != nil && !hp.paused && !hp.finished, hp.currentPos()) {
		seekSpinner(c, "hg-seek-wait")
	}
	if hp.listLoading || hp.loading {
		msg := "正在解析播放地址…"
		if hp.listLoading {
			msg = "正在加载剧集列表…"
		}
		ui.Column(c.Key("hg-player-loading")).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().Children(func() {
			ui.Row(c).Padding(10, 16).Radius(10).PassThrough().Children(func() {
				ui.Text(c, msg).FontSize(13).TextColor(white).TextStroke(hgStageStrokeWidth, hgStageOutline).PassThrough()
			})
		})
	}
}

func (a *app) hgControls(c *ui.Context, hp *hgPlayer, at, dur time.Duration, w float32) {
	fit := a.fitFor(c, hp.pl.vp, w, hgBarBase, a.drawerPanel(&hp.drawerOpen, hgDrawerWidth))
	show := hgBarFit(w - fit.width())
	col := ui.Column(c.Key("hg-controls")).Absolute().Left(0).Right(0).Bottom(0).
		Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.65), 180)
	col.Children(func() {
		a.hgProgress(c, hp, at, dur)
		ui.Row(c).Height(hgControlsRowHeight).PaddingX(10).Gap(4).AlignItems(ui.Center).Children(func() {
			icon, label := iconPause, "暂停"
			if hp.paused {
				icon, label = iconPlay, "播放"
			}
			if show[hgBarNav] {
				prev := iconButton(c.Key("hg-prev-ep"), iconBack, 15, onOff(hp.epIdx > 0, white, vid.faint), "上一集")
				if hp.epIdx <= 0 {
					prev.Disabled(true)
				} else if prev.Clicked() {
					hp.lastNav = time.Time{}
					a.hgStepEpisode(-1)
				}
			}
			if iconButton(c.Key("hg-toggle"), icon, 16, white, label).Clicked() {
				a.hgTogglePlay()
			}
			if show[hgBarNav] {
				canNext := hp.epIdx+1 < len(hp.episodes) || hp.canContinueUnavailableFeed()
				next := iconButton(c.Key("hg-next-ep"), iconNext, 15, onOff(canNext, white, vid.faint), "下一集")
				if !canNext {
					next.Disabled(true)
				} else if next.Clicked() {
					hp.lastNav = time.Time{}
					a.hgAdvanceEpisode(1, hp.canContinueUnavailableFeed())
				}
			}

			shown := at
			if hp.dragging {
				shown = time.Duration(float64(dur) * float64(hp.dragAt))
			}
			ui.Text(c, tl(clock(shown)+" / "+clock(dur))).FontSize(12).FontWeight(500).TextColor(ui.RGBA(255, 255, 255, 0.85)).Margin(0, 6, 0, 4).SingleLine()

			if show[hgBarDanmaku] && chip(c.Key("hg-danmaku"), "弹", !a.dmOff).Label(tl(onOff(a.dmOff, "开启弹幕", "关闭弹幕"))).Clicked() {
				a.dmOff = !a.dmOff
				a.hgEnsureDanmaku(hp)
			}
			if show[hgBarDanmakuSet] {
				a.danmakuSettingsButton(c, "hg-dm-set", &hp.dmSettingsOpen, func() {
					hp.qualityOpen, hp.speedOpen, hp.volumeOpen, hp.subtitleOpen = false, false, false, false
				})
			}
			if show[hgBarDanmakuInput] {
				danmakuField(c, "hg-dm", &hp.dmDraft, &hp.dmBox, func() { a.hgSendDanmaku(hp) })
			}

			ui.Box(c).Grow(1)

			if show[hgBarClear] && toggleChip(c.Key("hg-clear"), "清屏", a.clear).Clicked() {
				a.setClear(!a.clear)
			}
			if show[hgBarSubtitle] {
				a.hgSubtitleMenu(c, hp)
			}
			if show[hgBarQuality] {
				a.hgQualityMenu(c, hp)
			}
			if show[hgBarSpeed] {
				a.hgSpeedMenu(c, hp)
			}
			a.hgVolumeButton(c, hp)
			a.fitButton(c, "hg-fit", fit)
			if show[hgBarPip] && iconButton(c.Key("hg-pip"), iconPip, 16, onOff(a.pipOn, vid.accent, white), onOff(a.pipOn, "关闭小窗", "小窗")).Clicked() {
				a.setPip(!a.pipOn)
			}

			if show[hgBarExt] {
				a.extPlayerButton(c, "hg-ext", a.hgHandoff)
			}
			if show[hgBarSplit] {
				a.splitButton(c)
			}
			if iconButton(c.Key("hg-theater"), onOff(a.theater && !a.fullScreen(), iconUnfill, iconFillWindow), 16, white, onOff(a.theater && !a.fullScreen(), "退出网页全屏", "网页全屏")).Clicked() {
				a.toggleTheater()
			}
			full := a.fullScreen()
			if iconButton(c.Key("hg-full"), onOff(full, iconShrink, iconExpand), 16, white, onOff(full, "退出全屏", "全屏")).Clicked() {
				a.toggleFullScreen()
			}
			if show[hgBarComments] && chip(c.Key("hg-comments-toggle"), "评论", hp.drawerOpen && hp.drawerTab == hgDrawerTabComments).Label(tl("评论")).Clicked() {
				a.hgToggleComments(hp)
			}
			if show[hgBarEpisodes] && chip(c.Key("hg-drawer-toggle"), "选集", hp.drawerOpen && hp.drawerTab == hgDrawerTabEpisodes).Label(tl("选集")).Clicked() {
				if hp.drawerOpen && hp.drawerTab == hgDrawerTabEpisodes {
					hp.drawerOpen = false
				} else {
					hp.drawerOpen = true
					hp.drawerTab = hgDrawerTabEpisodes
				}
			}
		})
		a.rotateVideoButton(c, rotationVODBottom)
	})
}

// hgBarItem is a control of 红果's bar that gives way when the stage is too
// narrow for all of them, as barItem: in this order, the first kept longest.
// Play, the time, the volume, 网页全屏 and 全屏 always show.
type hgBarItem int

const (
	hgBarNav hgBarItem = iota // 上一集 and 下一集
	hgBarEpisodes
	hgBarDanmaku
	hgBarSpeed
	hgBarSplit
	hgBarPip
	hgBarExt
	hgBarComments
	hgBarQuality
	hgBarSubtitle
	hgBarDanmakuSet
	hgBarClear
	hgBarDanmakuInput
	hgBarItems
)

// hgBarWidth is how much of the bar each takes with the gap before it, as
// laid out (measured 2026-11-29; the definition's as barWidth's, 1080P).
var hgBarWidth = [hgBarItems]float32{70, 49, 36, 49, 36, 36, 36, 49, 76, 49, 34, 73, 270}

// hgBarBase is what the bar always shows: padding, play, the time, the
// volume, the two fills, gaps, the least room between.
const hgBarBase = 20 + 32 + 88 + 33 + 32 + 32 + 5*4 + 8

// hgBarFit is which items a bar w wide shows.
func hgBarFit(w float32) []bool {
	return fitBar(w, hgBarBase, hgBarWidth[:])
}

// fitBar is which of a bar's items show in w: as many as fit after base,
// what always shows, in their order, the first kept longest. widths are each
// one's with the gap before it, 0 for one the bar has not now. Before the bar
// is laid out (w 0) all show.
func fitBar(w, base float32, widths []float32) []bool {
	show := make([]bool, len(widths))
	room := w - base
	for i, iw := range widths {
		if w > 0 && room < iw {
			break
		}
		room -= iw
		show[i] = true
	}
	return show
}

func (a *app) hgProgress(c *ui.Context, hp *hgPlayer, at, dur time.Duration) {
	bar := ui.Box(c.Key("hg-progress")).Height(hgProgressHeight).Margin(0, 12).Cursor(ui.CursorPointer).Label("进度")
	w := bar.Bounds().W
	frac := func(x float32) float32 {
		if w <= 0 {
			return 0
		}
		return max(0, min(1, x/w))
	}
	bar.HandleInput(func(ev ui.InputEvent) bool {
		switch {
		case ev.Kind == ui.InputPointerDown && ev.Button == 0 && dur > 0 && hp.pl.vp != nil:
			hp.dragging, hp.dragAt = true, frac(ev.X)
			return true
		case ev.Kind == ui.InputPointerMove && hp.dragging:
			hp.dragAt = frac(ev.X)
			return true
		case ev.Kind == ui.InputPointerUp && hp.dragging:
			hp.dragging = false
			if !ev.Canceled {
				a.hgSeek(hp, time.Duration(float64(dur)*float64(frac(ev.X))))
			}
			return true
		}
		return false
	})

	f := float32(0)
	if dur > 0 {
		f = min(1, float32(at)/float32(dur))
	}
	if hp.dragging {
		f = hp.dragAt
	}
	px, _, over := bar.PointerPosition()
	hot := over || hp.dragging
	pointer := frac(px)
	if hp.dragging {
		pointer = hp.dragAt
	}
	accent := pal.accent
	bar.Draw(func(p *ui.Painter, r ui.Rect) {
		f := f
		if hp.pl.vp != nil && !hp.dragging && dur > 0 { // the clock as it paints, gliding without building the view
			f = min(1, float32(hp.at())/float32(dur))
			if !hp.paused {
				p.AnimationFrameRate(progressFPS)
			}
		}
		h := float32(3)
		if hot {
			h = 5
		}
		y := r.Y + r.H/2 - h/2
		p.Fill(ui.Rect{X: r.X - 1, Y: y - 1, W: r.W + 2, H: h + 2}, ui.RGBA(0, 0, 0, 0.25), h/2+1)
		p.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: h}, ui.RGBA(255, 255, 255, 0.3), h/2)
		if hot && !hp.dragging && pointer > f {
			p.Fill(ui.Rect{X: r.X, Y: y, W: r.W * pointer, H: h}, ui.RGBA(255, 255, 255, 0.5), h/2)
		}
		p.Fill(ui.Rect{X: r.X, Y: y, W: r.W * f, H: h}, accent, h/2)
		if hot {
			const k = 13
			p.Fill(ui.Rect{X: r.X + r.W*f - k/2, Y: y + h/2 - k/2, W: k, H: k}, white, k/2)
		}
	})
	if hot && dur > 0 && w > 0 {
		bar.Children(func() {
			const tipW = 56
			x := max(0, min(w-tipW, w*pointer-tipW/2))
			ui.Box(c.Key("hg-tip")).Absolute().Bottom(20).Left(x).Width(tipW).Height(22).Radius(6).Center().PassThrough().Children(func() {
				ui.Text(c, clock(time.Duration(float64(dur)*float64(pointer)))).FontSize(11.5).FontWeight(600).TextColor(white).
					TextStroke(hgStageStrokeWidth, hgStageOutline)
			})
		})
	}
}

func (hp *hgPlayer) aiSubKey() string {
	if hp == nil || hp.series.ID == "" {
		return ""
	}
	return "hg:" + hp.epKey(hp.epIdx)
}

func (hp *hgPlayer) aiSubSource() aisub.StreamSource {
	if hp == nil || hp.series.ID == "" {
		return aisub.StreamSource{}
	}
	rawURL := hp.pb.AudioURL
	if rawURL == "" && len(hp.pb.Streams) > 0 {
		rawURL = hp.pb.Streams[0].URL
	}
	return aisub.StreamSource{
		Key:      hp.aiSubKey(),
		URL:      rawURL,
		Duration: hp.duration(),
		Media:    hp.pl.live,
	}
}

func (a *app) hgSubtitleMenu(c *ui.Context, hp *hgPlayer) {
	label := onOff(a.aiSub.on, "AI 字幕", "字幕")
	b := chip(c.Key("hg-subtitle"), label, a.aiSub.on)
	b.Label(tl("字幕：" + label))
	if b.Clicked() {
		hp.subtitleOpen = !hp.subtitleOpen
		if hp.subtitleOpen {
			hp.qualityOpen, hp.speedOpen, hp.volumeOpen, hp.dmSettingsOpen = false, false, false, false
		}
	}
	key := hp.aiSubKey()
	barMenu(c, "hg-subtitle-menu", b, &hp.subtitleOpen, 184, func() {
		if choice(c, "关闭字幕", !a.aiSub.on).Clicked() {
			hp.subtitleOpen = false
			a.setAISubEnabled(false, key)
		}
		a.aiSubMenuItems(c, "hg-sub", key, func() { hp.subtitleOpen = false }, nil)
		a.subtitleSizeRow(c, "hg-sub-size")
	})
}

// hgFly is the bullet comments flying over hp's picture, w×h, for a frame
// late as danmakuLayer gives it.
func (a *app) hgFly(hp *hgPlayer, w, h float32, late time.Duration, pt dmPointer) ([]dmFlying, time.Duration) {
	if hp.seeking && hp.isSeeking() {
		return nil, seekPollEvery
	}
	at := hp.at() - time.Duration(float64(late)*a.rateOf(modeHongguo))
	flying, next := flyDanmakuArea(a, &hp.dm, hp.danmaku, func(d hg.Danmaku) dy.Danmaku { return dy.Danmaku{At: d.At, Text: d.Text} }, at, w, h, pt)
	if next > 0 {
		next = time.Duration(float64(next) / a.rateOf(modeHongguo))
	}
	return flying, next
}

// hgEnsureDanmaku loads hp's bullet comments from where it plays, once they
// are on and not loaded yet.
func (a *app) hgEnsureDanmaku(hp *hgPlayer) {
	if a.dmOff || hp.dmLoaded || hp.dmLoading {
		return
	}
	if ep, ok := hp.currentEpisode(); ok {
		a.hgLoadDanmaku(hp, ep, hp.at().Milliseconds(), "")
	}
}

// qualityShown is the definition hp's menu marks: the one chosen, or 智能
// where this episode has none of that name.
func (hp *hgPlayer) qualityShown() string {
	if hp.quality == "" || hp.quality == "智能" {
		return "智能"
	}
	for _, opt := range hp.qualityOptions() {
		if strings.EqualFold(opt, hp.quality) {
			return opt
		}
	}
	return "智能"
}

func (a *app) hgQualityMenu(c *ui.Context, hp *hgPlayer) {
	opts := hp.qualityOptions()
	shown := hp.qualityShown()
	b := chip(c.Key("hg-quality"), shown, shown != "智能")
	b.Label(tl("清晰度：" + shown))
	if b.Clicked() {
		hp.qualityOpen = !hp.qualityOpen
		if hp.qualityOpen {
			hp.speedOpen, hp.volumeOpen, hp.subtitleOpen, hp.dmSettingsOpen = false, false, false, false
		}
	}
	barMenu(c, "hg-quality-menu", b, &hp.qualityOpen, 96, func() {
		for _, n := range opts {
			if choice(c, n, strings.EqualFold(n, shown)).Clicked() {
				hp.qualityOpen = false
				a.hgSetQuality(n)
			}
		}
	})
}

func (a *app) hgSpeedMenu(c *ui.Context, hp *hgPlayer) {
	label := "倍速"
	if a.speedOf(modeHongguo) != 1 {
		label = strconv.FormatFloat(a.speedOf(modeHongguo), 'f', -1, 64) + "x"
	}
	b := chip(c.Key("hg-speed"), label, a.speedOf(modeHongguo) != 1)
	b.Label(tl("倍速：" + label))
	if b.Clicked() {
		hp.speedOpen = !hp.speedOpen
		if hp.speedOpen {
			hp.qualityOpen, hp.volumeOpen, hp.subtitleOpen, hp.dmSettingsOpen = false, false, false, false
		}
	}
	barMenu(c, "hg-speed-menu", b, &hp.speedOpen, 84, func() {
		for _, sp := range speeds {
			name := strconv.FormatFloat(sp, 'f', -1, 64) + "x"
			if choice(c, name, sp == a.speedOf(modeHongguo)).Clicked() {
				hp.speedOpen = false
				a.setSpeed(modeHongguo, sp)
			}
		}
	})
}

func (a *app) hgVolumeButton(c *ui.Context, hp *hgPlayer) {
	icon := iconVolume
	if a.muted || a.volume == 0 {
		icon = iconMuted
	}
	wheel := func(ev ui.InputEvent) bool {
		d, ok := wheelVolume(ev)
		if ok {
			a.nudgeVolume(d)
		}
		return ok
	}
	b := iconButton(c.Key("hg-volume"), icon, 17, white, "音量").HandleInput(wheel)
	if b.Clicked() {
		hp.volumeOpen = !hp.volumeOpen
		if hp.volumeOpen {
			hp.qualityOpen, hp.speedOpen, hp.subtitleOpen, hp.dmSettingsOpen = false, false, false, false
		}
	}
	barMenu(c, "hg-volume-menu", b, &hp.volumeOpen, 48, func() {
		ui.Text(c, tl(fmt.Sprint(int(math.Round(a.loudness()*100))))).FontSize(12).TextColor(vid.text).AlignSelf(ui.Center).Margin(4, 0)
		const knob, track = 14, 4
		v := a.volume
		if a.muted {
			v = 0
		}
		sl := ui.SliderBase(c.Key("hg-volume-slider"), &v, 0, 1).Vertical().Size(knob+12, 110).PaddingY(knob / 2).Step(0.01).
			AlignSelf(ui.Center).FocusRing(false).Label(tl("音量大小"))
		if sl.Changed() {
			a.setVolume(v, false)
		}
		accent := pal.accent
		sl.Draw(func(p *ui.Painter, r ui.Rect) {
			top, foot := r.Y+knob/2, r.Y+r.H-knob/2
			x := r.X + (r.W-track)/2
			y := foot - (foot-top)*float32(v)
			p.Fill(ui.Rect{X: x, Y: top - track/2, W: track, H: foot - top + track}, ui.RGBA(255, 255, 255, 0.2), track/2)
			p.Fill(ui.Rect{X: x, Y: y, W: track, H: foot - y + track/2}, accent, track/2)
			p.Fill(ui.Rect{X: r.X + (r.W-knob)/2, Y: y - knob/2, W: knob, H: knob}, white, knob/2)
		})
		m := iconButton(c.Key("hg-mute"), onOff(a.muted, iconMuted, iconVolume), 15, vid.text, onOff(a.muted, "取消静音", "静音")).AlignSelf(ui.Center)
		if m.Clicked() {
			if a.volume == 0 {
				a.volume = 0.5
			}
			a.setVolume(a.volume, !a.muted)
		}
	}).HandleInput(wheel)
}

func (a *app) hgEpisodeDrawer(c *ui.Context, h *hgApp, hp *hgPlayer) bool {
	var (
		histEntry hg.WatchEntry
		hasHist   bool
		fav       bool
	)
	if h != nil && h.hist != nil && hp.series.ID != "" {
		histEntry, hasHist = h.hist.Get(hp.series.ID)
	}
	fav = hgIsFavorited(h, hp.series.ID)

	drawer := a.panelWidth(ui.Column(c.Key("hg-drawer")), hgDrawerWidth).Radius(12).Clip().Background(pal.raised).Border(1, pal.cardBorder)
	_, _, overDrawer := drawer.PointerPosition()
	drawer.Children(func() {
		// Series header
		ui.Column(c.Key("hg-drawer-head")).Padding(14, 14, 10, 16).Gap(8).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl(hgFirstNonEmpty(hp.series.Title, "选集"))).FontSize(15).FontWeight(700).TextColor(pal.strong).SingleLine().Grow(1).Shrink(1).MinWidth(0)
				if iconButton(c.Key("hg-drawer-close"), iconClose, 15, pal.muted, "收起选集").Clicked() {
					hp.drawerOpen = false
				}
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				meta := hp.series.DisplayStatus()
				if meta == "" && len(hp.episodes) > 0 {
					meta = fmt.Sprintf("全 %d 集", len(hp.episodes))
				}
				if meta != "" {
					ui.Text(c, tl(meta)).FontSize(12).TextColor(pal.muted).SingleLine().Grow(1)
				} else {
					ui.Spacer(c)
				}
				if hp.series.ID != "" {
					favLabel := onOff(fav, "已追剧", "追剧")
					fb := ui.ButtonBase(c.Key("hg-drawer-fav")).Height(26).PaddingX(10).Gap(4).Radius(13).
						AlignItems(ui.Center).FocusRing(false).Label(tl(favLabel))
					if fav {
						fb.Background(pal.accent.Alpha(0.14)).Border(1, pal.accent.Alpha(0.45))
					} else {
						fb.Background(onOff(fb.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder)
					}
					fb.Children(func() {
						ui.Icon(c, onOff(fav, iconHeartFill, iconHeart)).Size(12, 12).TextColor(onOff(fav, pal.accent, pal.muted))
						ui.Text(c, tl(favLabel)).FontSize(12).FontWeight(600).TextColor(onOff(fav, pal.accent, pal.text)).SingleLine()
					})
					if fb.Clicked() {
						a.hgToggleFavorite(hp.series)
					}
				}
			})
		})

		ui.Box(c).Height(1).Background(pal.hairline)

		// Drawer tabs: 选集 / 简介 / 评论 / 弹幕
		cmLabel := "评论"
		if hp.epComments != nil {
			switch {
			case hp.epComments.total > 0:
				cmLabel = fmt.Sprintf("评论 %s", count(int(hp.epComments.total)))
			case len(hp.epComments.items) > 0:
				cmLabel = fmt.Sprintf("评论 %d", len(hp.epComments.items))
			}
		}
		dmLabel := "弹幕"
		switch {
		case hp.dmTotal > 0:
			dmLabel = fmt.Sprintf("弹幕 %s", count(hp.dmTotal))
		case len(hp.danmaku) > 0:
			dmLabel = fmt.Sprintf("弹幕 %d", len(hp.danmaku))
		}
		ui.Row(c.Key("hg-drawer-tabs")).Height(40).PaddingX(14).Gap(16).AlignItems(ui.Center).Children(func() {
			tabs := []struct {
				idx   int
				key   string
				label string
			}{
				{idx: hgDrawerTabEpisodes, key: "episodes", label: "选集"},
				{idx: hgDrawerTabInfo, key: "info", label: "简介"},
				{idx: hgDrawerTabComments, key: "comments", label: cmLabel},
				{idx: hgDrawerTabDanmaku, key: "danmaku", label: dmLabel},
			}
			for _, tb := range tabs {
				on := hp.drawerTab == tb.idx
				b := ui.ButtonBase(c.Key("hg-dtab:" + tb.key)).Column().Gap(4).AlignItems(ui.Center).FocusRing(false).Label(tl(tb.label))
				b.Children(func() {
					col := pal.muted
					if on {
						col = pal.strong
					} else if b.Hovered() {
						col = pal.text
					}
					ui.Text(c, tl(tb.label)).FontSize(13.5).FontWeight(onOff(on, 700, 500)).TextColor(col).SingleLine()
					bar := ui.Box(c).Width(18).Height(2.5).Radius(2)
					if on {
						bar.Background(pal.accent)
					}
				})
				if b.Clicked() {
					hp.drawerTab = tb.idx
					switch tb.idx {
					case hgDrawerTabComments:
						a.hgEnsureActiveComments(hp)
					case hgDrawerTabDanmaku:
						if !hp.dmLoaded && !hp.dmLoading {
							if ep, ok := hp.currentEpisode(); ok {
								a.hgLoadDanmaku(hp, ep, 0, "")
							}
						}
					}
				}
			}
		})
		ui.Box(c).Height(1).Background(pal.hairline)

		switch hp.drawerTab {
		case hgDrawerTabInfo:
			hgInfoDrawerBody(c, hp.series)
			return
		case hgDrawerTabComments:
			a.hgCommentsDrawerBody(c, h, hp)
			return
		case hgDrawerTabDanmaku:
			a.hgDanmakuDrawerBody(c, hp)
			return
		}

		// Multi-season pills
		if len(hp.seasons) > 1 {
			ui.ScrollHorizontal(c.Key("hg-drawer-seasons")).Height(34+barGutter).Padding(6, 14, barGutter, 14).Gap(6).AlignItems(ui.Center).Children(func() {
				for i, sn := range hp.seasons {
					label := a.hgSeasonLabel(sn, i)
					on := sn.SeriesID == hp.series.ID
					if a.hgSeasonPill(c, fmt.Sprintf("pseason:%s:%d", sn.SeriesID, i), label, on, sn.IsUpcoming()) {
						a.hgPlayerSwitchSeason(sn, false)
					}
				}
			})
		}

		// Grouped episode tabs
		if len(hp.episodes) > hgEpisodeGroupSize {
			groups := (len(hp.episodes) + hgEpisodeGroupSize - 1) / hgEpisodeGroupSize
			if hp.epGroup < 0 || hp.epGroup >= groups {
				hp.epGroup = hp.epIdx / hgEpisodeGroupSize
			}
			ui.ScrollHorizontal(c.Key("hg-drawer-groups")).Height(34+barGutter).Padding(6, 14, barGutter, 14).Gap(6).AlignItems(ui.Center).Children(func() {
				for g := range groups {
					start := g * hgEpisodeGroupSize
					end := min(len(hp.episodes), start+hgEpisodeGroupSize)
					lo := hp.episodeNumber(start)
					hi := hp.episodeNumber(end - 1)
					label := fmt.Sprintf("%d-%d", lo, hi)
					if a.hgPill(c, fmt.Sprintf("pepg:%d", g), label, hp.epGroup == g) {
						hp.epGroup = g
					}
				}
			})
		}

		// Episode grid
		ui.Scroll(c.Key("hg-drawer-scroll")).Grow(1).Padding(10, hgDrawerPadX, 16, hgDrawerPadX).Children(func() {
			if len(hp.episodes) == 0 {
				switch {
				case hp.series.IsUpcoming():
					ui.Text(c, tl(hgEmptyEpisodesNotice(hp.series, len(hp.seasons) > 1))).FontSize(12.5).TextColor(pal.faint)
				case hp.listErr.Kind != hg.ErrKindNone:
					ui.Text(c, tl("剧集列表加载失败")).FontSize(12.5).TextColor(pal.faint)
				case hp.listLoading:
					ui.Text(c, tl("正在加载剧集列表…")).FontSize(12.5).TextColor(pal.faint)
				default:
					ui.Text(c, tl("暂无可播放剧集")).FontSize(12.5).TextColor(pal.faint)
				}
				return
			}
			groups := (len(hp.episodes) + hgEpisodeGroupSize - 1) / hgEpisodeGroupSize
			if hp.epGroup < 0 || hp.epGroup >= groups {
				hp.epGroup = 0
			}
			start := hp.epGroup * hgEpisodeGroupSize
			end := min(len(hp.episodes), start+hgEpisodeGroupSize)
			picking := hp.pickingEpisodes()
			grid := ui.Row(c.Key(fmt.Sprintf("hg-drawer-grid:%d", hp.epGroup))).Wrap().Gap(hgEpisodeGap)
			if w := grid.Bounds().W; w > 0 {
				hp.pickCols = max(1, int((w+hgEpisodeGap)/(hgEpisodeCellW+hgEpisodeGap)))
			}
			grid.Children(func() {
				for i := start; i < end; i++ {
					ep := hp.episodes[i]
					num := hp.episodeNumber(i)
					active := i == hp.epIdx
					watched := !active && hasHist && ((ep.ID != "" && histEntry.Positions[ep.ID] > 0) || (ep.ID != "" && histEntry.EpisodeID == ep.ID))
					epLabel := fmt.Sprintf("%d", num)
					eb := ui.ButtonBase(c.Key(fmt.Sprintf("dep:%s:%d", ep.ID, i))).Width(hgEpisodeCellW).Height(36).Radius(8).
						Center().FocusRing(false).Label(tl(fmt.Sprintf("第%d集", num)))
					if picking && i == hp.pick {
						eb.Shadow(0, 0, 0, 2.5, pal.strong).AccessSelected(true) // a ring around it, whatever its fill
						if hp.pickMoved {
							eb.ScrollIntoView()
							hp.pickMoved = false
						}
					}
					switch {
					case active:
						eb.Background(pal.accent)
					case watched:
						eb.Background(pal.accent.Alpha(0.12)).Border(1, pal.accent.Alpha(0.35))
					case eb.Hovered():
						eb.Background(pal.hover).Border(1, pal.cardHoverBd)
					default:
						eb.Background(pal.pillBg).Border(1, pal.hairline)
					}
					eb.Children(func() {
						tc := pal.text
						if active {
							tc = white
						} else if watched {
							tc = pal.accent
						}
						ui.Text(c, tl(epLabel)).FontSize(13).FontWeight(onOff(active || watched, 700, 500)).TextColor(tc).SingleLine()
					})
					if eb.Clicked() {
						a.hgPlayEpisode(i)
					}
				}
			})
		})
	})
	return overDrawer
}

func (a *app) hgDanmakuDrawerBody(c *ui.Context, hp *hgPlayer) {
	ep, hasEp := hp.currentEpisode()
	if hasEp && !hp.dmLoaded && !hp.dmLoading {
		a.hgLoadDanmaku(hp, ep, 0, "")
	}
	at := hp.currentPos()

	// Compact toolbar: count + screen danmaku quick switch.
	ui.Row(c.Key("hg-dm-toolbar")).Padding(10, 14, 8, 14).Gap(8).AlignItems(ui.Center).Children(func() {
		info := fmt.Sprintf("已加载 %d 条", len(hp.danmaku))
		if hp.dmTotal > len(hp.danmaku) {
			info = fmt.Sprintf("已加载 %d / %s 条", len(hp.danmaku), count(hp.dmTotal))
		}
		ui.Text(c, tl(info)).FontSize(11.5).TextColor(pal.faint).SingleLine().Grow(1)
		screenOn := !a.dmOff
		sb := ui.ButtonBase(c.Key("hg-dm-screen-toggle")).Height(24).PaddingX(8).Radius(12).
			Center().FocusRing(false).Label(tl(onOff(screenOn, "关闭屏幕弹幕", "开启屏幕弹幕")))
		if screenOn {
			sb.Background(pal.accent.Alpha(0.14)).Border(1, pal.accent.Alpha(0.4))
		} else {
			sb.Background(onOff(sb.Hovered(), pal.hover, pal.pillBg)).Border(1, pal.hairline)
		}
		sb.Children(func() {
			ui.Text(c, tl(onOff(screenOn, "屏幕弹幕 开", "屏幕弹幕 关"))).FontSize(11).FontWeight(600).
				TextColor(onOff(screenOn, pal.accent, pal.muted)).SingleLine()
		})
		if sb.Clicked() {
			a.dmOff = !a.dmOff
		}
	})

	if len(hp.danmaku) == 0 {
		ui.Column(c.Key("hg-dm-empty")).Grow(1).Center().Padding(20).Gap(8).Children(func() {
			msg := "本集暂无弹幕"
			if hp.dmLoading {
				msg = "正在加载弹幕…"
			}
			ui.Text(c, tl(msg)).FontSize(12.5).TextColor(pal.faint)
		})
		return
	}

	nItems := len(hp.danmaku)
	totalRows := nItems + 1
	hp.dmList.KeepOffset = true
	hp.dmList.Key = func(row int) any {
		if row == nItems {
			return "dm-foot"
		}
		d := hp.danmaku[row]
		if d.ID != "" {
			return d.ID
		}
		return fmt.Sprintf("%d:%d", row, d.At.Milliseconds())
	}

	ui.List(c.Key("hg-dm-list"), &hp.dmList, totalRows, func(row int) {
		if row == nItems {
			ui.Row(c.Key("hg-dm-foot")).Padding(10, 14, 18, 14).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				switch {
				case hp.dmLoading:
					ui.Text(c, tl("正在加载更多弹幕…")).FontSize(12).TextColor(pal.faint)
				case hp.dmHasMore && hasEp:
					if ui.Button(c.Key("hg-dm-more"), tl("加载更多弹幕")).Clicked() {
						a.hgLoadDanmaku(hp, ep, at.Milliseconds(), hp.dmCursor)
					}
				default:
					ui.Text(c, tl("点击任意弹幕可跳转到对应时间")).FontSize(11.5).TextColor(pal.faint)
				}
			})
			return
		}

		d := hp.danmaku[row]
		near := at > 0 && d.At >= at-2*time.Second && d.At <= at+3*time.Second
		itemBtn := ui.ButtonBase(c.Key(fmt.Sprintf("dmrow:%d", row))).Row().Padding(7, 14).Gap(10).
			AlignItems(ui.Start).FocusRing(false).Label(fmt.Sprintf("%s %s", clock(d.At), d.Text))
		switch {
		case itemBtn.Hovered():
			itemBtn.Background(pal.hover)
		case near:
			itemBtn.Background(pal.accent.Alpha(0.08))
		}
		itemBtn.Children(func() {
			ui.Box(c).MinWidth(42).Padding(2, 6).Radius(5).Center().
				Background(onOff(near, pal.accent.Alpha(0.18), pal.pillBg)).Children(func() {
				ui.Text(c, tl(clock(d.At))).FontSize(11).FontWeight(600).
					TextColor(onOff(near, pal.accent, pal.muted)).SingleLine()
			})
			spans, pics := a.emojiSpans(d.Text, 12.5, 0)
			if len(pics) == 0 {
				ui.Text(c, tl(d.Text)).FontSize(12.5).TextColor(onOff(near, pal.strong, pal.text)).
					MaxLines(3).Grow(1).Shrink(1).MinWidth(0)
			} else {
				ui.RichText(c, spans...).FontSize(12.5).TextColor(onOff(near, pal.strong, pal.text)).
					Label(tl(d.Text)).MaxLines(3).Grow(1).Shrink(1).MinWidth(0).DrawObjects(pics.draw)
			}
			if d.Likes > 0 {
				ui.Row(c).Gap(3).AlignItems(ui.Center).Margin(2, 0, 0, 0).Children(func() {
					ui.Icon(c, iconHeart).Size(11, 11).TextColor(pal.faint)
					ui.Text(c, tl(count(int(d.Likes)))).FontSize(11).TextColor(pal.faint).SingleLine()
				})
			}
		})
		if itemBtn.Clicked() {
			a.hgSeek(hp, d.At)
		}
	}).Grow(1)
}
