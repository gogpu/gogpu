// Package platform provides OS-specific windowing abstraction.
package platform

import (
	"image"
	"sync/atomic"

	"github.com/gogpu/gpucontext"
)

// WindowID uniquely identifies a window. Zero is invalid.
type WindowID uint32

var nextWindowID atomic.Uint32

// NewWindowID allocates a new unique window ID.
func NewWindowID() WindowID {
	return WindowID(nextWindowID.Add(1))
}

// Config holds platform-agnostic window configuration.
type Config struct {
	Title                string
	Width                int
	Height               int
	Resizable            bool
	Fullscreen           bool
	Frameless            bool
	Transparent          bool
	UseDirectComposition bool // Windows DX12 only: set WS_EX_NOREDIRECTIONBITMAP at creation
	TabbingMode          int
	TabbingIdentifier    string
	MinWidth             int // 0 = no minimum constraint
	MinHeight            int // 0 = no minimum constraint
	MaxWidth             int // 0 = no maximum constraint
	MaxHeight            int // 0 = no maximum constraint
	Icon                 image.Image

	// LayerShell, when non-nil, creates a wlr-layer-shell surface (panel,
	// overlay, wallpaper) instead of an ordinary window. Linux/Wayland only;
	// ignored on other platforms.
	LayerShell *LayerShellConfig
}

// LayerShellConfig describes the wlr-layer-shell surface to create. Values map
// to wlr-layer-shell-unstable-v1: Layer and Anchor are bitfields/enums from
// that protocol, and KeyboardInteractivity selects none/exclusive/on_demand.
type LayerShellConfig struct {
	Namespace             string // namespace for compositor rules
	Layer                 uint32 // 0=background 1=bottom 2=top 3=overlay
	Anchor                uint32 // bitmask: 1=top 2=bottom 4=left 8=right
	KeyboardInteractivity uint32 // 0=none 1=exclusive 2=on_demand (needs v4)
	Width                 int32  // 0 with opposite edges anchored = compositor decides
	Height                int32
	ExclusiveZone         int32 // -1 = never reserve space
}

// Event represents a platform event.
//
// Fields are ordered by alignment: every event travels through the queue by
// value, and gocritic's hugeParam threshold is 256 bytes. Scattering the
// one-, two- and four-byte fields through the struct cost 11 bytes of padding
// and pushed it over that line, so they come last, largest fields first.
type Event struct {
	Width          int // for resize events: logical size (platform points/DIP)
	Height         int // for resize events: logical size (platform points/DIP)
	PhysicalWidth  int // for resize events: physical pixels (GPU framebuffer)
	PhysicalHeight int // for resize events: physical pixels (GPU framebuffer)

	// Payload is the data an event carries behind a pointer, so every event
	// without one keeps Event small enough to pass by value through the queue
	// and the platform helpers: the IME composition state of an IME lifecycle
	// event, or the LayoutText of a key press. Nil when the event has none.
	Payload *EventPayload

	// Pointer (EventPointer*)
	Pointer gpucontext.PointerEvent

	// Scroll (EventScroll)
	Scroll gpucontext.ScrollEvent

	// File drag-and-drop (EventDragEnter, EventDragDrop, EventDragMove, EventDragLeave)
	DragPaths []string // file paths (set on DragEnter and DragDrop)
	DragX     float64  // drop/hover position in physical pixels
	DragY     float64  // drop/hover position in physical pixels

	// Scale factor (EventScaleChanged)
	ScaleFactor float64

	WindowID WindowID
	Char     rune // character input (EventChar)

	// Keyboard (EventKeyDown, EventKeyUp)
	Key gpucontext.Key

	Mods    gpucontext.Modifiers
	Type    EventType
	Focused bool // for focus events: true = gained focus, false = lost focus
}

// EventPayload holds the data an Event carries behind a pointer.
type EventPayload struct {
	// IME is the composition payload of an IME lifecycle event.
	IME *IMEEvent
	// LayoutText is the text the active keyboard layout assigns to a key
	// press: Shift applied, Option/Meta, Alt, Ctrl and Command ignored;
	// control text the layout assigns (Enter "\r", Tab "\t", Escape "\x1b")
	// is kept. Side data of EventKeyDown, not committed text.
	LayoutText string
}

// IMEPayload returns the IME payload of an IME lifecycle event, nil otherwise.
func (e *Event) IMEPayload() *IMEEvent {
	if e.Payload == nil {
		return nil
	}
	return e.Payload.IME
}

