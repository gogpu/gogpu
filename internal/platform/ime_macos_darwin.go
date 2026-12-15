//go:build darwin

package platform

import (
	"log"
	"math"
	"os"
	"unicode/utf8"

	"github.com/gogpu/gogpu/internal/platform/darwin"
	"github.com/gogpu/gpucontext"
)

func imeTracef(format string, args ...any) {
	if os.Getenv("GOGPU_IME_TRACE") == "1" {
		log.Printf("[IME native] "+format, args...)
	}
}

// IMECapabilities reports the operations implemented by the AppKit backend.
func (w *darwinWindow) IMECapabilities() gpucontext.IMECapabilities {
	if w == nil || w.window == nil || !darwin.ViewSupportsTextInput(w.window.ContentView()) {
		return 0
	}
	return DefaultIMECapabilities()
}

func (w *darwinWindow) imeEnabled() bool {
	if w == nil {
		return false
	}
	w.imeMu.Lock()
	if w.imeDestroyed {
		w.imeMu.Unlock()
		return false
	}
	enabled := w.ime.enabled
	w.imeMu.Unlock()
	return enabled
}

func (w *darwinWindow) SetIMEEnabled(enabled bool) {
	imeTracef("SetIMEEnabled requested=%v", enabled)
	if w == nil {
		return
	}
	w.imeMu.Lock()
	if w.imeDestroyed {
		w.imeMu.Unlock()
		return
	}
	if enabled && (w.window == nil || !darwin.ViewSupportsTextInput(w.window.ContentView())) {
		w.imeMu.Unlock()
		imeTracef("enable rejected: native view does not support text input")
		return
	}
	if enabled && imeContentIsSensitive(w.ime.purpose, w.ime.hints) {
		enabled = false
	}
	imeTracef("SetIMEEnabled effective=%v", enabled)
	wasEnabled := w.ime.enabled
	canceled := w.ime.setEnabled(enabled)
	w.imeMu.Unlock()

	if enabled {
		darwin.WakeEventLoop()
		return
	}
	if canceled {
		w.queueEvent(Event{WindowID: w.id, Type: EventIMECanceled})
	}
	if wasEnabled {
		w.queueEvent(Event{WindowID: w.id, Type: EventIMEDisabled})
	}
	if canceled || wasEnabled {
		darwin.WakeEventLoop()
	}
}

func (w *darwinWindow) SetIMECursorArea(area gpucontext.IMECursorArea) {
	if w == nil || !validIMECursorArea(area) {
		return
	}
	w.imeMu.Lock()
	if w.imeDestroyed {
		w.imeMu.Unlock()
		return
	}
	w.ime.area = area
	w.imeMu.Unlock()
	darwin.WakeEventLoop()
}

func (w *darwinWindow) SetIMEContentType(purpose gpucontext.ContentPurpose, hints gpucontext.ContentHint) {
	if w == nil {
		return
	}
	w.imeMu.Lock()
	if w.imeDestroyed {
		w.imeMu.Unlock()
		return
	}
	w.ime.purpose = purpose
	w.ime.hints = hints
	sensitive := imeContentIsSensitive(purpose, hints)
	enabled := w.ime.enabled
	w.imeMu.Unlock()
	if enabled && sensitive {
		w.SetIMEEnabled(false)
	}
}

// SetIMESurroundingText is a no-op until AppKit ranges can be mapped to the
// application's caret. The surrounding-text capability is not advertised.
func (w *darwinWindow) SetIMESurroundingText(_ gpucontext.IMESurroundingText) {}

func (w *darwinWindow) CancelIME() {
	if w == nil {
		return
	}
	w.imeMu.Lock()
	if w.imeDestroyed {
		w.imeMu.Unlock()
		return
	}
	canceled := w.ime.unmark()
	w.imeMu.Unlock()
	if !canceled {
		return
	}
	w.queueEvent(Event{WindowID: w.id, Type: EventIMECanceled})
	darwin.WakeEventLoop()
}

