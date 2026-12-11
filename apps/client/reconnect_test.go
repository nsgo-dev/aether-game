package main

import (
	"testing"
	"time"

	"github.com/nsgo-dev/game/pkg/online/netplay"
)

func TestReconnectBackoffIsExponentialAndCapped(t *testing.T) {
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second, 30 * time.Second, 30 * time.Second}
	for attempts, w := range want {
		if got := reconnectBackoff(attempts); got != w {
			t.Fatalf("reconnectBackoff(%d) = %v, want %v", attempts, got, w)
		}
	}
	if got := reconnectBackoff(-1); got != time.Second {
		t.Fatalf("reconnectBackoff(-1) = %v, want 1s", got)
	}
}

type closeTrackingTransport struct {
	netplay.Transport
	closed chan struct{}
}

func (c *closeTrackingTransport) Close() error {
	close(c.closed)
	return nil
}

func TestReconnectAbandonedDialClosesLateConnection(t *testing.T) {
	ch := make(chan dialResult, 1)
	r := reconnectState{url: "ws://example.invalid", active: true, attempts: 3, dial: ch}
	r.reset()
	if r.dial != nil || r.active || r.attempts != 0 || r.url != "" {
		t.Fatalf("reset must clear all reconnect state, got %+v", r)
	}
	late := &closeTrackingTransport{closed: make(chan struct{})}
	ch <- dialResult{tr: late}
	select {
	case <-late.closed:
	case <-time.After(2 * time.Second):
		t.Fatal("a connection completing after the dial was abandoned must be closed")
	}
}

func TestReconnectFinishClearsAttemptsOnlyWhenCalled(t *testing.T) {
	r := reconnectState{url: "ws://example.invalid", active: true, attempts: 5, retryAt: time.Now()}
	r.finish()
	if r.active || r.attempts != 0 || !r.retryAt.IsZero() || r.url == "" {
		t.Fatalf("finish must end recovery but keep the redial target, got %+v", r)
	}
}
