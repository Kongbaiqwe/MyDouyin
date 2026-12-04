package app

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"douyin/internal/hg"
)

const hgFeedMetadataLimit = 40

type hgFeedSignalSnapshot struct {
	prefs    hg.FeedPreferences
	weights  map[string]int
	metadata map[string]hg.Series
	ids      []string
	skips    []hg.FeedSkip
	popular  map[string]int
	newPicks map[string]bool
}

func (a *app) hgReadFeedPreferences() hg.FeedPreferences {
	prefs, err := hg.ReadFeedPreferences(a.hgDir())
	if err != nil {
		return hg.DefaultFeedPreferences()
	}
	return prefs
}

func (a *app) hgFeedSignals() hgFeedSignalSnapshot {
	h := a.hg
	learning, _ := hg.ReadFeedLearning(a.hgDir())
	s := hgFeedSignalSnapshot{prefs: a.hgReadFeedPreferences(), weights: map[string]int{}, metadata: map[string]hg.Series{},
		skips: learning.Skips, popular: map[string]int{}, newPicks: map[string]bool{}}
	if h == nil {
		return s
	}
	for id, entry := range h.detailCache {
		if time.Since(entry.savedAt) < hgDetailCacheTTL {
			s.metadata[id] = entry.series
		}
	}
	if h.auth.signedIn {
		for _, entry := range h.auth.favs {
			if len(hgFeedLabels(entry.Series)) > 0 {
				s.metadata[entry.Series.ID] = entry.Series
			}
		}
		for _, entry := range h.auth.hist {
			if len(hgFeedLabels(entry.Series)) > 0 && len(hgFeedLabels(s.metadata[entry.Series.ID])) == 0 {
				s.metadata[entry.Series.ID] = entry.Series
			}
		}
	}
	for _, group := range []struct {
		entries []hgTrackEntry
		weight  int
	}{
		{hgMergedFavorites(h), 3}, {hgMergedHistory(h), 1},
	} {
		for _, e := range group.entries {
			if e.SeriesID == "" || !e.UpdatedAt.After(learning.ClearedAt) {
				continue
			}
			if series := e.series(); len(hgFeedLabels(series)) > 0 && len(hgFeedLabels(s.metadata[e.SeriesID])) == 0 {
				s.metadata[e.SeriesID] = series
			}
			if s.weights[e.SeriesID] != 0 {
				continue
			}
			s.weights[e.SeriesID] = group.weight
			if len(s.ids) < hgFeedMetadataLimit {
				s.ids = append(s.ids, e.SeriesID)
			}
		}
	}
	for _, skip := range s.skips {
		if s.weights[skip.SeriesID] != 0 && len(skip.Labels) > 0 && len(hgFeedLabels(s.metadata[skip.SeriesID])) == 0 {
			s.metadata[skip.SeriesID] = hg.Series{ID: skip.SeriesID, Category: skip.Category, Tags: skip.Tags}
			if len(hgFeedLabels(s.metadata[skip.SeriesID])) == 0 {
				s.metadata[skip.SeriesID] = hg.Series{ID: skip.SeriesID, Tags: skip.Labels}
			}
		}
	}
	for _, board := range h.activeRankBoards() {
		if board.ID == h.rankBoard && (board.Name == "热播榜" || board.Name == "热门榜") {
			for i, item := range h.rankItems {
				if item.SeriesID != "" {
					s.popular[item.SeriesID] = i + 1
				}
			}
			break
		}
	}
	if h.newResult != nil {
		for _, series := range h.newResult.items {
			if !series.IsUpcoming() && (series.PublishAt.IsZero() || !series.PublishAt.After(time.Now())) {
				s.newPicks[series.ID] = true
			}
		}
	}
	return s
}

func hgFeedPersonalizationOff(prefs hg.FeedPreferences) bool {
	return prefs.RecommendOff || prefs.Strength == "off"
}

func (s hgFeedSignalSnapshot) learnedGenreWeights(counts map[string]int) map[string]int {
	weights := map[string]int{}
	for id, weight := range s.weights {
		for _, label := range hgFeedLabels(s.metadata[id]) {
			weights[label] += weight
			if counts != nil {
				counts[label]++
			}
		}
	}
	for _, skip := range s.skips {
		for _, label := range skip.Labels {
			weights[label]--
		}
	}
	return weights
}

