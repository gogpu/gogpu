//go:build windows

package platform

import (
	"fmt"
	"log/slog"
	"math"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/dvoyni/gogpu/internal/platform/cursorposition"
	"github.com/dvoyni/gogpu/internal/platform/eventqueue"
	"github.com/gogpu/gpucontext"
	"golang.org/x/sys/windows"
)

// Win32 constants
const (
	csHRedraw          = 0x0002
	csVRedraw          = 0x0001
	wmDestroy          = 0x0002
	wmPaint            = 0x000F
	wmEraseBkgnd       = 0x0014
	wmSize             = 0x0005
	wmGetMinMaxInfo    = 0x0024
	wmClose            = 0x0010
	wmSetCursor        = 0x0020
	wmEnterSizeMove    = 0x0231 // Start of resize/move modal loop
	wmExitSizeMove     = 0x0232 // End of resize/move modal loop
	wmKeydown          = 0x0100
	wmKeyup            = 0x0101
	wmChar             = 0x0102
	wmSysChar          = 0x0106 // System char (AltGr on European keyboards)
	wmUnichar          = 0x0109 // Unicode char from third-party IME
	unicodeNochar      = 0xFFFF // WM_UNICHAR sentinel: "do you support WM_UNICHAR?"
	wmSysKeydown       = 0x0104 // System key down (Alt, F10)
	wmSysKeyup         = 0x0105 // System key up (Alt, F10)
	htClient           = 1      // WM_SETCURSOR hit test code for client area
	idcArrow           = 32512
	swShowNormal       = 1
	swShow             = 5
	swShowNA           = 8
	swRestore          = 9
	swHide             = 0 // SW_HIDE
	pmRemove           = 0x0001
	wsOverlappedWindow = 0x00CF0000
	wsVisible          = 0x10000000
	cwUseDefault       = 0x80000000
	vkEscape           = 0x1B
	vkProcessKey       = 0xE5   // VK_PROCESSKEY: key consumed by the IME
	swpNoActivate      = 0x0010 // SWP_NOACTIVATE

	// Mouse messages
	wmMouseMove   = 0x0200
	wmLButtonDown = 0x0201
	wmLButtonUp   = 0x0202
	wmRButtonDown = 0x0204
	wmRButtonUp   = 0x0205
	wmMButtonDown = 0x0207
	wmMButtonUp   = 0x0208
	wmMouseWheel  = 0x020A
	wmMouseHWheel = 0x020E
	wmXButtonDown = 0x020B
	wmXButtonUp   = 0x020C
	wmMouseLeave  = 0x02A3

	// Mouse button flags in wParam
	mkLButton  = 0x0001
	mkRButton  = 0x0002
	mkShift    = 0x0004
	mkControl  = 0x0008
	mkMButton  = 0x0010
	mkXButton1 = 0x0020
	mkXButton2 = 0x0040

	// XBUTTON identifiers in HIWORD of wParam for WM_XBUTTONDOWN/UP
	xButton1 = 0x0001
	xButton2 = 0x0002

	// Wheel delta constant
	wheelDelta = 120

	// TrackMouseEvent flags
	tmeLeave = 0x0002

	// Pointer messages (WM_POINTER*, Windows 8+)
	wmPointerDown           = 0x0246
	wmPointerUp             = 0x0247
	wmPointerUpdate         = 0x0245
	wmPointerEnter          = 0x0249
	wmPointerLeave          = 0x024A
	wmPointerCaptureChanged = 0x024C

	// Pointer types (from GetPointerType)
	ptPointer = 0x00000001 // PT_POINTER (generic)
	ptTouch   = 0x00000002 // PT_TOUCH
	ptPen     = 0x00000003 // PT_PEN
	ptMouse   = 0x00000004 // PT_MOUSE

	// Pointer flags in POINTER_INFO
	pointerFlagInContact    = 0x00000004
	pointerFlagPrimary      = 0x00002000
	pointerFlagFirstButton  = 0x00000010
	pointerFlagSecondButton = 0x00000020
	pointerFlagThirdButton  = 0x00000040

	// Keyboard lParam flags (GLFW/Ebiten pattern)
	kfExtended = 0x0100 // Extended key flag (bit 24 of lParam >> 16)

	// WM_TIMER for rendering during modal drag/resize loop.
	// Timer interval is 1ms so VSync naturally paces at ~60fps.
	// With 16ms, Windows' default 15.6ms timer resolution causes the timer
	// to fire every ~31ms (skips the first 15.6ms interrupt because 15.6 < 16),
	// resulting in ~30fps instead of 60fps.
	// With 1ms, the timer fires at the first system interrupt (~15.6ms),
	// and VSync blocks for ~16ms, giving a natural ~60fps cadence.
	wmTimer         = 0x0113
	wmNCLButtonDown = 0x00A1 // Non-client left button down (title bar, borders)
	renderTimerID   = 1      // Timer ID for modal-loop rendering
	renderTimerMS   = 1      // 1ms: fires at first system interrupt, VSync paces naturally

	// PeekMessage flags
	pmNoRemove = 0x0000

	// Scancodes for modifier keys (GLFW pattern)
	// Left-side keys use base scancode
	// Right-side keys use base scancode | 0x100 (extended)
	scLeftShift    = 0x2A
	scRightShift   = 0x36
	scLeftControl  = 0x1D
	scRightControl = 0x11D // 0x1D | 0x100
	scLeftAlt      = 0x38
	scRightAlt     = 0x138 // 0x38 | 0x100
	scLeftSuper    = 0x15B // Extended
	scRightSuper   = 0x15C // Extended

	// Cursor IDs for LoadCursor
	idcHand     = 32649
	idcIBeam    = 32513
	idcCross    = 32515
	idcSizeAll  = 32646
	idcSizeNS   = 32645
	idcSizeWE   = 32644
	idcSizeNWSE = 32642
	idcSizeNESW = 32643
	idcNo       = 32648
	idcWait     = 32514

	// Clipboard format
	cfUnicodeText = 13
	gmemMoveable  = 0x0002

	// SystemParametersInfo constants
	spiGetClientAreaAnimation  = 0x1042
	spiGetHighContrast         = 0x0042
	spiGetFontSmoothing        = 0x004A
	spiGetFontSmoothingType    = 0x200A
	fontSmoothingTypeClearType = 2
	hcfHighContrastOn          = 0x00000001

	// Registry: HKEY_LOCAL_MACHINE for subpixel layout
	hkeyLocalMachine uintptr = 0x80000002

	// Frameless window constants
	wsPopup      = 0x80000000 // WS_POPUP
	wsThickFrame = 0x00040000 // WS_THICKFRAME (for resize in frameless)
	wsCaption    = 0x00C00000 // WS_CAPTION (title bar)
	// WS_EX_NOREDIRECTIONBITMAP: DComp per-pixel alpha requires disabling the
	// DWM redirection bitmap; otherwise the swap chain is composed onto an
	// opaque redirection surface and transparency is not visible
	// (wgpu v0.30.35 release note; winit/wgpu-rs precedent).
	wsExNoRedirectionBitmap = 0x00200000
	wmNCHitTest             = 0x0084 // WM_NCHITTEST
	wmNCCalcSize            = 0x0083 // WM_NCCALCSIZE
	wmNCPaint               = 0x0085 // WM_NCPAINT
	wmNCActivate            = 0x0086 // WM_NCACTIVATE
	wmNCUAHDrawCaption      = 0x00AE // Undocumented: UxTheme caption draw
	wmNCUAHDrawFrame        = 0x00AF // Undocumented: UxTheme frame draw
	swMinimize              = 6      // SW_MINIMIZE
	swMaximize              = 3      // SW_MAXIMIZE

	// WM_NCHITTEST return values
	htCaption     = 2
	htSysMenu     = 3
	htMinButton   = 8
	htMaxButton   = 9
	htClose       = 20 // HTCLOSE
	htTop         = 12
	htBottom      = 15
	htLeft        = 10
	htRight       = 11
	htTopLeft     = 13
	htTopRight    = 14
	htBottomLeft  = 16
	htBottomRight = 17

	// SetWindowPos constants
	swpNoMove       = 0x0002
	swpNoSize       = 0x0001
	swpNoZOrder     = 0x0004
	swpFrameChanged = 0x0020

	// DwmEnableBlurBehindWindow flags (DWM_BLURBEHIND)
	dwmBBEnable     = 0x00000001 // DWM_BB_ENABLE
	dwmBBBlurRegion = 0x00000002 // DWM_BB_BLURREGION

	// GetWindowLongPtr index
	gwlStyle = ^uintptr(15) // GWL_STYLE = -16 as unsigned uintptr

	// SetWindowPos hwnd constants for Z-order
	hwndTopmost   = ^uintptr(0) // HWND_TOPMOST (-1)
	hwndNotopmost = ^uintptr(1) // HWND_NOTOPMOST (-2)

	// GetSystemMetrics / MonitorFromWindow constants
	smCXSizeFrame           = 32 // SM_CXSIZEFRAME
	smCYSizeFrame           = 33 // SM_CYSIZEFRAME
	smCYCaption             = 4  // SM_CYCAPTION
	smCXPaddedBorder        = 92 // SM_CXPADDEDBORDERWIDTH
	monitorDefaultToNearest = 2  // MONITOR_DEFAULTTONEAREST

	// DPI change messages
	wmDpiChanged       = 0x02E0 // WM_DPICHANGED
	wmDisplayChange    = 0x007E // WM_DISPLAYCHANGE
	wmWindowPosChanged = 0x0047 // WM_WINDOWPOSCHANGED
	wmGetDpiScaledSize = 0x02E4 // WM_GETDPISCALEDSIZE (Windows 10 1703+)

	// MonitorFromPoint flags
	monitorDefaultToPrimary = 1 // MONITOR_DEFAULTTOPRIMARY

	// GetDpiForMonitor type
	mdtEffectiveDpi = 0 // MDT_EFFECTIVE_DPI

	// Focus messages
	wmSetFocus    = 0x0007 // WM_SETFOCUS
	wmKillFocus   = 0x0008 // WM_KILLFOCUS
	wmActivate    = 0x0006 // WM_ACTIVATE
	waInactive    = 0      // WA_INACTIVE
	waActive      = 1      // WA_ACTIVE
	waClickActive = 2      // WA_CLICKACTIVE

	// IMM32 (Input Method Manager) composition messages and flags.
	wmIMESetContext       = 0x0281 // WM_IME_SETCONTEXT
	wmIMEStartComposition = 0x010D // WM_IME_STARTCOMPOSITION
	wmIMEEndComposition   = 0x010E // WM_IME_ENDCOMPOSITION
	wmIMEComposition      = 0x010F // WM_IME_COMPOSITION
	wmIMEChar             = 0x0286 // WM_IME_CHAR

	iscShowUICompositionWindow = 0x80000000 // ISC_SHOWUICOMPOSITIONWINDOW

	gcsCompStr   = 0x0008 // GCS_COMPSTR
	gcsCompAttr  = 0x0010 // GCS_COMPATTR
	gcsCursorPos = 0x0080 // GCS_CURSORPOS
	gcsResultStr = 0x0800 // GCS_RESULTSTR

	cfsPoint           = 0x0001 // CFS_POINT (COMPOSITIONFORM)
	immCFSCandidatePos = 0x0040 // CFS_CANDIDATEPOS (CANDIDATEFORM)
	immCFSExclude      = 0x0080 // CFS_EXCLUDE (CANDIDATEFORM)

	immNicompositionstr = 0x0015 // NI_COMPOSITIONSTR
	immCpsCancel        = 0x0004 // CPS_CANCEL

	iacChildren = 0x0001 // IACE_CHILDREN: no IME context for this window
	iacDefault  = 0x0010 // IACE_DEFAULT: the window's default IME context

	// wmIMEApply is posted by IMEController calls made from any goroutine; the
	// window thread applies the native IMM32 state (the IMM32 API is bound to
	// the thread that owns the window).
	wmIMEApply = 0x0402 // WM_USER + 2

	// Keyboard layouts
	wmInputLangChange = 0x0051 // WM_INPUTLANGCHANGE: lParam is the new layout
	mapvkVscToVkEx    = 3      // MAPVK_VSC_TO_VK_EX
	// toUnicodeKeepKeyboardState has ToUnicodeEx leave the keyboard state,
	// a pending dead key included, as it is (Windows 10 1607 and later).
	toUnicodeKeepKeyboardState = 1 << 2

	// WaitEvents / WakeUp constants
	wmWakeUp       = 0x0401     // WM_USER + 1 (custom wakeup message)
	qsAllinput     = 0x04FF     // QS_ALLINPUT
	mwmoInputAvail = 0x0004     // MWMO_INPUTAVAILABLE
	infinite       = 0xFFFFFFFF // INFINITE

	// File drag-and-drop (WM_DROPFILES from shell32)
	wmDropFiles = 0x0233

	// Registry constants
	hkeyCurrentUser uintptr = 0x80000001
	keyRead         uintptr = 0x20019

	// GDI GetDeviceCaps index for the screen DPI fallback (issue #472).
	logpixelsx = 88 // LOGPIXELSX
)

// msgStruct is the Windows MSG structure for PeekMessage.
type msgStruct struct {
	hwnd    windows.HWND
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ x, y int32 }
}

var (
	user32                 = windows.NewLazyDLL("user32.dll")
	kernel32               = windows.NewLazyDLL("kernel32.dll")
	procRegisterClassExW   = user32.NewProc("RegisterClassExW")
	procCreateWindowExW    = user32.NewProc("CreateWindowExW")
	procShowWindow         = user32.NewProc("ShowWindow")
	procUpdateWindow       = user32.NewProc("UpdateWindow")
	procPeekMessageW       = user32.NewProc("PeekMessageW")
	procTranslateMessage   = user32.NewProc("TranslateMessage")
	procDispatchMessageW   = user32.NewProc("DispatchMessageW")
	procDefWindowProcW     = user32.NewProc("DefWindowProcW")
	procPostQuitMessage    = user32.NewProc("PostQuitMessage")
	procLoadCursorW        = user32.NewProc("LoadCursorW")
	procSetCursor          = user32.NewProc("SetCursor")
	procGetModuleHandleW   = kernel32.NewProc("GetModuleHandleW")
	procDestroyWindow      = user32.NewProc("DestroyWindow")
	procGetClientRect      = user32.NewProc("GetClientRect")
	procClientToScreen     = user32.NewProc("ClientToScreen")
	procTrackMouseEvent    = user32.NewProc("TrackMouseEvent")
	procGetMessageTime     = user32.NewProc("GetMessageTime")
	procSetTimer           = user32.NewProc("SetTimer")
	procKillTimer          = user32.NewProc("KillTimer")
	procGetWindowLongPtrW  = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW  = user32.NewProc("SetWindowLongPtrW")
	procSetWindowPos       = user32.NewProc("SetWindowPos")
	procGetWindowPlacement = user32.NewProc("GetWindowPlacement")
	procSetWindowPlacement = user32.NewProc("SetWindowPlacement")
	procIsZoomed           = user32.NewProc("IsZoomed")
	procScreenToClient     = user32.NewProc("ScreenToClient")
	procInvalidateRect     = user32.NewProc("InvalidateRect")
	procGetSystemMetrics   = user32.NewProc("GetSystemMetrics")
	procMonitorFromWindow  = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW    = user32.NewProc("GetMonitorInfoW")
	procGetKeyboardLayout  = user32.NewProc("GetKeyboardLayout")
	procMapVirtualKeyExW   = user32.NewProc("MapVirtualKeyExW")
	procToUnicodeEx        = user32.NewProc("ToUnicodeEx")

	// DWM (Desktop Window Manager) for frameless window shadow
	dwmapi                        = windows.NewLazyDLL("dwmapi.dll")
	procDwmExtendFrameIntoClient  = dwmapi.NewProc("DwmExtendFrameIntoClientArea")
	procDwmEnableBlurBehindWindow = dwmapi.NewProc("DwmEnableBlurBehindWindow")
	procDwmFlush                  = dwmapi.NewProc("DwmFlush")

	// WaitEvents / WakeUp
	procMsgWaitForMultipleObjectsEx = user32.NewProc("MsgWaitForMultipleObjectsEx")
	procPostMessageW                = user32.NewProc("PostMessageW")

	// IMM32 (Input Method Manager). ImmGetContext, the composition-string
	// reads and the form setters are bound to the thread that owns the window;
	// they run only from the window procedure (see wmIMEApply).
	imm32                        = windows.NewLazyDLL("imm32.dll")
	procImmGetContext            = imm32.NewProc("ImmGetContext")
	procImmReleaseContext        = imm32.NewProc("ImmReleaseContext")
	procImmGetCompositionStringW = imm32.NewProc("ImmGetCompositionStringW")
	procImmSetCandidateWindow    = imm32.NewProc("ImmSetCandidateWindow")
	procImmSetCompositionWindow  = imm32.NewProc("ImmSetCompositionWindow")
	procImmNotifyIME             = imm32.NewProc("ImmNotifyIME")
	procImmAssociateContextEx    = imm32.NewProc("ImmAssociateContextEx")

	// DPI
	procGetDpiForWindow               = user32.NewProc("GetDpiForWindow")
	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware            = user32.NewProc("SetProcessDPIAware")
	procMonitorFromPoint              = user32.NewProc("MonitorFromPoint")
	procAdjustWindowRectExForDpi      = user32.NewProc("AdjustWindowRectExForDpi") // Win10 1607+
	procAdjustWindowRectEx            = user32.NewProc("AdjustWindowRectEx")       // fallback

	// shcore.dll: GetDpiForMonitor (Windows 8.1+)
	shcore               = windows.NewLazyDLL("shcore.dll")
	procGetDpiForMonitor = shcore.NewProc("GetDpiForMonitor")

	// Clipboard
	procOpenClipboard    = user32.NewProc("OpenClipboard")
	procCloseClipboard   = user32.NewProc("CloseClipboard")
	procGetClipboardData = user32.NewProc("GetClipboardData")
	procSetClipboardData = user32.NewProc("SetClipboardData")
	procEmptyClipboard   = user32.NewProc("EmptyClipboard")
	procGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	procGlobalLock       = kernel32.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	procGlobalFree       = kernel32.NewProc("GlobalFree")

	// Window focus and activation
	procBringWindowToTop    = user32.NewProc("BringWindowToTop")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procSetFocusW           = user32.NewProc("SetFocus")

	// Mouse capture (for drag tracking across window boundaries)
	procSetCapture     = user32.NewProc("SetCapture")
	procReleaseCapture = user32.NewProc("ReleaseCapture")

	// Cursor confinement and positioning (for CursorMode locked/confined)
	procClipCursor   = user32.NewProc("ClipCursor")
	procShowCursorW  = user32.NewProc("ShowCursor")
	procSetCursorPos = user32.NewProc("SetCursorPos")
	procGetCursorPos = user32.NewProc("GetCursorPos")

	// Pointer input (WM_POINTER*, Windows 8+)
	procGetPointerInfo    = user32.NewProc("GetPointerInfo")
	procGetPointerPenInfo = user32.NewProc("GetPointerPenInfo")

	// System preferences
	procSystemParametersInfoW = user32.NewProc("SystemParametersInfoW")

	// Registry (for dark mode)
	advapi32             = windows.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW    = advapi32.NewProc("RegOpenKeyExW")
	procRegQueryValueExW = advapi32.NewProc("RegQueryValueExW")
	procRegCloseKey      = advapi32.NewProc("RegCloseKey")

	// GDI32 (software backend pixel blitting)
	gdi32                 = windows.NewLazyDLL("gdi32.dll")
	procGetDC             = user32.NewProc("GetDC")
	procReleaseDC         = user32.NewProc("ReleaseDC")
	procGetDeviceCaps     = gdi32.NewProc("GetDeviceCaps")
	procSetDIBitsToDevice = gdi32.NewProc("SetDIBitsToDevice")
	procGetStockObject    = gdi32.NewProc("GetStockObject")
	procCreateRectRgn     = gdi32.NewProc("CreateRectRgn")
	procDeleteObject      = gdi32.NewProc("DeleteObject")

	// Shell32 (file drag-and-drop)
	shell32DnD          = windows.NewLazyDLL("shell32.dll")
	procDragAcceptFiles = shell32DnD.NewProc("DragAcceptFiles")
	procDragQueryFileW  = shell32DnD.NewProc("DragQueryFileW")
	procDragQueryPoint  = shell32DnD.NewProc("DragQueryPoint")
	procDragFinish      = shell32DnD.NewProc("DragFinish")
)

