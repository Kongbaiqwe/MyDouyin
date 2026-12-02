package media

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// AVPlayer plays FLV through the proxy: a live H.264 room as MPEG-TS, an
// HEVC file as fMP4.
func TestFLVPlaysInAVPlayer(t *testing.T) {
	for _, tc := range []struct {
		name, fixture string
		live          bool
	}{
		{"live H.264", "avc_aac.flv", true},
		{"HEVC file", "hevc_aac.flv", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := readFLVFixture(t, tc.fixture)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.live {
					w.Write(file)
					return
				}
				http.ServeContent(w, r, "v.flv", time.Time{}, bytes.NewReader(file))
			}))
			defer srv.Close()
			open := OpenVideoWithOptions
			if tc.live {
				open = OpenLiveWithOptions
			}
			l, err := open(t.Context(), srv.URL+"/room.flv", StreamOptions{})
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			for range 10 {
				f, err := l.Next()
				if err != nil {
					t.Fatal(err)
				}
				if f.Image.Bounds().Dx() != 128 {
					t.Fatalf("picture %v", f.Image.Bounds())
				}
			}
		})
	}
}
