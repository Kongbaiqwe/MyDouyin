package app

import (
	"log"
	"os"
	"time"
)

var hgTraceOn = os.Getenv("MYDOUYIN_HG_TRACE") == "1"

func hgTraceEnabled() bool {
	return hgTraceOn
}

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

func hgTraceElapsed(hp *hgPlayer) time.Duration {
	if hp == nil || hp.feed == nil || hp.feed.traceStart.IsZero() {
		return 0
	}
	return hgTraceDur(hp.feed.traceStart)
}