// trackMouseEventStruct is the TRACKMOUSEEVENT structure.
type trackMouseEventStruct struct {
	cbSize      uint32
	dwFlags     uint32
	hwndTrack   windows.HWND
	dwHoverTime uint32
}

// WNDCLASSEXW is the Win32 WNDCLASSEXW structure.
type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     windows.Handle
	hIcon         windows.Handle
	hCursor       windows.Handle
	hbrBackground windows.Handle
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       windows.Handle
}

// MSG is the Win32 MSG structure.
type msg struct {
	hwnd    windows.HWND
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ x, y int32 }
}

// RECT is the Win32 RECT structure.
type rect struct {
	left, top, right, bottom int32
}

// POINT is the Win32 POINT structure.
type point struct {
	x, y int32
}

// MINMAXINFO is the Win32 MINMAXINFO structure (WM_GETMINMAXINFO lParam).
type minMaxInfo struct {
	ptReserved     point
	ptMaxSize      point
	ptMaxPosition  point
	ptMinTrackSize point
	ptMaxTrackSize point
}

// pointerInfo is the Win32 POINTER_INFO structure.
type pointerInfo struct {
	pointerType           uint32
	pointerID             uint32
	frameID               uint32
	pointerFlags          uint32
	sourceDevice          uintptr
	hwndTarget            uintptr
	ptPixelLocation       point
	ptHimetricLocation    point
	ptPixelLocationRaw    point
	ptHimetricLocationRaw point
	dwTime                uint32
	historyCount          uint32
	inputData             int32
	dwKeyStates           uint32
	performanceCount      uint64
	buttonChangeType      int32
}

// pointerPenInfo is the Win32 POINTER_PEN_INFO structure.
type pointerPenInfo struct {
	pointerInfo pointerInfo
	penFlags    uint32
	penMask     uint32
	pressure    uint32 // 0-1024
	rotation    uint32
	tiltX       int32 // -90 to +90
	tiltY       int32 // -90 to +90
}

// bitmapInfoHeader is the Win32 BITMAPINFOHEADER structure for DIB operations.
type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32 // negative = top-down DIB
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32 // BI_RGB = 0
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

// windowPlacement is the Win32 WINDOWPLACEMENT structure.
type windowPlacement struct {
	length           uint32
	flags            uint32
	showCmd          uint32
	ptMinPosition    point
	ptMaxPosition    point
	rcNormalPosition rect
}

// monitorInfo is the Win32 MONITORINFO structure.
type monitorInfo struct {
	cbSize    uint32
	rcMonitor rect
	rcWork    rect
	dwFlags   uint32
}

// windowPos is the Win32 WINDOWPOS structure WM_WINDOWPOSCHANGED points to.
type windowPos struct {
	hwnd            uintptr
	hwndInsertAfter uintptr
	x, y, cx, cy    int32
	flags           uint32
}

// win32Size is the Win32 SIZE structure used by WM_GETDPISCALEDSIZE.
type win32Size struct {
	cx, cy int32
}

// candidateForm mirrors the Win32 CANDIDATEFORM structure used by
// ImmSetCandidateWindow. Coordinates are client pixels of the window that owns
// the input context.
type candidateForm struct {
	dwIndex      uint32
	dwStyle      uint32
	ptCurrentPos point
	rcArea       rect
}

// compositionForm mirrors the Win32 COMPOSITIONFORM structure used by
// ImmSetCompositionWindow. Coordinates are client pixels of the window that
// owns the input context.
type compositionForm struct {
	dwStyle      uint32
	ptCurrentPos point
	rcArea       rect
}

// win32Window holds all per-window state for a single Win32 window.
// Implements both per-window methods on windowsPlatform (legacy Platform)
// and the PlatformWindow interface (multi-window PlatformManager).
type win32Window struct {
	id       WindowID         // unique ID assigned by PlatformManager.CreateWindow
	platform *windowsPlatform // back-reference for process-level operations (cursor, clipboard, etc.)

	hwnd        windows.HWND
	width       int
	height      int
	shouldClose bool
	inSizeMove  bool         // True during modal resize/move loop
	sizeMu      sync.RWMutex // Protects width, height, inSizeMove for thread-safe access

	// monitor is what the window last reported with EventMonitorChanged, and
	// monitorHandle the HMONITOR it was read from, touched by wndProc alone.
	monitor       monitorReport
	monitorHandle uintptr

	// Mouse state tracking
	mouseX        float64
	mouseY        float64
	buttons       gpucontext.Buttons
	modifiers     gpucontext.Modifiers
	mouseInWindow bool
	mouseMu       sync.RWMutex // Protects mouse state

	// Frameless window state
	frameless       bool
	hitTestCallback func(x, y float64) gpucontext.HitTestResult

	// Fullscreen state (borderless fullscreen, Chromium/GLFW pattern)
	fullscreen     bool
	savedPlacement windowPlacement
	savedStyle     uint32

	// fullscreenOnShow holds Config.Fullscreen until the first Show: DX12
	// refuses a swap chain for a window made fullscreen while hidden, so a
	// window opened fullscreen enters fullscreen once it is shown.
	fullscreenOnShow bool

	highSurrogate      uint16 // UTF-16 high surrogate for emoji/CJK supplementary chars
	modalFrameCallback func() // Called on WM_TIMER during modal drag/resize
	callbackMu         sync.RWMutex

	// Timestamp reference for event timing
	startTime time.Time

	// Cursor mode state (0=normal, 1=locked, 2=confined)
	cursorMode    int   // the mode requested
	savedCursorX  int32 // saved cursor position before locking
	savedCursorY  int32
	cursorCenterX int32 // window center in screen coords (for warp-back)
	cursorCenterY int32
	cursorHidden  bool // tracks ShowCursor balance
	// cursorModeInForce is the mode applied: the requested one while the
	// window is active, Normal otherwise.
	cursorModeInForce int
	// active is whether the window is the active window, as the last
	// WM_ACTIVATE said.
	active bool

	// cursor is the cursor WM_SETCURSOR shows over the client area: the
	// shape SetCursor set, 0 when it hid the cursor.
	cursor uintptr

	// pendingPositions are the SetCursorPosition moves, in client pixels,
	// whose WM_MOUSEMOVE has not arrived yet.
	pendingPositions cursorposition.Pending

	// Window size constraints in logical pixels (0 = unconstrained)
	minWidth  int
	minHeight int
	maxWidth  int
	maxHeight int

	// IME state. The tracker and the desired state are shared between the
	// window thread and IMEController calls from any goroutine, so imeMu
	// guards them; the native IMM32 calls themselves run only on the window
	// thread, through the wmIMEApply message.
	imeMu        sync.Mutex
	imeDestroyed bool
	ime          imeTracker
	// imeManaged is set by the first SetIMEEnabled call. Until then the window
	// leaves the system IME alone: its own composition UI and WM_CHAR results,
	// as before the IME controller existed, so apps that never configure IME
	// still accept CJK input (LEAD-023 F1).
	imeManaged       bool
	imeDetached      bool // native context detached (IACE_CHILDREN) as the app asked
	imeApplyPosted   bool // a wmIMEApply message is already queued
	imeCancelPending bool // NI_COMPOSITIONSTR/CPS_CANCEL not yet sent
	imeArea          gpucontext.IMECursorArea
	imeAreaSet       bool
	imePurpose       gpucontext.ContentPurpose
	imeHints         gpucontext.ContentHint
	imeSurrounding   gpucontext.IMESurroundingText
}

// windowsPlatform implements Platform for Windows.
// Holds process-level state and a registry of windows keyed by HWND.
type windowsPlatform struct {
	hinstance windows.Handle

	// polledMessage is the MSG PeekMessage fills. It lives here, not on the
	// stack, so passing its address to the API does not move it to the heap
	// on every poll.
	polledMessage msg

	// Window registry keyed by HWND for WndProc routing.
	windowMu sync.RWMutex
	windows  map[windows.HWND]*win32Window

	// Primary window for backward-compatible single-window API.
	primary *win32Window

	// Unified event queue for ALL windows (ADR-017).
	// wndProc pushes events here; PollEvents dequeues.
	// Qt6/GTK4/SDL3/winit all use this pattern.
	// Ring buffer (ADR-031): fixed capacity, zero allocs, drops oldest on overflow.
	events *eventqueue.Queue[Event]

	// keyboardLayout is the layout KeyLabel reads: the thread's at Init, then
	// each one WM_INPUTLANGCHANGE reports.
	keyboardLayout uintptr

	// Menu state — implementation in menu_windows.go.
	// menuMu guards pendingMenu; applyMenu reads on the OS message thread.
	menuMu      sync.Mutex
	pendingMenu []MenuItem
	hMenu       windows.Handle
}

// Global instance for window procedure callback
var globalPlatform *windowsPlatform

// windowClassName names, in UTF-16, the window class initProcess registers
// and Destroy unregisters. A constant without a NUL never fails to convert.
var windowClassName, _ = windows.UTF16PtrFromString("GoGPUWindow")

// wndProcCallback is wndProc as the callback the window class holds. It is
// made once per process: syscall.NewCallback never frees a callback, and a
// process can make only a limited number of them.
var wndProcCallback = syscall.NewCallback(wndProc)

// newPlatformManager returns a real PlatformManager for Win32.
// windowsPlatform implements PlatformManager natively: process-level Init()
// sets up DPI awareness, HINSTANCE, and registers the window class; then
// CreateWindow() creates individual HWND windows.
func newPlatformManager() PlatformManager {
	return &windowsPlatform{
		windows: make(map[windows.HWND]*win32Window),
		events:  eventqueue.New[Event](eventqueue.DefaultCapacity),
	}
}

// --- PlatformManager implementation on windowsPlatform ---

// initProcess performs process-level Win32 initialization:
// DPI awareness, HINSTANCE, window class registration, default cursor.
// Called by both the PlatformManager Init() and the legacy Platform Init(config).
func (p *windowsPlatform) initProcess() error {
	// OleInitialize MUST be the first COM call on the main thread.
	// It calls CoInitializeEx(STA) internally AND installs the OLE drag-drop
	// message filter. If CoInitializeEx is called first (e.g., by file dialogs),
	// OleInitialize returns S_FALSE without installing the message filter,
	// causing DoDragDrop to fail with CO_E_NOT_SUPPORTED.
	procOleInitialize.Call(0)

	// Enable per-monitor DPI awareness programmatically.
	if err := procSetProcessDpiAwarenessContext.Find(); err == nil {
		procSetProcessDpiAwarenessContext.Call(^uintptr(3)) // -4 as uintptr
	} else if err := procSetProcessDPIAware.Find(); err == nil {
		procSetProcessDPIAware.Call()
	}

	// Store global reference for WndProc callback routing
	globalPlatform = p

	// Get HINSTANCE
	ret, _, _ := procGetModuleHandleW.Call(0)
	p.hinstance = windows.Handle(ret)

	// Register window class
	wndClass := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		style:         0,
		lpfnWndProc:   wndProcCallback,
		hInstance:     p.hinstance,
		lpszClassName: windowClassName,
	}

	blackBrush, _, _ := procGetStockObject.Call(4) // BLACK_BRUSH = 4
	wndClass.hbrBackground = windows.Handle(blackBrush)

	wndClass.hCursor = windows.Handle(shapeCursor(0))

	// The window class is process-wide and registered once per process, so a
	// second Init here registers a class that already exists, which fails with
	// ERROR_CLASS_ALREADY_EXISTS. Ignore the result, as winit does
	// (winit-win32/src/window.rs: "We ignore errors because registering the
	// same window class twice would trigger an error, and because errors here
	// are detected during CreateWindowEx anyway"); a real failure fails
	// CreateWindowExW below, whose error carries the Win32 code.
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wndClass)))

	return nil
}

// monitorDpiFromPoint returns the effective DPI for the monitor at (x, y).
// Pass usePrimary=true (and any x, y) to query the primary monitor.
// Returns 96 as a safe fallback when the shcore API is unavailable (pre-Win8.1).
func monitorDpiFromPoint(x, y int32, usePrimary bool) uint32 {
	var ptPacked uintptr
	var flag uintptr
	if usePrimary {
		flag = monitorDefaultToPrimary
		// ptPacked stays 0 — position is ignored with DEFAULTTOPRIMARY
	} else {
		// Pack POINT{x, y} into a single uintptr (x64: struct fits in one register).
		ptPacked = uintptr(uint32(x)) | (uintptr(uint32(y)) << 32)
		flag = monitorDefaultToNearest
	}
	monitor, _, _ := procMonitorFromPoint.Call(ptPacked, flag)
	if monitor == 0 {
		return 96
	}
	return monitorDpi(monitor)
}

// monitorDpi returns the effective DPI of monitor, a HMONITOR. Returns 96 as
// a safe fallback when the shcore API is unavailable (pre-Win8.1).
func monitorDpi(monitor uintptr) uint32 {
	if err := procGetDpiForMonitor.Find(); err != nil {
		return 96 // shcore.dll not available (pre-Win8.1)
	}
	var dpiX, dpiY uint32
	hr, _, _ := syscall.SyscallN(procGetDpiForMonitor.Addr(),
		monitor,
		mdtEffectiveDpi,
		uintptr(unsafe.Pointer(&dpiX)),
		uintptr(unsafe.Pointer(&dpiY)))
	if hr != 0 || dpiX == 0 {
		return 96
	}
	return dpiX
}

// dpiForWindow returns the window's effective DPI. user32!GetDpiForWindow
// exists only from Windows 10 1607; on older systems the lazy call would panic
// at the first window (issue #472), so the export is probed once and the screen
// DC's LOGPIXELSX is the fallback. hwnd may be 0, which also selects the
// fallback.
func dpiForWindow(hwnd uintptr) uint32 {
	dpiForWindowOnce.Do(func() {
		dpiForWindowFound = procGetDpiForWindow.Find() == nil
	})
	return dpiForWindowWith(dpiForWindowFound, hwnd)
}

// dpiForWindowWith is the testable form of dpiForWindow: found says whether
// user32 exports GetDpiForWindow.
func dpiForWindowWith(found bool, hwnd uintptr) uint32 {
	if found && hwnd != 0 {
		if dpi, _, _ := syscall.SyscallN(procGetDpiForWindow.Addr(), hwnd); dpi != 0 {
			return uint32(dpi)
		}
	}
	hdc, _, _ := syscall.SyscallN(procGetDC.Addr(), 0) // screen DC
	if hdc == 0 {
		return 96
	}
	dpi, _, _ := syscall.SyscallN(procGetDeviceCaps.Addr(), hdc, logpixelsx)
	syscall.SyscallN(procReleaseDC.Addr(), 0, hdc)
	if dpi == 0 {
		return 96
	}
	return uint32(dpi)
}

var (
	dpiForWindowOnce  sync.Once
	dpiForWindowFound bool
)

// adjustWindowRectForDpi adjusts r (initially client rect) to include the window frame
// at the given DPI. Falls back to AdjustWindowRectEx on pre-Win10 1607 systems.
func adjustWindowRectForDpi(r *rect, style uintptr, dpi uint32) {
	if err := procAdjustWindowRectExForDpi.Find(); err == nil {
		syscall.SyscallN(procAdjustWindowRectExForDpi.Addr(),
			uintptr(unsafe.Pointer(r)),
			style,
			0, // bMenu = FALSE
			0, // dwExStyle = 0
			uintptr(dpi))
	} else {
		syscall.SyscallN(procAdjustWindowRectEx.Addr(),
			uintptr(unsafe.Pointer(r)),
			style,
			0, // bMenu = FALSE
			0) // dwExStyle = 0
	}
}

// dwmBlurBehind mirrors the native DWM_BLURBEHIND structure.
type dwmBlurBehind struct {
	dwFlags                uint32
	fEnable                uint32
	hRgnBlur               uintptr
	fTransitionOnMaximized uint32
}

// enableDwmBlurBehind enables per-pixel-alpha compositing for the window
// using DwmEnableBlurBehindWindow with an empty blur region — the winit/SDL3
// pattern documented in ADR-060. WS_EX_LAYERED is intentionally NOT used:
// it is GDI whole-window opacity, not per-pixel alpha with GPU rendering.
func enableDwmBlurBehind(hwnd windows.HWND) {
	if hwnd == 0 {
		return
	}
	// CreateRectRgn(0, 0, -1, -1) creates an empty region.
	rgn, _, _ := procCreateRectRgn.Call(0, 0, ^uintptr(0), ^uintptr(0))
	if rgn == 0 {
		return
	}
	defer procDeleteObject.Call(rgn)

	bb := dwmBlurBehind{
		dwFlags:  dwmBBEnable | dwmBBBlurRegion,
		fEnable:  1, // TRUE
		hRgnBlur: rgn,
	}
	hr, _, _ := procDwmEnableBlurBehindWindow.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&bb)))
	if hr != 0 {
		// Non-fatal: DWM can be unavailable (e.g. Server Core, DWM disabled);
		// the window simply stays opaque.
		slog.Debug("gogpu: DwmEnableBlurBehindWindow failed, window stays opaque",
			"hr", hr)
	}
}

