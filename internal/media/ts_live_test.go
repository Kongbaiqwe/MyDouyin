package media

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// The fixtures are flv's, copied into MPEG-TS:
//
//	ffmpeg -i ../flv/avc_aac.flv -c copy -f mpegts avc_aac.ts
func readTSFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "ts", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A live MPEG-TS, as IPTV panels serve their channels, with no extension or
// with .ts, plays as live HLS; where it breaks, it is opened again and its
// timeline goes on after a discontinuity (#30).
func TestTSLivePlaysAsHLS(t *testing.T) {
	withHEVCToFMP4(t, false)
	for _, tc := range []struct {
		name, path, file string
		types            []byte
	}{
		{"no extension", "/live/user/pass/88", "avc_aac.ts", []byte{tsStreamAVC, tsStreamAAC}},
		{".ts", "/live/88.ts", "avc_aac.ts", []byte{tsStreamAVC, tsStreamAAC}},
		{"hevc", "/live/89", "hevc_aac.ts", []byte{tsStreamHEVC, tsStreamAAC}},
		{"mp3", "/live/90", "avc_mp3.ts", []byte{tsStreamAVC, tsStreamMP3}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := readTSFixture(t, tc.file)
			var conns atomic.Int32
			serve := func(w http.ResponseWriter, r *http.Request) {
				conns.Add(1)
				w.Header().Set("Content-Type", "video/mp2t")
				w.Write(file) // then the stream breaks
			}
			playlist, video, audio, types := playFLV(t, tc.path, serve, false, func(p string) bool {
				return strings.Contains(p, "#EXT-X-DISCONTINUITY\n")
			})
			if ended(playlist) || strings.Contains(playlist, "PLAYLIST-TYPE") {
				t.Fatalf("not live:\n%s", playlist)
			}
			if conns.Load() < 2 || video == 0 || audio == 0 || !bytes.Equal(types, tc.types) {
				t.Fatalf("%d connections, %d video and %d audio PES, types % x (want % x)", conns.Load(), video, audio, types, tc.types)
			}
		})
	}
}
