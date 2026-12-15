package gogpu

import (
	"testing"

	"github.com/gogpu/gogpu/internal/platform"
	"github.com/gogpu/gpucontext"
)

// layoutTextEvent boxes layout text for a synthetic key event.
func layoutTextEvent(s string) *platform.EventPayload {
	if s == "" {
		return nil
	}
	return &platform.EventPayload{LayoutText: s}
}

// TestLayoutText_OptionAsMeta pins the Option-as-Meta pair: with Option held,
// LayoutText is the Option-less layout character and ModAlt stays in Mods.
// Option+Shift+"," on a Spanish layout gives ";" with ModAlt|ModShift.
func TestLayoutText_OptionAsMeta(t *testing.T) {
	app := newTestApp()
	id := platform.NewWindowID()
	w := addTestWindow(app, id)

	var got gpucontext.KeyEvent
	var windowMods gpucontext.Modifiers
	app.eventSource.OnKeyPress(func(ev gpucontext.KeyEvent) { got = ev })
	w.SetOnKeyPress(func(_ gpucontext.Key, mods gpucontext.Modifiers) { windowMods = mods })

	want := gpucontext.KeyEvent{
		Key:        gpucontext.KeySemicolon,
		Mods:       gpucontext.ModAlt | gpucontext.ModShift,
		Pressed:    true,
		LayoutText: ";",
	}
	ke := app.dispatchKeyEvent(&platform.Event{
		WindowID: id,
		Type:     platform.EventKeyDown,
		Key:      gpucontext.KeySemicolon,
		Mods:     gpucontext.ModAlt | gpucontext.ModShift,
		Payload:  layoutTextEvent(";"),
	}, true)

	if got != want {
		t.Errorf("EventSource KeyEvent = %+v, want %+v", got, want)
	}
	if ke != want {
		t.Errorf("delivered KeyEvent = %+v, want %+v", ke, want)
	}
	if windowMods != gpucontext.ModAlt|gpucontext.ModShift {
		t.Errorf("window callback mods = %v, want ModAlt|ModShift", windowMods)
	}
}

// TestLayoutText_ControlText pins Enter, Tab and Escape as layout text that
// the layout assigns ("\r", "\t", "\x1b"), delivered on the press; a release
// never carries LayoutText even if the platform event had one.
func TestLayoutText_ControlText(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  gpucontext.Key
		text string
	}{
		{"Enter", gpucontext.KeyEnter, "\r"},
		{"Tab", gpucontext.KeyTab, "\t"},
		{"Escape", gpucontext.KeyEscape, "\x1b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := newTestApp()
			id := platform.NewWindowID()
			addTestWindow(app, id)

			var got gpucontext.KeyEvent
			app.eventSource.OnKeyPress(func(ev gpucontext.KeyEvent) { got = ev })

			app.dispatchKeyEvent(&platform.Event{
				WindowID: id,
				Type:     platform.EventKeyDown,
				Key:      tc.key,
				Payload:  layoutTextEvent(tc.text),
			}, true)
			if got.LayoutText != tc.text || !got.Pressed || got.Key != tc.key {
				t.Errorf("press KeyEvent = %+v, want %v with LayoutText %q", got, tc.key, tc.text)
			}

			var released gpucontext.KeyEvent
			app.eventSource.OnKeyRelease(func(ev gpucontext.KeyEvent) { released = ev })
			app.dispatchKeyEvent(&platform.Event{
				WindowID: id,
				Type:     platform.EventKeyUp,
				Key:      tc.key,
				Payload:  layoutTextEvent(tc.text),
			}, false)
			if released.Pressed || released.LayoutText != "" {
				t.Errorf("release KeyEvent = %+v, want Pressed=false and empty LayoutText", released)
			}
		})
	}
}

// TestLayoutText_NoDuplicateDelivery: one press reaches the EventSource
// listener once and the input-event queue once, with the same KeyEvent.
func TestLayoutText_NoDuplicateDelivery(t *testing.T) {
	app := newTestApp()
	id := platform.NewWindowID()
	addTestWindow(app, id)

	calls := 0
	var got gpucontext.KeyEvent
	app.eventSource.OnKeyPress(func(ev gpucontext.KeyEvent) {
		calls++
		got = ev
	})

	app.classifyEvent(&platform.Event{
		WindowID: id,
		Type:     platform.EventKeyDown,
		Key:      gpucontext.KeySemicolon,
		Mods:     gpucontext.ModAlt | gpucontext.ModShift,
		Payload:  layoutTextEvent(";"),
	}, nil, nil)

	if calls != 1 {
		t.Errorf("EventSource callback called %d times, want 1", calls)
	}
	if len(app.inputEvents) != 1 {
		t.Fatalf("input-event queue has %d events, want 1", len(app.inputEvents))
	}
	queued, ok := app.inputEvents[0].(gpucontext.KeyEvent)
	if !ok {
		t.Fatalf("queued event %T, want gpucontext.KeyEvent", app.inputEvents[0])
	}
	if queued != got {
		t.Errorf("queued KeyEvent = %+v, callback got %+v; want the same event", queued, got)
	}
	if queued.LayoutText != ";" || queued.Mods != gpucontext.ModAlt|gpucontext.ModShift || !queued.Pressed {
		t.Errorf("queued KeyEvent = %+v, want LayoutText \";\" with ModAlt|ModShift", queued)
	}
}