// createWindowWin32 creates a new Win32 HWND window from the given config.
// Shared between PlatformManager.CreateWindow and the legacy Init(config).
func (p *windowsPlatform) createWindowWin32(config Config) (*win32Window, error) {
	titlePtr, err := windows.UTF16PtrFromString(config.Title)
	if err != nil {
		return nil, fmt.Errorf("utf16 title: %w", err)
	}

	style := uintptr(wsOverlappedWindow)

	// WS_EX_NOREDIRECTIONBITMAP is only safe for the DX12 DirectComposition
	// path. Vulkan/GLES/Software and Auto present through the HWND and need
	// the DWM redirection surface; for them Transparent uses the legacy
	// DwmEnableBlurBehindWindow path below.
	useDComp := config.Transparent && config.UseDirectComposition
	dwExStyle := uintptr(0)
	if useDComp {
		dwExStyle = wsExNoRedirectionBitmap
	}

	// Best-guess DPI before HWND exists (SDL3 hybrid pattern).
	// Position is CW_USEDEFAULT → query primary monitor.
	guessDpi := monitorDpiFromPoint(0, 0, true)
	guessScale := float64(guessDpi) / 96.0

	// Scale logical → physical and include window frame.
	outerRect := rect{
		left:   0,
		top:    0,
		right:  int32(float64(config.Width) * guessScale),
		bottom: int32(float64(config.Height) * guessScale),
	}
	adjustWindowRectForDpi(&outerRect, style, guessDpi)
	physW := outerRect.right - outerRect.left
	physH := outerRect.bottom - outerRect.top

	// Create window with pre-scaled outer dimensions.
	hwnd, _, createErr := procCreateWindowExW.Call(
		dwExStyle,
		uintptr(unsafe.Pointer(windowClassName)),
		uintptr(unsafe.Pointer(titlePtr)),
		style,
		uintptr(cwUseDefault),
		uintptr(cwUseDefault),
		uintptr(physW),
		uintptr(physH),
		0, 0,
		uintptr(p.hinstance),
		0,
	)
	if hwnd == 0 {
		return nil, fmt.Errorf("CreateWindowExW failed: %w", createErr)
	}

	// Post-create verify — if the window landed on a monitor with a
	// different DPI than our guess, recalculate and reposition.
	actualDpi := dpiForWindow(hwnd)
	if actualDpi != guessDpi {
		actualScale := float64(actualDpi) / 96.0
		fixRect := rect{
			left:   0,
			top:    0,
			right:  int32(float64(config.Width) * actualScale),
			bottom: int32(float64(config.Height) * actualScale),
		}
		adjustWindowRectForDpi(&fixRect, style, actualDpi)
		fixW := fixRect.right - fixRect.left
		fixH := fixRect.bottom - fixRect.top
		procSetWindowPos.Call(hwnd, 0, 0, 0,
			uintptr(fixW), uintptr(fixH),
			swpNoMove|swpNoZOrder|swpNoActivate)
	}

	w := &win32Window{
		hwnd:      windows.HWND(hwnd),
		width:     config.Width,
		height:    config.Height,
		frameless: config.Frameless,
		startTime: time.Now(),
		cursor:    shapeCursor(0),

		fullscreenOnShow: config.Fullscreen,
	}

	// Register window in the map for WndProc routing
	p.windowMu.Lock()
	p.windows[w.hwnd] = w
	p.windowMu.Unlock()

	// The monitor the window opens on is known without an event; only a
	// change after this reports one.
	monitor, metrics, known := w.readMonitor()
	w.monitorHandle = monitor
	w.monitor.record(metrics, known)

	// Enable file drag-and-drop (WM_DROPFILES from shell32).
	procDragAcceptFiles.Call(uintptr(w.hwnd), 1) // TRUE

	// Enable DWM shadow for frameless windows. Transparent windows must skip
	// the DwmExtendFrameIntoClientArea call: it switches the window onto the
	// DWM glass composition path, which overrides DirectComposition per-pixel
	// alpha (semi-transparent content renders as an opaque tint — verified on
	// Windows 11 with gogpu#361). Frameless transparent windows therefore lose
	// the DWM system shadow; apps should draw their own shadow in-content.
	// SetWindowPos(swpFrameChanged) + updateSize are still required so the
	// WM_NCCALCSIZE JBR path removes the title bar.
	if config.Frameless {
		type margins struct {
			cxLeftWidth, cxRightWidth, cyTopHeight, cyBottomHeight int32
		}
		if !config.Transparent {
			m := margins{0, 0, 0, 1}
			procDwmExtendFrameIntoClient.Call(uintptr(w.hwnd), uintptr(unsafe.Pointer(&m)))
		}
		procSetWindowPos.Call(uintptr(w.hwnd), 0, 0, 0, 0, 0,
			swpNoMove|swpNoSize|swpNoZOrder|swpFrameChanged)
		w.updateSize()
	}

	// Transparent windows use one of two paths:
	//   - DirectComposition (explicit DX12): WS_EX_NOREDIRECTIONBITMAP was set
	//     at creation; blur-behind must NOT be enabled (winit skips it too).
	//   - Legacy blur-behind: Vulkan/GLES/Software/Auto present through the
	//     HWND and need the DWM redirection surface to stay visible.
	if config.Transparent {
		if useDComp {
			slog.Debug("gogpu: transparent window created with WS_EX_NOREDIRECTIONBITMAP (DirectComposition)",
				"hwnd", hwnd)
		} else {
			enableDwmBlurBehind(w.hwnd)
			slog.Debug("gogpu: transparent window created (legacy blur-behind path)",
				"hwnd", hwnd)
		}
	}

	w.updateSize()

	return w, nil
}

// CreateWindow implements PlatformManager.CreateWindow.
func (p *windowsPlatform) CreateWindow(config Config) (PlatformWindow, error) {
	w, err := p.createWindowWin32(config)
	if err != nil {
		return nil, err
	}
	w.id = NewWindowID()
	w.platform = p
	w.minWidth = config.MinWidth
	w.minHeight = config.MinHeight
	w.maxWidth = config.MaxWidth
	w.maxHeight = config.MaxHeight
	if p.primary == nil {
		p.primary = w
		// Apply any menu registered via SetApplicationMenu before the window existed.
		p.menuMu.Lock()
		hasPending := len(p.pendingMenu) > 0
		p.menuMu.Unlock()
		if hasPending {
			p.applyMenu()
		}
	} else {
		// Propagate the render timer callback so secondary windows also fire
		// modalFrameTick during their own drag/resize modal loops.
		p.primary.callbackMu.RLock()
		cb := p.primary.modalFrameCallback
		p.primary.callbackMu.RUnlock()
		if cb != nil {
			w.setModalFrameCallback(cb)
		}
	}
	return w, nil
}

// --- PlatformWindow implementation on win32Window ---

func (w *win32Window) ID() WindowID { return w.id }

func (w *win32Window) GetHandle() (instance, window uintptr) {
	if w.platform != nil {
		return uintptr(w.platform.hinstance), uintptr(w.hwnd)
	}
	return 0, uintptr(w.hwnd)
}

func (w *win32Window) ScaleFactor() float64 { return w.scaleFactor() }

func (w *win32Window) PrepareFrame() PrepareFrameResult {
	physW, physH := w.PhysicalSize()
	return PrepareFrameResult{
		ScaleFactor:    w.scaleFactor(),
		PhysicalWidth:  uint32(physW),
		PhysicalHeight: uint32(physH),
	}
}

func (w *win32Window) ShouldClose() bool { return w.shouldClose }

func (w *win32Window) SetTitle(title string) {
	if titlePtr, err := windows.UTF16PtrFromString(title); err == nil {
		procSetWindowTextW := user32.NewProc("SetWindowTextW")
		procSetWindowTextW.Call(uintptr(w.hwnd), uintptr(unsafe.Pointer(titlePtr)))
	}
}

func (w *win32Window) SetMinSize(width, height int) {
	w.sizeMu.Lock()
	w.minWidth = width
	w.minHeight = height
	w.sizeMu.Unlock()
}

func (w *win32Window) SetMaxSize(width, height int) {
	w.sizeMu.Lock()
	w.maxWidth = width
	w.maxHeight = height
	w.sizeMu.Unlock()
}

// SetCursor sets the cursor shown over this window's client area: at once
// when the cursor is there, and at each WM_SETCURSOR after.
func (w *win32Window) SetCursor(cursorID int) {
	w.cursor = shapeCursor(cursorID)
	w.mouseMu.RLock()
	inside := w.mouseInWindow
	w.mouseMu.RUnlock()
	if inside {
		procSetCursor.Call(w.cursor)
	}
}

func (w *win32Window) SetFrameless(frameless bool) {
	w.callbackMu.Lock()
	w.frameless = frameless
	w.callbackMu.Unlock()

	type margins struct {
		cxLeftWidth, cxRightWidth, cyTopHeight, cyBottomHeight int32
	}
	var m margins
	if frameless {
		m = margins{0, 0, 0, 1}
	}
	procDwmExtendFrameIntoClient.Call(uintptr(w.hwnd), uintptr(unsafe.Pointer(&m)))
	procSetWindowPos.Call(uintptr(w.hwnd), 0, 0, 0, 0, 0,
		swpNoMove|swpNoSize|swpNoZOrder|swpFrameChanged)
}

func (w *win32Window) IsFrameless() bool {
	w.callbackMu.RLock()
	defer w.callbackMu.RUnlock()
	return w.frameless
}

func (w *win32Window) SetHitTestCallback(fn func(x, y float64) gpucontext.HitTestResult) {
	w.callbackMu.Lock()
	defer w.callbackMu.Unlock()
	w.hitTestCallback = fn
}

func (w *win32Window) Minimize() {
	procShowWindow.Call(uintptr(w.hwnd), swMinimize)
}

func (w *win32Window) Maximize() {
	ret, _, _ := procIsZoomed.Call(uintptr(w.hwnd))
	if ret != 0 {
		procShowWindow.Call(uintptr(w.hwnd), swRestore)
	} else {
		procShowWindow.Call(uintptr(w.hwnd), swMaximize)
	}
}

func (w *win32Window) IsMaximized() bool {
	ret, _, _ := procIsZoomed.Call(uintptr(w.hwnd))
	return ret != 0
}

// SetFullscreen enters or exits borderless fullscreen mode (Chromium/GLFW pattern).
// On enter: saves window style and placement, removes decorations, covers the monitor.
// On exit: restores saved style and placement, removes topmost z-order.
func (w *win32Window) SetFullscreen(fullscreen bool) {
	if fullscreen == w.fullscreen {
		return
	}
	if fullscreen {
		// Save current window placement and style for restore.
		w.savedPlacement.length = uint32(unsafe.Sizeof(w.savedPlacement))
		procGetWindowPlacement.Call(uintptr(w.hwnd), uintptr(unsafe.Pointer(&w.savedPlacement)))
		style, _, _ := procGetWindowLongPtrW.Call(uintptr(w.hwnd), gwlStyle)
		w.savedStyle = uint32(style)

		// Remove window decorations.
		procSetWindowLongPtrW.Call(uintptr(w.hwnd), gwlStyle,
			style & ^uintptr(wsOverlappedWindow))

		// Get the monitor that contains this window.
		monitor, _, _ := procMonitorFromWindow.Call(uintptr(w.hwnd), monitorDefaultToNearest)
		var mi monitorInfo
		mi.cbSize = uint32(unsafe.Sizeof(mi))
		procGetMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&mi)))

		// Cover the entire monitor and set topmost.
		procSetWindowPos.Call(uintptr(w.hwnd), hwndTopmost,
			uintptr(mi.rcMonitor.left), uintptr(mi.rcMonitor.top),
			uintptr(mi.rcMonitor.right-mi.rcMonitor.left),
			uintptr(mi.rcMonitor.bottom-mi.rcMonitor.top),
			swpNoActivate|swpFrameChanged)
	} else {
		// Restore window decorations.
		procSetWindowLongPtrW.Call(uintptr(w.hwnd), gwlStyle, uintptr(w.savedStyle))
		// Restore window placement (position and size).
		procSetWindowPlacement.Call(uintptr(w.hwnd), uintptr(unsafe.Pointer(&w.savedPlacement)))
		// Remove topmost z-order.
		procSetWindowPos.Call(uintptr(w.hwnd), hwndNotopmost,
			0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate|swpFrameChanged)
	}
	w.fullscreen = fullscreen
}

// IsFullscreen returns true if the window is in borderless fullscreen mode.
func (w *win32Window) IsFullscreen() bool {
	return w.fullscreen
}

// MonitorMetrics returns the device-pixel size of the monitor holding most of
// the window, the rect SetFullscreen covers, and its effective DPI as a scale.
func (w *win32Window) MonitorMetrics() (MonitorMetrics, bool) {
	_, metrics, ok := w.readMonitor()
	return metrics, ok
}

// readMonitor answers the HMONITOR holding most of the window and what it
// measures.
func (w *win32Window) readMonitor() (uintptr, MonitorMetrics, bool) {
	monitor, _, _ := syscall.SyscallN(procMonitorFromWindow.Addr(), uintptr(w.hwnd), monitorDefaultToNearest)
	if monitor == 0 {
		return 0, MonitorMetrics{}, false
	}
	var mi monitorInfo
	mi.cbSize = uint32(unsafe.Sizeof(mi))
	if ret, _, _ := syscall.SyscallN(procGetMonitorInfoW.Addr(), monitor, uintptr(unsafe.Pointer(&mi))); ret == 0 {
		return monitor, MonitorMetrics{}, false
	}
	return monitor, MonitorMetrics{
		Width:  int(mi.rcMonitor.right - mi.rcMonitor.left),
		Height: int(mi.rcMonitor.bottom - mi.rcMonitor.top),
		Scale:  float64(monitorDpi(monitor)) / 96.0,
	}, true
}

// RequestSize resizes the window's content area to the given logical size in DIP.
// Ignores the request when fullscreen. If the window is maximized, it is restored
// first (winit pattern). The window position is preserved (SWP_NOMOVE).
func (w *win32Window) RequestSize(width, height int) {
	if w.fullscreen {
		return
	}

	// Clamp to constraints.
	w.sizeMu.RLock()
	if w.minWidth > 0 && width < w.minWidth {
		width = w.minWidth
	}
	if w.minHeight > 0 && height < w.minHeight {
		height = w.minHeight
	}
	if w.maxWidth > 0 && width > w.maxWidth {
		width = w.maxWidth
	}
	if w.maxHeight > 0 && height > w.maxHeight {
		height = w.maxHeight
	}
	w.sizeMu.RUnlock()

	// Restore from maximized state before resizing (winit pattern).
	ret, _, _ := procIsZoomed.Call(uintptr(w.hwnd))
	if ret != 0 {
		procShowWindow.Call(uintptr(w.hwnd), swRestore)
	}

	// Scale logical DIP to physical pixels.
	dpi := dpiForWindow(uintptr(w.hwnd))
	scale := float64(dpi) / 96.0
	physW := int32(float64(width) * scale)
	physH := int32(float64(height) * scale)

	// Add window frame to get outer dimensions.
	style, _, _ := procGetWindowLongPtrW.Call(uintptr(w.hwnd), gwlStyle)
	outerRect := rect{left: 0, top: 0, right: physW, bottom: physH}
	adjustWindowRectForDpi(&outerRect, style, dpi)

	outerW := uintptr(outerRect.right - outerRect.left)
	outerH := uintptr(outerRect.bottom - outerRect.top)
	if w.frameless {
		// JBR: WM_NCCALCSIZE removes the top NC area (title bar + top frame
		// + padded border) and folds it into the client area, but
		// AdjustWindowRect still included it in the outer height. Subtract it
		// here so the client area matches the requested logical size.
		cyCaption, _, _ := procGetSystemMetrics.Call(smCYCaption)
		cyFrame, _, _ := procGetSystemMetrics.Call(smCYSizeFrame)
		cyPadded, _, _ := procGetSystemMetrics.Call(smCXPaddedBorder)
		topNC := cyCaption + cyFrame + cyPadded
		if topNC < outerH {
			outerH -= topNC
		}
	}

	procSetWindowPos.Call(uintptr(w.hwnd), 0, 0, 0,
		outerW, outerH,
		swpNoMove|swpNoZOrder|swpNoActivate)
}

func (w *win32Window) Close() {
	procPostMessageW.Call(uintptr(w.hwnd), wmClose, 0, 0)
}

func (w *win32Window) Show() {
	procShowWindow.Call(uintptr(w.hwnd), swShowNA)
	procBringWindowToTop.Call(uintptr(w.hwnd))
	procSetForegroundWindow.Call(uintptr(w.hwnd))
	procSetFocusW.Call(uintptr(w.hwnd))
	procUpdateWindow.Call(uintptr(w.hwnd))
	if w.fullscreenOnShow {
		w.fullscreenOnShow = false
		w.SetFullscreen(true)
	}
}

// Hide hides the window (ShowWindow with SW_HIDE).
func (w *win32Window) Hide() {
	procShowWindow.Call(uintptr(w.hwnd), swHide)
}

// SetPosition moves the window to the given logical screen position (DIP),
// scaling to physical pixels with the window's current DPI. Size and
// Z-order are preserved (winit pattern).
func (w *win32Window) SetPosition(x, y int) {
	dpi := dpiForWindow(uintptr(w.hwnd))
	scale := float64(dpi) / 96.0
	physX := int32(float64(x) * scale)
	physY := int32(float64(y) * scale)

	procSetWindowPos.Call(uintptr(w.hwnd), 0,
		uintptr(physX), uintptr(physY), 0, 0,
		swpNoSize|swpNoZOrder|swpNoActivate)
}

func (w *win32Window) SyncFrame() {
	if w.InSizeMove() {
		procDwmFlush.Call()
	}
}

func (w *win32Window) SetCursorMode(mode int) {
	w.setCursorMode(mode)
}

// CursorMode returns the cursor mode in force: Normal while the window is not
// active, whatever was requested.
func (w *win32Window) CursorMode() int {
	return w.cursorModeInForce
}

// SetCursorPosition moves the cursor to a point in the client area
// (SetCursorPos). Windows reports the move as a WM_MOUSEMOVE, which is dropped. While Locked
// the cursor stays parked and the point is where releasing the lock puts it;
// while Confined, ClipCursor keeps the cursor in the client area.
func (w *win32Window) SetCursorPosition(x, y float64) error {
	scale := w.scaleFactor()
	target := point{x: int32(math.Round(x * scale)), y: int32(math.Round(y * scale))}
	procClientToScreen.Call(uintptr(w.hwnd), uintptr(unsafe.Pointer(&target)))
	if w.cursorMode == 1 {
		w.savedCursorX = target.x
		w.savedCursorY = target.y
		return nil
	}

	var from point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&from)))
	if ok, _, err := procSetCursorPos.Call(uintptr(target.x), uintptr(target.y)); ok == 0 {
		return fmt.Errorf("gogpu: SetCursorPos failed: %w", err)
	}
	// Read the position back: ClipCursor may have stopped the cursor short of
	// the target. A cursor that did not move gets no WM_MOUSEMOVE.
	var to point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&to)))
	if to != from {
		procScreenToClient.Call(uintptr(w.hwnd), uintptr(unsafe.Pointer(&to)))
		w.pendingPositions.Add(to.x, to.y)
	}
	return nil
}

