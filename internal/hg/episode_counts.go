package hg

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"strings"

	"github.com/beilunyang/openhongguo/sdk"
)

type episodeListCountsKey struct{}

type episodeListCounts struct {
	seriesID  string
	favorites int64
}

// SDK ListEpisodes uses the same response as GetSeries but only returns the
// episode rows. Keep followed_cnt (Series.FollowCount) from that response so the
// player can show the series' public shelf count without a second request.
type episodeDetailTransport struct{ sdk.Transport }

func (t episodeDetailTransport) Do(ctx context.Context, req *sdk.Request) (*sdk.Response, error) {
	resp, err := t.Transport.Do(ctx, req)
	counts, _ := ctx.Value(episodeListCountsKey{}).(*episodeListCounts)
	if counts == nil || req == nil || req.Method != "POST" {
		return resp, err
	}
	target, _, _ := strings.Cut(req.URL, "?")
	if strings.HasSuffix(target, "/novel/player/video_detail/v1/") {
		counts.favorites = 0
		if err == nil && resp != nil && resp.StatusCode == 200 {
			counts.favorites = detailFavoriteCount(resp.Body, counts.seriesID)
		}
	}
	return resp, err
}

func detailFavoriteCount(body []byte, seriesID string) int64 {
	var r io.Reader = bytes.NewReader(body)
	if bytes.HasPrefix(body, []byte{0x1f, 0x8b}) {
		zr, err := gzip.NewReader(r)
		if err != nil {
			return 0
		}
		defer zr.Close()
		r = zr
	}
	var response struct {
		Data struct {
			VideoData struct {
				ID       json.Number `json:"series_id"`
				IDString string      `json:"series_id_str"`
				Followed int64       `json:"followed_cnt"`
			} `json:"video_data"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(r, maxResponseBytes)).Decode(&response); err != nil {
		return 0
	}
	v := response.Data.VideoData
	if seriesID == "" || firstNonEmpty(v.IDString, v.ID.String()) != seriesID {
		return 0
	}
	return max(0, v.Followed)
}
