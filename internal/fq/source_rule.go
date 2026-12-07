// Copyright 2026 MyDouyin Authors
// SPDX-License-Identifier: Apache-2.0

package fq

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const (
	sourcesFileName      = "fanqie-sources.json"
	sourcesSchemaVersion = 1
	maxRegexPatternLen   = 2048
	maxSourceHeaders     = 16
	maxSourceMatches     = 10000
	maxSourcesImportSize = 4 << 20
	maxSourcesCount      = 500
)

// RuleMode values for declarative custom book sources (no JS evaluation).
const (
	RuleModeJSON  = "json"
	RuleModeRegex = "regex"
)

// BookSource defines a declarative, JS-free custom book source rule.
type BookSource struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	BaseURL    string            `json:"base_url"`
	Enabled    bool              `json:"enabled"`
	AllowLocal bool              `json:"allow_local,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`

	SearchURL  string     `json:"search_url,omitempty"`
	SearchMode string     `json:"search_mode,omitempty"` // "json" | "regex"
	Search     SearchRule `json:"search,omitempty"`

	Detail    *DetailRule    `json:"detail,omitempty"`
	Directory *DirectoryRule `json:"directory,omitempty"`
	Chapter   *ChapterRule   `json:"chapter,omitempty"`
}

// SearchRule selects search result items using JSON dot-paths or RE2 regexes (group 1).
type SearchRule struct {
	List     string `json:"list,omitempty"`
	BookID   string `json:"book_id,omitempty"`
	Title    string `json:"title,omitempty"`
	Author   string `json:"author,omitempty"`
	Abstract string `json:"abstract,omitempty"`
	Category string `json:"category,omitempty"`
	CoverURL string `json:"cover_url,omitempty"`
	PageURL  string `json:"page_url,omitempty"`
	Score    string `json:"score,omitempty"`
	HasMore  string `json:"has_more,omitempty"`
}

// DetailRule fetches and extracts book detail metadata.
// URL supports {book_id}.
type DetailRule struct {
	URL              string `json:"url"`
	Mode             string `json:"mode"` // "json" | "regex"
	Title            string `json:"title,omitempty"`
	Author           string `json:"author,omitempty"`
	Abstract         string `json:"abstract,omitempty"`
	Category         string `json:"category,omitempty"`
	CoverURL         string `json:"cover_url,omitempty"`
	Status           string `json:"status,omitempty"`
	WordCount        string `json:"word_count,omitempty"`
	LastChapterTitle string `json:"last_chapter_title,omitempty"`
}

// DirectoryRule fetches and extracts chapter entries.
// URL supports {book_id}.
type DirectoryRule struct {
	URL        string `json:"url"`
	Mode       string `json:"mode"` // "json" | "regex"
	List       string `json:"list,omitempty"`
	ItemID     string `json:"item_id,omitempty"`
	Title      string `json:"title,omitempty"`
	VolumeName string `json:"volume_name,omitempty"`
	ChapterURL string `json:"chapter_url,omitempty"`
}

// ChapterRule fetches and extracts chapter body text.
// URL supports {book_id} and {item_id}.
type ChapterRule struct {
	URL        string `json:"url"`
	Mode       string `json:"mode"` // "json" | "regex"
	Title      string `json:"title,omitempty"`
	Content    string `json:"content,omitempty"`
	Paragraphs string `json:"paragraphs,omitempty"`
	PrevItemID string `json:"prev_item_id,omitempty"`
	NextItemID string `json:"next_item_id,omitempty"`
	Locked     string `json:"locked,omitempty"`
}

func validateSourceURL(raw string, allowLocal bool) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("%w: invalid source URL %q", ErrInvalidURL, raw)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("%w: scheme must be http or https", ErrInvalidURL)
	}
	if u.User != nil {
		return nil, fmt.Errorf("%w: userinfo not allowed", ErrInvalidURL)
	}
	host := u.Hostname()
	if host == "" {
		return nil, fmt.Errorf("%w: empty host", ErrInvalidURL)
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !isSourceIPAllowed(ip, allowLocal) {
			return nil, fmt.Errorf("%w: %s", ErrSSRFBlocked, host)
		}
		return u, nil
	}
	if !allowLocal && isLocalHostname(host) {
		return nil, fmt.Errorf("%w: local host %q blocked", ErrSSRFBlocked, host)
	}
	return u, nil
}

func isLocalHostname(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	return h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") || h == "metadata.google.internal"
}

func isValidHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			continue
		}
		switch c {
		case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
			continue
		default:
			return false
		}
	}
	return true
}

func normalizeRuleMode(mode string) string {
	return strings.ToLower(strings.TrimSpace(mode))
}

