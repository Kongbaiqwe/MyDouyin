package hub

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// maxWatched and maxSearches bound current sources, newest first. Records
// for unavailable sources are kept on disk but never surfaced.
const (
	maxWatched  = 2000
	maxSearches = 60
)

// Query is one search typed into the app, and the mode it was typed in.
type Query struct {
	Text   string    `json:"q"`
	Source Source    `json:"src,omitempty"`
	At     time.Time `json:"at"`
}

// Log is the watch timeline and recent searches kept on this machine, one
// file for both. Writes coalesce on a timer so the UI thread never waits on
// the disk; Flush on the way out.
type Log struct {
	path     string
	mu       sync.Mutex
	saveMu   sync.Mutex
	watched  map[string]Item
	searches []Query
	// cleared is when each source's history was last cleared: what its
	// site still lists from before then stays hidden.
	cleared map[Source]time.Time
	// hidden is when individual items were deleted: a site copy from
	// before then stays hidden until watched again.
	hidden map[string]time.Time
	// forgottenAt remembers the in-memory (episode, progress) of an item
	// when it was forgotten so a passive checkpoint at the same position
	// (e.g. a paused player) does not clear its tombstone until playback
	// actually moves on.
	forgottenAt map[string]forgottenPos
	session     uint64
	dirty       bool
	timer       *time.Timer
	now         func() time.Time
	writeFn     func(path string, data []byte) error
}

type forgottenPos struct {
	episode  int
	progress time.Duration
	session  uint64
}

func (l *Log) NewWatchSession() uint64 {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.session++
	return l.session
}

type logFile struct {
	Version  int                  `json:"version"`
	Watched  []Item               `json:"watched"`
	Searches []Query              `json:"searches,omitempty"`
	Cleared  map[Source]time.Time `json:"cleared,omitempty"`
	Hidden   map[string]time.Time `json:"hidden,omitempty"`
}