func (s hgFeedSignalSnapshot) learnedGenres() []hg.LearnedGenre {
	counts := map[string]int{}
	weights := s.learnedGenreWeights(counts)
	var peak int
	for label := range counts {
		peak = max(peak, weights[label])
	}
	var genres []hg.LearnedGenre
	for label, count := range counts {
		genre := hg.LearnedGenre{Name: label, Count: count}
		if peak > 0 {
			genre.Weight = float64(max(0, weights[label])) / float64(peak)
		}
		genres = append(genres, genre)
	}
	slices.SortFunc(genres, func(left, right hg.LearnedGenre) int {
		if order := cmp.Compare(right.Weight, left.Weight); order != 0 {
			return order
		}
		return cmp.Compare(left.Name, right.Name)
	})
	return genres
}

func (a *app) hgUILearnedGenres() []hg.LearnedGenre {
	genres := a.hgFeedSignals().learnedGenres()
	return genres[:min(len(genres), 12)]
}

func (a *app) hgUILearningSummary() string {
	count := len(a.hgFeedSignals().weights)
	if count == 0 {
		return ""
	}
	return fmt.Sprintf("来自 %d 部看过 / 收藏的剧，收藏权重更高", count)
}

func (a *app) hgUIKnownGenres() []string {
	signals := a.hgFeedSignals()
	var labels []string
	for _, genre := range signals.learnedGenres() {
		labels = append(labels, genre.Name)
	}
	labels = append(labels, signals.prefs.Liked...)
	labels = append(labels, signals.prefs.Disliked...)
	labels = append(labels, "都市", "甜宠", "逆袭", "悬疑", "古装", "重生", "穿越", "家庭")
	return hgFeedLabels(hg.Series{Tags: labels})
}

func hgFeedLabels(series hg.Series) []string {
	return hgAppendFeedLabels(make([]string, 0, len(series.Tags)+1), series)
}

func hgAppendFeedLabels(labels []string, series hg.Series) []string {
	if category := strings.ToLower(strings.TrimSpace(series.Category)); category != "" {
		labels = append(labels, category)
	}
	for _, label := range series.Tags {
		label = strings.ToLower(strings.TrimSpace(label))
		if label != "" && !slices.Contains(labels, label) {
			labels = append(labels, label)
		}
	}
	return labels
}

func (s hgFeedSignalSnapshot) blocked(series hg.Series) bool {
	if slices.Contains(s.prefs.BlockedSeries, series.ID) {
		return true
	}
	return len(s.prefs.Disliked) > 0 && s.hasDislikedLabel(hgFeedLabels(series))
}

func (s hgFeedSignalSnapshot) hasDislikedLabel(labels []string) bool {
	for _, label := range s.prefs.Disliked {
		if slices.Contains(labels, strings.ToLower(strings.TrimSpace(label))) {
			return true
		}
	}
	return false
}

func hgHasNormalizedDislikedLabel(labels, disliked []string) bool {
	for _, label := range disliked {
		if slices.Contains(labels, label) {
			return true
		}
	}
	return false
}

func (s hgFeedSignalSnapshot) enrich(ctx context.Context, svc hg.Service, candidates []hg.Series) {
	if len(candidates) == 0 || (hgFeedPersonalizationOff(s.prefs) && len(s.prefs.Disliked) == 0) {
		return
	}
	ids := make([]string, 0, hgFeedMetadataLimit)
	for _, candidate := range candidates {
		if len(ids) >= hgFeedMetadataLimit/2 {
			break
		}
		if candidate.ID != "" && len(s.metadata[candidate.ID].Tags) == 0 && !slices.Contains(ids, candidate.ID) {
			ids = append(ids, candidate.ID)
		}
	}
	for _, id := range s.ids {
		if len(ids) >= hgFeedMetadataLimit {
			break
		}
		if len(hgFeedLabels(s.metadata[id])) == 0 && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) > 0 {
		ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		defer cancel()
		if entries, err := svc.GetSeriesBatch(ctx, ids); err == nil {
			for _, series := range entries {
				previous := s.metadata[series.ID]
				series.Category = hgFirstNonEmpty(series.Category, previous.Category)
				if len(series.Tags) == 0 {
					series.Tags = previous.Tags
				}
				s.metadata[series.ID] = series
			}
		}
	}
	for i, candidate := range candidates {
		if meta, ok := s.metadata[candidate.ID]; ok {
			candidates[i].Category = hgFirstNonEmpty(candidate.Category, meta.Category)
			candidates[i].Tags = append(slices.Clone(candidate.Tags), meta.Tags...)
		}
	}
}