func normalizeBookSource(src BookSource) BookSource {
	cp := cloneBookSource(src)
	cp.ID = strings.TrimSpace(cp.ID)
	cp.Name = strings.TrimSpace(cp.Name)
	cp.BaseURL = strings.TrimRight(strings.TrimSpace(cp.BaseURL), "/")
	cp.SearchMode = normalizeRuleMode(cp.SearchMode)
	if cp.Detail != nil {
		cp.Detail.Mode = normalizeRuleMode(cp.Detail.Mode)
	}
	if cp.Directory != nil {
		cp.Directory.Mode = normalizeRuleMode(cp.Directory.Mode)
	}
	if cp.Chapter != nil {
		cp.Chapter.Mode = normalizeRuleMode(cp.Chapter.Mode)
	}
	return cp
}

// ValidateBookSource validates schema, URL safety, headers, and compiles all RE2 patterns.
func ValidateBookSource(src BookSource) error {
	id := strings.TrimSpace(src.ID)
	if !isSafeToken(id) {
		return fmt.Errorf("%w: id must match [A-Za-z0-9_-]+", ErrInvalidSource)
	}
	if strings.EqualFold(id, BuiltinSourceID) {
		return fmt.Errorf("%w: id %q is reserved", ErrInvalidSource, BuiltinSourceID)
	}
	if strings.TrimSpace(src.Name) == "" {
		return fmt.Errorf("%w: name is required", ErrInvalidSource)
	}
	if _, err := validateSourceURL(src.BaseURL, src.AllowLocal); err != nil {
		return err
	}
	if len(src.Headers) > maxSourceHeaders {
		return fmt.Errorf("%w: too many headers", ErrInvalidSource)
	}
	for k, v := range src.Headers {
		if !isValidHeaderName(k) || !isPrintableASCIIHeader(v) {
			return fmt.Errorf("%w: invalid header %q", ErrInvalidSource, k)
		}
		if strings.EqualFold(k, "host") {
			return fmt.Errorf("%w: overriding Host header is forbidden", ErrInvalidSource)
		}
	}

	if strings.TrimSpace(src.SearchURL) != "" {
		mode := normalizeRuleMode(src.SearchMode)
		if err := validateRuleMode(mode); err != nil {
			return fmt.Errorf("%w: search_mode: %v", ErrInvalidSource, err)
		}
		if mode == RuleModeRegex {
			if err := validateRegexList(src.Search.List, src.Search.BookID, src.Search.Title, src.Search.Author, src.Search.Abstract, src.Search.Category, src.Search.CoverURL, src.Search.PageURL, src.Search.Score, src.Search.HasMore); err != nil {
				return err
			}
		}
	}
	if src.Detail != nil {
		if strings.TrimSpace(src.Detail.URL) == "" {
			return fmt.Errorf("%w: detail.url is required", ErrInvalidSource)
		}
		mode := normalizeRuleMode(src.Detail.Mode)
		if err := validateRuleMode(mode); err != nil {
			return fmt.Errorf("%w: detail.mode: %v", ErrInvalidSource, err)
		}
		if mode == RuleModeRegex {
			if err := validateRegexList(src.Detail.Title, src.Detail.Author, src.Detail.Abstract, src.Detail.Category, src.Detail.CoverURL, src.Detail.Status, src.Detail.WordCount, src.Detail.LastChapterTitle); err != nil {
				return err
			}
		}
	}
	if src.Directory != nil {
		if strings.TrimSpace(src.Directory.URL) == "" {
			return fmt.Errorf("%w: directory.url is required", ErrInvalidSource)
		}
		mode := normalizeRuleMode(src.Directory.Mode)
		if err := validateRuleMode(mode); err != nil {
			return fmt.Errorf("%w: directory.mode: %v", ErrInvalidSource, err)
		}
		if mode == RuleModeRegex {
			if err := validateRegexList(src.Directory.List, src.Directory.ItemID, src.Directory.Title, src.Directory.VolumeName, src.Directory.ChapterURL); err != nil {
				return err
			}
		}
	}
	if src.Chapter != nil {
		if strings.TrimSpace(src.Chapter.URL) == "" {
			return fmt.Errorf("%w: chapter.url is required", ErrInvalidSource)
		}
		mode := normalizeRuleMode(src.Chapter.Mode)
		if err := validateRuleMode(mode); err != nil {
			return fmt.Errorf("%w: chapter.mode: %v", ErrInvalidSource, err)
		}
		if mode == RuleModeRegex {
			if err := validateRegexList(src.Chapter.Title, src.Chapter.Content, src.Chapter.Paragraphs, src.Chapter.PrevItemID, src.Chapter.NextItemID, src.Chapter.Locked); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateRuleMode(mode string) error {
	switch normalizeRuleMode(mode) {
	case RuleModeJSON, RuleModeRegex:
		return nil
	default:
		return fmt.Errorf("must be %q or %q", RuleModeJSON, RuleModeRegex)
	}
}

func compileOptionalRegex(pattern string) (*regexp.Regexp, error) {
	if pattern == "" {
		return nil, nil
	}
	if len(pattern) > maxRegexPatternLen {
		return nil, fmt.Errorf("%w: regex pattern exceeds %d bytes", ErrInvalidSource, maxRegexPatternLen)
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid regex %q: %v", ErrInvalidSource, pattern, err)
	}
	return re, nil
}

func validateRegexList(patterns ...string) error {
	for _, p := range patterns {
		if _, err := compileOptionalRegex(p); err != nil {
			return err
		}
	}
	return nil
}

// evalJSONPath evaluates simple dot-paths such as "data.items", "$.data.list[0].id",
// or "items.0.title" against decoded JSON values (using json.Number for precision).
func evalJSONPath(root any, path string) any {
	path = strings.TrimSpace(path)
	if path == "" || path == "$" || path == "." {
		return root
	}
	path = strings.TrimPrefix(path, "$.")
	path = strings.TrimPrefix(path, "$")
	path = strings.ReplaceAll(path, "]", "")
	path = strings.ReplaceAll(path, "[", ".")

	cur := root
	for _, part := range strings.Split(path, ".") {
		if part == "" {
			continue
		}
		switch node := cur.(type) {
		case map[string]any:
			v, ok := node[part]
			if !ok {
				return nil
			}
			cur = v
		case []any:
			idx, err := strconv.Atoi(part)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil
			}
			cur = node[idx]
		default:
			return nil
		}
	}
	return cur
}

func jsonValueString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

func jsonValueBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i != 0
		}
		if f, err := x.Float64(); err == nil {
			return f != 0 && !math.IsNaN(f)
		}
		return false
	case float64:
		return x != 0 && !math.IsNaN(x)
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		return s == "true" || s == "1" || s == "yes"
	default:
		return false
	}
}

