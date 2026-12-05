//go:build linux

package wayland

import (
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"unsafe"

	"github.com/go-webgpu/goffi/ffi"
)

// wl_output is bound at version 2 at most: version 2 brings scale and done,
// and version 4's name and description events would need listeners too.
const outputBindVersion = 2

// wlOutputModeCurrent is wl_output.mode's flag for the output's current mode.
const wlOutputModeCurrent = 0x1

// outputMode is a wl_output's mode, in device pixels before its transform,
// the transform, and its integer scale.
type outputMode struct {
	width, height int32
	transform     int32
	scale         int32
}

// size answers the mode as the screen shows it: a transform that turns it a
// quarter swaps the width and height.
func (m outputMode) size() (width, height int32) {
	if m.transform%2 == 1 { // 90, 270 and their flipped forms
		return m.height, m.width
	}
	return m.width, m.height
}

// outputState is what a wl_output tells about itself: its current mode, and
// the update wl_output.done applies.
type outputState struct {
	name    uint32 // the global's name, which global_remove names
	version uint32 // the version bound: below 2, no done follows an update

	current, pending outputMode
}

// outputTracker is what each wl_output tells about itself and which of them
// the surface is on.
type outputTracker struct {
	mu sync.Mutex
	// outputs are the bound wl_output proxies.
	outputs map[uintptr]*outputState
	// entered are the outputs the surface is on, the one it entered last at
	// the end.
	entered []uintptr
}

// add records a wl_output proxy bound from global name at version.
func (t *outputTracker) add(proxy uintptr, name, version uint32) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.outputs == nil {
		t.outputs = map[uintptr]*outputState{}
	}
	mode := outputMode{scale: 1}
	t.outputs[proxy] = &outputState{name: name, version: version, current: mode, pending: mode}
}

// remove forgets the output of global name, which the surface leaves, and
// answers its proxy, 0 for a global that is no output.
func (t *outputTracker) remove(name uint32) uintptr {
	t.mu.Lock()
	defer t.mu.Unlock()
	for proxy, output := range t.outputs {
		if output.name == name {
			delete(t.outputs, proxy)
			t.entered = slices.DeleteFunc(t.entered, func(entered uintptr) bool { return entered == proxy })
			return proxy
		}
	}
	return 0
}

// update changes proxy's pending mode with change, and applies it at once
// for an output bound below version 2, which sends no done after it. It
// answers whether it applied the mode.
func (t *outputTracker) update(proxy uintptr, change func(*outputMode)) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	output := t.outputs[proxy]
	if output == nil {
		return false
	}
	change(&output.pending)
	if output.version >= 2 {
		return false
	}
	output.current = output.pending
	return true
}

// done applies proxy's pending mode.
func (t *outputTracker) done(proxy uintptr) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if output := t.outputs[proxy]; output != nil {
		output.current = output.pending
	}
}

// enter records that the surface entered proxy, the output it is on from now.
func (t *outputTracker) enter(proxy uintptr) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.entered = slices.DeleteFunc(t.entered, func(entered uintptr) bool { return entered == proxy })
	t.entered = append(t.entered, proxy)
}

// leave records that the surface left proxy: it is on the newest output it
// entered and is still on.
func (t *outputTracker) leave(proxy uintptr) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.entered = slices.DeleteFunc(t.entered, func(entered uintptr) bool { return entered == proxy })
}

// current answers the size in device pixels and the integer scale of the
// output the surface entered last and is still on, and false before it
// entered one or while that output's mode is unknown.
func (t *outputTracker) current() (width, height, scale int, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.entered) == 0 {
		return 0, 0, 0, false
	}
	output := t.outputs[t.entered[len(t.entered)-1]]
	if output == nil {
		return 0, 0, 0, false
	}
	w, h := output.current.size()
	if w <= 0 || h <= 0 {
		return 0, 0, 0, false
	}
	return int(w), int(h), int(max(output.current.scale, 1)), true
}

// proxies answers every bound output proxy.
func (t *outputTracker) proxies() []uintptr {
	t.mu.Lock()
	defer t.mu.Unlock()
	proxies := make([]uintptr, 0, len(t.outputs))
	for proxy := range t.outputs {
		proxies = append(proxies, proxy)
	}
	return proxies
}

// The listeners of the output registry, the outputs and the surface, made
// once, and the handle each registry, output and surface proxy belongs to.
var (
	outputListenersOnce    sync.Once
	outputRegistryListener [2]uintptr // global, global_remove
	outputListener         [4]uintptr // geometry, mode, done, scale
	outputSurfaceListener  [2]uintptr // enter, leave
	outputHandlesMu        sync.Mutex
	outputHandlesByProxy   = map[uintptr]*LibwaylandHandle{}
)

func initOutputListeners() {
	outputListenersOnce.Do(func() {
		outputRegistryListener[0] = ffi.NewCallback(outputRegistryGlobalCb)
		outputRegistryListener[1] = ffi.NewCallback(outputRegistryGlobalRemoveCb)
		outputListener[0] = ffi.NewCallback(outputGeometryCb)
		outputListener[1] = ffi.NewCallback(outputModeCb)
		outputListener[2] = ffi.NewCallback(outputDoneCb)
		outputListener[3] = ffi.NewCallback(outputScaleCb)
		outputSurfaceListener[0] = ffi.NewCallback(outputSurfaceEnterCb)
		outputSurfaceListener[1] = ffi.NewCallback(outputSurfaceLeaveCb)
	})
}

