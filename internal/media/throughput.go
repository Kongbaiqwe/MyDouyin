package media

import (
	"io"
	"net/http"
	"time"
)

type throughputTransport struct {
	http.RoundTripper
	record func(float64)
}

func (t throughputTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	started := time.Now()
	resp, err := t.RoundTripper.RoundTrip(req)
	if err == nil && req.Method == http.MethodGet && (resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent) {
		resp.Body = &throughputBody{ReadCloser: resp.Body, started: started, record: t.record}
	}
	return resp, err
}

type throughputBody struct {
	io.ReadCloser
	started time.Time
	record  func(float64)
	bytes   int
}

func (b *throughputBody) Read(buf []byte) (int, error) {
	n, err := b.ReadCloser.Read(buf)
	const sampleSize = 256 << 10
	if b.bytes < sampleSize {
		b.bytes += n
		if b.bytes >= sampleSize {
			b.record(float64(b.bytes) / max(0.001, time.Since(b.started).Seconds()))
		}
	}
	return n, err
}
