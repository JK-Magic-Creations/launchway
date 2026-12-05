package inspect

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"time"
)

// endlessLogs is a source that keeps producing lines until its context ends.
type endlessLogs struct{ reading *atomic.Int64 }

type endlessReader struct {
	ctx     context.Context
	reading *atomic.Int64
}

func (e endlessLogs) Open(ctx context.Context, _, _, _ string, _ LogOptions) (io.ReadCloser, error) {
	return endlessReader{ctx: ctx, reading: e.reading}, nil
}

func (r endlessReader) Read(p []byte) (int, error) {
	if r.ctx.Err() != nil {
		return 0, io.EOF
	}
	time.Sleep(50 * time.Microsecond)
	r.reading.Add(1)
	return copy(p, "2026-11-21T10:00:00Z a line of log output\n"), nil
}

func (endlessReader) Close() error { return nil }

// A follow that stops because emit says so returns while readers are still
// counting bytes; the notes it reports must be read under the readers' lock.
func TestFollowStoppedByEmitReadsItsCountersSafely(t *testing.T) {
	var n atomic.Int64
	lg := &Logger{Red: NewRedactor("x"), Src: endlessLogs{reading: &n}}
	targets := []LogTarget{{Source: "a", Pod: "p1"}, {Source: "b", Pod: "p2"}, {Source: "c", Pod: "p3"}}
	for range 5 {
		_, err := lg.Read(context.Background(), targets, LogOptions{Follow: true, TailLines: 10}, func([]LogLine) bool { return false })
		if err != nil {
			t.Fatal(err)
		}
	}
	if n.Load() == 0 {
		t.Fatal("the readers never ran")
	}
}