// TrackOutputs binds every wl_output on the connection, through a registry
// of its own, and follows the outputs the surface enters and leaves, so
// SurfaceOutput answers the one it entered last. changed is called inside
// the dispatch of the compositor's events each time that may change what
// SurfaceOutput or FractionalScale answers. Call it before the surface is
// first mapped: a compositor tells which outputs a surface enters as it maps
// it.
func (h *LibwaylandHandle) TrackOutputs(changed func()) error {
	if h.outputInterface == nil {
		return fmt.Errorf("wayland: wl_output_interface not found")
	}
	initOutputListeners()
	h.outputChanged = changed

	registry, err := h.newQueuedRegistry()
	if err != nil {
		return fmt.Errorf("wayland: output registry: %w", err)
	}
	h.outputRegistry = registry
	outputHandlesMu.Lock()
	outputHandlesByProxy[registry] = h
	outputHandlesByProxy[h.surface] = h
	outputHandlesMu.Unlock()

	if err := h.addListener(registry, uintptr(unsafe.Pointer(&outputRegistryListener[0]))); err != nil {
		return fmt.Errorf("wayland: add output registry listener: %w", err)
	}
	if err := h.addListener(h.surface, uintptr(unsafe.Pointer(&outputSurfaceListener[0]))); err != nil {
		return fmt.Errorf("wayland: add surface listener: %w", err)
	}
	if err := h.flush(); err != nil {
		return err
	}
	// The first roundtrip delivers the globals, binding the outputs; the
	// second their geometry, mode, scale and done.
	if err := h.roundtrip(); err != nil {
		return err
	}
	return h.roundtrip()
}

// SurfaceOutput answers the size in device pixels and the integer scale of
// the output the surface entered last and is still on, and false before it
// entered one, before TrackOutputs, or while the output's mode is unknown.
func (h *LibwaylandHandle) SurfaceOutput() (width, height, scale int, ok bool) {
	return h.outputs.current()
}

// destroyOutputs destroys the output registry and every output it bound.
func (h *LibwaylandHandle) destroyOutputs() {
	if h.outputRegistry == 0 {
		return
	}
	outputHandlesMu.Lock()
	delete(outputHandlesByProxy, h.outputRegistry)
	delete(outputHandlesByProxy, h.surface)
	proxies := h.outputs.proxies()
	for _, proxy := range proxies {
		delete(outputHandlesByProxy, proxy)
	}
	outputHandlesMu.Unlock()
	for _, proxy := range proxies {
		h.proxyDestroy(proxy)
	}
	h.proxyDestroy(h.outputRegistry)
	h.outputRegistry = 0
	h.outputChanged = nil
}

// notifyOutputChanged calls the function TrackOutputs was given, if any.
func (h *LibwaylandHandle) notifyOutputChanged() {
	if changed := h.outputChanged; changed != nil {
		changed()
	}
}

// outputHandle answers the handle proxy belongs to, nil for none.
func outputHandle(proxy uintptr) *LibwaylandHandle {
	outputHandlesMu.Lock()
	defer outputHandlesMu.Unlock()
	return outputHandlesByProxy[proxy]
}

func outputRegistryGlobalCb(_, registry uintptr, name uint32, iface uintptr, version uint32) {
	h := outputHandle(registry)
	if h == nil || cstrToString(iface) != InterfaceWlOutput {
		return
	}
	version = min(version, outputBindVersion)
	proxy, err := h.bindGlobal(registry, name, h.outputInterface, version)
	if err != nil {
		slog.Warn("wayland: bind wl_output failed", "err", err)
		return
	}
	h.outputs.add(proxy, name, version)
	outputHandlesMu.Lock()
	outputHandlesByProxy[proxy] = h
	outputHandlesMu.Unlock()
	if err := h.addListener(proxy, uintptr(unsafe.Pointer(&outputListener[0]))); err != nil {
		slog.Warn("wayland: add wl_output listener failed", "err", err)
	}
}

func outputRegistryGlobalRemoveCb(_, registry uintptr, name uint32) {
	h := outputHandle(registry)
	if h == nil {
		return
	}
	proxy := h.outputs.remove(name)
	if proxy == 0 {
		return
	}
	outputHandlesMu.Lock()
	delete(outputHandlesByProxy, proxy)
	outputHandlesMu.Unlock()
	h.proxyDestroy(proxy)
	h.notifyOutputChanged()
}

func outputGeometryCb(_, output uintptr, _, _, _, _, _ int32, _, _ uintptr, transform int32) {
	if h := outputHandle(output); h != nil {
		if h.outputs.update(output, func(m *outputMode) { m.transform = transform }) {
			h.notifyOutputChanged()
		}
	}
}

func outputModeCb(_, output uintptr, flags uint32, width, height, _ int32) {
	if flags&wlOutputModeCurrent == 0 {
		return
	}
	if h := outputHandle(output); h != nil {
		applied := h.outputs.update(output, func(m *outputMode) {
			m.width = width
			m.height = height
		})
		if applied {
			h.notifyOutputChanged()
		}
	}
}

func outputDoneCb(_, output uintptr) {
	if h := outputHandle(output); h != nil {
		h.outputs.done(output)
		h.notifyOutputChanged()
	}
}

func outputScaleCb(_, output uintptr, factor int32) {
	if h := outputHandle(output); h != nil {
		if h.outputs.update(output, func(m *outputMode) { m.scale = factor }) {
			h.notifyOutputChanged()
		}
	}
}

func outputSurfaceEnterCb(_, surface, output uintptr) {
	if h := outputHandle(surface); h != nil {
		h.outputs.enter(output)
		h.notifyOutputChanged()
	}
}

func outputSurfaceLeaveCb(_, surface, output uintptr) {
	if h := outputHandle(surface); h != nil {
		h.outputs.leave(output)
		h.notifyOutputChanged()
	}
}
