package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"douyin/internal/hg"
)

type hgFeedSnapshot struct {
	SavedAt              time.Time
	Channel, Cursor      string
	Items                []hg.Series
	Current              hg.Series
	Index, Shown, Offset int
	HasMore              bool
	Seen, Cursors        map[string]bool
	Reasons              map[string]string
}

func (a *app) hgLoadFeedSnapshot(channel string) hgFeedSnapshot {
	dir := a.hgCacheDir()
	if dir == "" {
		return hgFeedSnapshot{}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "hg-feed-position.json"))
	if err != nil {
		return hgFeedSnapshot{}
	}
	var saved hgFeedSnapshot
	if json.Unmarshal(raw, &saved) != nil || saved.SavedAt.IsZero() || time.Since(saved.SavedAt) > fastCacheTTL ||
		saved.Channel == "" || (channel != "" && saved.Channel != channel) ||
		saved.Index < 0 || saved.Index > saved.Shown || saved.Shown >= len(saved.Items) || saved.Offset < 0 ||
		saved.Current.ID == "" || saved.Seen == nil || saved.Cursors == nil || saved.Reasons == nil {
		return hgFeedSnapshot{}
	}
	return saved
}

func (a *app) hgSaveFeedSnapshot(f *hgFeedState) {
	if f == nil || f.index < 0 || a.hgActiveFeed() != f || a.hg.player.series.ID == "" {
		return
	}
	hgCacheWriteMu.RLock()
	defer hgCacheWriteMu.RUnlock()
	if dir := a.hgCacheDir(); dir != "" {
		writeJSONAtomic(filepath.Join(dir, "hg-feed-position.json"), hgFeedSnapshot{
			SavedAt: time.Now(), Channel: f.channel, Cursor: f.cursor, Items: f.items, Current: a.hg.player.series,
			Index: f.index, Shown: f.shown, Offset: f.offset, HasMore: f.hasMore,
			Seen: f.seen, Cursors: f.cursors, Reasons: f.reasons,
		})
	}
}