// LayoutText returns the layout text an EventKeyDown carries: the text the
// active keyboard layout assigns to the key press, with Shift applied and
// Option/Meta, Alt, Ctrl and Command ignored; control text the layout assigns
// (Enter "\r", Tab "\t", Escape "\x1b") is kept. Empty on a release and for a
// key with no layout-text representation.
func (e *Event) LayoutText() string {
	if e.Payload == nil {
		return ""
	}
	return e.Payload.LayoutText
}

// keyEventPayload boxes the layout text of a key press; empty is nil.
func keyEventPayload(s string) *EventPayload {
	if s == "" {
		return nil
	}
	return &EventPayload{LayoutText: s}
}

// IMEEvent is the payload of the IME lifecycle events. Text positions are
// UTF-8 byte offsets, as gpucontext.IMEState defines. Committed is set on
// EventIMECompositionEnd only: the committed string is delivered exactly once
// and is not repeated as an EventChar. Delete carries a delete-surrounding
// request from the platform IME.
type IMEEvent struct {
	State     gpucontext.IMEState
	Committed string
	Delete    gpucontext.IMEDeleteSurroundingEvent
}

// EventType represents the type of platform event.
type EventType uint8

const (
	EventNone EventType = iota
	EventClose
	EventResize
	EventFocus
	EventKeyDown
	EventKeyUp
	EventChar
	EventPointerDown
	EventPointerUp
	EventPointerMove
	EventPointerEnter
	EventPointerLeave
	EventScroll
	EventExpose
	EventDragEnter    // Files entered window area (OS file drag-and-drop)
	EventDragMove     // Files moving over window
	EventDragDrop     // Files dropped on window
	EventDragLeave    // Files left window area
	EventScaleChanged // DPI scale factor changed (ADR-059)

	// IME lifecycle events. Composition text travels separately from EventChar
	// so the app layer routes preedit and committed text without double
	// dispatching the native character messages.
	EventIMECompositionStart
	EventIMECompositionUpdate
	EventIMECompositionEnd
	EventIMECanceled
	EventIMEDisabled
	EventIMEDeleteSurrounding
)

// PrepareFrameResult contains per-frame surface state from the platform layer.
// Returned by PrepareFrame to inform the renderer about scale/size changes.
type PrepareFrameResult struct {
	// ScaleChanged indicates the DPI scale factor changed since last frame.
	// When true, the renderer should reconfigure the surface with new physical dimensions.
	ScaleChanged bool

	// ScaleFactor is the current DPI scale factor (1.0 = standard, 2.0 = Retina/HiDPI).
	ScaleFactor float64

	// PhysicalWidth is the current surface width in physical device pixels.
	PhysicalWidth uint32

	// PhysicalHeight is the current surface height in physical device pixels.
	PhysicalHeight uint32
}

// PixelBlitter is an optional interface for platforms that support
// direct pixel blitting to the window (software backend presentation).
// Platforms that do not implement this interface will not display
// software-rendered frames (headless mode still works).
type PixelBlitter interface {
	BlitPixels(pixels []byte, width, height int) error
}

// FileDialogOptions configures a native file open or save dialog.
type FileDialogOptions struct {
	Title            string
	Filters          []FileTypeFilter
	Directory        bool   // pick a directory instead of a file
	Multiple         bool   // allow multi-selection (open only)
	InitialDirectory string // starting directory (optional)
	DefaultFilename  string // suggested filename for save dialog (optional)
}

// FileTypeFilter restricts visible files in the dialog.
type FileTypeFilter struct {
	Name       string   // e.g. "Images"
	Extensions []string // e.g. ["*.png", "*.jpg"] or ["png", "jpg"]
}

