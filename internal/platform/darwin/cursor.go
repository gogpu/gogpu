//go:build darwin

package darwin

import (
	"errors"
	"sync"
	"unsafe"

	"github.com/go-webgpu/goffi/ffi"
	"github.com/go-webgpu/goffi/types"
)

// ErrCursorControlUnavailable reports that the CoreGraphics cursor functions
// could not be loaded.
var ErrCursorControlUnavailable = errors.New("darwin: CoreGraphics cursor functions not loaded")

// cursorCG holds the CoreGraphics symbols for the locked cursor mode.
var cursorCG struct {
	once sync.Once
	err  error

	associate unsafe.Pointer // CGAssociateMouseAndMouseCursorPosition
	warp      unsafe.Pointer // CGWarpMouseCursorPosition

	cifAssociate *types.CallInterface // (boolean_t) -> CGError
	cifWarp      *types.CallInterface // (CGPoint) -> CGError
}

func initCursorCG() error {
	cursorCG.once.Do(func() {
		cursorCG.err = loadCursorCG()
	})
	return cursorCG.err
}

func loadCursorCG() error {
	lib, err := ffi.LoadLibrary("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics")
	if err != nil {
		return errors.Join(ErrCursorControlUnavailable, err)
	}
	if cursorCG.associate, err = ffi.GetSymbol(lib, "CGAssociateMouseAndMouseCursorPosition"); err != nil {
		return errors.Join(ErrCursorControlUnavailable, err)
	}
	if cursorCG.warp, err = ffi.GetSymbol(lib, "CGWarpMouseCursorPosition"); err != nil {
		return errors.Join(ErrCursorControlUnavailable, err)
	}

	cursorCG.cifAssociate = &types.CallInterface{}
	err = ffi.PrepareCallInterface(cursorCG.cifAssociate, types.DefaultCall,
		types.SInt32TypeDescriptor, []*types.TypeDescriptor{types.UInt32TypeDescriptor})
	if err != nil {
		return err
	}
	// CGPoint is two doubles, the layout of NSPoint.
	cursorCG.cifWarp = &types.CallInterface{}
	return ffi.PrepareCallInterface(cursorCG.cifWarp, types.DefaultCall,
		types.SInt32TypeDescriptor, []*types.TypeDescriptor{nsPointType})
}

// AssociateMouseAndCursor calls CGAssociateMouseAndMouseCursorPosition.
// With associated false, mouse motion no longer moves the cursor, but mouse
// events keep reporting it in their deltaX/deltaY: the locked cursor mode.
func AssociateMouseAndCursor(associated bool) error {
	if err := initCursorCG(); err != nil {
		return err
	}
	var arg uint32
	if associated {
		arg = 1
	}
	var result int32
	args := [1]unsafe.Pointer{unsafe.Pointer(&arg)}
	if _, err := ffi.CallFunction(cursorCG.cifAssociate, cursorCG.associate,
		unsafe.Pointer(&result), args[:]); err != nil {
		return err
	}
	if result != 0 {
		return errors.New("darwin: CGAssociateMouseAndMouseCursorPosition failed")
	}
	return nil
}

// WarpCursor moves the cursor to p, in global display coordinates: points
// with the origin at the top-left corner of the primary display (see
// CocoaToGlobal). No mouse event is generated.
func WarpCursor(p NSPoint) error {
	if err := initCursorCG(); err != nil {
		return err
	}
	var result int32
	args := [1]unsafe.Pointer{unsafe.Pointer(&p)}
	if _, err := ffi.CallFunction(cursorCG.cifWarp, cursorCG.warp,
		unsafe.Pointer(&result), args[:]); err != nil {
		return err
	}
	if result != 0 {
		return errors.New("darwin: CGWarpMouseCursorPosition failed")
	}
	return nil
}

// HideCursor hides the cursor ([NSCursor hide]). Hides are counted: each
// needs its UnhideCursor.
func HideCursor() {
	if c := GetClass("NSCursor"); c != 0 {
		c.Send(RegisterSelector("hide"))
	}
}

