package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The fixtures are 25 fps video, keyframes a second apart, with sound;
// avc_aac.flv, 8 s, has its keyframes indexed in its onMetaData:
//
//	ffmpeg -f lavfi -i testsrc2=size=128x72:rate=25 -f lavfi -i sine=frequency=440:sample_rate=44100 -t 8 -pix_fmt yuv420p \
//	  -c:v libx264 -profile:v main -bf 2 -g 25 -keyint_min 25 -sc_threshold 0 -b:v 20k -c:a aac -b:a 16k -ac 1 \
//	  -flvflags add_keyframe_index avc_aac.flv
//
// hevc_aac.flv, 4 s at 40k, takes libx265 (Enhanced RTMP's hvc1) and
// avc_mp3.flv, as long, libmp3lame; neither is indexed.

func readFLVFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "flv", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// rewriteFLV gives b with each tag's data as edit returns it, the tag gone
// where edit returns nil.
func rewriteFLV(b []byte, edit func(kind byte, data []byte) []byte) []byte {
	hs := int(binary.BigEndian.Uint32(b[5:9]))
	out := append([]byte(nil), b[:hs+4]...)
	for p := hs + 4; p+11 <= len(b); {
		size := int(b[p+1])<<16 | int(b[p+2])<<8 | int(b[p+3])
		data := edit(b[p]&0x1f, b[p+11:p+11+size])
		if data != nil {
			h := append([]byte(nil), b[p:p+11]...)
			h[1], h[2], h[3] = byte(len(data)>>16), byte(len(data)>>8), byte(len(data))
			out = append(out, h...)
			out = append(out, data...)
			out = binary.BigEndian.AppendUint32(out, uint32(11+len(data)))
		}
		p += 11 + size + 4
	}
	return out
}

// legacyHEVC turns Enhanced RTMP's hvc1 tags into codec 12's, as Chinese
// CDNs send HEVC.
func legacyHEVC(kind byte, data []byte) []byte {
	if kind != flvTagVideo || data[0]&0x80 == 0 {
		return data
	}
	frameType, body := (data[0]>>4)&7, data[5:]
	switch data[0] & 0x0f {
	case 0:
		return append([]byte{frameType<<4 | 12, 0, 0, 0, 0}, body...)
	case 1:
		return append([]byte{frameType<<4 | 12, 1}, body...)
	case 3:
		return append([]byte{frameType<<4 | 12, 1, 0, 0, 0}, body...)
	}
	return nil
}

func noScript(kind byte, data []byte) []byte {
	if kind == flvTagScript {
		return nil
	}
	return data
}

// tsCounts counts the PES packets, one a frame, of a TS's video and audio,
// and tells the stream types its PMT declares.
func tsCounts(t *testing.T, ts []byte) (video, audio int, types []byte) {
	t.Helper()
	if len(ts) == 0 || len(ts)%tsPacketSize != 0 {
		t.Fatalf("TS of %d bytes", len(ts))
	}
	for p := 0; p < len(ts); p += tsPacketSize {
		pkt := ts[p : p+tsPacketSize]
		if pkt[0] != 0x47 {
			t.Fatalf("no sync byte at %d", p)
		}
		pid := uint16(pkt[1]&0x1f)<<8 | uint16(pkt[2])
		start := pkt[1]&0x40 != 0
		switch {
		case pid == tsPIDVideo && start:
			video++
		case pid == tsPIDAudio && start:
			audio++
		case pid == tsPIDPMT && start && types == nil:
			// pointer, table id, length(2), program(2), version, sections(2), PCR PID(2), info length(2)
			sec := pkt[5:]
			end := 3 + int(binary.BigEndian.Uint16(sec[1:3])&0x0fff) - 4
			for i := 12; i+5 <= end; i += 5 {
				types = append(types, sec[i])
			}
		}
	}
	return video, audio, types
}

var flvSegRe = regexp.MustCompile(`flv/\d+\.ts`)

func get(t *testing.T, u string) []byte {
	t.Helper()
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %d %s", u, resp.StatusCode, b)
	}
	return b
}

// playFLV registers name, as served by serve, and returns its playlist once
// it is complete or has a segment matching more, and the frames and stream
// types of its segments.
func playFLV(t *testing.T, path string, serve http.HandlerFunc, vod bool, done func(playlist string) bool) (playlist string, video, audio int, types []byte) {
	t.Helper()
	srv := httptest.NewServer(serve)
	t.Cleanup(srv.Close)
	pu, release, err := localProxy.register(context.Background(), srv.URL+path, nil, vod)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	if !strings.HasSuffix(pu, ".m3u8") {
		t.Fatalf("FLV served as %s", pu)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		playlist = string(get(t, pu))
		if done(playlist) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("playlist never got there:\n%s", playlist)
		}
		time.Sleep(50 * time.Millisecond)
	}
	base := strings.TrimSuffix(pu, "stream.m3u8")
	for _, seg := range flvSegRe.FindAllString(playlist, -1) {
		v, a, ty := tsCounts(t, get(t, base+seg))
		video, audio = video+v, audio+a
		if types == nil {
			types = ty
		}
	}
	return playlist, video, audio, types
}

func ended(playlist string) bool { return strings.Contains(playlist, "#EXT-X-ENDLIST") }

