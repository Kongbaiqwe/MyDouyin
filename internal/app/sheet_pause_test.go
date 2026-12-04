package app

import (
	"sync/atomic"
	"testing"

	"douyin/internal/dy"
)

func TestDouyinAuthorSheetPauseAcrossRounds(t *testing.T) {
	tests := []struct {
		name       string
		duplicates bool
		wantLive   int
		wantNotice string
	}{
		{"duplicate videos", true, 0, "接连几批没有新内容，已先停下。再点一次左侧栏可刷新"},
		{"live only", false, 4, "接连几批都是直播，已先停下。再点一次左侧栏可刷新"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			first, second := testNormalVideo("author-a", "作者甲"), testNormalVideo("author-b", "作者乙")
			first.AuthorID, second.AuthorID = "same-author", "same-author"
			var requests atomic.Int32
			feed := &sheetFeed{items: []dy.Video{first, second}, next: func() ([]dy.Video, error) {
				if requests.Add(1) > 4 && tt.duplicates {
					return []dy.Video{first, second}, nil
				}
				return []dy.Video{testLiveVideo("author-room", "直播")}, nil
			}}
			sh := &sheet{v: first, tab: sheetTabAuthor, author: feed}
			a := withRoots(&app{pages: []*page{stub("推荐", 0)}, skipLive: true, posted: make(chan func(), 16)})
			a.playSheetVideo(sh, sheetTabAuthor, 0)
			p := a.cur()
			waitPosted(t, a, func() bool { return !p.fetching })
			if p.idx != 0 || requests.Load() != 4 || p.emptyBatches != 4 || p.liveOnlyBatches != 4 ||
				p.done || p.msg != "接连几批都是直播，已先停下。再点一次左侧栏可刷新" || a.sheet == nil || a.sheet.author != feed || feed.page != p {
				t.Fatalf("first pause: idx=%d requests=%d empty=%d live=%d done=%v notice=%q",
					p.idx, requests.Load(), p.emptyBatches, p.liveOnlyBatches, p.done, p.msg)
			}

			ui := newTester(a)
			if err := ui.Click("作者乙"); err != nil {
				t.Fatal(err)
			}
			emptyAfterClick, liveAfterClick := p.emptyBatches, p.liveOnlyBatches
			waitPosted(t, a, func() bool { return !p.fetching })
			ui.Frame()
			rect, visible := ui.Find(p.msg)
			t.Logf("after click: (%d,%d); second pause: requests=%d empty=%d live=%d notice=%q y=%v visible=%v",
				emptyAfterClick, liveAfterClick, requests.Load(), p.emptyBatches, p.liveOnlyBatches, p.msg, rect.Y, visible)
			if a.cur() != p || p.idx != 1 || len(p.list) != 2 || requests.Load() != 8 ||
				emptyAfterClick != 0 || liveAfterClick != 0 || p.emptyBatches != 4 || p.liveOnlyBatches != tt.wantLive ||
				p.done || p.msg != tt.wantNotice || !visible || rect.Y != 104 || rect.W <= 0 || rect.H <= 0 {
				t.Fatalf("expected second pause on the same page with counts (4,%d) and top notice %q", tt.wantLive, tt.wantNotice)
			}
		})
	}
}
