package hg

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/beilunyang/openhongguo/adapters/memstore"
	"github.com/beilunyang/openhongguo/sdk"
)

func TestListEpisodesCarriesPublicCounts(t *testing.T) {
	const firstID, secondID = "7701328280862854168", "7706404415887903806"
	var detailCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/service/2/device_register/":
			http.SetCookie(w, &http.Cookie{Name: "ttreq", Value: "ticket-ok"})
			_, _ = io.WriteString(w, `{"device_id":7100000000000001,"install_id":7200000000000001,"device_id_str":"7100000000000001","install_id_str":"7200000000000001"}`)
		case "/novel/player/video_detail/v1/":
			detailCalls.Add(1)
			body, _ := io.ReadAll(r.Body)
			if strings.Contains(string(body), firstID) {
				w.Header().Set("Content-Encoding", "gzip")
				z := gzip.NewWriter(w)
				defer z.Close()
				_, _ = fmt.Fprintf(z, `{"code":0,"data":{"video_data":{"series_id":%s,"series_title":"第一部","episode_cnt":2,"followed_cnt":2526431,"digg_cnt":1234567,"video_list":[{"vid":"7701328426518465561","vid_index":1,"digged_count":597254},{"vid":"7701328426518465562","vid_index":2,"digged_count":0}]}}}`, firstID)
			} else {
				_, _ = fmt.Fprintf(w, `{"code":0,"data":{"video_data":{"series_id_str":%q,"series_title":"第二部","episode_cnt":1,"digg_cnt":9876,"video_list":[{"vid":"7706406239239932952","vid_index":1}]}}}`, secondID)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	sc, err := sdk.NewClient(sdk.Options{
		Transport:      episodeDetailTransport{Transport: newSDKTransport(true)},
		ProfileStore:   memstore.New(),
		APIOrigin:      srv.URL,
		RegisterOrigin: srv.URL,
		DeviceResets:   sdk.Int(0),
	})
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{clientRuntime: clientRuntime{sdk: sc}}
	eps, err := c.ListEpisodes(t.Context(), firstID)
	if err != nil || len(eps) != 2 {
		t.Fatalf("ListEpisodes first: %v, %v", eps, err)
	}
	if eps[0].LikeCount != 597254 || eps[1].LikeCount != 0 || eps[0].SeriesFavoriteCount != 2526431 || eps[1].SeriesFavoriteCount != 2526431 {
		t.Fatalf("unexpected per-episode likes or series-wide favorite counts: %+v", eps)
	}
	eps, err = c.ListEpisodes(t.Context(), secondID)
	if err != nil || len(eps) != 1 || eps[0].LikeCount != 0 || eps[0].SeriesFavoriteCount != 0 {
		t.Fatalf("ListEpisodes with counts missing: %v, %v", eps, err)
	}
	if got := detailCalls.Load(); got != 2 {
		t.Fatalf("detail calls = %d, want one per listing", got)
	}
}

func TestDetailFavoriteCountIsScopedToSeries(t *testing.T) {
	const id = "7701328280862854168"
	for _, test := range []struct {
		name, details string
		want          int64
	}{
		{"positive", `"series_id_str":"7701328280862854168","followed_cnt":42`, 42},
		{"other series", `"series_id_str":"7701328280862854169","followed_cnt":42`, 0},
		{"missing ID", `"followed_cnt":42`, 0},
		{"invalid count", `"series_id_str":"7701328280862854168","followed_cnt":{}`, 0},
		{"zero", `"series_id_str":"7701328280862854168","followed_cnt":0`, 0},
		{"negative", `"series_id_str":"7701328280862854168","followed_cnt":-42`, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := []byte(`{"data":{"video_data":{` + test.details + `}}}`)
			if got := detailFavoriteCount(body, id); got != test.want {
				t.Fatalf("detailFavoriteCount = %d, want %d", got, test.want)
			}
		})
	}
}