// An FLV file whose server takes ranges plays as VOD HLS: laid out by its
// onMetaData's keyframes where it has them, else as it is read, every frame
// in a segment once.
func TestFLVFileServesEveryFrame(t *testing.T) {
	withHEVCToFMP4(t, false)
	indexed := readFLVFixture(t, "avc_aac.flv")
	for _, tc := range []struct {
		name         string
		file         []byte
		frames, segs int // segs: at least
		types        []byte
	}{
		{"indexed", indexed, 200, 2, []byte{tsStreamAVC, tsStreamAAC}},
		{"unindexed", rewriteFLV(indexed, noScript), 200, 2, []byte{tsStreamAVC, tsStreamAAC}},
		{"hevc", readFLVFixture(t, "hevc_aac.flv"), 100, 1, []byte{tsStreamHEVC, tsStreamAAC}},
		{"hevc codec 12", rewriteFLV(readFLVFixture(t, "hevc_aac.flv"), legacyHEVC), 100, 1, []byte{tsStreamHEVC, tsStreamAAC}},
		{"mp3", readFLVFixture(t, "avc_mp3.flv"), 100, 1, []byte{tsStreamAVC, tsStreamMP3}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var ranges atomic.Int32
			serve := func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Range") != "" {
					ranges.Add(1)
				}
				http.ServeContent(w, r, "v.flv", time.Time{}, bytes.NewReader(tc.file))
			}
			playlist, video, audio, types := playFLV(t, "/v.flv", serve, true, ended)
			if !strings.Contains(playlist, "#EXT-X-PLAYLIST-TYPE:VOD") {
				t.Fatalf("not VOD:\n%s", playlist)
			}
			var total float64
			infs := regexp.MustCompile(`#EXTINF:([\d.]+)`).FindAllStringSubmatch(playlist, -1)
			for _, m := range infs {
				d, _ := strconv.ParseFloat(m[1], 64)
				total += d
			}
			if want := float64(tc.frames) / 25; len(infs) < tc.segs || total < want-0.1 || total > want+0.2 {
				t.Fatalf("%d segments lasting %.2fs, want %d and %.2fs:\n%s", len(infs), total, tc.segs, want, playlist)
			}
			if video != tc.frames || audio == 0 || !bytes.Equal(types, tc.types) {
				t.Fatalf("%d video frames (want %d), %d audio PES, types % x (want % x)", video, tc.frames, audio, types, tc.types)
			}
			if ranges.Load() < 2 {
				t.Fatalf("segments not fetched by range: %d ranged requests", ranges.Load())
			}
		})
	}
}

func withHEVCToFMP4(t *testing.T, on bool) {
	was := enableHEVCToFMP4
	enableHEVCToFMP4 = on
	t.Cleanup(func() { enableHEVCToFMP4 = was })
}

// For AVPlayer, which plays HEVC in fMP4 and not in MPEG-TS, an HEVC FLV's
// segments are fMP4 after an init segment.
func TestFLVHEVCAsFMP4(t *testing.T) {
	withHEVCToFMP4(t, true)
	file := readFLVFixture(t, "hevc_aac.flv")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "v.flv", time.Time{}, bytes.NewReader(file))
	}))
	defer srv.Close()
	pu, release, err := localProxy.register(context.Background(), srv.URL+"/v.flv", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	var playlist string
	for deadline := time.Now().Add(10 * time.Second); !ended(playlist); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("never ended:\n%s", playlist)
		}
		playlist = string(get(t, pu))
	}
	base := strings.TrimSuffix(pu, "stream.m3u8")
	segs := regexp.MustCompile(`flv/\d+\.m4s`).FindAllString(playlist, -1)
	if !strings.Contains(playlist, `#EXT-X-MAP:URI="flv/init.mp4"`) || len(segs) == 0 {
		t.Fatalf("no fMP4:\n%s", playlist)
	}
	if init := get(t, base+"flv/init.mp4"); !bytes.Equal(init[4:8], []byte("ftyp")) || !bytes.Contains(init, []byte("hvcC")) {
		t.Fatalf("init segment begins % x", init[:16])
	}
	if seg := get(t, base+segs[0]); !bytes.Contains(seg[:64], []byte("moof")) {
		t.Fatalf("segment begins % x", seg[:16])
	}
}

// A live FLV whose audio is not AAC plays as live HLS of MPEG-TS; where it
// breaks, it is opened again and its timeline goes on after a discontinuity.
func TestFLVLiveReconnects(t *testing.T) {
	file := readFLVFixture(t, "avc_mp3.flv")
	var conns atomic.Int32
	serve := func(w http.ResponseWriter, r *http.Request) {
		conns.Add(1)
		w.Header().Set("Content-Type", "video/x-flv")
		w.Write(file) // then the stream breaks
	}
	playlist, video, _, types := playFLV(t, "/live/room.flv", serve, false, func(p string) bool {
		return strings.Contains(p, "#EXT-X-DISCONTINUITY\n")
	})
	if ended(playlist) || strings.Contains(playlist, "PLAYLIST-TYPE") {
		t.Fatalf("not live:\n%s", playlist)
	}
	if conns.Load() < 2 || video == 0 || !bytes.Equal(types, []byte{tsStreamAVC, tsStreamMP3}) {
		t.Fatalf("%d connections, %d frames, types % x", conns.Load(), video, types)
	}
}

// What plays nowhere natively goes to an external player.
func TestFLVUnsupportedCodecNeedsExternalPlayer(t *testing.T) {
	vp6 := rewriteFLV(readFLVFixture(t, "avc_aac.flv"), func(kind byte, data []byte) []byte {
		if kind == flvTagVideo {
			return append([]byte{data[0]&0xf0 | 4}, data[1:]...)
		}
		return data
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "v.flv", time.Time{}, bytes.NewReader(vp6))
	}))
	defer srv.Close()
	_, _, err := localProxy.register(context.Background(), srv.URL+"/v.flv", nil, true)
	if !errors.Is(err, ErrNeedsExternalPlayer) || !strings.Contains(err.Error(), "VP6") {
		t.Fatalf("VP6 FLV: %v", err)
	}
}
