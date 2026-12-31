//go:build linux

package platform

import (
	"os"
	"testing"
	"time"
)

func drainX11TestCloses(p *x11Platform) []WindowID {
	var closes []WindowID
	for range 1000 {
		event := p.PollEvents()
		if event.Type == EventNone {
			break
		}
		if event.Type == EventClose {
			closes = append(closes, event.WindowID)
		}
	}
	return closes
}

func TestX11SecondaryWindowCloseQueuesEvent(t *testing.T) {
	if os.Getenv("DISPLAY") == "" {
		t.Skip("DISPLAY is not set")
	}
	p := &x11Platform{}
	if err := p.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Destroy)

	cfg := Config{Title: "close test", Width: 200, Height: 150}
	primary, err := p.CreateWindow(cfg)
	if err != nil {
		t.Fatalf("create primary window: %v", err)
	}
	first, err := p.CreateWindow(cfg)
	if err != nil {
		t.Fatalf("create first secondary window: %v", err)
	}
	second, err := p.CreateWindow(cfg)
	if err != nil {
		t.Fatalf("create second secondary window: %v", err)
	}
	drainX11TestCloses(p)

	done := make(chan struct{})
	go func() {
		defer close(done)
		p.WaitEvents()
	}()

	first.Close()
	first.Close()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		p.WakeUp()
		<-done
		t.Fatal("closing a secondary window did not wake the event loop")
	}

	closes := drainX11TestCloses(p)
	if len(closes) != 1 || closes[0] != first.ID() {
		t.Fatalf("close events = %v, want [%v]", closes, first.ID())
	}
	if primary.ShouldClose() || second.ShouldClose() {
		t.Fatal("closing one secondary window affected another window")
	}

	first.Destroy()
	if len(p.secondaries) != 1 || p.secondaries[0].winID != second.ID() {
		t.Fatal("destroyed secondary window is still registered")
	}

	second.Close()
	closes = drainX11TestCloses(p)
	if len(closes) != 1 || closes[0] != second.ID() {
		t.Fatalf("close events = %v, want [%v]", closes, second.ID())
	}

	primary.Close()
	if !primary.ShouldClose() {
		t.Fatal("primary window ShouldClose = false after Close")
	}
	if closes := drainX11TestCloses(p); len(closes) != 0 {
		t.Fatalf("primary close events = %v, want none", closes)
	}
}