func (w *win32Window) SetModalFrameCallback(fn func()) {
	w.setModalFrameCallback(fn)
}

func (w *win32Window) SetHeaderAlignment(_ int) {} // Win32 title bar is drawn by DWM; alignment is not supported

// StartDrag initiates an outgoing drag-and-drop via COM DoDragDrop.
// Blocks until the drag completes; done fires before returning.
func (w *win32Window) StartDrag(paths []string, done func(DragResult)) {
	startDragWindows(paths, done)
}

func (w *win32Window) Destroy() {
	w.destroyIMEState()
	// The cursor mode in force is given up here: once the window leaves
	// p.windows, the deactivation DestroyWindow sends no longer reaches
	// applyCursorMode, and the clip, which is the whole system's, would
	// outlive the window and the process.
	w.active = false
	w.applyCursorMode()
	if w.platform != nil {
		w.platform.windowMu.Lock()
		delete(w.platform.windows, w.hwnd)
		w.platform.windowMu.Unlock()
	}
	// The HWND is read under imeMu: IMEController calls from other goroutines
	// capture it there (imeContext), and Destroy runs while they may still be
	// in flight.
	w.imeMu.Lock()
	hwnd := uintptr(w.hwnd)
	w.imeMu.Unlock()
	if hwnd != 0 {
		procDestroyWindow.Call(hwnd)
		w.imeMu.Lock()
		w.hwnd = 0
		w.imeMu.Unlock()
	}
}

// Verify PlatformWindow interface compliance.
var _ PlatformWindow = (*win32Window)(nil)

// Verify PlatformManager interface compliance (the manager methods are
// split between initManager/CreateWindow above and the existing process-level
// methods like PollEvents, WaitEvents, etc. already on windowsPlatform).
var _ PlatformManager = (*windowsPlatform)(nil)

// Init implements PlatformManager.Init — process-level initialization only.
func (p *windowsPlatform) Init() error {
	p.keyboardLayout, _, _ = procGetKeyboardLayout.Call(0)
	return p.initProcess()
}

// KeyLabel answers the character the current layout prints on key,
// unshifted: what ToUnicodeEx types for the virtual key the layout puts at
// key's scancode, with no modifier down. A dead key answers its spacing
// character, and leaves no dead key pending.
func (p *windowsPlatform) KeyLabel(key gpucontext.Key) rune {
	scancode, ok := scancodeOfKey(key)
	if !ok {
		return 0
	}
	// MapVirtualKeyEx takes an extended scancode with its 0xE0 prefix.
	prefixed := scancode
	if scancode&kfExtended != 0 {
		prefixed = 0xE000 | scancode&0xFF
	}
	virtualKey, _, _ := syscall.SyscallN(procMapVirtualKeyExW.Addr(), prefixed, mapvkVscToVkEx, p.keyboardLayout)
	if virtualKey == 0 {
		return 0
	}
	var keyState [256]byte
	var text [8]uint16
	result, _, _ := syscall.SyscallN(procToUnicodeEx.Addr(), virtualKey, scancode&0xFF,
		uintptr(unsafe.Pointer(&keyState[0])), uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)),
		toUnicodeKeepKeyboardState, p.keyboardLayout)
	count := int32(result)
	switch {
	case count == 0:
		return 0
	case count < 0:
		// A dead key, its spacing character in text.
		count = 1
	}
	return utf16.Decode(text[:count])[0]
}

func (w *win32Window) updateSize() {
	var r rect
	syscall.SyscallN(procGetClientRect.Addr(), uintptr(w.hwnd), uintptr(unsafe.Pointer(&r)))

	w.sizeMu.Lock()
	w.width = int(r.right - r.left)
	w.height = int(r.bottom - r.top)
	w.sizeMu.Unlock()
}

func (p *windowsPlatform) PollEvents() Event {
	// Process all pending Windows messages (NULL HWND = all windows on this thread).
	// syscall.SyscallN directly: LazyProc.Call is //go:uintptrescapes and
	// allocates its arguments on every call. The message's address is
	// converted in each argument list, which keeps it valid for the call
	// (unsafe.Pointer rule 4); a uintptr held in a variable would not.
	for {
		ret, _, _ := syscall.SyscallN(procPeekMessageW.Addr(), uintptr(unsafe.Pointer(&p.polledMessage)), 0, 0, 0, pmRemove)
		if ret == 0 {
			break
		}
		syscall.SyscallN(procTranslateMessage.Addr(), uintptr(unsafe.Pointer(&p.polledMessage)))
		syscall.SyscallN(procDispatchMessageW.Addr(), uintptr(unsafe.Pointer(&p.polledMessage)))
	}

	// If an IME ended without a post-END WM_CHAR result, terminate the pending
	// lifecycle now rather than leaving it open indefinitely. The adapter maps
	// an empty post-END result to cancellation.
	p.flushPendingIMECharResults()

	return p.dequeueEvent()
}

// flushPendingIMECharResults closes a post-END character-result lifecycle
// that no further WM_CHAR message completed.
func (p *windowsPlatform) flushPendingIMECharResults() {
	p.windowMu.RLock()
	defer p.windowMu.RUnlock()
	for _, w := range p.windows {
		w.imeMu.Lock()
		pending := w.ime.hasPendingCharResult()
		w.imeMu.Unlock()
		if pending {
			w.finishIMECharResult()
		}
	}
}

func (p *windowsPlatform) ShouldClose() bool {
	return p.primary.shouldClose
}

func (p *windowsPlatform) LogicalSize() (width, height int) {
	return p.primary.LogicalSize()
}

func (w *win32Window) LogicalSize() (width, height int) {
	w.sizeMu.RLock()
	defer w.sizeMu.RUnlock()

	scale := w.scaleFactor()
	if scale <= 0 || scale == 1.0 {
		return w.width, w.height
	}
	return int(float64(w.width) / scale), int(float64(w.height) / scale)
}

func (p *windowsPlatform) PhysicalSize() (width, height int) {
	return p.primary.PhysicalSize()
}

func (w *win32Window) PhysicalSize() (width, height int) {
	w.sizeMu.RLock()
	defer w.sizeMu.RUnlock()
	return w.width, w.height
}

// reportMonitorChange queues EventMonitorChanged when what MonitorMetrics
// answers differs from what the window last reported. wndProc calls it.
func (w *win32Window) reportMonitorChange(p *windowsPlatform) {
	monitor, metrics, known := w.readMonitor()
	w.monitorHandle = monitor
	if w.monitor.record(metrics, known) {
		p.queueEvent(Event{Type: EventMonitorChanged, WindowID: w.id})
	}
}

// scaleFactor returns the DPI scale factor for the window.
// Must NOT hold sizeMu (calls syscall).
func (w *win32Window) scaleFactor() float64 {
	dpi := dpiForWindow(uintptr(w.hwnd))
	return float64(dpi) / 96.0
}

func (p *windowsPlatform) InSizeMove() bool {
	return p.primary.InSizeMove()
}

func (w *win32Window) InSizeMove() bool {
	w.sizeMu.RLock()
	defer w.sizeMu.RUnlock()
	return w.inSizeMove
}

func (p *windowsPlatform) GetHandle() (instance, window uintptr) {
	return uintptr(p.hinstance), uintptr(p.primary.hwnd)
}

// SetModalFrameCallback registers a callback invoked via WM_TIMER during
// the Win32 modal drag/resize loop to keep rendering alive.
//
// When the user drags or resizes a window, DefWindowProc enters a modal
// message loop that blocks the application's main loop. A 16ms timer
// (~60fps) fires WM_TIMER messages inside this modal loop, invoking
// the callback to render frames and update application state.
//
// The callback runs on the main thread (same as the normal main loop),
// preserving the existing serialization between onUpdate and onDraw.
//
// Future: An independent render thread would eliminate this mechanism
// by decoupling the render loop from the message pump. See ROADMAP.md.
func (p *windowsPlatform) SetModalFrameCallback(fn func()) {
	p.primary.setModalFrameCallback(fn)
}

func (w *win32Window) setModalFrameCallback(fn func()) {
	w.callbackMu.Lock()
	w.modalFrameCallback = fn
	w.callbackMu.Unlock()
}

// Destroy implements PlatformManager.Destroy.
// Destroys all remaining windows and releases process-level resources.
// The window class stays registered for the process: it is process-wide,
// initProcess tolerates registering it again, and unregistering it would pull
// the class out from under a platform in the same process that is still open.
// Pattern: collect + remove under lock, then DestroyWindow outside lock.
// DestroyWindow sends WM_DESTROY synchronously to wndProc, which needs
// windowMu.RLock — holding the write lock would deadlock.
// Same pattern as win32Window.Destroy and GLFW's RemovePropW-before-DestroyWindow.
func (p *windowsPlatform) Destroy() {
	p.windowMu.Lock()
	toDestroy := make([]*win32Window, 0, len(p.windows))
	for hwnd, w := range p.windows {
		if w != nil {
			// The cursor mode in force is given up, as win32Window.Destroy
			// does.
			w.active = false
			w.applyCursorMode()
		}
		toDestroy = append(toDestroy, w)
		delete(p.windows, hwnd)
	}
	p.windowMu.Unlock()

	for _, w := range toDestroy {
		if w == nil {
			continue
		}
		w.destroyIMEState()
		w.imeMu.Lock()
		hwnd := uintptr(w.hwnd)
		w.imeMu.Unlock()
		if hwnd != 0 {
			procDestroyWindow.Call(hwnd)
		}
	}
	p.hMenu = 0
	p.primary = nil
	globalPlatform = nil
}

// WaitEvents blocks until at least one OS event is available.
// MsgWaitForMultipleObjectsEx blocks the thread with zero CPU usage until
// input arrives. MWMO_INPUTAVAILABLE returns immediately if messages are
// already queued. Does NOT remove messages; PollEvents (PeekMessage) does that.
func (p *windowsPlatform) WaitEvents() {
	procMsgWaitForMultipleObjectsEx.Call(
		0,                       // nCount (no handles)
		0,                       // pHandles (nil)
		uintptr(infinite),       // dwMilliseconds
		uintptr(qsAllinput),     // dwWakeMask
		uintptr(mwmoInputAvail), // dwFlags
	)
}

// WakeUp unblocks WaitEvents from any goroutine.
// PostMessageW is thread-safe and wakes MsgWaitForMultipleObjectsEx.
// With no window open there is nothing to post to, and nothing waits:
// only a HostLoop runs with no window, and it never calls WaitEvents.
func (p *windowsPlatform) WakeUp() {
	if p.primary == nil {
		return
	}
	syscall.SyscallN(procPostMessageW.Addr(), uintptr(p.primary.hwnd), uintptr(wmWakeUp), 0, 0)
}

// ScaleFactor returns the DPI scale factor for the primary window, or the primary
// monitor DPI when called before window creation (satisfies PlatScaleProvider).
func (p *windowsPlatform) ScaleFactor() float64 {
	if p.primary != nil {
		return p.primary.scaleFactor()
	}
	return float64(monitorDpiFromPoint(0, 0, true)) / 96.0
}

func (p *windowsPlatform) PrepareFrame() PrepareFrameResult {
	w, h := p.primary.PhysicalSize()
	return PrepareFrameResult{
		ScaleFactor:    p.primary.scaleFactor(),
		PhysicalWidth:  uint32(w),
		PhysicalHeight: uint32(h),
	}
}

func (p *windowsPlatform) ClipboardRead() (string, error) {
	ret, _, _ := procOpenClipboard.Call(uintptr(p.primary.hwnd))
	if ret == 0 {
		return "", fmt.Errorf("OpenClipboard failed")
	}
	defer procCloseClipboard.Call()

	h, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return "", nil // clipboard empty or not text
	}

	ptr, _, _ := procGlobalLock.Call(h)
	if ptr == 0 {
		return "", fmt.Errorf("GlobalLock failed")
	}
	defer procGlobalUnlock.Call(h)

	// Read UTF-16 null-terminated string from locked global memory.
	// ptr is a valid address returned by GlobalLock; we must convert
	// uintptr -> unsafe.Pointer to read it.  go vet flags this pattern
	// but it is the standard way to work with Win32 memory APIs.
	p16 := (*uint16)(unsafe.Pointer(ptr)) //nolint:govet // syscall return value from GlobalLock
	text := windows.UTF16PtrToString(p16)
	return text, nil
}

func (p *windowsPlatform) ClipboardWrite(text string) error {
	ret, _, _ := procOpenClipboard.Call(uintptr(p.primary.hwnd))
	if ret == 0 {
		return fmt.Errorf("OpenClipboard failed")
	}
	defer procCloseClipboard.Call()

	procEmptyClipboard.Call()

	utf16Text, err := windows.UTF16FromString(text)
	if err != nil {
		return err
	}

	size := len(utf16Text) * 2 // UTF-16 = 2 bytes per char
	h, _, _ := procGlobalAlloc.Call(gmemMoveable, uintptr(size))
	if h == 0 {
		return fmt.Errorf("GlobalAlloc failed")
	}

	ptr, _, _ := procGlobalLock.Call(h)
	if ptr == 0 {
		procGlobalFree.Call(h)
		return fmt.Errorf("GlobalLock failed")
	}

	// Copy UTF-16 data to locked global memory.
	// ptr is a valid address from GlobalLock; uintptr -> Pointer conversion
	// is the standard pattern for Win32 memory APIs.
	dst := unsafe.Pointer(ptr) //nolint:govet // syscall return value from GlobalLock
	for i := 0; i < len(utf16Text); i++ {
		*(*uint16)(unsafe.Add(dst, uintptr(i)*2)) = utf16Text[i]
	}

	procGlobalUnlock.Call(h)

	ret, _, _ = procSetClipboardData.Call(cfUnicodeText, h)
	if ret == 0 {
		procGlobalFree.Call(h)
		return fmt.Errorf("SetClipboardData failed")
	}
	// After SetClipboardData succeeds, the system owns the handle
	return nil
}

