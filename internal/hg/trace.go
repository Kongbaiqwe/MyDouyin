package hg

import (
	"context"
	"log"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/beilunyang/openhongguo/sdk"
)

var hgTraceOn = os.Getenv("MYDOUYIN_HG_TRACE") == "1"

func hgTracef(format string, args ...any) {
	if !hgTraceOn {
		return
	}
	args = append([]any{time.Now().Format("2006-01-02T15:04:05.000")}, args...)
	log.Printf("hg-trace ts=%s "+format, args...)
}

func hgTraceDur(start time.Time) time.Duration {
	return time.Since(start).Round(time.Millisecond)
}

type hgTraceTransport struct {
	inner sdk.Transport
}

func wrapHGTransport(inner sdk.Transport) sdk.Transport {
	if !hgTraceOn {
		return inner
	}
	return &hgTraceTransport{inner: inner}
}

func (t *hgTraceTransport) Do(ctx context.Context, req *sdk.Request) (*sdk.Response, error) {
	start := time.Now()
	resp, err := t.inner.Do(ctx, req)
	status, size := 0, 0
	if resp != nil {
		status, size = resp.StatusCode, len(resp.Body)
	}
	method, target := "", ""
	if req != nil {
		method, target = req.Method, hgTraceTarget(req.URL)
	}
	hgTracef("net method=%s target=%s status=%d bytes=%d dur=%s err=%v",
		method, target, status, size, hgTraceDur(start), err)
	return resp, err
}

func hgTraceTarget(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		return u.Host + u.Path
	}
	if i := strings.IndexByte(raw, '?'); i >= 0 {
		raw = raw[:i]
	}
	return raw
}
