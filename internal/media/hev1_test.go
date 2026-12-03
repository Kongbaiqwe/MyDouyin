//go:build darwin

package media

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/testutil"
)

func TestHEV1PatchWriterAndAVFoundation(t *testing.T) {
	// 1. Unit test chunk-boundary patching.
	var raw bytes.Buffer
	raw.Write([]byte("prefix"))
	raw.Write([]byte("stsd\x00\x00\x00\x00\x00\x00\x00\x01\x00\x00\x00\x56hev1rest"))
	var out bytes.Buffer
	pw := &hev1PatchWriter{dst: &out}
	for _, b := range raw.Bytes() {
		if _, err := pw.Write([]byte{b}); err != nil {
			t.Fatal(err)
		}
	}
	if err := pw.Flush(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out.Bytes(), []byte("hvc1rest")) || bytes.Contains(out.Bytes(), []byte("hev1")) {
		t.Fatalf("patch failed: %q", out.String())
	}

	// 2. Real ffmpeg hev1 MP4 (moov at EOF) played via AVFoundation!
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := testutil.PersistentTempDir(t)
	mp4Path := filepath.Join(dir, "hev1.mp4")
	cmd := exec.Command("ffmpeg", "-y", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24:duration=2",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=2",
		"-c:v", "libx265", "-pix_fmt", "yuv420p", "-c:a", "aac", mp4Path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg failed: %v\n%s", err, out)
	}
	data, err := os.ReadFile(mp4Path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("hev1")) {
		t.Fatalf("expected ffmpeg default hev1 tag in test fixture")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeContent(w, r, "hev1.mp4", time.Now(), bytes.NewReader(data))
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	lv, err := OpenNativeWithOptions(ctx, srv.URL+"/chunk?id=test", StreamOptions{Client: srv.Client()}, true)
	if err != nil {
		t.Fatalf("OpenNativeWithOptions: %v", err)
	}
	defer lv.Close()
	w, h, err := lv.WaitReady()
	if err != nil {
		t.Fatalf("WaitReady on hev1 MP4 failed: %v", err)
	}
	if w != 320 || h != 180 {
		t.Fatalf("unexpected size %dx%d", w, h)
	}
	t.Logf("AVFoundation natively decoded hev1 MP4 after streaming patch (%dx%d)", w, h)
}