// DarkMode returns true if the system dark mode is active.
// Reads AppsUseLightTheme from the Windows registry.
func (p *windowsPlatform) DarkMode() bool {
	keyPath, _ := windows.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`)
	valueName, _ := windows.UTF16PtrFromString("AppsUseLightTheme")

	var key uintptr
	ret, _, _ := procRegOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(keyPath)),
		0,
		keyRead,
		uintptr(unsafe.Pointer(&key)),
	)
	if ret != 0 {
		return false
	}
	defer procRegCloseKey.Call(key)

	var value uint32
	var valueSize uint32 = 4
	var valueType uint32
	ret, _, _ = procRegQueryValueExW.Call(
		key,
		uintptr(unsafe.Pointer(valueName)),
		0,
		uintptr(unsafe.Pointer(&valueType)),
		uintptr(unsafe.Pointer(&value)),
		uintptr(unsafe.Pointer(&valueSize)),
	)
	if ret != 0 {
		return false
	}

	return value == 0 // 0 = dark mode, 1 = light mode
}

// ReduceMotion returns true if the user prefers reduced animation.
// Checks if client area animation is disabled via SystemParametersInfo.
func (p *windowsPlatform) ReduceMotion() bool {
	var enabled uint32 // BOOL
	ret, _, _ := procSystemParametersInfoW.Call(
		spiGetClientAreaAnimation,
		0,
		uintptr(unsafe.Pointer(&enabled)),
		0,
	)
	if ret == 0 {
		return false
	}
	return enabled == 0 // animations disabled = reduce motion
}

// highContrastInfo matches the Windows HIGHCONTRAST structure layout.
type highContrastInfo struct {
	cbSize            uint32
	dwFlags           uint32
	lpszDefaultScheme *uint16
}

// HighContrast returns true if high contrast mode is active.
func (p *windowsPlatform) HighContrast() bool {
	var hc highContrastInfo
	hc.cbSize = uint32(unsafe.Sizeof(hc))
	ret, _, _ := procSystemParametersInfoW.Call(
		spiGetHighContrast,
		uintptr(hc.cbSize),
		uintptr(unsafe.Pointer(&hc)),
		0,
	)
	if ret == 0 {
		return false
	}
	return hc.dwFlags&hcfHighContrastOn != 0
}

// FontScale returns font size preference multiplier.
// On Windows, font scale is derived from the DPI scale factor.
func (p *windowsPlatform) FontScale() float32 {
	return float32(p.ScaleFactor())
}

// FontSmoothing returns the OS text anti-aliasing mode.
// Detection uses the same Win32 APIs as SubpixelLayout:
//   - SPI_GETFONTSMOOTHING → BOOL: smoothing on/off
//   - SPI_GETFONTSMOOTHINGTYPE → FE_FONTSMOOTHINGSTANDARD (1) or FE_FONTSMOOTHINGCLEARTYPE (2)
//
// Logic: smoothing=false → None; smoothing=true + standard → Grayscale;
// smoothing=true + cleartype → Subpixel.
func (p *windowsPlatform) FontSmoothing() gpucontext.FontSmoothing {
	var enabled uint32
	ret, _, _ := procSystemParametersInfoW.Call(
		spiGetFontSmoothing, 0,
		uintptr(unsafe.Pointer(&enabled)), 0,
	)
	if ret == 0 || enabled == 0 {
		return gpucontext.FontSmoothingNone
	}

	var smoothingType uint32
	ret, _, _ = procSystemParametersInfoW.Call(
		spiGetFontSmoothingType, 0,
		uintptr(unsafe.Pointer(&smoothingType)), 0,
	)
	if ret == 0 || smoothingType != fontSmoothingTypeClearType {
		return gpucontext.FontSmoothingGrayscale
	}

	return gpucontext.FontSmoothingSubpixel
}

// SubpixelLayout returns the display's subpixel arrangement for LCD text rendering.
// Detection follows Qt6's pattern (qwindowsscreen.cpp):
//  1. Check if font smoothing is enabled (SPI_GETFONTSMOOTHING)
//  2. Check if ClearType is the smoothing type (SPI_GETFONTSMOOTHINGTYPE)
//  3. Read PixelStructure from registry (Avalon.Graphics\DISPLAY1)
//     0=flat/grayscale, 1=RGB, 2=BGR. Default RGB if ClearType is on.
func (p *windowsPlatform) SubpixelLayout() gpucontext.SubpixelLayout {
	// Step 1: Check if font smoothing is enabled at all.
	var enabled uint32
	ret, _, _ := procSystemParametersInfoW.Call(
		spiGetFontSmoothing, 0,
		uintptr(unsafe.Pointer(&enabled)), 0,
	)
	if ret == 0 || enabled == 0 {
		return gpucontext.SubpixelNone
	}

	// Step 2: Check if ClearType (subpixel) smoothing is active, not Standard (grayscale).
	var smoothingType uint32
	ret, _, _ = procSystemParametersInfoW.Call(
		spiGetFontSmoothingType, 0,
		uintptr(unsafe.Pointer(&smoothingType)), 0,
	)
	if ret == 0 || smoothingType != fontSmoothingTypeClearType {
		return gpucontext.SubpixelNone
	}

	// Step 3: Read pixel structure from registry.
	// HKLM\SOFTWARE\Microsoft\Avalon.Graphics\DISPLAY1\PixelStructure
	// Values: 0=flat(grayscale), 1=RGB, 2=BGR.
	keyPath, _ := windows.UTF16PtrFromString(`SOFTWARE\Microsoft\Avalon.Graphics\DISPLAY1`)
	valueName, _ := windows.UTF16PtrFromString("PixelStructure")

	var key uintptr
	ret, _, _ = procRegOpenKeyExW.Call(
		hkeyLocalMachine,
		uintptr(unsafe.Pointer(keyPath)),
		0, keyRead,
		uintptr(unsafe.Pointer(&key)),
	)
	if ret != 0 {
		// Registry key not found — ClearType is on but no pixel structure set.
		// Default to RGB (most common LCD arrangement).
		return gpucontext.SubpixelRGB
	}
	defer procRegCloseKey.Call(key) // RegCloseKey error is non-actionable

	var pixelStructure uint32
	var valueSize uint32 = 4
	var valueType uint32
	ret, _, _ = procRegQueryValueExW.Call(
		key,
		uintptr(unsafe.Pointer(valueName)),
		0,
		uintptr(unsafe.Pointer(&valueType)),
		uintptr(unsafe.Pointer(&pixelStructure)),
		uintptr(unsafe.Pointer(&valueSize)),
	)
	if ret != 0 {
		return gpucontext.SubpixelRGB // default when ClearType is on
	}

	switch pixelStructure {
	case 1:
		return gpucontext.SubpixelRGB
	case 2:
		return gpucontext.SubpixelBGR
	default:
		// 0 = flat/grayscale. Unusual with ClearType on, but respect it.
		return gpucontext.SubpixelNone
	}
}

func (p *windowsPlatform) SetCursorMode(mode int) {
	p.primary.setCursorMode(mode)
}

func (w *win32Window) setCursorMode(mode int) {
	if mode == w.cursorMode {
		return
	}

	if mode == 1 {
		// Save current cursor position for restoration
		var pt point
		syscall.SyscallN(procGetCursorPos.Addr(), uintptr(unsafe.Pointer(&pt)))
		w.savedCursorX = pt.x
		w.savedCursorY = pt.y
	}
	wasLocked := w.cursorModeInForce == 1
	w.cursorMode = mode
	w.pendingPositions.Clear()
	w.applyCursorMode()

	// Restore cursor position when the application lets a lock in force go
	if wasLocked {
		syscall.SyscallN(procSetCursorPos.Addr(), uintptr(w.savedCursorX), uintptr(w.savedCursorY))
	}
}

// applyCursorMode puts the requested cursor mode in force while the window is
// active, and Normal while it is not: the clip and the hidden cursor are the
// active window's alone.
func (w *win32Window) applyCursorMode() {
	mode := 0
	if w.active {
		mode = w.cursorMode
	}
	if mode == 0 && w.cursorModeInForce == 0 {
		return
	}
	w.cursorModeInForce = mode

	switch mode {
	case 1: // Locked
		// Compute window center in screen coordinates
		w.updateCursorClipRect()

		// Clip cursor to window
		var r rect
		syscall.SyscallN(procGetClientRect.Addr(), uintptr(w.hwnd), uintptr(unsafe.Pointer(&r)))
		var origin point
		syscall.SyscallN(procClientToScreen.Addr(), uintptr(w.hwnd), uintptr(unsafe.Pointer(&origin)))
		clipRect := rect{
			left:   origin.x + r.left,
			top:    origin.y + r.top,
			right:  origin.x + r.right,
			bottom: origin.y + r.bottom,
		}
		syscall.SyscallN(procClipCursor.Addr(), uintptr(unsafe.Pointer(&clipRect)))

		// Hide cursor
		if !w.cursorHidden {
			syscall.SyscallN(procShowCursorW.Addr(), 0) // FALSE = hide
			w.cursorHidden = true
		}

		// Warp to center
		syscall.SyscallN(procSetCursorPos.Addr(), uintptr(w.cursorCenterX), uintptr(w.cursorCenterY))

	case 2: // Confined
		// Clip cursor to window
		var r rect
		syscall.SyscallN(procGetClientRect.Addr(), uintptr(w.hwnd), uintptr(unsafe.Pointer(&r)))
		var origin point
		syscall.SyscallN(procClientToScreen.Addr(), uintptr(w.hwnd), uintptr(unsafe.Pointer(&origin)))
		clipRect := rect{
			left:   origin.x + r.left,
			top:    origin.y + r.top,
			right:  origin.x + r.right,
			bottom: origin.y + r.bottom,
		}
		syscall.SyscallN(procClipCursor.Addr(), uintptr(unsafe.Pointer(&clipRect)))

		// Show cursor if it was hidden
		if w.cursorHidden {
			syscall.SyscallN(procShowCursorW.Addr(), 1) // TRUE = show
			w.cursorHidden = false
		}

	default: // Normal (0)
		// Release clip
		syscall.SyscallN(procClipCursor.Addr(), 0)

		// Show cursor if hidden
		if w.cursorHidden {
			syscall.SyscallN(procShowCursorW.Addr(), 1) // TRUE = show
			w.cursorHidden = false
		}
	}
}

func (p *windowsPlatform) CursorMode() int {
	return p.primary.CursorMode()
}

func (w *win32Window) updateCursorClipRect() {
	var r rect
	syscall.SyscallN(procGetClientRect.Addr(), uintptr(w.hwnd), uintptr(unsafe.Pointer(&r)))
	var origin point
	syscall.SyscallN(procClientToScreen.Addr(), uintptr(w.hwnd), uintptr(unsafe.Pointer(&origin)))
	w.cursorCenterX = origin.x + (r.right-r.left)/2
	w.cursorCenterY = origin.y + (r.bottom-r.top)/2
}

func (p *windowsPlatform) SetFrameless(frameless bool) {
	w := p.primary
	w.callbackMu.Lock()
	w.frameless = frameless
	w.callbackMu.Unlock()

	// Style is always WS_OVERLAPPEDWINDOW (Chrome approach).
	// WM_NCCALCSIZE removes the title bar when frameless=true.
	// Toggle DWM frame extension for shadow.
	type margins struct {
		cxLeftWidth, cxRightWidth, cyTopHeight, cyBottomHeight int32
	}
	var m margins
	if frameless {
		m = margins{0, 0, 0, 1} // 1px bottom = enable DWM shadow
	}
	procDwmExtendFrameIntoClient.Call(uintptr(w.hwnd), uintptr(unsafe.Pointer(&m)))

	// Force WM_NCCALCSIZE recalculation
	procSetWindowPos.Call(uintptr(w.hwnd), 0, 0, 0, 0, 0,
		swpNoMove|swpNoSize|swpNoZOrder|swpFrameChanged)
}

func (p *windowsPlatform) IsFrameless() bool {
	w := p.primary
	w.callbackMu.RLock()
	defer w.callbackMu.RUnlock()
	return w.frameless
}

func (p *windowsPlatform) SetHitTestCallback(fn func(x, y float64) gpucontext.HitTestResult) {
	w := p.primary
	w.callbackMu.Lock()
	defer w.callbackMu.Unlock()
	w.hitTestCallback = fn
}

func (p *windowsPlatform) SyncFrame() {
	// DwmFlush synchronizes with Desktop Window Manager composition.
	// During resize, this ensures our rendered frame and the DWM window
	// border update appear in the same composition cycle, reducing lag.
	if p.primary.InSizeMove() {
		procDwmFlush.Call()
	}
}

func (p *windowsPlatform) Minimize() {
	procShowWindow.Call(uintptr(p.primary.hwnd), swMinimize)
}

func (p *windowsPlatform) Maximize() {
	if p.IsMaximized() {
		procShowWindow.Call(uintptr(p.primary.hwnd), swRestore)
	} else {
		procShowWindow.Call(uintptr(p.primary.hwnd), swMaximize)
	}
}

func (p *windowsPlatform) IsMaximized() bool {
	ret, _, _ := procIsZoomed.Call(uintptr(p.primary.hwnd))
	return ret != 0
}

func (p *windowsPlatform) CloseWindow() {
	procPostMessageW.Call(uintptr(p.primary.hwnd), wmClose, 0, 0)
}

func (p *windowsPlatform) SetAppName(name string) {}

// queueEvent pushes an event to the unified platform queue (ADR-017).
// Called from wndProc for ALL windows. Per-WindowID resize coalescing.
func (p *windowsPlatform) queueEvent(event Event) {
	// Coalesce resize events per-window to avoid swapchain recreation storm.
	// During drag resize, Windows sends hundreds of WM_SIZE messages.
	if event.Type == EventResize {
		wid := event.WindowID
		if p.events.CoalesceLast(func(e Event) bool {
			return e.Type == EventResize && e.WindowID == wid
		}, event) {
			return
		}
	}

	p.events.Push(event)
}

// dequeueEvent returns the next event from the unified queue.
func (p *windowsPlatform) dequeueEvent() Event {
	if e, ok := p.events.Pop(); ok {
		return e
	}
	return Event{Type: EventNone}
}

// handleDropFiles processes WM_DROPFILES by extracting file paths from the
// HDROP handle and queuing an EventDragDrop event. Uses shell32 APIs:
// DragQueryFileW for path extraction, DragQueryPoint for drop position,
// DragFinish to release the HDROP resource.
func (p *windowsPlatform) handleDropFiles(w *win32Window, wParam uintptr) {
	hDrop := wParam

	// Query file count: index 0xFFFFFFFF returns the number of files.
	count, _, _ := syscall.SyscallN(procDragQueryFileW.Addr(), hDrop, 0xFFFFFFFF, 0, 0)
	if count == 0 {
		syscall.SyscallN(procDragFinish.Addr(), hDrop)
		return
	}

	paths := make([]string, 0, count)
	buf := make([]uint16, 260) // MAX_PATH

	for i := uintptr(0); i < count; i++ {
		// Query required buffer length (returns number of characters, not including null).
		needed, _, _ := syscall.SyscallN(procDragQueryFileW.Addr(), hDrop, i, 0, 0)
		if needed == 0 {
			continue
		}
		if needed+1 > uintptr(len(buf)) {
			buf = make([]uint16, needed+1)
		}
		syscall.SyscallN(procDragQueryFileW.Addr(), hDrop, i, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		paths = append(paths, syscall.UTF16ToString(buf[:needed]))
	}

	// Query the drop point (in client coordinates).
	var pt point
	syscall.SyscallN(procDragQueryPoint.Addr(), hDrop, uintptr(unsafe.Pointer(&pt)))

	syscall.SyscallN(procDragFinish.Addr(), hDrop)

	if len(paths) > 0 {
		p.queueEvent(Event{
			WindowID:  w.id,
			Type:      EventDragDrop,
			DragPaths: paths,
			DragX:     float64(pt.x),
			DragY:     float64(pt.y),
		})
	}
}

// extractMousePos extracts mouse position from lParam.
// Returns signed coordinates (can be negative near screen edges).
func extractMousePos(lParam uintptr) (x, y float64) {
	// Low word is X, high word is Y (signed 16-bit values)
	xRaw := int16(lParam & 0xFFFF)
	yRaw := int16((lParam >> 16) & 0xFFFF)
	return float64(xRaw), float64(yRaw)
}

// extractModifiers extracts keyboard modifiers from wParam mouse flags.
func extractModifiers(wParam uintptr) gpucontext.Modifiers {
	var mods gpucontext.Modifiers
	if wParam&mkShift != 0 {
		mods |= gpucontext.ModShift
	}
	if wParam&mkControl != 0 {
		mods |= gpucontext.ModControl
	}
	// Note: Alt key state not available in mouse wParam,
	// would need GetKeyState(VK_MENU) for that
	return mods
}

// extractButtons extracts button state from wParam mouse flags.
func extractButtons(wParam uintptr) gpucontext.Buttons {
	var btns gpucontext.Buttons
	if wParam&mkLButton != 0 {
		btns |= gpucontext.ButtonsLeft
	}
	if wParam&mkRButton != 0 {
		btns |= gpucontext.ButtonsRight
	}
	if wParam&mkMButton != 0 {
		btns |= gpucontext.ButtonsMiddle
	}
	if wParam&mkXButton1 != 0 {
		btns |= gpucontext.ButtonsX1
	}
	if wParam&mkXButton2 != 0 {
		btns |= gpucontext.ButtonsX2
	}
	return btns
}

// extractWheelDelta extracts wheel delta from wParam.
// Returns normalized delta (positive = up/right).
func extractWheelDelta(wParam uintptr) float64 {
	// HIWORD is signed wheel delta
	delta := int16(wParam >> 16)
	return float64(delta) / wheelDelta
}

// extractXButton extracts which X button from wParam for WM_XBUTTONDOWN/UP.
func extractXButton(wParam uintptr) gpucontext.Button {
	xButton := (wParam >> 16) & 0xFFFF
	if xButton == xButton1 {
		return gpucontext.ButtonX1
	}
	if xButton == xButton2 {
		return gpucontext.ButtonX2
	}
	return gpucontext.ButtonNone
}

func (w *win32Window) dispatchPointerEvent(ev gpucontext.PointerEvent) {
	var evType EventType
	switch ev.Type {
	case gpucontext.PointerDown:
		evType = EventPointerDown
	case gpucontext.PointerUp:
		evType = EventPointerUp
	case gpucontext.PointerMove:
		evType = EventPointerMove
	case gpucontext.PointerEnter:
		evType = EventPointerEnter
	case gpucontext.PointerLeave:
		evType = EventPointerLeave
	default:
		evType = EventPointerMove
	}
	w.platform.queueEvent(Event{WindowID: w.id, Type: evType, Pointer: ev})
}

func (w *win32Window) dispatchScrollEvent(ev gpucontext.ScrollEvent) {
	w.platform.queueEvent(Event{WindowID: w.id, Type: EventScroll, Scroll: ev})
}

func (w *win32Window) dispatchKeyEvent(key gpucontext.Key, mods gpucontext.Modifiers, pressed bool) {
	evType := EventKeyDown
	if !pressed {
		evType = EventKeyUp
	}
	w.platform.queueEvent(Event{WindowID: w.id, Type: evType, Key: key, Mods: mods})
}

// Virtual key code constants for keyboard handling.
const (
	vkBack      = 0x08
	vkTab       = 0x09
	vkReturn    = 0x0D
	vkShift     = 0x10
	vkControl   = 0x11
	vkMenu      = 0x12 // Alt
	vkPause     = 0x13
	vkCancel    = 0x03 // Ctrl+Break arrives as VK_CANCEL, not VK_PAUSE
	vkCapital   = 0x14 // Caps Lock
	vkSpace     = 0x20
	vkPrior     = 0x21 // Page Up
	vkNext      = 0x22 // Page Down
	vkEnd       = 0x23
	vkHome      = 0x24
	vkLeftKey   = 0x25
	vkUpKey     = 0x26
	vkRightKey  = 0x27
	vkDownKey   = 0x28
	vkInsert    = 0x2D
	vkDeleteKey = 0x2E
	vkLWin      = 0x5B
	vkRWin      = 0x5C
	vkNumpad0   = 0x60
	vkNumpad1   = 0x61
	vkNumpad2   = 0x62
	vkNumpad3   = 0x63
	vkNumpad4   = 0x64
	vkNumpad5   = 0x65
	vkNumpad6   = 0x66
	vkNumpad7   = 0x67
	vkNumpad8   = 0x68
	vkNumpad9   = 0x69
	vkMultiply  = 0x6A
	vkAdd       = 0x6B
	vkSubtract  = 0x6D
	vkDecimal   = 0x6E
	vkDivide    = 0x6F
	vkF1        = 0x70
	vkF2        = 0x71
	vkF3        = 0x72
	vkF4        = 0x73
	vkF5        = 0x74
	vkF6        = 0x75
	vkF7        = 0x76
	vkF8        = 0x77
	vkF9        = 0x78
	vkF10       = 0x79
	vkF11       = 0x7A
	vkF12       = 0x7B
	vkNumLock   = 0x90
	vkScroll    = 0x91 // Scroll Lock
	vkLShift    = 0xA0
	vkRShift    = 0xA1
	vkLControl  = 0xA2
	vkRControl  = 0xA3
	vkLMenu     = 0xA4 // Left Alt
	vkRMenu     = 0xA5 // Right Alt
	vkOEM1      = 0xBA // ;:
	vkOEMPlus   = 0xBB // =+
	vkOEMComma  = 0xBC // ,<
	vkOEMMinus  = 0xBD // -_
	vkOEMPeriod = 0xBE // .>
	vkOEM2      = 0xBF // /?
	vkOEM3      = 0xC0 // `~
	vkOEM4      = 0xDB // [{
	vkOEM5      = 0xDC // \|
	vkOEM6      = 0xDD // ]}
	vkOEM7      = 0xDE // '"
)

