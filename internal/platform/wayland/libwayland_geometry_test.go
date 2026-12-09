//go:build linux

package wayland

import "testing"

// TestWindowGeometryFollowsRequestedSize pins the fix for #608: after a
// client-side resize of a floating window, the window geometry must carry the
// new size. Before, the geometry only ever came from the last configure, so
// the compositor kept the old size and sent it back with its next configure.
func TestWindowGeometryFollowsRequestedSize(t *testing.T) {
	h := &LibwaylandHandle{}
	if _, _, _, _, ok := h.windowGeometry(); ok {
		t.Fatal("windowGeometry reported a size before any configure or request")
	}

	h.configuredW, h.configuredH = 960, 540 // first configure
	assertGeometry(t, h, "after the configure", 0, 0, 960, 540)

	h.setRequestedContentSize(720, 400) // RequestSize(720, 400)
	assertGeometry(t, h, "after RequestSize", 0, 0, 720, 400)
}

// TestWindowGeometryCSD checks the geometry with client-side decorations in
// each state, as xdgSurfaceConfigureCb sent it before windowGeometry was
// split out of it.
func TestWindowGeometryCSD(t *testing.T) {
	painter := DefaultCSDPainter{}
	tbH := int32(painter.TitleBarHeight())
	h := &LibwaylandHandle{
		csdActive:   true,
		csdPainter:  painter,
		csdContentW: 720,
		csdContentH: 400,
		configuredW: 1920,
		configuredH: 1080,
	}
	assertGeometry(t, h, "normal", 0, 0, 720, 400)

	h.csdState.Maximized = true
	assertGeometry(t, h, "maximized", 0, -tbH, 720, 400+tbH)

	h.csdState.Fullscreen = true
	assertGeometry(t, h, "fullscreen", 0, 0, 1920, 1080)
}

func assertGeometry(t *testing.T, h *LibwaylandHandle, when string, wantX, wantY, wantW, wantH int32) {
	t.Helper()
	x, y, w, ht, ok := h.windowGeometry()
	if !ok || x != wantX || y != wantY || w != wantW || ht != wantH {
		t.Errorf("%s: windowGeometry = (%d, %d, %d, %d, ok %v), want (%d, %d, %d, %d, ok true)",
			when, x, y, w, ht, ok, wantX, wantY, wantW, wantH)
	}
}
