package media

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// AVPlayer plays a live MPEG-TS, which it cannot fetch itself, through the
// proxy, whether its address has no extension or .ts (#30).
func TestTSLivePlaysInAVPlayer(t *testing.T) {
	file := readTSFixture(t, "avc_aac.ts")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		w.Write(file)
	}))
	defer srv.Close()
	for _, path := range []string{"/live/user/pass/88", "/live/88.ts"} {
		t.Run(path, func(t *testing.T) {
			l, err := OpenLiveWithOptions(t.Context(), srv.URL+path, StreamOptions{})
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