// keyByScancode maps a scancode, with kfExtended set for extended keys, to the
// key at that position on a US QWERTY keyboard.
var keyByScancode = map[uintptr]gpucontext.Key{
	0x01:  gpucontext.KeyEscape,
	0x02:  gpucontext.Key1,
	0x03:  gpucontext.Key2,
	0x04:  gpucontext.Key3,
	0x05:  gpucontext.Key4,
	0x06:  gpucontext.Key5,
	0x07:  gpucontext.Key6,
	0x08:  gpucontext.Key7,
	0x09:  gpucontext.Key8,
	0x0A:  gpucontext.Key9,
	0x0B:  gpucontext.Key0,
	0x0C:  gpucontext.KeyMinus,
	0x0D:  gpucontext.KeyEqual,
	0x0E:  gpucontext.KeyBackspace,
	0x0F:  gpucontext.KeyTab,
	0x10:  gpucontext.KeyQ,
	0x11:  gpucontext.KeyW,
	0x12:  gpucontext.KeyE,
	0x13:  gpucontext.KeyR,
	0x14:  gpucontext.KeyT,
	0x15:  gpucontext.KeyY,
	0x16:  gpucontext.KeyU,
	0x17:  gpucontext.KeyI,
	0x18:  gpucontext.KeyO,
	0x19:  gpucontext.KeyP,
	0x1A:  gpucontext.KeyLeftBracket,
	0x1B:  gpucontext.KeyRightBracket,
	0x1C:  gpucontext.KeyEnter,
	0x1E:  gpucontext.KeyA,
	0x1F:  gpucontext.KeyS,
	0x20:  gpucontext.KeyD,
	0x21:  gpucontext.KeyF,
	0x22:  gpucontext.KeyG,
	0x23:  gpucontext.KeyH,
	0x24:  gpucontext.KeyJ,
	0x25:  gpucontext.KeyK,
	0x26:  gpucontext.KeyL,
	0x27:  gpucontext.KeySemicolon,
	0x28:  gpucontext.KeyApostrophe,
	0x29:  gpucontext.KeyGrave,
	0x2B:  gpucontext.KeyBackslash,
	0x2C:  gpucontext.KeyZ,
	0x2D:  gpucontext.KeyX,
	0x2E:  gpucontext.KeyC,
	0x2F:  gpucontext.KeyV,
	0x30:  gpucontext.KeyB,
	0x31:  gpucontext.KeyN,
	0x32:  gpucontext.KeyM,
	0x33:  gpucontext.KeyComma,
	0x34:  gpucontext.KeyPeriod,
	0x35:  gpucontext.KeySlash,
	0x37:  gpucontext.KeyNumpadMultiply,
	0x39:  gpucontext.KeySpace,
	0x3A:  gpucontext.KeyCapsLock,
	0x3B:  gpucontext.KeyF1,
	0x3C:  gpucontext.KeyF2,
	0x3D:  gpucontext.KeyF3,
	0x3E:  gpucontext.KeyF4,
	0x3F:  gpucontext.KeyF5,
	0x40:  gpucontext.KeyF6,
	0x41:  gpucontext.KeyF7,
	0x42:  gpucontext.KeyF8,
	0x43:  gpucontext.KeyF9,
	0x44:  gpucontext.KeyF10,
	0x45:  gpucontext.KeyPause, // Num Lock is the extended 0x145
	0x46:  gpucontext.KeyScrollLock,
	0x47:  gpucontext.KeyNumpad7,
	0x48:  gpucontext.KeyNumpad8,
	0x49:  gpucontext.KeyNumpad9,
	0x4A:  gpucontext.KeyNumpadSubtract,
	0x4B:  gpucontext.KeyNumpad4,
	0x4C:  gpucontext.KeyNumpad5,
	0x4D:  gpucontext.KeyNumpad6,
	0x4E:  gpucontext.KeyNumpadAdd,
	0x4F:  gpucontext.KeyNumpad1,
	0x50:  gpucontext.KeyNumpad2,
	0x51:  gpucontext.KeyNumpad3,
	0x52:  gpucontext.KeyNumpad0,
	0x53:  gpucontext.KeyNumpadDecimal,
	0x57:  gpucontext.KeyF11,
	0x58:  gpucontext.KeyF12,
	0x11C: gpucontext.KeyEnter, // Numpad Enter
	0x135: gpucontext.KeyNumpadDivide,
	0x145: gpucontext.KeyNumLock,
	0x147: gpucontext.KeyHome,
	0x148: gpucontext.KeyUp,
	0x149: gpucontext.KeyPageUp,
	0x14B: gpucontext.KeyLeft,
	0x14D: gpucontext.KeyRight,
	0x14F: gpucontext.KeyEnd,
	0x150: gpucontext.KeyDown,
	0x151: gpucontext.KeyPageDown,
	0x152: gpucontext.KeyInsert,
	0x153: gpucontext.KeyDelete,

	scLeftShift:    gpucontext.KeyLeftShift,
	scRightShift:   gpucontext.KeyRightShift,
	0x136:          gpucontext.KeyRightShift, // CJK IMEs set the extended flag on Right Shift
	scLeftControl:  gpucontext.KeyLeftControl,
	scRightControl: gpucontext.KeyRightControl,
	scLeftAlt:      gpucontext.KeyLeftAlt,
	scRightAlt:     gpucontext.KeyRightAlt,
	scLeftSuper:    gpucontext.KeyLeftSuper,
	scRightSuper:   gpucontext.KeyRightSuper,
}

// scancodeOfKey answers the scancode keyByScancode names key at, the lowest
// when it names several, and false when it names none.
func scancodeOfKey(key gpucontext.Key) (uintptr, bool) {
	var found uintptr
	for scancode, named := range keyByScancode {
		if named == key && (found == 0 || scancode < found) {
			found = scancode
		}
	}
	return found, found != 0
}

// getKeyState calls GetKeyState to check if a key is pressed.
var procGetKeyState = user32.NewProc("GetKeyState")

// getKeyModifiers returns the current keyboard modifier state.
func getKeyModifiers() gpucontext.Modifiers {
	var mods gpucontext.Modifiers

	// Check shift
	ret, _, _ := syscall.SyscallN(procGetKeyState.Addr(), uintptr(vkShift))
	if int16(ret) < 0 {
		mods |= gpucontext.ModShift
	}

	// Check control
	ret, _, _ = syscall.SyscallN(procGetKeyState.Addr(), uintptr(vkControl))
	if int16(ret) < 0 {
		mods |= gpucontext.ModControl
	}

	// Check alt
	ret, _, _ = syscall.SyscallN(procGetKeyState.Addr(), uintptr(vkMenu))
	if int16(ret) < 0 {
		mods |= gpucontext.ModAlt
	}

	// Check super (Windows key)
	retL, _, _ := syscall.SyscallN(procGetKeyState.Addr(), uintptr(vkLWin))
	retR, _, _ := syscall.SyscallN(procGetKeyState.Addr(), uintptr(vkRWin))
	if int16(retL) < 0 || int16(retR) < 0 {
		mods |= gpucontext.ModSuper
	}

	// Check caps lock (toggle state)
	ret, _, _ = syscall.SyscallN(procGetKeyState.Addr(), uintptr(vkCapital))
	if ret&1 != 0 {
		mods |= gpucontext.ModCapsLock
	}

	// Check num lock (toggle state)
	ret, _, _ = syscall.SyscallN(procGetKeyState.Addr(), uintptr(vkNumLock))
	if ret&1 != 0 {
		mods |= gpucontext.ModNumLock
	}

	return mods
}

// vkCodeToKey converts a Windows virtual key code to gpucontext.Key. The
// virtual key follows the layout, so it serves only messages without a
// scancode; keyFromMessage uses keyByScancode otherwise.
func vkCodeToKey(vkCode uintptr) gpucontext.Key {
	// Letters A-Z (0x41-0x5A)
	if vkCode >= 0x41 && vkCode <= 0x5A {
		return gpucontext.KeyA + gpucontext.Key(vkCode-0x41)
	}

	// Numbers 0-9 (0x30-0x39)
	if vkCode >= 0x30 && vkCode <= 0x39 {
		return gpucontext.Key0 + gpucontext.Key(vkCode-0x30)
	}

	// Function keys F1-F12
	if vkCode >= vkF1 && vkCode <= vkF12 {
		return gpucontext.KeyF1 + gpucontext.Key(vkCode-vkF1)
	}

	// Numpad 0-9
	if vkCode >= vkNumpad0 && vkCode <= vkNumpad9 {
		return gpucontext.KeyNumpad0 + gpucontext.Key(vkCode-vkNumpad0)
	}

	switch vkCode {
	// Navigation
	case vkEscape:
		return gpucontext.KeyEscape
	case vkTab:
		return gpucontext.KeyTab
	case vkBack:
		return gpucontext.KeyBackspace
	case vkReturn:
		return gpucontext.KeyEnter
	case vkSpace:
		return gpucontext.KeySpace
	case vkInsert:
		return gpucontext.KeyInsert
	case vkDeleteKey:
		return gpucontext.KeyDelete
	case vkHome:
		return gpucontext.KeyHome
	case vkEnd:
		return gpucontext.KeyEnd
	case vkPrior:
		return gpucontext.KeyPageUp
	case vkNext:
		return gpucontext.KeyPageDown
	case vkLeftKey:
		return gpucontext.KeyLeft
	case vkRightKey:
		return gpucontext.KeyRight
	case vkUpKey:
		return gpucontext.KeyUp
	case vkDownKey:
		return gpucontext.KeyDown

	// Modifiers
	case vkLShift:
		return gpucontext.KeyLeftShift
	case vkRShift:
		return gpucontext.KeyRightShift
	case vkLControl:
		return gpucontext.KeyLeftControl
	case vkRControl:
		return gpucontext.KeyRightControl
	case vkLMenu:
		return gpucontext.KeyLeftAlt
	case vkRMenu:
		return gpucontext.KeyRightAlt
	case vkLWin:
		return gpucontext.KeyLeftSuper
	case vkRWin:
		return gpucontext.KeyRightSuper

	// Punctuation
	case vkOEMMinus:
		return gpucontext.KeyMinus
	case vkOEMPlus:
		return gpucontext.KeyEqual
	case vkOEM4:
		return gpucontext.KeyLeftBracket
	case vkOEM6:
		return gpucontext.KeyRightBracket
	case vkOEM5:
		return gpucontext.KeyBackslash
	case vkOEM1:
		return gpucontext.KeySemicolon
	case vkOEM7:
		return gpucontext.KeyApostrophe
	case vkOEM3:
		return gpucontext.KeyGrave
	case vkOEMComma:
		return gpucontext.KeyComma
	case vkOEMPeriod:
		return gpucontext.KeyPeriod
	case vkOEM2:
		return gpucontext.KeySlash

	// Numpad operators
	case vkMultiply:
		return gpucontext.KeyNumpadMultiply
	case vkAdd:
		return gpucontext.KeyNumpadAdd
	case vkSubtract:
		return gpucontext.KeyNumpadSubtract
	case vkDecimal:
		return gpucontext.KeyNumpadDecimal
	case vkDivide:
		return gpucontext.KeyNumpadDivide

	// Lock keys
	case vkCapital:
		return gpucontext.KeyCapsLock
	case vkScroll:
		return gpucontext.KeyScrollLock
	case vkNumLock:
		return gpucontext.KeyNumLock
	case vkPause:
		return gpucontext.KeyPause
	}

	return gpucontext.KeyUnknown
}

// translateKey converts a Windows key message to the gpucontext.Key at the
// key's physical position, as keyFromMessage does, and drops the Left Ctrl
// that Windows sends ahead of Right Alt for AltGr on European layouts.
func translateKey(wParam, lParam uintptr) gpucontext.Key {
	key := keyFromMessage(wParam, lParam)
	if key == gpucontext.KeyLeftControl && isAltGrSequence() {
		return gpucontext.KeyUnknown // Skip Ctrl part of AltGr
	}
	return key
}

// keyFromMessage names the key of a WM_KEYDOWN/WM_KEYUP message by its
// scancode and extended flag, not by its virtual key code, which follows the
// layout: the key in the Q position reports KeyQ on AZERTY too, as on macOS,
// Wayland and the browser. GLFW and SDL translate the same way.
func keyFromMessage(wParam, lParam uintptr) gpucontext.Key {
	switch wParam {
	case vkProcessKey:
		// The IME consumed the key.
		return gpucontext.KeyUnknown
	case vkCancel:
		// Ctrl+Break is delivered as VK_CANCEL (0x03), distinct from the
		// plain Pause key (VK_PAUSE). Report it as KeyCancel so hosts can
		// bind Ctrl+Break to an interrupt without losing the distinction.
		return gpucontext.KeyCancel
	}

	// Bits 16-23: scancode, bit 24: extended flag
	scancode := (lParam >> 16) & (kfExtended | 0xFF)
	if scancode == 0 {
		// Injected input may carry a virtual key alone.
		return vkCodeToKey(wParam)
	}
	return keyByScancode[scancode]
}

// isAltGrSequence checks if the current Left Ctrl is part of an AltGr sequence.
// AltGr on European keyboards sends Left Ctrl + Right Alt with the same timestamp.
// We detect this by peeking at the next message in the queue.
//
// This is the standard GLFW/Ebiten approach for handling AltGr correctly.
func isAltGrSequence() bool {
	// Get current message timestamp
	currentTime, _, _ := syscall.SyscallN(procGetMessageTime.Addr())

	// Peek at next message without removing it
	var next msgStruct
	ret, _, _ := syscall.SyscallN(procPeekMessageW.Addr(),
		uintptr(unsafe.Pointer(&next)),
		0, // NULL hwnd = all windows
		0, // wMsgFilterMin
		0, // wMsgFilterMax
		uintptr(pmNoRemove),
	)

	if ret == 0 {
		return false // No message in queue
	}

	// Check if next message is a key event
	if next.message != wmKeydown && next.message != wmSysKeydown &&
		next.message != wmKeyup && next.message != wmSysKeyup {
		return false
	}

	// Check if it's Right Alt (VK_MENU with extended bit) with same timestamp
	if next.wParam == vkMenu {
		nextScancode := int((next.lParam >> 16) & (kfExtended | 0xFF))
		if nextScancode&kfExtended != 0 && next.time == uint32(currentTime) {
			return true // This is AltGr sequence
		}
	}

	return false
}

func (w *win32Window) trackMouseLeave() {
	tme := trackMouseEventStruct{
		cbSize:    uint32(unsafe.Sizeof(trackMouseEventStruct{})),
		dwFlags:   tmeLeave,
		hwndTrack: w.hwnd,
	}
	// TrackMouseEvent returns BOOL; we ignore the result as failure is non-fatal
	ret, _, _ := syscall.SyscallN(procTrackMouseEvent.Addr(), uintptr(unsafe.Pointer(&tme)))
	_ = ret // Ignore return value
}

func (w *win32Window) eventTimestamp() time.Duration {
	return time.Since(w.startTime)
}

func (w *win32Window) createPointerEvent(
	eventType gpucontext.PointerEventType,
	button gpucontext.Button,
	x, y float64,
	wParam uintptr,
) gpucontext.PointerEvent {
	buttons := extractButtons(wParam)
	modifiers := extractModifiers(wParam)

	// Convert physical pixels -> logical (DIP) coordinates.
	// With DPI awareness, WM_MOUSEMOVE reports physical pixels, but UI layout
	// uses logical coordinates (App.Size() returns LogicalSize).
	scale := w.scaleFactor()
	if scale > 1.0 {
		x /= scale
		y /= scale
	}

	// For button down/up, set pressure based on button state
	var pressure float32
	if eventType == gpucontext.PointerDown || buttons != gpucontext.ButtonsNone {
		pressure = 0.5 // Default pressure for mouse
	}

	return gpucontext.PointerEvent{
		Type:        eventType,
		PointerID:   1, // Mouse always has ID 1
		X:           x,
		Y:           y,
		Pressure:    pressure,
		TiltX:       0,
		TiltY:       0,
		Twist:       0,
		Width:       1,
		Height:      1,
		PointerType: gpucontext.PointerTypeMouse,
		IsPrimary:   true,
		Button:      button,
		Buttons:     buttons,
		Modifiers:   modifiers,
		Timestamp:   w.eventTimestamp(),
	}
}

func (w *win32Window) mouseCapture(wParam uintptr) {
	w.mouseMu.Lock()
	wasPressedBefore := w.buttons != gpucontext.ButtonsNone
	w.buttons = extractButtons(wParam)
	w.mouseMu.Unlock()

	if !wasPressedBefore {
		syscall.SyscallN(procSetCapture.Addr(), uintptr(w.hwnd))
	}
}

func (w *win32Window) mouseRelease(wParam uintptr) {
	newButtons := extractButtons(wParam)

	w.mouseMu.Lock()
	w.buttons = newButtons
	w.mouseMu.Unlock()

	if newButtons == gpucontext.ButtonsNone {
		syscall.SyscallN(procReleaseCapture.Addr())
	}
}

// getPointerID extracts pointer ID from wParam (LOWORD).
func getPointerID(wParam uintptr) uint32 {
	return uint32(wParam & 0xFFFF)
}

// hitTestResultToWin32 converts gpucontext.HitTestResult to Win32 NCHITTEST values.
func hitTestResultToWin32(result gpucontext.HitTestResult) uintptr {
	switch result {
	case gpucontext.HitTestCaption:
		return htCaption
	case gpucontext.HitTestClose:
		return htClose
	case gpucontext.HitTestMaximize:
		return htMaxButton
	case gpucontext.HitTestMinimize:
		return htMinButton
	case gpucontext.HitTestResizeN:
		return htTop
	case gpucontext.HitTestResizeS:
		return htBottom
	case gpucontext.HitTestResizeW:
		return htLeft
	case gpucontext.HitTestResizeE:
		return htRight
	case gpucontext.HitTestResizeNW:
		return htTopLeft
	case gpucontext.HitTestResizeNE:
		return htTopRight
	case gpucontext.HitTestResizeSW:
		return htBottomLeft
	case gpucontext.HitTestResizeSE:
		return htBottomRight
	default:
		return htClient
	}
}

// mapWin32PointerType maps Win32 PT_* constants to gpucontext.PointerType.
func mapWin32PointerType(ptType uint32) gpucontext.PointerType {
	switch ptType {
	case ptTouch:
		return gpucontext.PointerTypeTouch
	case ptPen:
		return gpucontext.PointerTypePen
	default:
		return gpucontext.PointerTypeMouse
	}
}

// buttonsFromPointerFlags extracts button state from POINTER_INFO.pointerFlags.
func buttonsFromPointerFlags(flags uint32) gpucontext.Buttons {
	var btns gpucontext.Buttons
	if flags&pointerFlagFirstButton != 0 {
		btns |= gpucontext.ButtonsLeft
	}
	if flags&pointerFlagSecondButton != 0 {
		btns |= gpucontext.ButtonsRight
	}
	if flags&pointerFlagThirdButton != 0 {
		btns |= gpucontext.ButtonsMiddle
	}
	return btns
}

// buttonFromEventType determines which single button changed for down/up events.
func buttonFromEventType(eventType gpucontext.PointerEventType, flags uint32) gpucontext.Button {
	if eventType == gpucontext.PointerDown || eventType == gpucontext.PointerUp {
		if flags&pointerFlagFirstButton != 0 {
			return gpucontext.ButtonLeft
		}
		if flags&pointerFlagSecondButton != 0 {
			return gpucontext.ButtonRight
		}
		if flags&pointerFlagThirdButton != 0 {
			return gpucontext.ButtonMiddle
		}
	}
	return gpucontext.ButtonNone
}