func (w *darwinWindow) handleIMEKeyDown(view darwin.ID, event darwin.ID) bool {
	if w == nil || event == 0 {
		return false
	}
	w.imeMu.Lock()
	w.imeKey.begin(w.ime.marked)
	w.imeMu.Unlock()
	// This callback is reached on AppKit's main thread. Deferring the
	// input-context invalidation to this boundary keeps controller methods
	// safe when widgets update IME state from a render/worker goroutine.
	w.flushNativeIMEReset(view)
	w.applyMacIMEArea(view)
	darwin.InvalidateInputContext(view)
	imeTracef("interpretKeyEvents begin")
	darwin.InterpretKeyEvent(view, event)
	imeTracef("interpretKeyEvents end")
	w.flushNativeIMEReset(view)
	w.imeMu.Lock()
	consumed := w.imeKey.consumed
	w.imeMu.Unlock()
	return consumed
}

// A command forwarded by the input method ends any uncommitted preedit. A
// command after a commit belongs to the same key and must remain consumed.
func (w *darwinWindow) handleMacIMECommand() {
	w.imeMu.Lock()
	forward := w.imeKey.command()
	canceled := forward && w.ime.unmark()
	w.imeMu.Unlock()
	if canceled {
		w.queueEvent(Event{WindowID: w.id, Type: EventIMECanceled})
	}
}

func (w *darwinWindow) flushNativeIMEReset(view darwin.ID) {
	if w == nil {
		return
	}
	w.imeMu.Lock()
	reset := w.ime.nativeNeedsUnmark
	w.ime.nativeNeedsUnmark = false
	w.imeMu.Unlock()
	if reset {
		darwin.UnmarkText(view)
	}
}

func (w *darwinWindow) applyMacIMEArea(view darwin.ID) {
	if w == nil {
		return
	}
	w.imeMu.Lock()
	area := w.ime.area
	w.imeMu.Unlock()
	darwin.SetTextInputCursorArea(view, area.X, area.Y)
}

func (w *darwinWindow) handleMacSetMarkedText(text darwin.ID, selectedLocation, selectedLength,
	_, _ uintptr) {
	if w == nil {
		return
	}
	value := darwin.ObjectString(text)
	w.imeMu.Lock()
	if w.imeDestroyed || !w.ime.enabled || imeContentIsSensitive(w.ime.purpose, w.ime.hints) {
		w.imeMu.Unlock()
		return
	}
	imeTracef("setMarkedText text=%q selection=%d:%d", value, selectedLocation, selectedLength)
	w.imeKey.mark()
	started, composition := w.ime.setMarked(value, selectedLocation, selectedLength)
	w.imeMu.Unlock()
	w.applyMacIMEAreaForWindow()
	if !composition.IsValid() {
		return
	}
	if started {
		w.queueEvent(Event{WindowID: w.id, Type: EventIMECompositionStart})
	}
	w.queueEvent(Event{
		WindowID: w.id,
		Type:     EventIMECompositionUpdate,
		Payload:  &EventPayload{IME: &IMEEvent{State: composition}},
	})
}

func (w *darwinWindow) applyMacIMEAreaForWindow() {
	if w == nil || w.window == nil {
		return
	}
	w.applyMacIMEArea(w.window.ContentView())
}

func (w *darwinWindow) handleMacInsertText(text darwin.ID, _, _ uintptr) bool {
	if w == nil {
		return false
	}
	value := darwin.ObjectString(text)
	if macIMEControlInsert(value) {
		return false
	}
	w.imeMu.Lock()
	if w.imeDestroyed || !w.ime.enabled || imeContentIsSensitive(w.ime.purpose, w.ime.hints) {
		w.imeMu.Unlock()
		return false
	}
	imeTracef("insertText text=%q", value)
	wasMarked := w.ime.insert(value)
	if wasMarked {
		if value == "" {
			w.imeKey.mark()
		} else {
			w.imeKey.commit()
		}
	}
	imeTracef("insertText previousMarked=%v", wasMarked)
	w.imeMu.Unlock()

	if wasMarked {
		if value == "" {
			// An empty native insert clears a marked range without committing
			// text. Report cancellation so consumers discard their preedit.
			w.queueEvent(Event{WindowID: w.id, Type: EventIMECanceled})
			return true
		}
		// NSTextInputClient's insertText: is the one committed-text path. It is
		// delivered exactly once and is never duplicated as EventChar.
		w.queueEvent(Event{
			WindowID: w.id,
			Type:     EventIMECompositionEnd,
			Payload:  &EventPayload{IME: &IMEEvent{Committed: value}},
		})
		return true
	}
	// AppKit also uses insertText: for ordinary text while IME is enabled.
	// Preserve the public EventChar stream for that non-composition path.
	w.dispatchMacInsertedText(value)
	return true
}