func evalJSONString(root any, path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	return jsonValueString(evalJSONPath(root, path))
}

func matchRegexFirst(re *regexp.Regexp, text string) string {
	if re == nil {
		return ""
	}
	m := re.FindStringSubmatch(text)
	if len(m) == 0 {
		return ""
	}
	if len(m) > 1 {
		return m[1]
	}
	return m[0]
}

func matchRegexAll(re *regexp.Regexp, text string) []string {
	if re == nil {
		return nil
	}
	matches := re.FindAllStringSubmatch(text, maxSourceMatches)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) > 1 {
			out = append(out, m[1])
		} else if len(m) == 1 {
			out = append(out, m[0])
		}
	}
	return out
}

type sourcesDiskState struct {
	Version int          `json:"version"`
	Sources []BookSource `json:"sources"`
}

// SourceStore persists custom declarative BookSources to fanqie-sources.json (0600).
type SourceStore struct {
	mu      sync.RWMutex
	path    string
	sources map[string]BookSource
}

// NewSourceStore opens or initializes a SourceStore (memory-only when dir == "").
func NewSourceStore(dir string) (*SourceStore, error) {
	ss := &SourceStore{
		sources: make(map[string]BookSource),
	}
	dir = strings.TrimSpace(dir)
	if dir != "" {
		ss.path = filepath.Join(dir, sourcesFileName)
		if err := ss.load(); err != nil {
			return nil, err
		}
	}
	return ss, nil
}