// PlatformManager handles process-level platform operations.
// One per application. Manages window lifecycle and event loop.
type PlatformManager interface {
	// Init initializes the platform subsystem.
	Init() error

	// CreateWindow creates a new platform window and returns it.
	CreateWindow(config Config) (PlatformWindow, error)

	// PollEvents returns the next pending event across ALL windows.
	// Returns Event with Type=EventNone if no events are pending.
	PollEvents() Event

	// WaitEvents blocks until at least one OS event is available.
	WaitEvents()

	// WakeUp unblocks WaitEvents from any goroutine. Thread-safe.
	WakeUp()

	// ClipboardRead reads text from system clipboard.
	ClipboardRead() (string, error)

	// ClipboardWrite writes text to system clipboard.
	ClipboardWrite(text string) error

	// DarkMode returns true if system dark mode is active.
	DarkMode() bool

	// ReduceMotion returns true if user prefers reduced animation.
	ReduceMotion() bool

	// HighContrast returns true if high contrast mode is active.
	HighContrast() bool

	// FontScale returns font size preference multiplier.
	FontScale() float32

	// SubpixelLayout returns the display's subpixel arrangement for LCD text.
	SubpixelLayout() gpucontext.SubpixelLayout

	// FontSmoothing returns the OS text anti-aliasing mode.
	// Used by text rendering pipelines to select between aliased, grayscale,
	// and subpixel anti-aliasing.
	FontSmoothing() gpucontext.FontSmoothing

	// SetAppName sets the application name (displayed in menus).
	SetAppName(name string)

	// ShowOpenFileDialog opens a native file picker dialog.
	// Returns nil, nil if the user cancels.
	ShowOpenFileDialog(opts FileDialogOptions) ([]string, error)

	// ShowSaveFileDialog opens a native file save dialog.
	// Returns "", nil if the user cancels.
	ShowSaveFileDialog(opts FileDialogOptions) (string, error)

	// Destroy releases all platform resources.
	Destroy()
}

// WakeUpHookSetter is implemented by event-loop-driven platforms that need
// the application to provide the mechanism used to schedule a loop turn.
// Browser/WASM uses this to translate WakeUp calls into a coalesced
// requestAnimationFrame callback.
type WakeUpHookSetter interface {
	SetWakeUpHook(func())
}

// PlatformWindow represents a single OS window.
// Multiple PlatformWindows can exist per PlatformManager.
type PlatformWindow interface {
	// ID returns the unique window identifier.
	ID() WindowID

	// GetHandle returns platform-specific handles for GPU surface creation.
	GetHandle() (instance, window uintptr)

	// LogicalSize returns window size in platform points (DIP).
	LogicalSize() (width, height int)

	// PhysicalSize returns GPU framebuffer size in device pixels.
	PhysicalSize() (width, height int)

	// ScaleFactor returns the DPI scale factor.
	ScaleFactor() float64

	// PrepareFrame updates platform-specific surface state before frame acquisition.
	PrepareFrame() PrepareFrameResult

	// InSizeMove returns true during modal resize/move operations.
	InSizeMove() bool

	// ShouldClose returns true if window close was requested.
	ShouldClose() bool

	// SetTitle changes the window title.
	SetTitle(title string)

	// SetMinSize sets the minimum window size in logical pixels.
	// Use 0 for a dimension to remove that minimum constraint.
	SetMinSize(width, height int)

	// SetMaxSize sets the maximum window size in logical pixels.
	// Use 0 for a dimension to remove that maximum constraint.
	SetMaxSize(width, height int)

	// SetCursor changes the mouse cursor shape.
	SetCursor(cursorID int)

	// SetFrameless enables or disables frameless window mode.
	SetFrameless(frameless bool)

	// IsFrameless returns true if the window has no OS chrome.
	IsFrameless() bool

	// SetFullscreen enters or exits fullscreen mode.
	// On Windows: borderless fullscreen (Chromium/GLFW pattern).
	// On macOS: native toggleFullScreen with animation.
	// On X11: _NET_WM_STATE_FULLSCREEN via EWMH.
	// On Wayland: xdg_toplevel.set_fullscreen / unset_fullscreen.
	SetFullscreen(fullscreen bool)

	// IsFullscreen returns true if the window is currently in fullscreen mode.
	IsFullscreen() bool

	// MonitorSize returns the size in device pixels of the monitor the window
	// is on. ok is false when the platform cannot tell.
	// On Windows: the window's monitor rect (the process is per-monitor DPI aware).
	// On macOS: the frame of the window's screen times its backing scale factor.
	// On X11: the default screen, which spans every monitor of a multi-head desktop.
	// On Wayland: unknown.
	// On Browser: screen.width/height times devicePixelRatio.
	MonitorSize() (width, height int, ok bool)

	// SetHitTestCallback sets the callback for custom hit testing in frameless mode.
	SetHitTestCallback(fn func(x, y float64) gpucontext.HitTestResult)

	// Minimize minimizes the window.
	Minimize()

	// Maximize toggles between maximized and restored window state.
	Maximize()

	// IsMaximized returns true if the window is maximized.
	IsMaximized() bool

	// Close requests the window to close.
	Close()

	// Show makes the window visible and gives it input focus.
	// Called by App after GPU initialization to avoid black-screen flash.
	// On Wayland and Browser this is a no-op (compositor controls visibility).
	Show()

	// Hide hides the window.
	// On Wayland this is a no-op (the compositor controls window visibility;
	// clients can only minimize a toplevel). On Browser it is a no-op.
	Hide()

	// SetPosition moves the window to the given logical screen position
	// (top-left origin, DIP). On Wayland this is a no-op — the compositor
	// owns toplevel placement.
	SetPosition(x, y int)

	// SyncFrame synchronizes the rendered frame with the compositor.
	SyncFrame()

	// SetCursorMode sets the cursor confinement/lock mode.
	SetCursorMode(mode int)

	// CursorMode returns the current cursor mode.
	CursorMode() int

	// SetModalFrameCallback registers a callback for platform modal operations.
	SetModalFrameCallback(fn func())

	// RequestSize requests the window to resize its content area to the given
	// logical size in DIP (device-independent pixels). The request is ignored
	// when the window is in fullscreen mode. On Wayland, this is advisory —
	// the compositor may reject the request for tiled/maximized windows.
	RequestSize(width, height int)

	// StartDrag initiates an outgoing drag-and-drop operation with the given
	// file paths. The done callback is invoked when the drag completes with a
	// result indicating whether the data was copied, moved, or canceled.
	//
	// This must be called from the main thread (inside a pointer-down handler
	// or similar user gesture). On platforms that block the caller during the
	// drag session (Windows DoDragDrop, X11 XDND source loop), the callback
	// fires before StartDrag returns. On platforms with async DnD (Wayland,
	// macOS), the callback fires later when the compositor or pasteboard
	// reports completion.
	StartDrag(paths []string, done func(DragResult))

	// Destroy releases native window resources.
	Destroy()
}

