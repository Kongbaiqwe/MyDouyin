package app

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"douyin/internal/hg"
)

func hgValidRankSeriesID(id string) bool {
	n, err := strconv.ParseUint(id, 10, 64)
	return err == nil && n != 0
}

func hgRankSeries(it hg.RankItem) hg.Series {
	return hg.Series{ID: it.SeriesID, Title: it.Title, CoverURL: it.CoverURL,
		Abstract: it.Intro, Score: it.Score, EpisodeCount: it.EpisodeCount}
}

func (a *app) hgPlayRankSeries(it hg.RankItem) {
	h := a.hg
	if h == nil || h.svc == nil || !hgValidRankSeriesID(it.SeriesID) || h.rankPlayID == it.SeriesID {
		return
	}
	h.rankPlayID = it.SeriesID
	h.rankPlayGen++
	gen, boardGen, svc := h.rankPlayGen, h.rankGen, h.svc
	s := hgRankSeries(it)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
		defer cancel()
		episodes, err := svc.ListEpisodes(ctx, s.ID)
		episodes = slices.DeleteFunc(episodes, func(ep hg.Episode) bool { return strings.TrimSpace(ep.ID) == "" })
		a.post(func() {
			if a.hg != h || h.rankPlayGen != gen {
				return
			}
			h.rankPlayID = ""
			if a.mode != modeHongguo || h.root != hgRootRank || h.top() != nil || h.rankGen != boardGen {
				return
			}
			if err != nil {
				a.toast = hg.ClassifyError(err).Message
				return
			}
			if len(episodes) == 0 {
				a.toast = "这部剧暂无可播放的剧集"
				return
			}
			progress, _ := hgMergedProgress(h, s.ID)
			a.hgOpenPlayer(s, episodes, hgResumeEpisodeIndex(episodes, progress))
		})
	}()
}

const hgNewPickDayLimit = 4

// Query one page per recent calendar date. These are curated candidates, not a
// replacement for the calendar's complete (and independently paginated) list.
func (a *app) hgLoadNewPicks() {
	h := a.hg
	if h == nil || h.svc == nil {
		return
	}
	l := h.newPicks
	l.reset()
	l.loading = true
	gen, svc := l.gen, h.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), hgRequestTimeout)
		defer cancel()
		picks, err := hgCollectNewPicks(ctx, svc, time.Now())
		a.post(func() {
			if a.hg != h || l.gen != gen {
				return
			}
			l.loading = false
			l.loaded = true
			l.appendUnique(picks)
			if err != nil {
				l.err = hg.ClassifyError(err)
			}
		})
	}()
}

func hgCollectNewPicks(ctx context.Context, svc hg.Service, now time.Time) ([]hg.Series, error) {
	page, err := svc.NewReleases(ctx, "", "")
	if err != nil {
		return nil, err
	}
	// The SDK expects YYYYMMDD. Use the China-local day only to bound
	// candidates, not to claim a show's actual release date.
	const dateKey = "20060102"
	china := time.FixedZone("UTC+8", 8*60*60)
	today := now.In(china)
	latest, earliest := today.Format(dateKey), today.AddDate(0, 0, -6).Format(dateKey)
	var dates []string
	var defaultDate string
	for _, d := range page.Days {
		if d.Selected {
			defaultDate = d.Date
		}
		if _, err := time.Parse(dateKey, d.Date); err == nil && earliest <= d.Date && d.Date <= latest {
			dates = append(dates, d.Date)
		}
	}
	slices.Sort(dates)
	dates = slices.Compact(dates)
	slices.Reverse(dates)
	l := newHGSeriesList()
	add := func(items []hg.Series) {
		for _, s := range items {
			if s.ID != "" && (s.ReleaseStatus == hg.ReleaseReleased || s.ReleaseStatus == hg.ReleaseOngoing || s.ReleaseStatus == hg.ReleaseFinished) {
				l.appendUnique([]hg.Series{s})
			}
		}
	}
	if len(page.Days) == 0 {
		add(page.Items)
	}
	for _, date := range dates[:min(len(dates), hgNewPickDayLimit)] {
		if date == defaultDate {
			add(page.Items)
			continue
		}
		day, err := svc.NewReleases(ctx, date, "")
		if err != nil {
			return l.items, err
		}
		add(day.Items)
	}
	return l.items, nil
}

func (a *app) hgEnsureNewLoaded() {
	h := a.hg
	l := h.newPicks
	if h.newCalendar {
		l = h.newResult
	}
	if !l.loaded && !l.loading && l.err.Kind == hg.ErrKindNone {
		a.hgRefreshNew()
	}
}

func (a *app) hgRefreshNew() {
	if a.hg.newCalendar {
		a.hgLoadNewReleases(true)
	} else {
		a.hgLoadNewPicks()
	}
}
