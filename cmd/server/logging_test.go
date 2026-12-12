//go:build !js

package main

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

// blockingWriter blocks every Write until release is closed, like a log pipe nobody drains.
type blockingWriter struct {
	release chan struct{}
	mu      sync.Mutex
	buf     bytes.Buffer
}

func (w *blockingWriter) Write(p []byte) (int, error) {
	<-w.release
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *blockingWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

// TestAsyncLogHandlerNeverBlocksTheCaller logs through a writer that is stuck: the log calls (made on the Host goroutine in production) return at once, the overflow is dropped and counted, and flushing after the writer recovers writes the queued records and the drop report.
func TestAsyncLogHandlerNeverBlocksTheCaller(t *testing.T) {
	w := &blockingWriter{release: make(chan struct{})}
	h, flush := newAsyncLogHandler(newLogger(w, slog.LevelInfo, false).Handler(), 4)
	logger := slog.New(h).With("service", "test")
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 200 {
			logger.Info("connection connected", "peer", i)
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a stuck log writer blocked the logging goroutine")
	}
	close(w.release)
	// The writer drains the queue; one more record carries the drop report.
	q := h.(*asyncLogHandler).q
	for deadline := time.Now().Add(5 * time.Second); len(q.ch) > 0; {
		if time.Now().After(deadline) {
			t.Fatal("the writer did not drain the queue")
		}
		time.Sleep(time.Millisecond)
	}
	logger.Info("after recovery")
	flush()
	flush() // idempotent
	out := w.String()
	if !strings.Contains(out, "event=log.dropped") {
		t.Fatalf("the dropped records must be reported:\n%s", out)
	}
	if !strings.Contains(out, "service=test") || !strings.Contains(out, "after recovery") {
		t.Fatalf("queued records keep their attributes and are written by flush:\n%s", out)
	}
	logger.Info("after flush")
	if !strings.Contains(w.String(), "after flush") {
		t.Fatal("a record logged after flush is written synchronously")
	}
}