// RawMouseMotionController is an optional PlatformWindow interface for
// windows that can report raw (unaccelerated) pointer motion while the cursor
// is locked (cursor mode 1), like GLFW_RAW_MOUSE_MOTION. With raw motion on,
// locked-mode PointerMove DeltaX/DeltaY are device motion before the OS
// pointer-acceleration curve; otherwise they are unchanged.
//
// Windows that don't implement it don't support raw motion; callers use type
// assertion.
type RawMouseMotionController interface {
	// SetRawMouseMotion turns raw motion on or off. It may be called in any
	// cursor mode; it only changes the deltas while the cursor is locked.
	SetRawMouseMotion(enabled bool)

	// RawMouseMotion reports whether raw motion was asked for.
	RawMouseMotion() bool

	// RawMouseMotionSupported reports whether this window's display server
	// can deliver raw motion.
	RawMouseMotionSupported() bool
}

// DragResult describes how a drag-and-drop operation ended.
type DragResult int

const (
	// DragCancelled means the user canceled the drag.
	DragCancelled DragResult = iota
	// DragCopied means the target copied the dragged data.
	DragCopied
	// DragMoved means the target moved the dragged data.
	DragMoved
)

// DisplayLocker is an optional interface for platforms where the display
// connection is shared between threads and requires explicit synchronization.
// On Wayland, wl_display is NOT thread-safe — the main thread's event dispatch
// and the render thread's Vulkan WSI calls (present, acquire) can corrupt
// internal state if they run concurrently. Platforms that implement this
// interface provide Lock/Unlock around critical wl_display operations.
// Platforms that don't need display-level locking (X11, Win32, macOS, browser)
// simply don't implement this interface — callers use type assertion.
//
// ADR-041 Phase 2: Wayland wl_display thread safety.
type DisplayLocker interface {
	// DisplayLock acquires the display mutex. Must be called by the render
	// thread before Vulkan WSI operations (surface acquire, present).
	DisplayLock()

	// DisplayUnlock releases the display mutex.
	DisplayUnlock()
}