func (w *darwinWindow) dispatchMacInsertedText(value string) {
	// Command shortcuts are key events. Drop text that arrives while Command
	// is held, matching dispatchCharacters in the IME-off path.
	if w.modifiers&gpucontext.ModSuper != 0 {
		return
	}
	if !utf8.ValidString(value) {
		return
	}
	for _, r := range value {
		if r >= 0xF700 && r <= 0xF8FF {
			continue
		}
		if r >= 32 && r != 127 {
			w.queueEvent(Event{WindowID: w.id, Type: EventChar, Char: r})
		}
	}
}

func (w *darwinWindow) handleMacUnmarkText() {
	if w == nil {
		return
	}
	w.imeMu.Lock()
	if w.imeDestroyed || !w.ime.enabled {
		w.imeMu.Unlock()
		return
	}
	canceled := w.ime.unmark()
	// The native callback itself already unmarked NSTextView; avoid scheduling
	// another native reset while retaining the public cancellation event.
	w.ime.nativeNeedsUnmark = false
	w.imeMu.Unlock()
	if canceled {
		w.queueEvent(Event{WindowID: w.id, Type: EventIMECanceled})
	}
}

func validIMECursorArea(area gpucontext.IMECursorArea) bool {
	return area.X >= 0 && area.Y >= 0 && area.Width >= 0 && area.Height >= 0 &&
		!math.IsNaN(area.X) && !math.IsNaN(area.Y) &&
		!math.IsNaN(area.Width) && !math.IsNaN(area.Height) &&
		!math.IsInf(area.X, 0) && !math.IsInf(area.Y, 0) &&
		!math.IsInf(area.Width, 0) && !math.IsInf(area.Height, 0)
}

// Forward the v2 controller/provider methods through PlatformWindow, which
// deliberately remains source-compatible with existing implementations.
func (dw *darwinPlatformWindow) IMECapabilities() gpucontext.IMECapabilities {
	if dw != nil && dw.owner != nil {
		return dw.owner.IMECapabilities()
	}
	return 0
}

func (dw *darwinPlatformWindow) SetIMEEnabled(enabled bool) {
	if dw != nil && dw.owner != nil {
		dw.owner.SetIMEEnabled(enabled)
	}
}

func (dw *darwinPlatformWindow) SetIMECursorArea(area gpucontext.IMECursorArea) {
	if dw != nil && dw.owner != nil {
		dw.owner.SetIMECursorArea(area)
	}
}

func (dw *darwinPlatformWindow) SetIMEContentType(purpose gpucontext.ContentPurpose, hints gpucontext.ContentHint) {
	if dw != nil && dw.owner != nil {
		dw.owner.SetIMEContentType(purpose, hints)
	}
}

func (dw *darwinPlatformWindow) SetIMESurroundingText(text gpucontext.IMESurroundingText) {
	if dw != nil && dw.owner != nil {
		dw.owner.SetIMESurroundingText(text)
	}
}

func (dw *darwinPlatformWindow) CancelIME() {
	if dw != nil && dw.owner != nil {
		dw.owner.CancelIME()
	}
}

var _ gpucontext.IMEController = (*darwinWindow)(nil)
var _ gpucontext.IMEController = (*darwinPlatformWindow)(nil)
