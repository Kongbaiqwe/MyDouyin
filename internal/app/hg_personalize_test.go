package app

import (
	"context"
	"slices"
	"testing"

	"douyin/internal/hg"
)

func TestHGLearnedGenresUseFeedLearning(t *testing.T) {
	signals := hgFeedSignalSnapshot{
		prefs:   hg.FeedPreferences{Liked: []string{"穿越"}},
		weights: map[string]int{"favorite": 3, "watched": 1, "unknown": 1},
		metadata: map[string]hg.Series{
			"favorite": {Category: "悬疑", Tags: []string{"悬疑", "都市"}},
			"watched":  {Category: "悬疑", Tags: []string{"甜宠"}},
		},
		skips: []hg.FeedSkip{{Labels: []string{"悬疑", "甜宠", "古装"}}},
	}
	want := []hg.LearnedGenre{
		{Name: "悬疑", Weight: 1, Count: 2},
		{Name: "都市", Weight: 1, Count: 1},
		{Name: "甜宠", Weight: 0, Count: 1},
	}
	if got := signals.learnedGenres(); !slices.Equal(got, want) {
		t.Fatalf("learned genres = %+v, want %+v", got, want)
	}
}

func TestHGRecommendOffDisablesPersonalization(t *testing.T) {
	signals := hgFeedSignalSnapshot{
		prefs:   hg.FeedPreferences{RecommendOff: true, Strength: "strong", Bias: "popular", Liked: []string{"悬疑"}, BlockedSeries: []string{"blocked"}},
		popular: map[string]int{"favorite": 1},
	}
	items := []hg.Series{{ID: "first"}, {ID: "favorite", Category: "悬疑"}}
	reasons := map[string]string{"favorite": "previous reason"}
	signals.enrich(context.Background(), nil, items)
	signals.rank(items, 0, reasons)
	if items[0].ID != "first" || len(reasons) != 0 || !signals.blocked(hg.Series{ID: "blocked"}) {
		t.Fatalf("items = %+v, reasons = %v", items, reasons)
	}
}