func (s hgFeedSignalSnapshot) rank(items []hg.Series, offset int, reasons map[string]string) {
	for _, item := range items {
		delete(reasons, item.ID)
	}
	if hgFeedPersonalizationOff(s.prefs) {
		return
	}
	weights := s.learnedGenreWeights(nil)
	for _, label := range s.prefs.Liked {
		weights[strings.ToLower(strings.TrimSpace(label))] += 20
	}
	switch s.prefs.Bias {
	case "new":
		now := time.Now()
		date := func(series hg.Series) time.Time {
			if series.PublishAt.After(now) {
				return time.Time{}
			}
			return series.PublishAt
		}
		slices.SortStableFunc(items, func(left, right hg.Series) int {
			if order := date(right).Compare(date(left)); order != 0 {
				return order
			}
			if s.newPicks[left.ID] == s.newPicks[right.ID] {
				return 0
			}
			if s.newPicks[left.ID] {
				return -1
			}
			return 1
		})
	case "popular":
		position := func(series hg.Series) int {
			if rank := s.popular[series.ID]; rank > 0 {
				return rank
			}
			return len(s.popular) + len(items) + 1
		}
		slices.SortStableFunc(items, func(left, right hg.Series) int { return position(left) - position(right) })
	}
	scores := map[string]int{}
	var dislikedBuffer [8]string
	disliked := dislikedBuffer[:0]
	for _, label := range s.prefs.Disliked {
		disliked = append(disliked, strings.ToLower(strings.TrimSpace(label)))
	}
	var labelBuffer [8]string
	labels := labelBuffer[:0]
	for _, item := range items {
		if slices.Contains(s.prefs.BlockedSeries, item.ID) || item.IsUpcoming() {
			continue
		}
		labels = hgAppendFeedLabels(labels[:0], item)
		if hgHasNormalizedDislikedLabel(labels, disliked) {
			continue
		}
		bestScore := scores[item.ID]
		var bestLabel string
		for _, label := range labels {
			if weight := weights[label]; weight > bestScore {
				bestScore, bestLabel = weight, label
			}
		}
		if bestLabel != "" {
			scores[item.ID] = bestScore
			reasons[item.ID] = "你喜欢的 " + bestLabel
		}
	}
	interval := 5
	switch s.prefs.Strength {
	case "medium":
		interval = 3
	case "strong":
		interval = 2
	}
	var scoreBuffer [32]int
	orderedScores := scoreBuffer[:0]
	for _, item := range items {
		orderedScores = append(orderedScores, scores[item.ID])
	}
	for i := range items {
		if (offset+i+1)%interval != 0 {
			continue
		}
		best := i
		bestScore := orderedScores[i]
		for j := i + 1; j < len(items); j++ {
			if score := orderedScores[j]; score > bestScore {
				best, bestScore = j, score
			}
		}
		pick := items[best]
		copy(items[i+1:best+1], items[i:best])
		items[i] = pick
		copy(orderedScores[i+1:best+1], orderedScores[i:best])
		orderedScores[i] = bestScore
	}
}

func (a *app) hgNoteFeedSkip(series hg.Series) {
	if hgFeedPersonalizationOff(a.hgReadFeedPreferences()) {
		return
	}
	dir := a.hgDir()
	learning, err := hg.ReadFeedLearning(dir)
	if err != nil {
		return
	}
	labels := hgFeedLabels(series)
	if len(labels) == 0 {
		if known, ok := a.hgFeedSignals().metadata[series.ID]; ok {
			series = known
			labels = hgFeedLabels(series)
		}
	}
	learning.Skips = slices.DeleteFunc(learning.Skips, func(skip hg.FeedSkip) bool { return skip.SeriesID == series.ID })
	learning.Skips = append(learning.Skips, hg.FeedSkip{SeriesID: series.ID, Category: series.Category, Tags: series.Tags, Labels: labels})
	if len(learning.Skips) > 200 {
		learning.Skips = learning.Skips[len(learning.Skips)-200:]
	}
	_ = hg.WriteFeedLearning(dir, learning)
}