func (w *win32Window) createPointerEventFromWMPointer(
	eventType gpucontext.PointerEventType,
	wParam, lParam uintptr,
) gpucontext.PointerEvent {
	pointerID := getPointerID(wParam)

	// Get pointer info
	var info pointerInfo
	ret, _, _ := syscall.SyscallN(procGetPointerInfo.Addr(), uintptr(pointerID), uintptr(unsafe.Pointer(&info)))
	if ret == 0 {
		// Fallback: use lParam coordinates
		x, y := extractMousePos(lParam)
		return gpucontext.PointerEvent{
			Type:        eventType,
			PointerID:   int(pointerID),
			X:           x,
			Y:           y,
			Width:       1,
			Height:      1,
			PointerType: gpucontext.PointerTypeMouse,
			IsPrimary:   true,
			Timestamp:   w.eventTimestamp(),
		}
	}

	// Convert screen coordinates to client coordinates (physical pixels),
	// then to logical (DIP) coordinates for UI layout.
	var origin point
	syscall.SyscallN(procClientToScreen.Addr(), uintptr(w.hwnd), uintptr(unsafe.Pointer(&origin)))
	x := float64(info.ptPixelLocation.x - origin.x)
	y := float64(info.ptPixelLocation.y - origin.y)
	if scale := w.scaleFactor(); scale > 1.0 {
		x /= scale
		y /= scale
	}

	pointerType := mapWin32PointerType(info.pointerType)
	isPrimary := info.pointerFlags&pointerFlagPrimary != 0
	buttons := buttonsFromPointerFlags(info.pointerFlags)
	button := buttonFromEventType(eventType, info.pointerFlags)
	modifiers := getKeyModifiers()

	// Default pressure
	var pressure float32
	if info.pointerFlags&pointerFlagInContact != 0 {
		pressure = 0.5
	}

	var tiltX, tiltY float32
	var width, height float32 = 1, 1

	// For pen input, get detailed pen info
	if pointerType == gpucontext.PointerTypePen {
		var penInfo pointerPenInfo
		ret, _, _ = syscall.SyscallN(procGetPointerPenInfo.Addr(), uintptr(pointerID), uintptr(unsafe.Pointer(&penInfo)))
		if ret != 0 {
			// Pressure: 0-1024 -> 0.0-1.0
			pressure = float32(penInfo.pressure) / 1024.0
			tiltX = float32(penInfo.tiltX)
			tiltY = float32(penInfo.tiltY)
		}
	}

	// For touch input, pressure is 0.5 when in contact (already set above)
	// Width/Height could come from contact rect, but GetPointerTouchInfo
	// would be needed -- keep defaults for now

	return gpucontext.PointerEvent{
		Type:        eventType,
		PointerID:   int(pointerID),
		X:           x,
		Y:           y,
		Pressure:    pressure,
		TiltX:       tiltX,
		TiltY:       tiltY,
		Width:       width,
		Height:      height,
		PointerType: pointerType,
		IsPrimary:   isPrimary,
		Button:      button,
		Buttons:     buttons,
		Modifiers:   modifiers,
		Timestamp:   w.eventTimestamp(),
	}
}

// wndProc is the window procedure callback.
//
//nolint:maintidx,gocognit // message dispatch functions inherently have high complexity
func wndProc(hwnd windows.HWND, message uint32, wParam, lParam uintptr) uintptr {
	p := globalPlatform
	if p == nil {
		ret, _, _ := syscall.SyscallN(procDefWindowProcW.Addr(), uintptr(hwnd), uintptr(message), wParam, lParam)
		return ret
	}

	p.windowMu.RLock()
	w := p.windows[hwnd]
	p.windowMu.RUnlock()
	if w == nil {
		ret, _, _ := syscall.SyscallN(procDefWindowProcW.Addr(), uintptr(hwnd), uintptr(message), wParam, lParam)
		return ret
	}

	switch message {
	case wmClose:
		w.shouldClose = true
		p.queueEvent(Event{Type: EventClose, WindowID: w.id})
		return 0

	case wmInputLangChange:
		// Each window of the thread may hear the one change: report it once.
		if lParam != p.keyboardLayout {
			p.keyboardLayout = lParam
			p.queueEvent(Event{Type: EventKeyboardLayoutChanged, WindowID: w.id})
		}

	case wmGetMinMaxInfo:
		mmi := (*minMaxInfo)(unsafe.Pointer(lParam)) //nolint:govet // lParam is MINMAXINFO*
		// Let DefWindowProc fill defaults first.
		syscall.SyscallN(procDefWindowProcW.Addr(), uintptr(hwnd), uintptr(message), wParam, lParam)
		w.sizeMu.RLock()
		minW, minH, maxW, maxH := w.minWidth, w.minHeight, w.maxWidth, w.maxHeight
		w.sizeMu.RUnlock()
		if minW > 0 {
			mmi.ptMinTrackSize.x = int32(minW)
		}
		if minH > 0 {
			mmi.ptMinTrackSize.y = int32(minH)
		}
		if maxW > 0 {
			mmi.ptMaxTrackSize.x = int32(maxW)
		}
		if maxH > 0 {
			mmi.ptMaxTrackSize.y = int32(maxH)
		}
		return 0

	case wmNCUAHDrawCaption, wmNCUAHDrawFrame:
		// Block undocumented UxTheme caption/frame drawing messages.
		// These cause border artifacts on frameless windows.
		// Source: rossy/borderless-window, wangwenx190/framelesshelper
		w.callbackMu.RLock()
		frameless := w.frameless
		w.callbackMu.RUnlock()
		if frameless {
			return 0
		}

	case wmNCActivate:
		// THE KEY FIX: Prevent non-client area repaint on focus change.
		// DefWindowProc with lParam=-1 processes activation state change
		// but SKIPS repainting the non-client area. This eliminates the
		// visible border flash when the window gains/loses focus.
		// Source: Chromium, Electron, rossy/borderless-window, FramelessHelper
		w.callbackMu.RLock()
		frameless := w.frameless
		w.callbackMu.RUnlock()
		if frameless {
			// Invalidate client area to force GPU redraw over any NC artifacts.
			syscall.SyscallN(procInvalidateRect.Addr(), uintptr(w.hwnd), 0, 0)
			return 1
		}

	case wmNCPaint:
		// Let DefWindowProc handle WM_NCPAINT -- DWM draws shadow + borders.
		// Our GPU renderer covers the borders. JBR approach.

	case wmNCCalcSize:
		// JBR approach: remove ONLY the title bar (top NC area).
		// Keep left/right/bottom NC borders so DWM shadow works.
		// GPU renderer draws over the thin NC borders.
		w.callbackMu.RLock()
		frameless := w.frameless
		w.callbackMu.RUnlock()

		if frameless && wParam != 0 {
			// Save original top before DefWindowProc adjusts it
			rgrc := (*rect)(unsafe.Pointer(lParam)) //nolint:govet // lParam is NCCALCSIZE_PARAMS*
			frameTop := rgrc.top

			// Let Windows calculate NC area (borders, title bar)
			syscall.SyscallN(procDefWindowProcW.Addr(), uintptr(hwnd), uintptr(message), wParam, lParam)

			// Restore top -- removes title bar but keeps side/bottom borders
			rgrc.top = frameTop

			if ret, _, _ := syscall.SyscallN(procIsZoomed.Addr(), uintptr(w.hwnd)); ret != 0 {
				// When maximized, add frame border to top to prevent
				// window from extending above the screen
				borderY, _, _ := syscall.SyscallN(procGetSystemMetrics.Addr(), smCYSizeFrame)
				padded, _, _ := syscall.SyscallN(procGetSystemMetrics.Addr(), smCXPaddedBorder)
				rgrc.top += int32(borderY + padded)
			}
			return 0
		}

	case wmNCHitTest:
		// Custom hit testing for frameless windows
		w.callbackMu.RLock()
		cb := w.hitTestCallback
		frameless := w.frameless
		w.callbackMu.RUnlock()

		if frameless && cb != nil {
			// Get cursor position in screen coordinates from lParam
			screenX := int16(lParam & 0xFFFF)
			screenY := int16((lParam >> 16) & 0xFFFF)

			// Convert screen to client coordinates
			pt := point{x: int32(screenX), y: int32(screenY)}
			syscall.SyscallN(procScreenToClient.Addr(), uintptr(w.hwnd), uintptr(unsafe.Pointer(&pt)))

			// Convert to logical (DIP) coordinates
			scale := w.scaleFactor()
			logX := float64(pt.x)
			logY := float64(pt.y)
			if scale > 1.0 {
				logX /= scale
				logY /= scale
			}

			result := cb(logX, logY)
			return hitTestResultToWin32(result)
		}

	case wmSetFocus:
		p.queueEvent(Event{Type: EventFocus, WindowID: w.id, Focused: true})
		return 0

	case wmKillFocus:
		p.queueEvent(Event{Type: EventFocus, WindowID: w.id, Focused: false})
		// Losing focus drops an active preedit, which would otherwise wait for
		// an end that never comes. The input context stays as the app asked
		// (winit does not touch it on focus loss either).
		w.CancelIME()
		return 0

	case wmActivate:
		// Release cursor grab on focus loss, re-grab on focus gain.
		w.active = wParam&0xFFFF != waInactive
		w.applyCursorMode()

	case wmDropFiles:
		p.handleDropFiles(w, wParam)
		return 0

	case wmWakeUp:
		// No-op: sole purpose is to unblock MsgWaitForMultipleObjectsEx in WaitEvents.
		return 0

	case wmCommand:
		// HIWORD(wParam) == 0: menu notification (1 = accelerator, non-zero = control).
		if (wParam>>16)&0xFFFF == 0 {
			dispatchMenuCommand(uint16(wParam & 0xFFFF))
		}
		return 0

	case wmRebuildMenu:
		// Posted by SetApplicationMenu from any goroutine; rebuild here on OS thread.
		p.applyMenu()
		return 0

	case wmInitMenuPopup:
		// HIWORD(lParam) == 1 indicates the Window/system menu (Alt+Space) — skip it.
		// For our menu bar popups, sync enabled/disabled state just before display.
		if (lParam>>16)&0xFFFF == 0 {
			syncPopupEnabled(wParam)
		}
		return 0

	case wmGetDpiScaledSize:
		// Tell Windows the correct outer window size at the new DPI before WM_DPICHANGED fires.
		// This prevents Windows from using stale frame metrics during multi-monitor transitions.
		// SDL3 (SDL_windowswindow.c) and GLFW (win32_window.c) both implement this message.
		newDpi := uint32(wParam)
		sizeOut := (*win32Size)(unsafe.Pointer(lParam)) //nolint:govet // lParam is SIZE*
		logW, logH := w.LogicalSize()
		scale := float64(newDpi) / 96.0
		outerRect := rect{
			left:   0,
			top:    0,
			right:  int32(float64(logW) * scale),
			bottom: int32(float64(logH) * scale),
		}
		curStyle, _, _ := syscall.SyscallN(procGetWindowLongPtrW.Addr(), uintptr(w.hwnd), gwlStyle)
		adjustWindowRectForDpi(&outerRect, curStyle, newDpi)
		sizeOut.cx = outerRect.right - outerRect.left
		sizeOut.cy = outerRect.bottom - outerRect.top
		return 1 // TRUE: we computed the size

	case wmDpiChanged:
		// Window moved to a monitor with different DPI.
		// lParam points to a RECT with the suggested new position/size.
		suggestedRect := (*rect)(unsafe.Pointer(lParam)) //nolint:govet // lParam is RECT*
		syscall.SyscallN(procSetWindowPos.Addr(), uintptr(w.hwnd), 0,
			uintptr(suggestedRect.left),
			uintptr(suggestedRect.top),
			uintptr(suggestedRect.right-suggestedRect.left),
			uintptr(suggestedRect.bottom-suggestedRect.top),
			swpNoZOrder|swpNoActivate)

		// Update cached client size after DPI-driven resize.
		w.updateSize()
		w.applyStoredIMECursorArea()

		// Emit ScaleChanged BEFORE Resize (cause before effect, ADR-059).
		logW, logH := w.LogicalSize()
		p.queueEvent(Event{
			Type:        EventScaleChanged,
			WindowID:    w.id,
			ScaleFactor: w.scaleFactor(),
			Width:       logW,
			Height:      logH,
		})

		// Queue resize event with new DPI-adjusted dimensions.
		physW, physH := w.PhysicalSize()
		p.queueEvent(Event{
			Type:           EventResize,
			WindowID:       w.id,
			Width:          logW,
			Height:         logH,
			PhysicalWidth:  physW,
			PhysicalHeight: physH,
		})

		// The monitor's scale changed, whether or not the window moved.
		w.reportMonitorChange(p)
		return 0

	case wmWindowPosChanged:
		// A move or resize may put most of the window on another monitor,
		// one of the same DPI included, which sends no WM_DPICHANGED: it is
		// read again only when the monitor holding most of it is another.
		// DefWindowProc below still sends WM_SIZE and WM_MOVE.
		pos := (*windowPos)(unsafe.Pointer(lParam)) //nolint:govet // lParam is WINDOWPOS*
		if pos.flags&(swpNoMove|swpNoSize) != swpNoMove|swpNoSize {
			monitor, _, _ := syscall.SyscallN(procMonitorFromWindow.Addr(), uintptr(w.hwnd), monitorDefaultToNearest)
			if monitor != w.monitorHandle {
				w.reportMonitorChange(p)
			}
		}

	case wmDisplayChange:
		// A monitor's resolution changed, or one was added or removed.
		w.reportMonitorChange(p)

	case wmDestroy:
		syscall.SyscallN(procPostQuitMessage.Addr(), 0)
		return 0

	case wmEraseBkgnd:
		// Suppress background erase during resize (Ebiten/GLFW pattern).
		// Without this, Windows fills the invalidated region with the window
		// class background brush, causing visible flicker during resize.
		// GPU-rendered apps handle all drawing; no GDI erase is needed.
		return 1

	case wmPaint:
		// Validate the paint region so Windows stops sending WM_PAINT.
		ret, _, _ := syscall.SyscallN(procDefWindowProcW.Addr(), uintptr(hwnd), uintptr(message), wParam, lParam)
		// Queue EventExpose so the event-driven render loop repaints.
		// Without this, the window stays black after alt-tab or uncovering
		// until a mouse/keyboard event arrives (matches X11 Expose pattern).
		p.queueEvent(Event{WindowID: w.id, Type: EventExpose})
		return ret

	case wmSize:
		newWidth := int(lParam & 0xFFFF)
		newHeight := int((lParam >> 16) & 0xFFFF)

		// A zero size is kept too: a minimized window has no client area, so
		// it reports 0x0 until the restore's WM_SIZE, as GetClientRect
		// answers, and a frame loop draws nothing meanwhile.
		w.sizeMu.Lock()
		sizeChanged := newWidth != w.width || newHeight != w.height
		inSizeMove := w.inSizeMove
		if sizeChanged {
			w.width = newWidth
			w.height = newHeight
		}
		w.sizeMu.Unlock()

		// During modal resize loop, don't queue events - wait for WM_EXITSIZEMOVE.
		// DWM stretches the old swapchain content to the new window size; this is
		// standard GPU-app behavior on Windows (Chrome, VS Code, Electron all do this).
		// Resizing the swapchain during modal causes worse artifacts (flicker between
		// stretched and correctly-sized frames) because DWM stretches BEFORE our
		// render can complete.
		if sizeChanged && !inSizeMove {
			// On Windows, WM_SIZE provides physical pixels (client rect).
			// Compute logical size from DPI scale for the event.
			logW, logH := newWidth, newHeight
			dpi := dpiForWindow(uintptr(w.hwnd))
			if dpi != 96 {
				scale := float64(dpi) / 96.0
				logW = int(float64(newWidth) / scale)
				logH = int(float64(newHeight) / scale)
			}
			p.queueEvent(Event{
				Type:           EventResize,
				WindowID:       w.id,
				Width:          logW,
				Height:         logH,
				PhysicalWidth:  newWidth,
				PhysicalHeight: newHeight,
			})

			// A locked or confined cursor's clip and center follow the new
			// client area.
			w.applyCursorMode()
		}
		return 0

	case wmNCLButtonDown:
		// Start render timer BEFORE DefWindowProc enters modal drag detection.
		// When the user clicks the title bar or resize border, DefWindowProc runs
		// a nested modal loop to distinguish click from drag (~500ms delay).
		// Starting the timer here keeps animation alive during that delay.
		syscall.SyscallN(procSetTimer.Addr(), uintptr(w.hwnd), renderTimerID, renderTimerMS, 0)

		// DefWindowProc handles the actual drag/resize detection (may block).
		ret, _, _ := syscall.SyscallN(procDefWindowProcW.Addr(), uintptr(hwnd), uintptr(message), wParam, lParam)

		// If DefWindowProc returned without entering a modal loop, kill the timer.
		// WM_ENTERSIZEMOVE sets inSizeMove=true; if still false, no modal loop started.
		w.sizeMu.RLock()
		inModal := w.inSizeMove
		w.sizeMu.RUnlock()
		if !inModal {
			syscall.SyscallN(procKillTimer.Addr(), uintptr(w.hwnd), renderTimerID)
		}
		return ret

	case wmEnterSizeMove:
		w.sizeMu.Lock()
		w.inSizeMove = true
		w.sizeMu.Unlock()

		// Ensure render timer is running for the modal resize/move loop.
		// Timer may already be running from WM_NCLBUTTONDOWN; SetTimer with
		// the same ID safely replaces it (no duplicate timers).
		syscall.SyscallN(procSetTimer.Addr(), uintptr(w.hwnd), renderTimerID, renderTimerMS, 0)
		return 0

	case wmExitSizeMove:
		// Stop the render timer -- normal main loop rendering resumes.
		syscall.SyscallN(procKillTimer.Addr(), uintptr(w.hwnd), renderTimerID)

		w.sizeMu.Lock()
		w.inSizeMove = false
		w.sizeMu.Unlock()

		// Queue final resize event when resize ends
		w.updateSize()
		physW, physH := w.PhysicalSize()
		logW, logH := w.LogicalSize()
		p.queueEvent(Event{
			Type:           EventResize,
			WindowID:       w.id,
			Width:          logW,
			Height:         logH,
			PhysicalWidth:  physW,
			PhysicalHeight: physH,
		})
		// The loop's resizes and moves left the clip and center where they
		// were.
		w.applyCursorMode()
		return 0

	case wmTimer:
		if wParam == renderTimerID {
			// Invoke the modal frame callback to render a frame during
			// the modal drag/resize loop. The callback runs on the main
			// thread, preserving serialization with onUpdate/onDraw.
			w.callbackMu.RLock()
			callback := w.modalFrameCallback
			w.callbackMu.RUnlock()

			if callback != nil {
				callback()
			}
			return 0
		}

	case wmKeydown, wmSysKeydown:
		w.beforeIMEKeyDown()
		// Convert to Key using scancode-based translation (GLFW/Ebiten pattern)
		// This correctly handles Left/Right modifiers and AltGr
		key := translateKey(wParam, lParam)

		// Skip if key is unknown (e.g., Ctrl part of AltGr sequence)
		if key == gpucontext.KeyUnknown {
			return 0
		}
		mods := getKeyModifiers()

		// Dispatch keyboard event
		w.dispatchKeyEvent(key, mods, true)

		// For WM_SYSKEYDOWN: let DefWindowProc handle Alt+F4, Alt+Tab
		// but suppress menu activation on Alt alone
		if message == wmSysKeydown {
			// Alt+F4 should still close the window
			if wParam == vkF4 && mods&gpucontext.ModAlt != 0 {
				ret, _, _ := syscall.SyscallN(procDefWindowProcW.Addr(), uintptr(hwnd), uintptr(message), wParam, lParam)
				return ret
			}
			// Suppress other system key behavior (menu activation)
			return 0
		}
		return 0

	case wmKeyup, wmSysKeyup:
		// Convert to Key using scancode-based translation (GLFW/Ebiten pattern)
		key := translateKey(wParam, lParam)

		// Skip if key is unknown (e.g., Ctrl part of AltGr sequence)
		if key == gpucontext.KeyUnknown {
			return 0
		}
		mods := getKeyModifiers()

		// Dispatch keyboard event
		w.dispatchKeyEvent(key, mods, false)

		// For WM_SYSKEYUP: suppress menu activation
		return 0

	case wmChar, wmSysChar, wmIMEChar:
		// WM_CHAR/WM_SYSCHAR are generated by TranslateMessage().
		// wParam is a UTF-16 code unit -- supplementary characters (emoji, CJK)
		// arrive as two consecutive messages: high surrogate then low surrogate.
		// Pattern: GLFW 3.4 win32_window.c + Ebiten textinput_windows.go
		codeUnit := uint16(wParam)
		// A committed IME result may echo back as WM_CHAR after the composition
		// ended; it was already delivered through EventIMECompositionEnd.
		if w.consumeIMECharResult(codeUnit) {
			return 0
		}
		if w.consumeIMECharUnit(codeUnit) {
			return 0
		}
		if codeUnit >= 0xD800 && codeUnit <= 0xDBFF {
			// High surrogate -- store and wait for low surrogate
			w.highSurrogate = codeUnit
			return 0
		}
		var char rune
		if codeUnit >= 0xDC00 && codeUnit <= 0xDFFF {
			// Low surrogate -- combine with stored high surrogate
			if w.highSurrogate != 0 {
				char = (rune(w.highSurrogate)-0xD800)<<10 + (rune(codeUnit) - 0xDC00) + 0x10000
			}
		} else {
			char = rune(codeUnit)
		}
		w.highSurrogate = 0
		// Filter control characters (Ctrl+A..Z = 0x01..0x1A, DEL = 0x7F)
		if char >= 32 && char != 127 {
			p.queueEvent(Event{WindowID: w.id, Type: EventChar, Char: char})
		}
		return 0

	case wmUnichar:
		// WM_UNICHAR from third-party IMEs -- wParam is a full Unicode codepoint.
		if wParam == unicodeNochar {
			return 1 // "Yes, we support WM_UNICHAR"
		}
		char := rune(wParam)
		// A committed IME result may echo back as WM_UNICHAR; it was already
		// delivered through EventIMECompositionEnd.
		if char >= 0 && char <= 0x10FFFF && w.consumeIMEUnichar(char) {
			return 0
		}
		if char >= 32 && char != 127 {
			p.queueEvent(Event{WindowID: w.id, Type: EventChar, Char: char})
		}
		return 0

	case wmIMESetContext:
		// A managed window renders the preedit itself, so keep the IME from
		// drawing its own composition window (winit, SDL3). An unmanaged one
		// keeps the system composition UI.
		if w.imeIsManaged() {
			lParam &^= iscShowUICompositionWindow
		}
		ret, _, _ := procDefWindowProcW.Call(uintptr(hwnd), uintptr(message), wParam, lParam)
		return ret

	case wmIMEStartComposition:
		if w.imeIsManaged() {
			w.handleIMEStart()
		}
		ret, _, _ := procDefWindowProcW.Call(uintptr(hwnd), uintptr(message), wParam, lParam)
		return ret

	case wmIMEComposition:
		if !w.imeIsManaged() {
			// DefWindowProc turns the result into WM_IME_CHAR and then WM_CHAR,
			// the text input path apps had before the IME controller.
			ret, _, _ := procDefWindowProcW.Call(uintptr(hwnd), uintptr(message), wParam, lParam)
			return ret
		}
		// Handling the message without DefWindowProc is what hides the text
		// the IME would otherwise draw (winit).
		w.handleIMEComposition(lParam)
		return 0

	case wmIMEEndComposition:
		if w.imeIsManaged() {
			w.handleIMEEnd()
		}
		ret, _, _ := procDefWindowProcW.Call(uintptr(hwnd), uintptr(message), wParam, lParam)
		return ret

	case wmIMEApply:
		// Posted by gpucontext.IMEController calls from any goroutine.
		w.applyIMENativeState()
		return 0

	case wmSetCursor:
		// Show the window's own cursor in the client area. This also
		// replaces a resize cursor left over once a resize ends.
		hitTest := lParam & 0xFFFF
		if hitTest == htClient {
			_, _, _ = syscall.SyscallN(procSetCursor.Addr(), w.cursor)
			return 1 // Cursor was set
		}
		// Let Windows handle non-client area cursors
		ret, _, _ := syscall.SyscallN(procDefWindowProcW.Addr(), uintptr(hwnd), uintptr(message), wParam, lParam)
		return ret

	// Pointer input (touch/pen via WM_POINTER*, Windows 8+)
	// WM_POINTER* fires for touch and pen input by default.
	// Mouse continues via WM_MOUSE* messages (no EnableMouseInPointer).
	case wmPointerDown:
		ev := w.createPointerEventFromWMPointer(gpucontext.PointerDown, wParam, lParam)
		w.dispatchPointerEvent(ev)
		return 0

	case wmPointerUp:
		ev := w.createPointerEventFromWMPointer(gpucontext.PointerUp, wParam, lParam)
		w.dispatchPointerEvent(ev)
		return 0

	case wmPointerUpdate:
		ev := w.createPointerEventFromWMPointer(gpucontext.PointerMove, wParam, lParam)
		w.dispatchPointerEvent(ev)
		return 0

	case wmPointerEnter:
		ev := w.createPointerEventFromWMPointer(gpucontext.PointerEnter, wParam, lParam)
		w.dispatchPointerEvent(ev)
		return 0

	case wmPointerLeave:
		ev := w.createPointerEventFromWMPointer(gpucontext.PointerLeave, wParam, lParam)
		w.dispatchPointerEvent(ev)
		return 0

	// Mouse movement
	case wmMouseMove:
		x, y := extractMousePos(lParam)

		// In locked mode, compute delta from center and warp back
		if w.cursorModeInForce == 1 {
			// Convert client coords to screen coords to compare with center
			var screenPt point
			screenPt.x = int32(x)
			screenPt.y = int32(y)
			syscall.SyscallN(procClientToScreen.Addr(), uintptr(w.hwnd), uintptr(unsafe.Pointer(&screenPt)))

			deltaX := float64(screenPt.x - w.cursorCenterX)
			deltaY := float64(screenPt.y - w.cursorCenterY)

			// Skip the warp-back event (delta=0 means cursor is at center)
			if deltaX == 0 && deltaY == 0 {
				return 0
			}

			// Warp cursor back to center
			syscall.SyscallN(procSetCursorPos.Addr(), uintptr(w.cursorCenterX), uintptr(w.cursorCenterY))

			// Update mouse state
			w.mouseMu.Lock()
			w.buttons = extractButtons(wParam)
			w.modifiers = extractModifiers(wParam)
			w.mouseInWindow = true
			w.mouseMu.Unlock()

			// Emit move event with relative deltas
			ev := w.createPointerEvent(gpucontext.PointerMove, gpucontext.ButtonNone, x, y, wParam)
			ev.DeltaX = deltaX
			ev.DeltaY = deltaY
			w.dispatchPointerEvent(ev)
			return 0
		}

		// A SetCursorPosition move is not the user's: take its position,
		// report nothing. Windows makes each WM_MOUSEMOVE from where the cursor
		// is now, so set positions whose move did not come were merged into
		// this one.
		positionSet := w.pendingPositions.Arrived(int32(x), int32(y))
		w.pendingPositions.Clear()
		if positionSet {
			w.mouseMu.Lock()
			w.mouseX = x
			w.mouseY = y
			w.mouseMu.Unlock()
			return 0
		}

		// Track mouse enter/leave
		w.mouseMu.Lock()
		wasInWindow := w.mouseInWindow
		w.mouseX = x
		w.mouseY = y
		w.buttons = extractButtons(wParam)
		w.modifiers = extractModifiers(wParam)
		w.mouseInWindow = true
		w.mouseMu.Unlock()

		// First move in window - send PointerEnter
		if !wasInWindow {
			w.trackMouseLeave()
			ev := w.createPointerEvent(gpucontext.PointerEnter, gpucontext.ButtonNone, x, y, wParam)
			w.dispatchPointerEvent(ev)
		}

		// Always send PointerMove
		ev := w.createPointerEvent(gpucontext.PointerMove, gpucontext.ButtonNone, x, y, wParam)
		w.dispatchPointerEvent(ev)
		return 0

	case wmMouseLeave:
		w.mouseMu.Lock()
		x, y := w.mouseX, w.mouseY
		buttons := w.buttons
		modifiers := w.modifiers
		w.mouseInWindow = false
		w.mouseMu.Unlock()

		// Convert cached physical pixels to logical (DIP) coordinates,
		// same as createPointerEvent does for all other pointer events.
		scale := w.scaleFactor()
		if scale > 1.0 {
			x /= scale
			y /= scale
		}

		ev := gpucontext.PointerEvent{
			Type:        gpucontext.PointerLeave,
			PointerID:   1,
			X:           x,
			Y:           y,
			Pressure:    0,
			Width:       1,
			Height:      1,
			PointerType: gpucontext.PointerTypeMouse,
			IsPrimary:   true,
			Button:      gpucontext.ButtonNone,
			Buttons:     buttons,
			Modifiers:   modifiers,
			Timestamp:   w.eventTimestamp(),
		}
		w.dispatchPointerEvent(ev)
		return 0

	// Left button
	case wmLButtonDown:
		w.mouseCapture(wParam)
		x, y := extractMousePos(lParam)
		ev := w.createPointerEvent(gpucontext.PointerDown, gpucontext.ButtonLeft, x, y, wParam)
		w.dispatchPointerEvent(ev)
		return 0

	case wmLButtonUp:
		x, y := extractMousePos(lParam)
		ev := w.createPointerEvent(gpucontext.PointerUp, gpucontext.ButtonLeft, x, y, wParam)
		w.dispatchPointerEvent(ev)
		w.mouseRelease(wParam)
		return 0

	// Right button
	case wmRButtonDown:
		w.mouseCapture(wParam)
		x, y := extractMousePos(lParam)
		ev := w.createPointerEvent(gpucontext.PointerDown, gpucontext.ButtonRight, x, y, wParam)
		w.dispatchPointerEvent(ev)
		return 0

	case wmRButtonUp:
		x, y := extractMousePos(lParam)
		ev := w.createPointerEvent(gpucontext.PointerUp, gpucontext.ButtonRight, x, y, wParam)
		w.dispatchPointerEvent(ev)
		w.mouseRelease(wParam)
		return 0

	// Middle button
	case wmMButtonDown:
		w.mouseCapture(wParam)
		x, y := extractMousePos(lParam)
		ev := w.createPointerEvent(gpucontext.PointerDown, gpucontext.ButtonMiddle, x, y, wParam)
		w.dispatchPointerEvent(ev)
		return 0

	case wmMButtonUp:
		x, y := extractMousePos(lParam)
		ev := w.createPointerEvent(gpucontext.PointerUp, gpucontext.ButtonMiddle, x, y, wParam)
		w.dispatchPointerEvent(ev)
		w.mouseRelease(wParam)
		return 0

	// X buttons (back/forward)
	case wmXButtonDown:
		w.mouseCapture(wParam)
		x, y := extractMousePos(lParam)
		button := extractXButton(wParam)
		ev := w.createPointerEvent(gpucontext.PointerDown, button, x, y, wParam)
		w.dispatchPointerEvent(ev)
		return 1 // Must return TRUE for XBUTTON messages

	case wmXButtonUp:
		x, y := extractMousePos(lParam)
		button := extractXButton(wParam)
		ev := w.createPointerEvent(gpucontext.PointerUp, button, x, y, wParam)
		w.dispatchPointerEvent(ev)
		w.mouseRelease(wParam)
		return 1 // Must return TRUE for XBUTTON messages

	// Vertical scroll wheel
	case wmMouseWheel:
		// For wheel messages, coordinates are screen-relative
		// Convert to client coordinates using ScreenToClient
		screenX, screenY := extractMousePos(lParam)
		pt := point{x: int32(screenX), y: int32(screenY)}
		syscall.SyscallN(procScreenToClient.Addr(), uintptr(w.hwnd), uintptr(unsafe.Pointer(&pt)))
		x, y := float64(pt.x), float64(pt.y)
		// Convert physical pixels -> logical (DIP) coordinates.
		// ScreenToClient returns physical pixels; UI uses logical coordinates
		// (same conversion as createPointerEvent for mouse move/click).
		if scale := w.scaleFactor(); scale > 1.0 {
			x /= scale
			y /= scale
		}
		deltaY := extractWheelDelta(wParam)

		ev := gpucontext.ScrollEvent{
			X:         x,
			Y:         y,
			DeltaX:    0,
			DeltaY:    -deltaY, // Invert: wheel up = scroll content up = negative deltaY
			DeltaMode: gpucontext.ScrollDeltaLine,
			Modifiers: extractModifiers(wParam),
			Timestamp: w.eventTimestamp(),
		}
		w.dispatchScrollEvent(ev)
		return 0

	// Horizontal scroll wheel
	case wmMouseHWheel:
		// For wheel messages, coordinates are screen-relative
		// Convert to client coordinates using ScreenToClient
		screenX, screenY := extractMousePos(lParam)
		pt := point{x: int32(screenX), y: int32(screenY)}
		syscall.SyscallN(procScreenToClient.Addr(), uintptr(w.hwnd), uintptr(unsafe.Pointer(&pt)))
		x, y := float64(pt.x), float64(pt.y)
		// Convert physical pixels -> logical (DIP) coordinates.
		// ScreenToClient returns physical pixels; UI uses logical coordinates
		// (same conversion as createPointerEvent for mouse move/click).
		if scale := w.scaleFactor(); scale > 1.0 {
			x /= scale
			y /= scale
		}
		deltaX := extractWheelDelta(wParam)

		ev := gpucontext.ScrollEvent{
			X:         x,
			Y:         y,
			DeltaX:    deltaX, // Positive = scroll content right
			DeltaY:    0,
			DeltaMode: gpucontext.ScrollDeltaLine,
			Modifiers: extractModifiers(wParam),
			Timestamp: w.eventTimestamp(),
		}
		w.dispatchScrollEvent(ev)
		return 0
	}

	ret, _, _ := syscall.SyscallN(procDefWindowProcW.Addr(), uintptr(hwnd), uintptr(message), wParam, lParam)
	return ret
}

