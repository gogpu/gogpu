package gogpu

import (
	"bytes"
	"testing"

	"github.com/gogpu/gogpu/gmath"
)

// RenderToImage called while a window frame is active (inside OnDraw, where
// Renderer.currentSurface points at the window) must still draw into its
// off-screen texture. It used to swap only Renderer.primary, so draws went to
// the window and the returned image was all zeros.
func TestRenderToImageInsideActiveFrame(t *testing.T) {
	r, err := NewHeadlessRenderer()
	if err != nil {
		t.Skipf("headless renderer unavailable: %v", err)
	}
	t.Cleanup(func() {
		r.Destroy()
		r.ReleaseInstance()
	})

	draw := func(dc *Context) {
		dc.ClearColor(gmath.Hex(0x3366CC))
	}
	want, err := r.RenderToImage(8, 8, draw)
	if err != nil {
		t.Fatalf("RenderToImage outside a frame: %v", err)
	}

	// Simulate OnDraw: a window surface is the active one.
	window := &RenderTarget{renderer: r, width: 8, height: 8, format: r.surfaceFormat}
	r.currentSurface = window
	got, err := r.RenderToImage(8, 8, draw)
	if err != nil {
		t.Fatalf("RenderToImage inside a frame: %v", err)
	}
	if r.currentSurface != window {
		t.Error("RenderToImage did not restore the active surface")
	}
	r.currentSurface = nil

	if !bytes.Equal(got.Pix, want.Pix) {
		t.Fatalf("image rendered inside a frame differs from one rendered outside: first pixel %v, want %v",
			got.Pix[:4], want.Pix[:4])
	}
}
