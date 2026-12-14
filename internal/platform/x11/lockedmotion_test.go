//go:build linux

package x11

import "testing"

// TestLockedMotionDeltaAtFractionalScale verifies #623: in locked mode the
// pointer position is compared with the centre in physical pixels and only
// the resulting displacement is converted to logical units.
func TestLockedMotionDeltaAtFractionalScale(t *testing.T) {
	const (
		logicalDeltaX = 24.0
		logicalDeltaY = -16.0
	)
	for _, scale := range []float64{1.0, 1.25, 1.5, 2.0} {
		p, rec := newRecordedPlatform()
		p.scaleFactor = scale
		w := p.primary
		w.width = int(200 * scale)
		w.height = int(160 * scale)
		w.cursorMode = 1
		w.cursorGrabbed = true
		w.cursorCenterX = int16(w.width / 2)
		w.cursorCenterY = int16(w.height / 2)

		// The pointer moved by the logical delta from the centre, reported
		// by X11 in physical pixels.
		evX := int16(float64(w.cursorCenterX) + logicalDeltaX*scale)
		evY := int16(float64(w.cursorCenterY) + logicalDeltaY*scale)
		p.handleMotionNotify(w, &MotionNotifyEvent{EventX: evX, EventY: evY})

		events := popPointer(w)
		if len(events) != 1 {
			t.Fatalf("scale %v: got %d pointer events, want 1", scale, len(events))
		}
		ev := events[0]
		if ev.DeltaX != logicalDeltaX || ev.DeltaY != logicalDeltaY {
			t.Errorf("scale %v: delta %v,%v, want %v,%v",
				scale, ev.DeltaX, ev.DeltaY, logicalDeltaX, logicalDeltaY)
		}
		if sent := rec.take(); len(sent) != 24 || sent[0] != OpcodeWarpPointer {
			t.Errorf("scale %v: locked motion sent %v, want one WarpPointer", scale, sent)
		}

		// The warp-back MotionNotify at the centre is not motion.
		p.handleMotionNotify(w, &MotionNotifyEvent{EventX: w.cursorCenterX, EventY: w.cursorCenterY})
		if events := popPointer(w); len(events) != 0 {
			t.Errorf("scale %v: warp-back reported %+v", scale, events)
		}
	}
}