func (p *windowsPlatform) BlitPixels(pixels []byte, width, height int) error {
	if p.primary != nil {
		return p.primary.BlitPixels(pixels, width, height)
	}
	return fmt.Errorf("gogpu: no primary window for BlitPixels")
}

// BlitPixels copies RGBA pixel data to the window using GDI SetDIBitsToDevice.
// Implements the PixelBlitter interface for software backend presentation.
func (w *win32Window) BlitPixels(pixels []byte, width, height int) error {
	hdc, _, _ := procGetDC.Call(uintptr(w.hwnd))
	if hdc == 0 {
		return fmt.Errorf("gogpu: GetDC failed")
	}
	defer procReleaseDC.Call(uintptr(w.hwnd), hdc)

	bmi := bitmapInfoHeader{
		biSize:     40,
		biWidth:    int32(width),
		biHeight:   -int32(height), // negative = top-down
		biPlanes:   1,
		biBitCount: 32,
	}

	// Software backend stores RGBA, Windows DIB expects BGRA -- swap R<->B
	bgra := make([]byte, len(pixels))
	for i := 0; i < len(pixels)-3; i += 4 {
		bgra[i+0] = pixels[i+2] // B
		bgra[i+1] = pixels[i+1] // G
		bgra[i+2] = pixels[i+0] // R
		bgra[i+3] = pixels[i+3] // A
	}

	procSetDIBitsToDevice.Call(
		hdc,
		0, 0, // dest x, y
		uintptr(width), uintptr(height),
		0, 0, // src x, y
		0, uintptr(height), // start scan, num scans
		uintptr(unsafe.Pointer(&bgra[0])),
		uintptr(unsafe.Pointer(&bmi)),
		0, // DIB_RGB_COLORS
	)

	return nil
}

func (p *windowsPlatform) ShowOpenFileDialog(opts FileDialogOptions) ([]string, error) {
	hwnd := uintptr(0)
	if p.primary != nil {
		hwnd = uintptr(p.primary.hwnd)
	}
	return showOpenFileDialog(hwnd, opts)
}

func (p *windowsPlatform) ShowSaveFileDialog(opts FileDialogOptions) (string, error) {
	hwnd := uintptr(0)
	if p.primary != nil {
		hwnd = uintptr(p.primary.hwnd)
	}
	return showSaveFileDialog(hwnd, opts)
}

// shapeCursor loads the system cursor of a gpucontext.CursorShape value, 0
// for CursorNone, which hides the cursor.
func shapeCursor(cursorID int) uintptr {
	var idc uintptr
	switch cursorID {
	case 0:
		idc = idcArrow // Default
	case 1:
		idc = idcHand // Pointer
	case 2:
		idc = idcIBeam // Text
	case 3:
		idc = idcCross // Crosshair
	case 4:
		idc = idcSizeAll // Move
	case 5:
		idc = idcSizeNS // ResizeNS
	case 6:
		idc = idcSizeWE // ResizeEW
	case 7:
		idc = idcSizeNWSE // ResizeNWSE
	case 8:
		idc = idcSizeNESW // ResizeNESW
	case 9:
		idc = idcNo // NotAllowed
	case 10:
		idc = idcWait // Wait
	case 11: // None
		return 0
	default:
		idc = idcArrow
	}
	cursor, _, _ := procLoadCursorW.Call(0, idc)
	return cursor
}