// FrameGater is an optional interface for platforms that implement compositor
// frame callback gating. On Wayland, the compositor controls presentation
// timing via wl_surface.frame callbacks. Without gating, the render loop can
// submit frames faster than the compositor can composite them, causing visible
// tearing with CSD subsurfaces (BUG-WL-006).
//
// Platforms that don't need frame gating (X11, Win32, macOS, browser) simply
// don't implement this interface — callers use type assertion.
//
// FRAME-001: Wayland frame callback gating (winit 3-state pattern).
type FrameGater interface {
	// FrameCallbackReady reports whether the compositor has acknowledged the
	// previous frame and the render loop may submit a new one. Returns true
	// when no frame callback is pending (initial state) or when the compositor
	// has fired the done event. Returns false while waiting for the compositor.
	FrameCallbackReady() bool
}

// PresentationSyncer is an optional transactional interface for platforms
// whose compositor synchronization must be prepared before presentation.
// It lets the renderer force synchronization for one frame independently of
// the platform's normal frame-pacing policy and cancel the preparation if
// presentation fails.
type PresentationSyncer interface {
	// PrepareFrameSync prepares compositor synchronization for the next
	// presentation. When force is false, the platform's normal pacing policy
	// applies. It returns true only when a synchronization request was prepared
	// by this call and can therefore be canceled.
	PrepareFrameSync(force bool) bool

	// CancelFrameSync cancels the synchronization request most recently
	// prepared by PrepareFrameSync.
	CancelFrameSync()
}

type MenuRole int

const (
	MenuRoleNone MenuRole = iota
	MenuRoleAbout
	MenuRolePreferences
	MenuRoleServices
	MenuRoleHide
	MenuRoleHideOthers
	MenuRoleShowAll
	MenuRoleQuit
	MenuRoleClose
	MenuRoleMinimize
	MenuRoleZoom
	MenuRoleFullScreen
	MenuRoleBringAllToFront
)

// HeaderAligner is an optional interface for platform windows that support
// native title bar alignment. Platforms that don't support title alignment
// simply don't implement this interface — callers use type assertion.
//
// alignment values: 0 = center (default), 1 = left, 2 = right.
// On macOS Left/Right enable NSWindowStyleMaskFullSizeContentView with a
// transparent title bar so GPU-rendered content fills the header area.
type HeaderAligner interface {
	SetHeaderAlignment(alignment int)
}

// LiveResizeRenderer is an optional interface for platform windows that can
// receive a callback to trigger a render during live resize. On macOS,
// AppKit runs a modal tracking loop during window resize that blocks the
// outer event loop; without this hook the old frame is stretched by the
// compositor until the drag ends.
type LiveResizeRenderer interface {
	SetLiveResizeHook(fn func())
}

// LiveResizePhaser is an optional interface for platform windows that report
// the start and end of a live resize drag. The app layer uses these to toggle
// Metal transaction-based present (macOS): enabled during the drag so the
// drawable swap commits atomically with the resize CA transaction, disabled
// afterwards so normal rendering presents without main-thread coupling.
type LiveResizePhaser interface {
	SetLiveResizePhaseHooks(start, end func())
}

// PlatScaleProvider is an optional interface for platforms that can report the
// primary display DPI scale factor before a window is created. Callers use a
// type assertion: if sp, ok := manager.(PlatScaleProvider); ok { ... }
//
// On macOS this is implemented via [NSScreen mainScreen].backingScaleFactor,
// which is available before NSApplication initialization (Flutter/GLFW pattern).
type PlatScaleProvider interface {
	ScaleFactor() float64
}

// PlatMenuManager is an optional interface for platforms that support
// native application menus (macOS). Platforms that don't support menus
// simply don't implement this interface.
type PlatMenuManager interface {
	// SetApplicationMenu replaces the native application menu with the given items.
	SetApplicationMenu(items []MenuItem)
	// AddToSystemMenu adds items to a standard system menu (Application, Window, etc.).
	// If the platform doesn't support the requested menu, it returns false.
	AddToSystemMenu(menu SystemMenu, items []MenuItem) bool
}

// SystemMenu identifies a standard menu that can be extended.
type SystemMenu int

const (
	SystemMenuApplication SystemMenu = iota
	SystemMenuWindow
)

// MenuItem is a platform-agnostic description of a menu item.
// Mirrors gogpu.MenuItem without importing gogpu.
type MenuItem struct {
	Title     string
	Action    func()
	Role      MenuRole
	Disabled  bool
	Separator bool
	Submenu   []MenuItem
}

// NewManager creates a platform-specific PlatformManager.
// Each platform file provides newPlatformManager().
func NewManager() PlatformManager {
	return newPlatformManager()
}
