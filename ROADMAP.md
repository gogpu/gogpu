# GoGPU Roadmap

> **Pure Go GPU Computing Ecosystem**
>
> Designed to power professional graphics applications, game engines, and IDEs.

---

## Vision

**GoGPU** is a Pure Go GPU computing ecosystem designed for:
- Professional graphics applications
- IDEs and development tools
- Game engines and simulations
- Cross-platform GUI applications

Our goal is to become the **reference graphics ecosystem** for Go — comparable to the Rust ecosystem (wgpu, naga, vello).

### Core Principles

1. **Pure Go** — No CGO, easy cross-compilation, single binary deployment
2. **WebGPU-First** — Follow W3C WebGPU specification
3. **Triple Backend** — Pure Go (default), Rust FFI (`-tags rust`), Browser WASM (ADR-038)
4. **Enterprise-Ready** — Production-grade error handling and patterns

---

## Current State: v0.56.6

✅ **Production-ready** with full feature set:
- **Go 1.27 floor + wgpu v0.35.15** — `go.mod` at `go 1.27.0` (Go 1.25 is out of support); deps wgpu v0.35.15 (naga v0.22.11, webgpu v0.6.3), gpucontext v0.32.3, gputypes v0.9.3, goffi v0.6.10, golang.org/x/sys v0.51.0; CI runs the newest Go (`stable`), the `go.mod` minimum, and the README parity check
- **`App.MonitorSize`** (#511, by @dvoyni) — the size in device pixels of the monitor the window is on, so an app can choose windowed or fullscreen before going fullscreen; Windows the monitor nearest the window, macOS the window's screen, X11 the default screen (spans every monitor on a multi-head desktop), Wayland `ok=false`, browser `screen × devicePixelRatio`. The gg-using demos (`examples/mandelbrot`, `examples/ime-check`) moved to gogpu/gg (#602)
- **macOS fullscreen fixes** — startup fullscreen is applied when the window is first shown (#642, by @janearc; part (a) of #514), and mouse moves keep arriving after a window leaves fullscreen (#565, fixes #552, by @dvoyni)
- **Layout text on key events (#600)** (#632, reported by @Inmovilizame) — `gpucontext.KeyEvent.LayoutText` on key press (Shift and Caps Lock applied; Option/Meta, Alt, Ctrl and Command ignored; control text kept); macOS UCKeyTranslate, Windows ToUnicodeEx, X11/Wayland xkbcommon; delivered through `App.PollInputEvent()` and the `EventSource` callbacks
- **macOS IME Command guard** (#638, fixes #635) — with the IME enabled, the non-composition `insertText:` path drops text while Command is held, matching `dispatchCharacters` in the IME-off path; committed composition text is unchanged. **Windows layout tests** (#639, test-only) unload the keyboard layouts they load
- **`HostLoop` (preview)** (#517, @dvoyni) — `NewHostLoop(app)` drives an `App` from a caller-owned main loop (`Start`, `PumpEvents`, `Running`, `ConsumeRedrawRequest`, `BeginFrame`, `EndFrame`, `Stop`) with no render thread; `Run` is rebuilt on the same steps. Preview: the rest of the base stack and the per-window provider/`WindowIdentity` API are still open; announced as a MINOR when complete
- **`Config.RequiredFeatures`** (#510, @dvoyni) — optional device features the app asks for, passed to `Adapter.RequestDevice`; **X11 `Maximize`/`IsMaximized`** (#498) through `_NET_WM_STATE`
- **Raw mouse motion in locked mode** (#618, @cssbruno) — `App.SetRawMouseMotion(true)`: unaccelerated deltas on X11 (XInput2 `XI_RawMotion`) and Wayland (`zwp_relative_pointer_v1` `dx_unaccel`); off by default; Windows/macOS follow in #620
- **OS file-drag enter/move/leave** (#506, @sogonov) — `App.OnDragEnter`, `OnDragMove`, `OnDragLeave` on all desktop platforms
- **Wayland layer surfaces** (#507, @darkliquid) — `Config.WithLayerShell` (`zwlr_layer_shell_v1`): panels, overlays, wallpapers, launchers
- **`Config.StartHidden`** (#573, @janearc) — start the window without taking focus on every platform
- **Window state and input fixes** — X11 `Minimize` (ICCCM iconify) and 0x0 for a minimized window on X11 (#619, @cssbruno), Windows (#601, @dvoyni) and the Vulkan surface (#596, @dvoyni); macOS Command shortcuts no longer type their letter (#617, @janearc); Wayland `RequestSize` sets the window geometry (#609) and the continuous loop waits for the frame gate (#613); `RenderToImage` from `OnDraw` (#615) — all @cssbruno
- **`App.StartAnimation` before `Run`** no longer panics, README example corrected (#621, fixed in #627); **X11 cursor lock at a fractional scale** computes its delta in physical pixels (#623, fixed in #628)
- **CI gates** — the public API golden is regenerated and diff-checked on every PR (#624); `go vet` is clean on every build target with a `Vet - all build targets` job (#625)
- **GPU loss reaches the app** — `OnSurfaceLost` (transient, gogpu recreates the surface) and `OnDeviceLost` (terminal, `Run` returns the error); three failed recreates escalate; per-backend coverage documented
- **Stable error identity** — one sentinel block in `errors.go`, wrapped end to end (`ErrNotInitialized`, `ErrNoGPU`, `ErrSurfaceLost`, `ErrDeviceLost`); three sentinels that nothing could return were removed (breaking, pre-1.0)
- **Linux dead keys and Compose** (#562, @dvoyni) — X11 and Wayland run text input through libxkbcommon's compose table for the active locale
- **Input methods (IME)** — Windows IMM32 and macOS NSTextInputClient: composition events, committed text, candidate-area placement, password/hidden content keeps the system IME disabled. Linux X11/Wayland follow in #331
- **Breaking: the legacy backend and provider API is gone** (#458) — `App.DeviceProvider()`, `Config.Backend`/`WithBackend`, the `Backend*` constants and `gpu/types.BackendType`; migration in the CHANGELOG
- **Textured quads share the frame encoder** (#461, @besmpl) — one encoder and one submit per frame instead of one per quad
- **Strided texture uploads + GPUStats** (#484) — `Texture.UpdateRegion(region, data, layout)` for zero-copy dirty bands; `Renderer.GetCounters()` + `Context.FrameStats()` behind `GOGPU_STATS=1`
- **Outgoing drag source** (#427, ADR-061) — `Window.StartDrag(DragData, callback)` on all 5 platforms (Windows COM DoDragDrop, macOS NSDraggingSource, X11 XDND v5, Wayland wl_data_source, Browser stub). Enterprise references: Qt6, SDL3, winit
- **Per-pixel alpha transparency** (#361, @shaolei) — `Config.WithTransparent(bool)` for overlay/tray popup windows. Windows DwmBlurBehind, macOS isOpaque+clearColor, X11 ARGB visual
- **Window control API** (#361, @shaolei) — `Window.Show()`, `Hide()`, `SetPosition()`, `SetSize()` on all desktop platforms
- **Input ordering fix** (#425, @FDUTCH) — `JustPressed`/`Delta` now visible in `OnUpdate` (Ebiten/Unity/Godot ordering)
- **Quit wakes idle loop** (#406, @lkmavi) — `App.Quit()` invokes `WakeUp` so event-driven loop exits without waiting for input (GLFW/winit/SDL pattern)
- **macOS checkptr safe** (#406, @jbunds) — ObjC associated object replaced with Go-side `sync.Map` (purego pattern)
- **Demand-driven idle loop fix** (#411, @samyfodil) — 0% CPU on idle windows (was ~27% on X11). `acquireFailed` flag for lazy acquire correctness
- **Runtime DPI/scale change** (#409, ADR-059) — `ScaleChangedEvent` on all 5 platforms. Multi-display HiDPI: window drag between Retina and FullHD. winit/Qt6/SDL3 patterns
- **SDL-style event queue** (ADR-058) — `App.PollInputEvent()` with sealed `InputEvent` interface. Three coexisting input models: callbacks, polling, event queue. Research: Qt6, SDL3, winit, Flutter, Bevy, Gio, Ebiten
- **Font smoothing OS detection** (#396, ADR-057) — `App.FontSmoothing()` returns None/Grayscale/Subpixel on all 5 platforms (Qt6 pattern)
- **Runtime window resize** (#397) — `App.RequestSize(width, height)` on all 5 platforms (winit/SDL3 patterns, DPI-aware, maximized restore)
- **Single-encoder compositing** (#393, @besmpl) — frame-owned `CommandEncoder()` for multi-pass rendering (g3d + gg overlay, single queue submit)
- **OS drag-and-drop** (#387, #427) — incoming: all 4 desktop platforms (Windows WM_DROPFILES, X11 XDND v5, macOS NSDragging, Wayland wl_data_device); outgoing: all 5 platforms via `StartDrag`
- **CSD maximize/fullscreen geometry** (#300) — 5 bugs fixed (enterprise research: GTK4, winit/SCTK, SDL3/libdecor). Negative offset geometry model, fullscreen state parsing, decoration lifecycle.
- **Hidden-then-show window creation** — GLFW/Ebiten/SDL3/Flutter pattern: window created hidden, shown after GPU init. Eliminates black flash and WM_SETFOCUS race on all platforms.
- **Universal App Lifecycle** — RenderTarget, QuitOnLastWindowClosed, AppLifecycle enum (5 states), surface/lifecycle callbacks (ADR-026, Phases 1-3)
- **macOS system menu** — `SetMenu()`, `SetCustomMenu()`, `MenuRole`, native menu bar (ADR-022, @lkmavi)
- **Linux clipboard** — X11 ICCCM selection + Wayland wl_data_device (PLAT-009, ADR-037)
- **Wayland cursor shapes** — 12 cursor shapes via wp_cursor_shape_manager_v1, CSD resize cursors (PLAT-008)
- **Three-mode render loop** — IDLE/ANIMATING/CONTINUOUS modes with lazy swapchain acquire (ADR-023)
- **SubpixelLayout detection** — LCD/ClearType auto-detect on all platforms (ADR-024)
- **Platform system sounds** — `sound.Play(sound.Click)` on Windows/macOS/Linux, zero CGO (ADR-025)
- **Window close lifecycle** — `SetOnClose(func() bool)` rejection, ID pool, `OnAnyWindowClosed` (ADR-022, @lkmavi)
- **macOS window delegate** — `GoGPUWindowDelegate` with `windowShouldClose:`, per-window routing (ADR-022 Phase 2, @lkmavi)
- **Centralized input dispatch** — all input events through `PollEvents()` with `WindowID` (ADR-021, @lkmavi)
- **Adapter-aware render mode** — `GOGPU_RENDER_MODE=auto|cpu|gpu` (ADR-020)
- **macOS native window tabbing** — `Config.WithTabbingMode()` + `WithTabbingIdentifier()` (@lkmavi)
- **Runtime fullscreen** — `App.SetFullscreen(bool)`, `App.ToggleFullscreen()` on all platforms (ADR-018)
- **Multi-window** — `App.NewWindow()` creates additional windows with shared GPU device (ADR-010)
- **X11 window icon** — `Config.WithIcon(image.Image)` via EWMH `_NET_WM_ICON` (@samyfodil)
- **Damage-aware presentation** — `Context.SetDamageRects()` passes dirty regions to compositor (ADR-013)
- **Triple-backend WebGPU** — Pure Go / Rust FFI / Browser WASM via build tags (ADR-038)
- **Native file dialogs** — macOS NSPanel, Windows COM, Linux D-Bus + zenity/kdialog (ADR-036, @lkmavi)
- **Native menus** — macOS NSMenu, Windows HMENU, Linux D-Bus AppMenu (ADR-040, @lkmavi)
- **Wayland thread safety** — app event queue separation, CSD displayMu, configure gate, wl_shm eager init (ADR-041, #292)
- **PlatformManager / PlatformWindow** — clean process-level / per-window split (Qt6 pattern)
- Multi-thread architecture (Ebiten/Gio pattern)
- Event-driven rendering with three-state model (0% CPU when idle)
- **ScrollPhase / IsMomentum** — macOS trackpad momentum detection (ADR-032), pixel/line/page delta modes
- **Wayland key repeat** — client-side timer via timerfd, `xkb_keymap_key_repeats` (ADR-033)
- **Multi-keyboard layout (X11 + Wayland)** — XKB extension + xkbcommon, group-aware keysym lookup, Cyrillic/Ukrainian/Belarusian (ADR-027, @unxed)
- **Unified XKB text input** — shared xkbcommon for X11+Wayland, AltGr/Level3 on all international layouts, named modifier resolution, `KeyWithoutModifiers` for shortcuts (ADR-029, @unxed)
- **Unicode text input** — SetCharCallback on all platforms (Win32/macOS/X11/Wayland)
- **HiDPI logical sizing** — `WithSize` in logical DIP, per-monitor DPI, WM_DPICHANGED (ADR-030)
- **Ring buffer event queue** — lock-free EventQueue[T] on all platforms (ADR-031)
- **Automatic GPU resource lifecycle** — `TrackResource(io.Closer)` + LIFO shutdown
- DeviceProvider/EventSource/WindowProvider/PlatformProvider for UI integration
- Zero-copy surface rendering via SurfaceView
- Cross-platform: Windows (Vulkan/DX12), Linux (Vulkan/Wayland), macOS (Metal)
- **Software backend** — always available, Windows/macOS/X11 screen presentation
- Structured logging via log/slog with `GOGPU_LOG` env var
- **HiDPI/Retina** — logical/physical pixel split, per-monitor DPI, programmatic DPI awareness
- **X11 multi-touch** via XInput2 pure Go wire protocol
- **Frameless windows** — `Config.Frameless` + WindowChrome interface (JBR pattern on Win32)
- **Wayland CSD** — client-side decorations with title bar, buttons, edge resize
- **GPU compute** — compute shaders with GPU particles example
- **Deferred resource destruction** — Rust LifetimeTracker parity in wgpu
- **Mouse grab / pointer lock** — locked, confined, normal modes (SDL parity, Win32 + X11 + Wayland)
- **Adapter power preference** — `GOGPU_POWER_PREFERENCE` env var for dual-GPU laptops
- **Event-driven frame pacing** — render only on invalidation, 0% GPU when idle (winit/Flutter/Qt pattern)

### Recent Highlights

| Version | Date | Key Changes |
|---------|------|-------------|
| **v0.56.6** | 2026-12-20 | **`App.MonitorSize`** (#511 @dvoyni) — monitor size in device pixels before going fullscreen (Windows nearest monitor; macOS the window's screen; X11 default screen spanning monitors; Wayland ok=false; browser screen×dpr). gg-using examples moved to gogpu/gg (#602). deps wgpu v0.35.15 (#527 Metal GPU-written textures @samyfodil, #524 DX12/Vulkan HAL allocations @Uzer007-admin). |
| **v0.56.5** | 2026-12-20 | **macOS fullscreen fixes**: startup fullscreen applied when the window is first shown (#642 @janearc, part (a) of #514); mouse moves keep arriving after leaving fullscreen (#565 @dvoyni, fixes #552). deps wgpu v0.35.14 (#523 SPIR-V on Metal/GLES/DX12, #522 Metal host-writable write order, naga v0.22.11 `enable wgpu_f64;`, webgpu v0.6.3, x/sys v0.51.0). |
| **v0.56.4** | 2026-12-16 | **macOS IME Command guard** (#638, fixes #635): the non-composition `insertText:` path drops text while Command is held (committed composition text unchanged); Windows layout tests unload the layouts they load (#639, test-only). deps wgpu v0.35.12 (#518 GLES `CopyTextureToBuffer`, #521 Metal point-list @samyfodil), goffi v0.6.10 (#158 arm64/Windows ABI, #159/#161 allocs), webgpu v0.6.2 (indirect). |
| **v0.56.3** | 2026-12-15 | **Layout text on key events (#600)** (#632, reported by @Inmovilizame): `gpucontext.KeyEvent.LayoutText` on key press (Shift/Caps applied; Option/Meta, Alt, Ctrl and Command ignored; control text kept) through `App.PollInputEvent()` and the `EventSource` callbacks; macOS UCKeyTranslate, Windows ToUnicodeEx, X11/Wayland xkbcommon. deps wgpu v0.35.11 (#519 Metal present command buffer leak #460, #517 software fragment shader and vertex components @samyfodil). |
| **v0.56.2** | 2026-12-15 | **gpucontext v0.32.3 compatibility**: `EventSource.OnKeyPress`/`OnKeyRelease` take `gpucontext.KeyEvent` (`LayoutText` populated in the following layout-text release), restoring the build with gpucontext v0.32.3 (g3d v0.1.13). Also `Config.RequiredFeatures` (#510 @dvoyni), X11 `Maximize`/`IsMaximized` via `_NET_WM_STATE` (#498), and **`HostLoop` preview** (#517 @dvoyni) — `NewHostLoop(app)`: a caller-owned main loop (`Start`/`PumpEvents`/`BeginFrame`/`EndFrame`/`Stop`), announced as a MINOR when the rest of the stack lands. deps gpucontext v0.32.3, wgpu v0.35.10. |
| **v0.56.1** | 2026-12-15 | **Go 1.27 floor + wgpu v0.35.9** (naga v0.22.9, gpucontext v0.32.2, gputypes v0.9.3, goffi v0.6.9). Raw mouse motion in locked mode on X11/Wayland (#618 @cssbruno); OS file-drag enter/move/leave (#506 @sogonov); Wayland layer surfaces (#507 @darkliquid); `Config.StartHidden` (#573 @janearc). Fixed: X11 `Minimize` + 0x0, Windows 0x0 and Vulkan surface for minimized windows (#619, #601, #596), macOS Command shortcuts typing their letter (#617 @janearc), Wayland `RequestSize` geometry (#609) and continuous-mode spin (#613), `RenderToImage` from `OnDraw` (#615), `StartAnimation` before `Run` (#621), X11 cursor lock at fractional scale (#623). CI: API golden and vet-all-targets gates. |
| **v0.56.0** | 2026-11-26 | **GPU loss callbacks + error identity** — `OnSurfaceLost`/`OnDeviceLost`, `Run` returns the device-loss error; one root sentinel block, identity wired end to end. **Breaking**: `ErrWindowClosed`, `ErrPlatformNotSupported`, `ErrNotImplemented` removed (nothing could return them). Linux dead keys/Compose (#562 @dvoyni). Fixes: macOS Zoom deadlock (#559), Wayland wheel notch (#563), Wayland second window (#564), Windows window class lifetime (#586). deps gpucontext v0.32.1, wgpu v0.35.6. |
| **v0.55.0** | 2026-11-23 | **IME on Windows and macOS** (#560 @lkmavi; Windows backend based on #462 @besmpl; Linux to follow #331). **Breaking**: legacy backend/provider API removed (#458) with migration. Textured quads share the frame encoder (#461). Fixes: pre-1607 Windows startup (#472), Wayland input stall (ui#240), `EventSource.OnResize`. deps wgpu v0.35.5, gputypes v0.9.2, naga v0.22.7. |
| **v0.54.1** | 2026-11-08 | **Fix release**: Windows fullscreen at startup (#508), Windows keys by physical position (#520), Wayland CSD teardown (#518), macOS fullscreen deadlock (#522) and cursor unhide (#523), panic stacks across the thread boundary (#494), FFI pointer pinning, software identity present. deps wgpu v0.34.9, naga v0.21.4, goffi v0.6.8, gputypes v0.8.2. |
| **v0.54.0** | 2026-08-31 | **Strided UpdateRegion + GPUStats** (#484). Struct params (ADR-072). deps wgpu v0.34.2, gpucontext v0.31.3, gputypes v0.8.0. |
| **v0.53.2** | 2026-08-30 | DownlevelCapabilities (ADR-071). deps wgpu v0.33.0, gpucontext v0.30.0. |
| **v0.50.0** | 2026-08-06 | **Outgoing drag source** (#427, ADR-061) — `StartDrag` all 5 platforms. Per-pixel alpha (#361, @shaolei). Input ordering fix (#425, @FDUTCH). deps wgpu v0.30.36. |
| **v0.49.2** | 2026-08-05 | Input JustPressed/Delta ordering fix (#425, @FDUTCH). 38 enterprise input tests. |
| **v0.49.1** | 2026-08-04 | macOS menu Role+Action fix (#423, @jbunds). |
| **v0.49.0** | 2026-08-04 | Per-pixel alpha transparency (#361, @shaolei). Window Show/Hide/SetPosition/SetSize. |
| **v0.48.5** | 2026-08-02 | deps wgpu v0.30.35 — DX12 DirectComposition for per-pixel alpha. |
| **v0.48.4** | 2026-08-02 | Quit wakes idle loop (@jbunds). macOS checkptr fix (@jbunds). |
| **v0.45.1** | 2026-07-27 | **DnD complete** — macOS NSDragging + Wayland wl_data_device. All 4 platforms. |
| **v0.45.0** | 2026-07-27 | **OS file drag-and-drop** (#387, Windows+X11). fix: Wayland 60fps (#379), macOS title double-render (#384), macOS tabbing (#383). |
| **v0.44.11** | 2026-07-26 | **MarkExternalContent** (#341) — multi-pass frame compositing for g3d+ui. deps: wgpu v0.30.23, goffi v0.6.2 (@besmpl). |
| **v0.44.10** | 2026-07-20 | **Linux WindowID stamping** + X11 multi-window + Wayland secondary Close (@lkmavi, #381). |
| **v0.44.9** | 2026-07-16 | **deps:** wgpu v0.30.22 — Metal MSAA Intel Mac crash fix (@AnyCPU). |
| **v0.44.8** | 2026-07-15 | **deps:** wgpu v0.30.21 — software backend row stride, blend state, BGRA readTexel fixes. |
| **v0.44.7** | 2026-07-14 | **pixelPresented frame lifecycle** (ADR-052) — fixes software backend PRESENT ERROR. deps: wgpu v0.30.20 (DX12 UMA @Zeroes1). |
| **v0.44.6** | 2026-07-12 | **Wayland flush EAGAIN retry** (#368, ADR-051) — GLFW pattern, unblocks @kivutar. deps: wgpu v0.30.19. |
| **v0.44.5** | 2026-07-12 | **Wayland fractional scale** (@kivutar #369) + **WriteSurfacePixels** (#370). goffi v0.6.0 errno always-capture. deps: wgpu v0.30.18, goffi v0.6.0, gpucontext v0.21.1. |
| **v0.44.1** | 2026-07-08 | **macOS live resize fix** (@lkmavi) — IOSurface churn eliminated via NSAutoreleasePool + transaction present. Run() refactor. Enterprise-validated (wgpu-rs, Flutter, Skia). |
| **v0.44.0** | 2026-07-08 | **Multi-backend auto-selection** (#357) — Auto enumerates DX12+Vulkan+GLES, picks best GPU. Old GPUs without Vulkan get DX12/GLES instead of software. Rust wgpu pattern. |
| **v0.43.4** | 2026-07-03 | **deps:** wgpu v0.30.9, goffi v0.5.6 — callback stack-move corruption fix (@tie, goffi#59) |
| **v0.43.3** | 2026-07-01 | **Software backend fixes** — WM_PAINT EventExpose (#354), deps wgpu v0.30.8 (MSAA rejection, BGRA blending, dynamic offsets). Reported by @ChristianG1984 |
| **v0.43.2** | 2026-07-01 | **X11 window icon** (@samyfodil) — `Config.WithIcon(image.Image)` via EWMH `_NET_WM_ICON`. ARGB encoding with un-premultiplication. |
| **v0.43.1** | 2026-06-30 | **Header alignment + multi-window fixes** (@lkmavi) — `HeaderAlignment` API, macOS live resize, macOS/Wayland/Windows multi-window event routing and CSD fixes |
| **v0.43.0** | 2026-06-29 | **Event-driven rendering by default** — `DefaultConfig().ContinuousRender: false` (winit 0.29 pattern). 0% CPU when idle. |
| **v0.42.11** | 2026-06-28 | **Golden tests + RenderToImage** (@lkmavi) — headless GPU rendering, 9 example scenes, pixel-by-pixel comparison |
| **v0.42.10** | 2026-06-28 | **RG16 bug fix** — migrate to gputypes.BlockCopySize (87 formats, Rust parity). deps: gputypes v0.5.1, wgpu v0.30.7 |
| **v0.42.9** | 2026-06-28 | **Wayland frame callback gating** (ui#152, BUG-WL-006) — `wl_surface.frame` 3-state machine (winit pattern) via C libwayland FFI. Fixes CSD desync during animation. ADR-049. |
| **v0.42.8** | 2026-06-25 | **deps:** wgpu v0.30.5 — Software backend text rendering fix (@samyfodil) |
| **v0.42.7** | 2026-06-25 | **deps:** wgpu v0.30.4 — Metal stencil state translation fix |
| **v0.42.6** | 2026-06-25 | **Surface-outdated on present** (@samyfodil, #342) — present() recovery + X11 resize flicker fix (CWBackPixmap=None). **fc-match** fallback for subpixel detection. **ErrSurfaceLost** symmetric handling. |
| **v0.42.5** | 2026-06-24 | **wl_output.subpixel wired** (#338) — bind wl_output via Pure Go registry, read compositor EDID data |
| **v0.42.4** | 2026-06-24 | **Subpixel default None** (#338) — changed from RGB to None on Wayland+X11. `GOGPU_SUBPIXEL_LAYOUT` env var. ADR-047. |
| **v0.42.3** | 2026-06-24 | **macOS live resize** + **API polish** (@lkmavi, #335 #336) — contentsGravity, SetTitle (3 platforms), OnFocus/HasFocus, SetMinSize/SetMaxSize (4 platforms), WithResizable, NewSeparator, error sentinels |
| **v0.42.2** | 2026-06-23 | **X11/NVIDIA SIGSEGV** (@samyfodil, #332) — reorder teardown: XCloseDisplay before vkDestroyInstance. Split ReleaseInstance from Destroy. |
| **v0.39.3** | 2026-05-26 | **Linux clipboard** (PLAT-009, ADR-037) — X11 ICCCM selection + Wayland data_device. ClipboardRead/Write work on all Linux platforms. deps: wgpu v0.28.8. |
| **v0.39.2** | 2026-05-25 | **Wayland cursor shapes** (wp_cursor_shape_manager_v1, 12 shapes + CSD resize cursors) + **platform fixes** — damage_buffer (#272), Activated→EventFocus (#273), DPI MouseLeave (#271), X11 HitTest (#270), dispatchFocus (BUG-FOCUS-001) |
| **v0.39.1** | 2026-05-22 | **AppLifecycle enum + callbacks** (ADR-026 Phase 3 complete) — AppLifecycle (5 states), OnSurfaceAvailable/Destroyed, OnResumed/Suspended/MemoryWarning |
| **v0.39.0** | 2026-05-22 | **ADR-026 Universal Lifecycle** — QuitOnLastWindowClosed, primary close resilience, RenderTarget (public type), initDevice/initSurface split, SurfaceState, WindowID real type. `examples/lifecycle/`. deps: wgpu v0.28.7 |
| **v0.38.0** | 2026-05-21 | **macOS menu API** (#242, @lkmavi) + **custom dynamic menus** (#264, @lkmavi) — SetMenu, SetCustomMenu, MenuRole, Submenu. **Renderer decoupling** (LIFECYCLE Phase 2) — SurfaceState, per-window platWindow. PlatformProvider delegation (ADR-024). deps: wgpu v0.28.6 (GLES hidden window) |
| **v0.37.12** | 2026-05-21 | **PlatformProvider delegation** (ADR-024) -- GPUContextAdapter implements PlatformProvider, LCD auto-detection works. deps: wgpu v0.28.6 (GLES hidden window) |
| **v0.37.11** | 2026-05-21 | **deps:** wgpu v0.28.5 (indirect validation nil guard, Metal present fixes) |
| **v0.37.10** | 2026-05-19 | **timerfd key repeat** (#240) -- goroutine→timerfd in Poll set, fixes GUI freeze + xkb data race |
| **v0.37.9** | 2026-05-17 | **deps:** wgpu v0.28.3 |
| **v0.37.8** | 2026-05-17 | **deps:** wgpu v0.28.2 (swapchain extent diagnostics) |
| **v0.37.7** | 2026-05-17 | **Windows ESC fix** (#254) -- removed hardcoded ESC=close, app decides |
| **v0.37.6** | 2026-05-17 | **Universal keysym-to-Unicode** (ADR-034) -- 828-entry table replaces 70-entry Cyrillic, all X11 scripts |
| **v0.37.5** | 2026-05-17 | **AltGr/Level3 fix** (#233) -- XkbModifierStateMask subscription, guillemets work |
| **v0.37.4** | 2026-05-17 | **X11 layout switch fix** (#233) -- lockedGroup uint8 bug + Wayland pattern for effective group |
| **v0.37.3** | 2026-05-17 | **X11 initial state sync + XWayland** (#233) -- xkbGetFullState + UpdateMask, XWayland detection, XkbNewKeyboardNotify |
| **v0.37.2** | 2026-05-17 | **Diagnostic logging** (#247) — slog.Debug in PresentTexture/drawTexturedQuad/resize for HiDPI debugging |
| **v0.37.1** | 2026-05-17 | **X11 Russian keyboard fix** (#233) — `_XKB_RULES_NAMES` root window property for multi-layout keymap (pure Go, zero deps) |
| **v0.37.0** | 2026-05-17 | **ScrollPhase/IsMomentum** (#239, ADR-032) + **Wayland key repeat** (#240, ADR-033) + **X11 detectable auto-repeat** — gpucontext v0.19.0 |
| **v0.36.2** | 2026-05-16 | **HiDPI logical sizing** (#237, ADR-030) + **Ring buffer event queue** (#238, ADR-031) — WithSize=logical, EventQueue[T] all platforms |
| **v0.36.1** | 2026-05-16 | **X11 keyboard regression fix** — XkbStateNotify 6-field sync (winit pattern), UpdateKey→UpdateMask, cascading fallback |
| **v0.36.0** | 2026-05-16 | **Unified XKB text input** (#233, ADR-029, @unxed) — AltGr/Level3 on all layouts, shared xkbcommon for X11+Wayland, 15 FFI bindings, ModsIndices, KeyWithoutModifiers |
| **v0.35.0** | 2026-05-15 | **Browser/WASM platform** + XKB constant fix (#70, #227) — `GOOS=js GOARCH=wasm`, wgpu v0.28.1, bits 13-14 group extraction |
| **v0.34.8** | 2026-05-15 | **Wayland keyboard layout** + X11 runtime switch fix (#227, @paulie-g) — xkbcommon, MappingNotify fallback, 44 tests |
| **v0.34.7** | 2026-05-14 | **Multi-keyboard layout X11** (#227, ADR-027, @unxed) — XKB group tracking, Cyrillic keysyms, 27 tests |
| **v0.34.6** | 2026-05-14 | Deferred SetHitTestCallback — frameless drag fix |
| **v0.34.5** | 2026-05-14 | deps: wgpu v0.27.5 (NULL handle guards) |
| **v0.34.4** | 2026-05-13 | macOS delegate + PUA key filter + Linux EventClose + deps wgpu v0.27.4 |
| **v0.34.3** | 2026-05-11 | deps: wgpu v0.27.3 |
| **v0.34.2** | 2026-05-11 | **Window close lifecycle** (#213, ADR-022, @lkmavi) — close rejection, ID pool, OnAnyWindowClosed |
| **v0.34.1** | 2026-05-10 | deps: wgpu v0.27.2 |
| **v0.34.0** | 2026-05-09 | **System sounds** (ADR-025) — `sound/` subpackage, winmm/NSSound/canberra, zero CGO |
| **v0.33.0** | 2026-05-09 | **SubpixelLayout detection** (ADR-024) — LCD/ClearType auto-detect, all platforms, gpucontext v0.18.0 |
| **v0.32.3** | 2026-05-08 | **Three-mode render loop** (ADR-023) — IDLE/ANIMATING/CONTINUOUS, lazy acquire, 10%→<1% GPU for UI |
| **v0.32.2** | 2026-05-07 | Fix EventSource callback loss on Run() — lazy init for pre-Run() registrations |
| **v0.32.1** | 2026-05-07 | **Centralized input dispatch** (ADR-021, #210, @lkmavi) — multi-window input fix, per-window callbacks, 54 tests |
| **v0.32.0** | 2026-05-06 | **Render mode** (ADR-020), **macOS tabbing** (@lkmavi), AdapterInfo, wgpu v0.27.0 |
| **v0.31.1** | 2026-05-05 | X11 remote display auth fix (#203, @sverrehu), lint cleanup |
| **v0.31.0** | 2026-05-01 | **Runtime fullscreen** (ADR-018) — all 4 platforms, wgpu v0.26.12, gpucontext v0.16.0 |
| **v0.30.3** | 2026-04-30 | Multi-window deadlock + lost events fix (ADR-017), scroll accumulate+snapshot, particle sim example (@snakeru), wgpu v0.26.10 (45% validation) |
| **v0.29.4** | 2026-04-26 | wgpu v0.26.6 — compute barriers (VAL-008/009/010) |
| **v0.29.2** | 2026-04-25 | **Damage-aware presentation** + Vulkan validation fixes (uniform buffer CopyDst, PRESENT_SRC_KHR), wgpu v0.26.4 |
| **v0.28.1** | 2026-04-23 | EventFocus on all platforms (Win32, X11, Wayland, macOS), WindowID on all events |
| **v0.28.0** | 2026-04-23 | **Multi-window** — App.NewWindow(), PlatformManager/PlatformWindow, shared GPU device, per-window frame loop |
| **v0.27.1** | 2026-04-21 | Wayland pointer lock, adapter power preference, X11 event loop fix, macOS blit fix |
| **v0.27.0** | 2026-04-09 | Mouse grab / pointer lock — Win32 + X11 (SDL parity) |
| **v0.26.0** | 2026-03-31 | Enterprise fence architecture, Wayland CSD, GPU particles, present mode fallback |
| **v0.25.0** | 2026-03-21 | Frameless windows (Win32/macOS/X11/Wayland), WM_DPICHANGED, VSync config |

---

## Upcoming

### v0.42.x — HiDPI Enterprise Fix (#306, ADR-044)

Windows DPI-aware window creation. Unified pre-scale + verify pattern (Qt6/SDL3/winit research).

- [x] macOS ScaleFactor three-tier resolution (PR #313, @lkmavi)
- [x] Windows pre-scale + verify + WM_GETDPISCALEDSIZE + PlatScaleProvider (PR #314, @lkmavi, ADR-044)
- [x] macOS physical-size tracking + windowDidChangeScreen delegate (PR #316, @lkmavi)
- [ ] `Config.Width`/`Config.Height` docs: "pixels" → "logical points (DIP)"
- [ ] @TimLai666 verification on AMD Radeon 890M, Windows 11, 200%

### v0.42.x — API Cleanup (#311)

Enterprise API audit: unexport internals, remove dead code, fix documentation.

- [ ] Unexport 7 internal types: SurfaceState, RenderTarget, WindowManager, PlatformWindowCloser, AnimationController, Invalidator, GestureRecognizer
- [x] Remove dead `gogpu.DeviceProvider` interface (replaced by `gpucontext.DeviceProvider`, removed with `App.DeviceProvider()`)
- [x] Replace type aliases `FileDialogOptions`/`FileTypeFilter` with real types
- [x] Rewrite `doc.go` (says "macOS: Planned" — fully supported since v0.21.0)
- [x] Remove `Config.Backend` + `WithBackend()` (deprecated first, then removed; backend selection is wgpu build tags)
- [ ] `App.SetTitle()` — platform layer ready, expose in public API

### v0.43.x — Wayland Cursor Fallback (ADR-043)

- [ ] libwayland-cursor.so via goffi — 4 functions for cursor image loading
- [ ] Fallback chain: wp_cursor_shape_v1 → libwayland-cursor → embedded defaults

### Ecosystem Dependencies (#312)

- [ ] Cascade wgpu v0.29.15 + naga v0.17.15 → gg → ui → g3d
- [ ] Sync x/sys v0.46.0, goffi v0.5.3 across systray, audio

### Universal App Lifecycle (ADR-026)

Surface-based lifecycle for desktop + mobile + web + headless. Replaces "primary window" concept. GPU Device decoupled from any window. Research: 15 enterprise frameworks (Flutter, SDL3, Qt6, winit, Bevy).

- [x] **Phase 2** — Renderer decoupling: RenderTarget, SurfaceState, per-window platWindow, initDevice/initSurface split (v0.38.0)
- [x] **Phase 3** — Lifecycle API: `AppLifecycle` enum (5 states), `QuitOnLastWindowClosed`, OnSurfaceAvailable/Destroyed, OnResumed/Suspended/MemoryWarning (v0.39.0-v0.39.1)
- [ ] **Phase 4** — Mobile platforms: Android ANativeWindow, iOS CAMetalLayer, Web canvas (community)

### v1.0.0 — Production Release

- [ ] API stability guarantee
- [ ] Semantic versioning commitment
- [ ] Long-term support plan
- [ ] Enterprise deployment guide
- [ ] Comprehensive documentation

---

## Future Ideas

| Theme | Description | Status |
|-------|-------------|--------|
| **Multi-Window** | Multiple windows per App (IDE/tool pattern) | ✅ Shipped (v0.28.0) |
| **WebAssembly** | WASM target for browser via WebGPU | ✅ Shipped — v0.35.0, `GOOS=js GOARCH=wasm` (#70) |
| **Android** | Android platform support | Backlog (ANDROID-001) |
| **iOS** | iOS platform support | Planned |
| **Ecosystem Logging** | Unified slog-based logging across all repos | Backlog (TASK-LOG-001) |
| **System Tray** | OS-level tray icon (Win32/macOS/Linux) | ✅ Shipped — [gogpu/systray](https://github.com/gogpu/systray) v0.1.0 |
| **Native Dialogs** | File open/save, color picker, message box | Planned |
| **Drag & Drop** | OS-level incoming (all 4 desktop, v0.45.0) + outgoing drag source (`StartDrag`, all 5 platforms, v0.50.0, ADR-061) | ✅ Shipped |
| **Clipboard** | Text clipboard on all platforms (Win32/macOS/X11/Wayland). Rich clipboard (images, HTML, custom types) planned | ✅ Text shipped (v0.39.3) |
| **Notifications** | OS-level desktop notifications | Planned |
| **Independent Render Thread** | Decouple render loop from message pump | [Research](docs/dev/research/INDEPENDENT_RENDER_THREAD.md) |
| **Ray Tracing** | RT extensions when available | Future |

---

## Architecture

```
                    User Application
                          │
          ┌───────────────┼───────────────┐
          │               │               │
      gogpu/gg        gogpu/gogpu      Custom
    2D Graphics       GPU Framework     Apps
          │               │               │
          └───────────────┼───────────────┘
                          │
             gogpu/gpucontext (shared interfaces)
                          │
          ┌───────────────┼───────────────┐
          │                               │
     Rust Backend                  Pure Go Backend
   (go-webgpu/webgpu)               (gogpu/wgpu)
          │                               │
          └───────────────┼───────────────┘
                          │
    ┌─────────┬─────────┬─────────┬─────────┬─────────┐
    │ Vulkan  │  DX12   │  Metal  │  GLES   │ Software│
    │ Win+Lin │ Windows │  macOS  │ Win+Lin │ All     │
    └─────────┴─────────┴─────────┴─────────┴─────────┘
```

---

## Ecosystem

| Component | Version | Description |
|-----------|---------|-------------|
| **gogpu/gogpu** | v0.56.2 | GPU application framework, windowing, multi-window, damage-aware present |
| **gogpu/wgpu** | v0.35.10 | Pure Go WebGPU (Vulkan, Metal, DX12, GLES, Software) |
| **gogpu/naga** | v0.22.9 | Shader compiler (WGSL → SPIR-V/MSL/GLSL/HLSL/DXIL) |
| **gogpu/gg** | v0.52.5 | 2D graphics with GPU acceleration, Vello compute, scene renderer |
| **gogpu/ui** | v0.1.54 | GUI toolkit: 22+ widgets, 4 themes, offscreen renderer |
| **gogpu/gpucontext** | v0.32.2 | Shared interfaces (DeviceProvider, TextureView, TextureRegionUpdater) |
| **gogpu/gputypes** | v0.9.3 | WebGPU type definitions (zero value = spec default) |
| **gogpu/compose** | design | Multi-process composition library |
| **gogpu/g3d** | v0.1.11 | 3D rendering (scene graph, PBR Blinn-Phong, forward renderer, 5 backends) |
| **gogpu/gg-pdf** | v0.1.0 | PDF export |
| **gogpu/gg-svg** | v0.1.0 | SVG export |

**Total: ~635K+ lines of Pure Go, zero CGO.**

---

## Released Versions

| Version | Date | Highlights |
|---------|------|------------|
| **v0.29.2** | 2026-04-25 | Damage-aware presentation, Vulkan validation fixes, wgpu v0.26.4 |
| **v0.28.1** | 2026-04-23 | EventFocus on all platforms, WindowID on all events |
| **v0.28.0** | 2026-04-23 | Multi-window (ADR-010), PlatformManager/PlatformWindow, WindowManager |
| **v0.27.0** | 2026-04-09 | Mouse grab / pointer lock (SDL parity) |
| **v0.26.1** | 2026-04-05 | CSD resize overhaul, event queue pattern, DPI awareness |
| **v0.26.0** | 2026-03-31 | Enterprise fence, Wayland CSD + single connection, GPU particles, present mode fallback |
| **v0.25.1** | 2026-03-25 | X11/Wayland DPI, macOS platform stubs, BlitPixels cross-platform |
| **v0.25.0** | 2026-03-21 | Frameless windows, WM_DPICHANGED, VSync config, WindowChrome |
| v0.24.5 | 2026-03-18 | SetLogger propagation to all subsystems (#150) |
| v0.24.4 | 2026-03-16 | GOGPU_GRAPHICS_API env var, PresentTexture, RenderTarget |
| v0.24.3 | 2026-03-16 | wgpu v0.21.2 (core validation layer) |
| v0.24.2 | 2026-03-15 | Rust backend adapter limits fix |
| v0.24.1 | 2026-03-15 | X11/Wayland Unicode text input (#138) |
| **v0.24.0** | 2026-03-15 | Renderer → wgpu public API, Unicode text input, FencePool migration |
| **v0.23.0** | 2026-03-11 | Logical/physical pixel split, macOS Retina, PhysicalSize API |
| **v0.22.0** | 2026-02-27 | X11 multi-touch (XInput2), extension query infrastructure |
| v0.21.0 | 2026-02 | Wayland Vulkan surface, server-side decorations |
| **v0.20.0** | 2026-02 | TrackResource, ResourceTracker, deferred destruction queue |
| v0.19.0 | 2026-02 | Cross-platform Rust backend |
| **v0.18.0** | 2026-02 | HAL-direct, GraphicsAPI selection, SurfaceView, slog, event-driven model |
| v0.17.0 | 2026-02 | HalProvider, compute support |
| v0.16.0 | 2026-02 | WindowProvider, PlatformProvider |
| v0.15.x | 2026-02 | Render-on-demand, Event System, modal loop rendering |
| v0.14.x | 2026-01 | gpucontext.TextureDrawer, gg/ggcanvas integration |
| v0.13.x | 2026-01 | Multi-thread architecture, gputypes integration |
| v0.12.x | 2026-01 | gpucontext integration (DeviceProvider, EventSource) |
| v0.1–0.11 | 2025-12 – 2026-01 | Core features, Wayland, X11, Cocoa, Metal, Vulkan |

> **See [CHANGELOG.md](CHANGELOG.md) for detailed release notes**

---

## Platform Support

| Platform | Windowing | GPU Backends | Status |
|----------|-----------|--------------|--------|
| **Windows** | Win32 | Vulkan, DX12, GLES, Software | Production |
| **Linux X11** | X11 | Vulkan, GLES, Software | Community Testing |
| **Linux Wayland** | Wayland (xdg-shell v6, CSD, wlr-layer-shell) | Vulkan, GLES, Software | Community Testing |
| **macOS** | Cocoa (AppKit) | Metal, Software | Community Testing |

All platforms use Pure Go FFI (no CGO required).

---

## Contributing

We welcome contributions! Priority areas:

1. **Platform Testing** — macOS, Linux X11/Wayland
2. **API Feedback** — Try the library and report pain points
3. **Test Cases** — Expand test coverage
4. **Examples** — Real-world usage examples
5. **Documentation** — Improve docs and guides

See [CONTRIBUTING.md](CONTRIBUTING.md) for guidelines.

---

## Non-Goals

- **2D graphics library** — See gogpu/gg
- **Shader language design** — Follow WGSL spec

---

## License

MIT License — see [LICENSE](LICENSE) for details.