// OpenLog reads path, or starts an empty log when it is missing. An empty
// path keeps the log in memory only, as tests and a settings-less run do.
func OpenLog(path string) (*Log, error) {
	l := &Log{
		path:        path,
		watched:     map[string]Item{},
		cleared:     map[Source]time.Time{},
		hidden:      map[string]time.Time{},
		forgottenAt: map[string]forgottenPos{},
		now:         time.Now,
		writeFn:     writeAtomic,
	}
	if path == "" {
		return l, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	var f logFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	for _, it := range f.Watched {
		if it.ID == "" {
			continue
		}
		l.watched[it.Key()] = it
	}
	l.searches = f.Searches
	sort.SliceStable(l.searches, func(i, j int) bool { return l.searches[i].At.After(l.searches[j].At) })
	for src, t := range f.Cleared {
		l.cleared[src] = t
	}
	for k, t := range f.Hidden {
		if k != "" && !t.IsZero() {
			l.hidden[k] = t
		}
	}
	return l, nil
}

// Record puts it on the timeline, timestamped now unless it carries its own.
// A key recorded again takes this play's episode, keeps the further progress
// within one episode, and any metadata the earlier record had and this lacks.
func (l *Log) Record(it Item) {
	if l == nil || it.ID == "" || !it.Source.Supported() {
		return
	}
	at := it.WatchedAt
	if at.IsZero() {
		at = l.now()
	}
	it.WatchedAt = at
	l.mu.Lock()
	defer l.mu.Unlock()
	key := it.Key()
	if _, hidden := l.hidden[key]; hidden {
		if it.WatchSession != 0 {
			if fp, ok := l.forgottenAt[key]; ok && it.WatchSession <= fp.session {
				return
			}
		} else if fp, ok := l.forgottenAt[key]; ok && it.Episode == fp.episode && (it.Progress-fp.progress).Abs() < time.Second {
			return
		}
	}
	old, exists := l.watched[key]
	if exists {
		it = mergeRecord(old, it)
		if _, hidden := l.hidden[key]; !hidden && it == old {
			return
		}
	}
	l.watched[key] = it
	delete(l.hidden, key)
	delete(l.forgottenAt, key)
	if !exists {
		l.pruneLocked()
	}
	l.scheduleLocked()
}

// Get returns the current record for a source and ID.
func (l *Log) Get(source Source, id string) (Item, bool) {
	if l == nil {
		return Item{}, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	it, ok := l.watched[Item{Source: source, ID: id}.Key()]
	return it, ok
}

// Recent is the supported sources' timeline, newest first, up to limit (all when 0).
func (l *Log) Recent(limit int) []Item {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	out := l.supportedWatchedLocked()
	l.mu.Unlock()
	sortNewest(out)
	return clip(out, limit)
}

// RecordSearch remembers a search typed in source. Repeating one moves it to
// the front instead of listing it twice.
func (l *Log) RecordSearch(q string, source Source) {
	q = strings.TrimSpace(q)
	if l == nil || q == "" || !source.Supported() {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.searches = append(l.searches, Query{})
	copy(l.searches[1:], l.searches)
	l.searches[0] = Query{Text: q, Source: source, At: l.now()}
	count := 1
	kept := l.searches[:1]
	for _, old := range l.searches[1:] {
		if old.Source.Supported() {
			if count >= maxSearches || strings.EqualFold(old.Text, q) {
				continue
			}
			count++
		}
		kept = append(kept, old)
	}
	l.searches = kept
	sort.SliceStable(l.searches, func(i, j int) bool { return l.searches[i].At.After(l.searches[j].At) })
	l.scheduleLocked()
}

// Clear empties src's watch history, or every source's when src is "": its
// records here go, and Visible hides what its site lists from before now.
// The sites' own histories are not touched.
func (l *Log) Clear(src Source) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for _, s := range allSources {
		if src == "" || s == src {
			l.cleared[s] = now
		}
	}
	for k, it := range l.watched {
		if src == "" || it.Source == src {
			delete(l.watched, k)
		}
	}
	for k := range l.hidden {
		if src == "" || strings.HasPrefix(k, string(src)+":") {
			delete(l.hidden, k)
		}
	}
	for k := range l.forgottenAt {
		if src == "" || strings.HasPrefix(k, string(src)+":") {
			delete(l.forgottenAt, k)
		}
	}
	l.scheduleLocked()
}

// Forget removes one item from the local timeline and records a tombstone so
// copies from a site's own history watched at or before now stay hidden until
// the item is watched again.
func (l *Log) Forget(src Source, id string) bool {
	if l == nil || id == "" {
		return false
	}
	key := Item{Source: src, ID: id}.Key()
	l.mu.Lock()
	defer l.mu.Unlock()
	if old, ok := l.watched[key]; ok {
		l.forgottenAt[key] = forgottenPos{episode: old.Episode, progress: old.Progress, session: l.session}
	} else {
		l.forgottenAt[key] = forgottenPos{session: l.session}
	}
	delete(l.watched, key)
	l.hidden[key] = l.now()
	l.scheduleLocked()
	return true
}

// Visible drops from items what was watched before its source was cleared or
// the item was forgotten, as well as undated copies which may be as old.
func (l *Log) Visible(items []Item) []Item {
	if l == nil {
		return items
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	out := items[:0:0]
	for _, it := range items {
		if t, ok := l.cleared[it.Source]; ok && !it.WatchedAt.After(t) {
			continue
		}
		if t, ok := l.hidden[it.Key()]; ok && !it.WatchedAt.After(t) {
			continue
		}
		out = append(out, it)
	}
	return out
}

// ForgetSearch drops q from the visible recent searches; ForgetSearch("")
// clears all visible searches.
func (l *Log) ForgetSearch(q string) {
	if l == nil {
		return
	}
	q = strings.TrimSpace(q)
	l.mu.Lock()
	defer l.mu.Unlock()
	kept := l.searches[:0]
	for _, s := range l.searches {
		if !s.Source.Supported() || (q != "" && !strings.EqualFold(s.Text, q)) {
			kept = append(kept, s)
		}
	}
	l.searches = kept
	sort.SliceStable(l.searches, func(i, j int) bool { return l.searches[i].At.After(l.searches[j].At) })
	l.scheduleLocked()
}

// Searches is the supported sources' recent searches, newest first.
func (l *Log) Searches(limit int) []Query {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	var out []Query
	for _, s := range l.searches {
		if s.Source.Supported() {
			out = append(out, s)
			if limit > 0 && len(out) == limit {
				break
			}
		}
	}
	l.mu.Unlock()
	return out
}

// Flush writes anything still owed to disk.
func (l *Log) Flush() error {
	if l == nil || l.path == "" {
		return nil
	}
	l.mu.Lock()
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
	l.mu.Unlock()
	return l.write()
}

func (l *Log) scheduleLocked() {
	l.dirty = true
	if l.path == "" || l.timer != nil {
		return
	}
	l.timer = time.AfterFunc(1500*time.Millisecond, func() {
		l.mu.Lock()
		l.timer = nil
		l.mu.Unlock()
		_ = l.write()
	})
}

func (l *Log) write() error {
	l.saveMu.Lock()
	defer l.saveMu.Unlock()

	l.mu.Lock()
	if !l.dirty {
		l.mu.Unlock()
		return nil
	}
	items := make([]Item, 0, len(l.watched))
	for _, it := range l.watched {
		items = append(items, it)
	}
	sortNewest(items)
	searches := append([]Query(nil), l.searches...)
	cleared := make(map[Source]time.Time, len(l.cleared))
	for src, t := range l.cleared {
		cleared[src] = t
	}
	hidden := make(map[string]time.Time, len(l.hidden))
	for k, t := range l.hidden {
		hidden[k] = t
	}
	l.dirty = false
	path, writeFn := l.path, l.writeFn
	l.mu.Unlock()

	data, err := json.Marshal(logFile{Version: 1, Watched: items, Searches: searches, Cleared: cleared, Hidden: hidden})
	if err != nil {
		return err
	}
	if werr := writeFn(path, data); werr != nil {
		l.mu.Lock()
		l.dirty = true // still owed
		l.mu.Unlock()
		return werr
	}
	return nil
}

func (l *Log) supportedWatchedLocked() []Item {
	items := make([]Item, 0, len(l.watched))
	for _, it := range l.watched {
		if it.Source.Supported() {
			items = append(items, it)
		}
	}
	return items
}

func (l *Log) pruneLocked() {
	if len(l.watched) <= maxWatched {
		return
	}
	items := l.supportedWatchedLocked()
	if len(items) <= maxWatched {
		return
	}
	sortNewest(items)
	for _, drop := range items[maxWatched:] {
		delete(l.watched, drop.Key())
	}
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".hub-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