// UnhideCursor balances one HideCursor ([NSCursor unhide]).
func UnhideCursor() {
	if c := GetClass("NSCursor"); c != 0 {
		c.Send(RegisterSelector("unhide"))
	}
}

// MouseLocation returns the cursor position in Cocoa screen coordinates
// ([NSEvent mouseLocation]: points, origin at the bottom-left corner of the
// primary display).
func MouseLocation() NSPoint {
	initSelectors()
	initClasses()
	return ID(classes.NSEvent).GetPoint(RegisterSelector("mouseLocation"))
}

// CocoaToGlobal converts a point in Cocoa screen coordinates (bottom-left
// origin) to the global display coordinates of CoreGraphics (top-left
// origin), against the height of the primary display: the first entry of
// [NSScreen screens], whose frame origin is (0, 0).
func CocoaToGlobal(p NSPoint) NSPoint {
	initSelectors()
	initClasses()
	screens := classes.NSScreen.Send(selectors.screens)
	if screens.IsNil() {
		return p
	}
	primary := screens.Send(RegisterSelector("firstObject"))
	if primary.IsNil() {
		return p
	}
	return NSPoint{X: p.X, Y: primary.GetRect(selectors.frame).Size.Height - p.Y}
}

// GetMouseDelta returns the motion of a mouse moved or dragged NSEvent
// ([NSEvent deltaX], [NSEvent deltaY]), in points with y growing downward.
// These deltas carry the system's pointer acceleration, and are reported
// even while the cursor is dissociated from the mouse.
func GetMouseDelta(event ID) (dx, dy float64) {
	if event.IsNil() {
		return 0, 0
	}
	initSelectors()
	return event.GetDouble(selectors.deltaX), event.GetDouble(selectors.deltaY)
}

// ContentCenter returns the center of the window's content area in Cocoa
// screen coordinates. The content view fills the window frame from its
// bottom-left corner, under the title bar.
func (w *Window) ContentCenter() NSPoint {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.nsWindow.IsNil() || w.contentView.IsNil() {
		return NSPoint{}
	}
	frame := w.nsWindow.GetRect(selectors.frame)
	content := w.contentView.GetRect(selectors.bounds)
	return NSPoint{
		X: frame.Origin.X + content.Size.Width/2,
		Y: frame.Origin.Y + content.Size.Height/2,
	}
}

// ContentScreenRect returns the window's content area in Cocoa screen
// coordinates (points, origin at the bottom-left corner of the primary
// display). The
// content view fills the window frame from its bottom-left corner, under the
// title bar.
func (w *Window) ContentScreenRect() NSRect {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.nsWindow.IsNil() || w.contentView.IsNil() {
		return NSRect{}
	}
	frame := w.nsWindow.GetRect(selectors.frame)
	content := w.contentView.GetRect(selectors.bounds)
	return NSRect{Origin: frame.Origin, Size: content.Size}
}

// EventTimestamp returns [NSEvent timestamp]: seconds since system startup,
// the clock of SystemUptime.
func EventTimestamp(event ID) float64 {
	if event.IsNil() {
		return 0
	}
	return event.GetDouble(cursorSelectors().timestamp)
}

// SystemUptime returns [[NSProcessInfo processInfo] systemUptime], the clock
// of NSEvent timestamps.
func SystemUptime() float64 {
	sels := cursorSelectors()
	if sels.processInfoClass == 0 {
		return 0
	}
	info := sels.processInfoClass.Send(sels.processInfo)
	if info.IsNil() {
		return 0
	}
	return info.GetDouble(sels.systemUptime)
}

// cursorSelectors returns the selectors and class used on every mouse event
// in the locked mode, registered once.
var cursorSelectors = sync.OnceValue(func() struct {
	timestamp, processInfo, systemUptime SEL
	processInfoClass                     Class
} {
	return struct {
		timestamp, processInfo, systemUptime SEL
		processInfoClass                     Class
	}{
		timestamp:        RegisterSelector("timestamp"),
		processInfo:      RegisterSelector("processInfo"),
		systemUptime:     RegisterSelector("systemUptime"),
		processInfoClass: GetClass("NSProcessInfo"),
	}
})