func (ss *SourceStore) load() error {
	raw, err := os.ReadFile(ss.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("fq: read sources: %w", err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	if len(raw) > maxSourcesImportSize {
		return ErrPayloadTooLarge
	}
	var st sourcesDiskState
	if err := json.Unmarshal(raw, &st); err != nil {
		return fmt.Errorf("fq: parse sources: %w", err)
	}
	for _, src := range st.Sources {
		norm := normalizeBookSource(src)
		if ValidateBookSource(norm) != nil {
			continue
		}
		if _, exists := ss.sources[norm.ID]; !exists && len(ss.sources) >= maxSourcesCount {
			break
		}
		ss.sources[norm.ID] = norm
	}
	return nil
}

func (ss *SourceStore) saveLocked() error {
	st := sourcesDiskState{
		Version: sourcesSchemaVersion,
		Sources: ss.listLocked(),
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > maxSourcesImportSize {
		return ErrPayloadTooLarge
	}
	if ss.path == "" {
		return nil
	}
	return writeFileAtomic(ss.path, data, 0o600)
}

func (ss *SourceStore) listLocked() []BookSource {
	out := make([]BookSource, 0, len(ss.sources))
	for _, s := range ss.sources {
		out = append(out, cloneBookSource(s))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// List returns copies of all stored custom book sources.
func (ss *SourceStore) List() []BookSource {
	ss.mu.RLock()
	defer ss.mu.RUnlock()
	return ss.listLocked()
}

// Get returns one custom book source by ID.
func (ss *SourceStore) Get(id string) (BookSource, bool) {
	ss.mu.RLock()
	defer ss.mu.RUnlock()
	s, ok := ss.sources[strings.TrimSpace(id)]
	if !ok {
		return BookSource{}, false
	}
	return cloneBookSource(s), true
}

// Upsert validates and saves a custom book source.
func (ss *SourceStore) Upsert(src BookSource) error {
	src = normalizeBookSource(src)
	if err := ValidateBookSource(src); err != nil {
		return err
	}

	ss.mu.Lock()
	defer ss.mu.Unlock()
	prev, existed := ss.sources[src.ID]
	if !existed && len(ss.sources) >= maxSourcesCount {
		return ErrPayloadTooLarge
	}
	ss.sources[src.ID] = cloneBookSource(src)
	if err := ss.saveLocked(); err != nil {
		if existed {
			ss.sources[src.ID] = prev
		} else {
			delete(ss.sources, src.ID)
		}
		return err
	}
	return nil
}

// Delete removes a custom book source by ID.
func (ss *SourceStore) Delete(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return ErrInvalidID
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	prev, existed := ss.sources[id]
	if !existed {
		return nil
	}
	delete(ss.sources, id)
	if err := ss.saveLocked(); err != nil {
		ss.sources[id] = prev
		return err
	}
	return nil
}

// SetEnabled toggles whether a stored source is enabled.
func (ss *SourceStore) SetEnabled(id string, enabled bool) error {
	id = strings.TrimSpace(id)
	ss.mu.Lock()
	defer ss.mu.Unlock()
	cur, ok := ss.sources[id]
	if !ok {
		return ErrNotFound
	}
	prev := cur
	cur.Enabled = enabled
	ss.sources[id] = cur
	if err := ss.saveLocked(); err != nil {
		ss.sources[id] = prev
		return err
	}
	return nil
}

// ExportJSON serializes stored custom book sources to JSON.
func (ss *SourceStore) ExportJSON() ([]byte, error) {
	ss.mu.RLock()
	defer ss.mu.RUnlock()
	st := sourcesDiskState{
		Version: sourcesSchemaVersion,
		Sources: ss.listLocked(),
	}
	return json.MarshalIndent(st, "", "  ")
}

// ImportJSON validates and imports either a versioned envelope or a JSON array of BookSource.
func (ss *SourceStore) ImportJSON(data []byte) (int, error) {
	if len(data) > maxSourcesImportSize {
		return 0, ErrPayloadTooLarge
	}
	var incoming []BookSource
	trimmed := strings.TrimSpace(string(data))
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(data, &incoming); err != nil {
			return 0, fmt.Errorf("%w: %v", ErrInvalidSource, err)
		}
	} else {
		var st sourcesDiskState
		if err := json.Unmarshal(data, &st); err != nil {
			return 0, fmt.Errorf("%w: %v", ErrInvalidSource, err)
		}
		if st.Version != 0 && st.Version != sourcesSchemaVersion {
			return 0, fmt.Errorf("%w: unsupported version %d", ErrInvalidSource, st.Version)
		}
		incoming = st.Sources
	}
	if len(incoming) > maxSourcesCount {
		return 0, ErrPayloadTooLarge
	}
	for i := range incoming {
		incoming[i] = normalizeBookSource(incoming[i])
		if err := ValidateBookSource(incoming[i]); err != nil {
			return 0, err
		}
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	prev := make(map[string]BookSource, len(ss.sources))
	for k, v := range ss.sources {
		prev[k] = v
	}
	for _, src := range incoming {
		ss.sources[src.ID] = cloneBookSource(src)
	}
	if len(ss.sources) > maxSourcesCount {
		ss.sources = prev
		return 0, ErrPayloadTooLarge
	}
	if err := ss.saveLocked(); err != nil {
		ss.sources = prev
		return 0, err
	}
	return len(incoming), nil
}

func cloneBookSource(src BookSource) BookSource {
	cp := src
	if src.Headers != nil {
		cp.Headers = make(map[string]string, len(src.Headers))
		for k, v := range src.Headers {
			cp.Headers[k] = v
		}
	}
	if src.Detail != nil {
		d := *src.Detail
		cp.Detail = &d
	}
	if src.Directory != nil {
		d := *src.Directory
		cp.Directory = &d
	}
	if src.Chapter != nil {
		c := *src.Chapter
		cp.Chapter = &c
	}
	return cp
}
