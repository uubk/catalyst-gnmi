package device_test

import (
	"context"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/uubk/catalyst-gnmi/sim"
)

// IOS prints its uptime in whole minutes, so a new session can put the start
// of a switch that kept running up to a minute later than the last one did.
// That is no restart; a reload is.
func TestUptimeInMinutes(t *testing.T) {
	var mu sync.Mutex
	var lag time.Duration
	b := newBench(t, capture(t), func(sw *sim.Switch) {
		sw.Now = func() time.Time {
			mu.Lock()
			defer mu.Unlock()
			return time.Now().Add(-lag)
		}
	})
	var restarts atomic.Int32
	var conns struct {
		sync.Mutex
		open []io.Closer
	}
	opts := b.opts
	opts.Dial = func(ctx context.Context) (io.ReadWriteCloser, error) {
		c := b.sw.Conn()
		conns.Lock()
		conns.open = append(conns.open, c)
		conns.Unlock()
		return c, nil
	}
	opts.Restarted = func() { restarts.Add(1) }
	b.opts = opts
	d := b.start(t)
	read := func() {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			if _, err := d.Read(t.Context()); err == nil {
				return
			} else if time.Now().After(deadline) {
				t.Fatalf("reading the switch: %v", err)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	reconnect := func() {
		t.Helper()
		conns.Lock()
		for _, c := range conns.open {
			_ = c.Close()
		}
		conns.open = nil
		conns.Unlock()
		read()
	}
	read()
	// The switch prints a whole minute less than the session before saw.
	mu.Lock()
	lag = time.Minute
	mu.Unlock()
	reconnect()
	if n := restarts.Load(); n != 0 {
		t.Fatalf("%d restarts told for an uptime a minute shorter; want none", n)
	}
	b.sw.Reload()
	reconnect()
	if n := restarts.Load(); n != 1 {
		t.Fatalf("%d restarts told after a reload; want 1", n)
	}
}
