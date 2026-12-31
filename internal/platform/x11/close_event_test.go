//go:build linux

package x11

import (
	"sync"
	"testing"

	"github.com/gogpu/gogpu/internal/platform/eventqueue"
)

func TestRequestCloseEvent(t *testing.T) {
	p, _ := newRecordedPlatform()
	p.conn.eventQ = newEventQueue()

	if event := p.PollEvents(); event.Type != EventTypeNone {
		t.Fatalf("initial event = %v, want none", event.Type)
	}

	// Concurrent requests before delivery produce a single close event.
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.RequestCloseEvent()
		}()
	}
	wg.Wait()

	if !p.ShouldClose() {
		t.Fatal("ShouldClose = false after RequestCloseEvent")
	}
	if event := p.PollEvents(); event.Type != EventTypeClose {
		t.Fatalf("event = %v, want close", event.Type)
	}
	if event := p.PollEvents(); event.Type != EventTypeNone {
		t.Fatalf("extra event = %v, want none", event.Type)
	}

	// A later request, such as one made after a rejected close, is delivered.
	p.RequestCloseEvent()
	if event := p.PollEvents(); event.Type != EventTypeClose {
		t.Fatalf("retried event = %v, want close", event.Type)
	}
}

func TestRequestCloseEventAfterOverflow(t *testing.T) {
	p, _ := newRecordedPlatform()
	p.conn.eventQ = newEventQueue()
	p.primary.events = eventqueue.New[PlatformEvent](2)

	p.RequestCloseEvent()
	p.primary.queueEvent(PlatformEvent{Type: EventTypeFocus})
	p.primary.queueEvent(PlatformEvent{Type: EventTypeExpose})

	// The first close event was dropped when the queue overflowed.
	p.RequestCloseEvent()

	closes := 0
	for {
		event := p.PollEvents()
		if event.Type == EventTypeNone {
			break
		}
		if event.Type == EventTypeClose {
			closes++
		}
	}
	if closes != 1 {
		t.Fatalf("close events = %d, want 1", closes)
	}
}

func TestCloseWindowPrimaryKeepsFlagOnlyBehavior(t *testing.T) {
	p, _ := newRecordedPlatform()
	p.conn.eventQ = newEventQueue()
	p.CloseWindow()
	if !p.ShouldClose() {
		t.Fatal("ShouldClose = false after CloseWindow")
	}
	if event := p.PollEvents(); event.Type != EventTypeNone {
		t.Fatalf("event = %v, want none", event.Type)
	}
}
