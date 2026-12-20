# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.56.6] - 2026-12-20

### Added

- **`App.MonitorSize`** (#511, by @dvoyni). Returns the size in device pixels of the monitor the window is on, so an app can choose between a window and fullscreen before going fullscreen. `ok` is false before the window exists and on platforms that cannot tell. Windows reports the monitor nearest the window (the area `SetFullscreen` covers); macOS the screen most of the window is on (on a screen with a camera notch fullscreen stops below the menu bar and is shorter than this); X11 the default X screen, which on a multi-head desktop spans every monitor and so is larger than the monitor fullscreen covers; Wayland returns `ok == false`; the browser reports `screen.width`/`height` times `devicePixelRatio`.

### Changed

- **Dependencies: wgpu v0.35.14 → v0.35.15.** wgpu v0.35.15 is a PATCH with no public API change: Metal no longer writes into textures the GPU has written (#527, by @samyfodil) — a Metal texture now records when the GPU may write it (a `CopyBufferToTexture`/`CopyTextureToTexture` destination, a color, resolve or depth/stencil attachment of a render pass, or created with `StorageBinding`), and queue `WriteTexture` and pending writes respect it; DX12 and Vulkan HAL do fewer Go allocations in render recording and submission (#524, by @Uzer007-admin), with a partial texture-state commit fix in DX12. Dependencies are unchanged from v0.35.14 (naga v0.22.11, webgpu v0.6.3, golang.org/x/sys v0.51.0).
- **Examples moved to the gg repository.** `examples/mandelbrot` and `examples/ime-check` — the two demos that drew through gg — now live in gogpu/gg as `gg/examples/mandelbrot` and `gg/examples/ime-check` (gogpu/gg#602), as modules on released gg v0.52.14 and gogpu v0.56.5. gogpu itself never depended on gg; the repository now has no gg reference, and `examples/` holds only root-module examples.

## [0.56.5] - 2026-12-20

### Changed

- **Dependencies: wgpu v0.35.12 → v0.35.14.** wgpu v0.35.13 and v0.35.14 are PATCH releases with no public API
  change. v0.35.13 runs SPIR-V shader modules on Metal, GLES and DX12 (#523, by @samyfodil) — they compiled only
  WGSL modules from naga IR and failed a SPIR-V module at pipeline creation; DX12 lowers a SPIR-V source (magic
  number) and keeps taking other words as pre-compiled bytecode. It also keeps queue order in Metal for writes
  into host-writable textures, with completion tracking fail-closed (#522, by @samyfodil), and carries naga
  v0.22.10 (MSL fixes: entry-point globals, scalar `distance`/`length`, fixed-size array stride padding). v0.35.14
  carries naga v0.22.11 — WGSL `f64` and the `lf` literal suffix now require `enable wgpu_f64;`, matching Rust
  naga (migration: add `enable wgpu_f64;` at the top of any WGSL shader that uses `f64` or `lf`) — and webgpu
  v0.6.3 (indirect).
- **Dependencies: golang.org/x/sys v0.47.0 → v0.51.0.** Selected through the module graph by wgpu v0.35.14;
  x/sys v0.51.0's `go.mod` requires Go 1.26.0, covered by our Go 1.27 floor (floor unchanged).

### Fixed

- **macOS: startup fullscreen is applied when the window is first shown** (#642, by @janearc). AppKit ignores
  `toggleFullScreen:` for a window that is not on screen yet, so `Config.Fullscreen` was silently dropped on
  macOS and `SetFullscreen` called while hidden was lost. The darwin window keeps a pending fullscreen state
  from `WindowConfig.Fullscreen` at creation or from `SetFullscreen` while hidden, and `Show()` applies it once
  the window is on screen; later Hide/Show cycles keep the state the user toggled to. Part (a) of #514; the
  borderless option and `SetFullscreen` from `OnDraw` stay open.
- **macOS: mouse moves keep arriving after a window leaves fullscreen** (#565, fixes #552, by @dvoyni). After a
  window leaves native fullscreen, AppKit can tag mouse moves with the window that was under the cursor during
  the animation, so `[NSEvent window]` is nil and the moves were dropped until the next click. A windowless
  mouse move is now kept when the point is inside the window and the window server reports this window
  frontmost there (its window number matches), with the point converted to window coordinates. Other
  windowless events are dropped as before.

## [0.56.4] - 2026-12-16

### Changed

- **Dependencies: wgpu v0.35.11 → v0.35.12.** wgpu v0.35.12 is a PATCH with no public API change: GLES
  `CopyTextureToBuffer` now writes the copied rows into the GL buffer as well as its CPU shadow, so GLES
  buffer-to-buffer copies, vertex fetches and shader reads of copied textures see the data (#518, by @samyfodil);
  Metal point-list pipelines draw points at one pixel (#521, by @samyfodil). It carries goffi v0.6.10 and,
  indirectly through wgpu, webgpu v0.6.2 (a PATCH with the same goffi bump only).
- **Dependencies: goffi v0.6.9 → v0.6.10.** goffi v0.6.10 is a PATCH with no API change: arm64 small-struct
  alignment and Windows arm64 variadic calls in X registers (#158); by-reference struct copies pooled on Windows
  amd64/arm64, with no per-call allocation when the copy fits the 512-byte inline buffer (#159); System V amd64
  refilled argument blocks keep their inline stack words (#161).

### Fixed

- **macOS: a Command shortcut no longer types its letter while the IME is enabled** (#638, fixes #635, follow-up
  to #617 by @janearc). The non-composition `insertText:` path queued an `EventChar` for the chord's text whatever
  the modifiers; `dispatchMacInsertedText` now returns when Command is held, as `dispatchCharacters` does with the
  IME off. Committed composition text is not filtered.
- **Windows tests: the layout tests no longer leave loaded keyboard layouts behind** (#639). `loadTestLayout`
  loaded the U.S., Spanish and German layouts with `LoadKeyboardLayoutW` and never unloaded them, so every test
  run left Spanish and German in the session's loaded-layout list, visible in the language switcher, until logoff.
  `TestMain` now snapshots the loaded layouts before the first test load and unloads only the unique HKLs the tests
  added; loads pass `KLF_NOTTELLSHELL`. Test-only change, no library code.

## [0.56.3] - 2026-12-15

### Added

- **Layout text on key events (#600)** (#632, reported by @Inmovilizame). `gpucontext.KeyEvent.LayoutText` now
  carries the layout character on every key press, delivered through `App.PollInputEvent()` and the
  `EventSource.OnKeyPress`/`OnKeyRelease` callbacks, which pass the canonical `KeyEvent`. The text follows the
  active keyboard layout with Shift and Caps Lock applied and Option/Meta, Alt, Ctrl and Command ignored; control
  text the layout assigns (Enter `"\r"`, Tab `"\t"`, Escape `"\x1b"`) is kept; it is empty on release and for keys
  with no layout-text representation. macOS reads it through `UCKeyTranslate` (HIToolbox): Option, Command and
  Control ignored, function-key Private Use Area sentinels dropped, dead keys read from a fresh state, non-text
  keys skipped. Windows uses `ToUnicodeEx` with an explicit key state (Caps and Num Lock toggle bits; Ctrl and Alt
  ignored except AltGr level 3 on layouts that have one; a dead key is read before `TranslateMessage` arms it).
  X11 and Wayland use the xkbcommon state lookup with a keysym fallback; the Wayland client-side key repeat
  replays the stored text.

### Changed

- **Dependencies: wgpu v0.35.10 → v0.35.11.** wgpu v0.35.11 is a PATCH release with no public API change: Metal
  releases the present command buffer after commit, fixing the one-`MTLCommandBuffer`-per-presented-frame leak
  (#519, fixes #460, reported by @Inmovilizame); the software backend runs the fragment shader of vertex-buffer
  draws when the vertex shader writes no `@location` output and fills missing vertex components from
  `(0, 0, 0, 1)` (#517, by @samyfodil). wgpu's `go.mod` is unchanged.

## [0.56.2] - 2026-12-15

### Added

- **`HostLoop`: the caller-owned main loop (preview)** (#517, by @dvoyni). `NewHostLoop(app)` lets a host that
  owns its main loop — a game engine, an editor — drive an `App` one step at a time: `Start`, `PumpEvents`,
  `Running`, `ConsumeRedrawRequest`, `BeginFrame`, `EndFrame` and `Stop`, all on the OS main thread that `Start`
  ran on, with no render thread; `Run` is rebuilt on the same steps. `PumpEvents` drains platform events and
  dispatches the callbacks without drawing, waits only while the user drags a move or resize, allocates nothing
  when no event is pending, and delivers `OnSurfaceLost` and `OnDeviceLost` as `Run` does. `BeginFrame` returns
  `ok=false` without acquiring for a hidden, zero-size or frame-gated window, or when the acquire fails;
  `ConsumeRedrawRequest` lets a host draw on demand; `Stop` does nothing unless `Start` succeeded. Once `Run` or
  a `HostLoop` has started the app, `Run` and `Start` return `ErrHostLoopStarted` — from that loop's own
  callbacks too and after it stops; a start that fails leaves the app free to start again.

  **Preview:** this is the first step of the HostLoop work (ADR-073) and is announced as a MINOR only when
  complete. Still missing: the rest of the base stack — starting the loop without a window and per-window
  lifecycle (`NewWindow`, `Destroy`, `ReplaceDevice`), `BeginFrame`/`EndFrame` error results and
  `HostLoop.Err()`, per-window resize handling and failed-configure reporting, `RequiredLimits`/
  `ForceFallbackAdapter`, and the surface-qualified startup (first `NewWindow` → adapter → `RequestDevice`) —
  and the per-window provider/`WindowIdentity` API.

- **`Config.RequiredFeatures` and `Config.WithRequiredFeatures(features gputypes.Features)`** (#510, by @dvoyni).
  The optional device features the app asks for, passed to `Adapter.RequestDevice`; before, the device was
  created with no optional features, so a consumer reaching for one through `DeviceProvider` could not use it.
  The zero value asks for none, so existing apps are unchanged. A failed request names the features asked for,
  those the adapter lacks and those it supports.

### Changed

- **Input edges clear at the start of each frame** (#517, by @dvoyni). `JustPressed`, `JustReleased` and
  `Mouse.Delta` are now cleared at the start of each frame instead of after `onUpdate`: once per `Run` frame
  and at each `HostLoop.PumpEvents`, so `OnDraw` sees the same edges `onUpdate` saw. `onUpdate` is unchanged.

- **gpucontext v0.32.3: `EventSource.OnKeyPress` and `OnKeyRelease` take `gpucontext.KeyEvent`.** The
  event-source adapter now maps the callbacks to the canonical `KeyEvent` (`Key`, `Mods`, and `Pressed` set to
  true/false); `LayoutText` is empty for now, which the contract allows where the platform does not report it.
  `Window.SetOnKeyPress` and `SetOnKeyRelease` keep their `(gpucontext.Key, gpucontext.Modifiers)` signatures.
  The examples use the new callbacks. This is a compatibility PATCH: gogpu v0.56.1 with gpucontext v0.32.3
  (for example through g3d v0.1.13) failed to compile in the adapter, and this release restores that pairing.
  Populating `LayoutText` follows in a separate release.

  Migration:

  ```go
  // before
  events.OnKeyPress(func(key gpucontext.Key, mods gpucontext.Modifiers) { /* ... */ })
  // after (gpucontext v0.32.3+)
  events.OnKeyPress(func(ev gpucontext.KeyEvent) { /* ev.Key, ev.Mods */ })
  ```

- **Dependencies: wgpu v0.35.9 → v0.35.10.** wgpu v0.35.10 is a PATCH release with no public API change: Metal
  uploads the `_buffer_sizes` table only for an entry point that uses a runtime-sized array (#484, by
  @cssbruno), and the release moves its gpucontext requirement to v0.32.3.

### Performance

- **Windows event pump allocates less** (#517, by @dvoyni). The `PeekMessage` pump and the window procedure's
  key, mouse and size paths call Win32 through `syscall.SyscallN` instead of `LazyProc.Call`, which
  heap-allocated its arguments on every call; a typed ASCII character reaches the text-input callbacks without
  allocating its string.

### Fixed

- **A window that fails to open no longer leaks the platform** (#517, by @dvoyni). When the platform started and
  its first window could not be created, `Run` returned the error without destroying the platform manager; it is
  now destroyed, for `Run` and `HostLoop.Start`.

- **X11 `Maximize` and `IsMaximized` through `_NET_WM_STATE`** (#498). `Window.Maximize` sends the EWMH
  `_NET_WM_STATE` add/remove client message with `_NET_WM_STATE_MAXIMIZED_VERT`/`_NET_WM_STATE_MAXIMIZED_HORZ`,
  toggling on the current state; `IsMaximized` reports true when both atoms are set. The call reads the
  property back from the X server; the window manager's own response is not asserted.

## [0.56.1] - 2026-12-15

### Added

- **OS file-drag enter, move and leave events** (#506, by @sogonov). `App.OnDragEnter`, `App.OnDragMove` and
  `App.OnDragLeave` deliver the drag in progress that the platform layers already reported (macOS `draggingEntered:` /
  `draggingUpdated:` / `draggingExited:`, X11 XdndEnter / XdndPosition / XdndLeave, Wayland `wl_data_device`
  enter / motion / leave); before, only the drop reached the application, so it could not show where the drop
  would land.
- **Wayland layer surfaces (`zwlr_layer_shell_v1`)** (#507, by @darkliquid). `Config.WithLayerShell` asks for a
  layer surface instead of an ordinary window — panels, overlays, wallpapers, launchers: namespace, layer,
  anchor and zone sizes, runtime keyboard interactivity and input region, with the `layer_shell` example.
  Surface proxies are cleaned up on shutdown.
- **`Config.StartHidden`** (#573, by @janearc). The primary window starts hidden on every platform: macOS takes
  the Accessory activation policy and does not activate, Windows and X11 create it unmapped, Wayland shows it on
  its first presented buffer, browsers are unchanged. The window is shown later as usual.
- **Raw (unaccelerated) mouse motion in locked cursor mode** (#618, by @cssbruno). `App.SetRawMouseMotion(true)`
  makes `PointerMove` `DeltaX`/`DeltaY` in locked mode the device's own motion, before the OS pointer-acceleration
  curve; `RawMouseMotion()` reports the request and `RawMouseMotionSupported()` whether the window can deliver
  it. Off by default. Linux: X11 through XInput2 `XI_RawMotion` (device units, not divided by the HiDPI scale)
  and Wayland through `zwp_relative_pointer_v1` `dx_unaccel`. Windows and macOS are not supported in this
  release. On X11 absolute-axis devices such as pens and tablets are not distinguished: their raw valuators may
  be absolute positions rather than relative deltas, so use a relative mouse for mouse look.

### Changed

- **Go 1.27 floor.** Requires Go 1.27 or newer (was Go 1.25). Go 1.25 is out of support since 1.27 shipped, 1.26
  leaves the support window when 1.28 ships (~Feb 2027), and one supported version keeps the CI matrix honest.
  `go.mod` moves to `go 1.27.0` (the `tools` module and the nested `examples/ime-check` and `examples/mandelbrot`
  follow in the same change). CI runs the newest Go (`stable`) per OS alongside the exact `go.mod` minimum
  (`test-minimum`) with `GOTOOLCHAIN: local`, and the README requirements line follows. PATCH-level: the public
  interface is unchanged.
- **Dependencies: wgpu v0.35.6 → v0.35.9, naga v0.22.7 → v0.22.9.** Three wgpu PATCH releases: v0.35.7 (Vulkan
  `CopyTextureToTexture` copies array layers other than 0, DX12 reports `ErrDeviceLost` at submit and present,
  the software backend releases destroyed objects, finished encoders release their usage trackers), v0.35.8
  (the Go 1.27 floor, the Metal, Vulkan, GLES and logging fixes, the allocation cuts) and v0.35.9 (DX12: a
  `Queue.WriteTexture` in a pending-writes batch could be silently dropped when its staging offset was not a
  multiple of 512; texture writes now stage at the backend's copy-offset alignment — #510, by @samyfodil). naga
  v0.22.8's validator refuses entry point arguments/results and struct members without bindings (Rust parity)
  and enforces the `@blend_src` struct rules; gogpu's own shaders (quad, blit, overlay, triangle) compile and
  the full suite, golden image tests included, passes on the stricter validator. v0.35.8 also brings the
  Go 1.27-floor dependencies: gpucontext v0.32.1 → v0.32.2, gputypes v0.9.2 → v0.9.3, go-webgpu/goffi v0.6.8 →
  v0.6.9, webgpu v0.5.5 → v0.6.1 (indirect; the `-tags rust` binding). gogpu's public API is unchanged; goffi
  v0.6.9 also brings the opt-in `goffi_cgo_dl` Linux cgo bridge, NetBSD amd64/arm64, descriptor validation,
  Windows `GetLastError` as errno (42 argument slots), the fakecgo spill slots, the System V scalar fast path,
  a variadic AL fix, the arm64 layout no-allocation path and `ErrNoCgoRuntime`.
- **Public API golden enforced on every PR** (#624). The signature-level golden is regenerated to the current
  public surface (340 identifiers; the layer-shell API from #507 and the drag events from #506 included); a new
  `API Golden` job regenerates the four contexts on every PR and fails on any diff, so an intended API change
  must carry its regenerated files and an unintended one cannot slip in.
- **`go vet` clean on every build target, gated by a `Vet - all build targets` CI job** (#625). The 44 Windows
  and 6 darwin `unsafe.Pointer` findings are gone: COM callbacks, interface pointers and out-parameters are
  `unsafe.Pointer`, one documented bridge covers the Win32 addresses (`GlobalLock`/`GlobalAlloc`, window-proc
  messages), and darwin's `ID.SendPointer` writes the `UTF8String` result straight into an `unsafe.Pointer`.
  The new job runs `go vet` for linux, windows, darwin and js/wasm and sits in the Required checks gate.

### Performance

- **Frame-loop allocation and lock cuts** (#611, by @cssbruno). Textured-quad uniform chunks and bind groups are
  reused through a per-`RenderTarget` free list instead of created and released every frame; the per-draw
  escapes in `endTexturedQuadPass` and in the bind-group offsets are removed; `Mat4.Mul` is unrolled; the
  keyboard and mouse input state is lock-free (atomic bitsets and packed atomics, same public API and per-frame
  semantics, including scroll not lost across a frame boundary).

### Fixed

- **macOS: Command shortcuts no longer type their letter** (#617, by @janearc). With IME off, `keyDown` queued an
  `EventChar` for printable characters whatever the modifiers, so Cmd+O also typed "o" into the focused field.
  `dispatchCharacters` now returns when Command is held; Option still types (international layouts make
  characters with it) and the key event is unchanged.
- **Wayland: `App.RequestSize` sets the window geometry** (#609, by @cssbruno; fixes #608). The new size was
  stored and drawn at, but the window geometry stayed at the last configure's size, so the compositor kept the
  old size and sent it back with its next configure (a focus change or minimize on KWin). `RequestSize` now
  sends `xdg_surface.set_window_geometry` (and resizes the CSD decorations), double-buffered with the next
  commit.
- **Wayland: the main loop waits for the frame gate instead of spinning in continuous mode** (#613, by
  @cssbruno; fixes #612). With `ContinuousRender` on Wayland, `runFrame` skipped `OnDraw` while the frame
  callback was pending but did not block either, so it spun through `PollEvents`, `OnUpdate` and the idle work.
  It now blocks in `waitForFrameGate`, processing the events that arrive until the gate opens.
- **`RenderToImage` called from `OnDraw` draws off-screen and returns the image** (#615, by @cssbruno; fixes
  #614). It swapped only `Renderer.primary` to its synthetic target while draw calls resolve their target
  through `activeSurface` (`currentSurface`, the window inside `OnDraw`), so the image came back all zero.
  `currentSurface` now points at the synthetic target for the duration and is restored afterwards.
- **X11: `Minimize` iconifies the window, and a minimized window reports 0x0** (#619, by @cssbruno). `Minimize`
  sends what Xlib's `XIconifyWindow` sends (ICCCM 4.1.4): a `WM_CHANGE_STATE` `ClientMessage` with
  `IconicState` to the root window. A window minimized by the WM or by the app reports 0x0 from `Size` and
  `PhysicalSize` (via `_NET_WM_STATE_HIDDEN` and `WM_STATE`), so the frame loop stops drawing it, as on Windows
  and Wayland.
- **Vulkan: minimizing a window no longer loses its surface** (#596, by @dvoyni). The surface could see the zero
  extent before the pump read the minimize. The failed reconfigure logged `reconfigure after outdated failed`,
  marked the surface lost and fired `OnSurfaceLost`, and three minimizes in a row ended `Run` with
  `ErrDeviceLost`. The surface now waits unconfigured and is configured again on the first frame after the
  restore.
- **Windows: a minimized window reports 0x0** (#601, by @dvoyni). `Size`, `PhysicalSize` and `OnResize` now
  report 0x0 while a window is minimized, and its size again once restored. Before, a minimized window kept its
  last size, so a frame loop could not tell it was minimized and kept acquiring frames.
- **`App.StartAnimation` is safe before `Run`; the README example is corrected** (#621, reported by @cssbruno;
  fixed in #627). `StartAnimation` dereferenced a nil controller before `Run`, because the controller was
  created in `startRunLoop`; it is now a zero-value-usable value on `App`, so `StartAnimation`/`Stop` work right
  after `NewApp` and a token started before `Run` stays active from the first frame. The README "Event-Driven
  Rendering" example now shows the `OnUpdate` + `RequestRedraw` pairing animation mode requires and states the
  real contract: while a token is alive the loop ticks `OnUpdate` at VSync rate and draws on `RequestRedraw`.
- **X11: cursor lock at a fractional scale no longer feeds itself** (#623, reported by @cssbruno; fixed in
  #628). In locked mode the pointer position was converted to logical DIP before subtracting the physical-pixel
  center; at 150% the warp-back event arrived shifted by the scale and produced a non-zero delta, so a
  stationary mouse kept turning the view. The delta is now computed in physical pixels and only the resulting
  displacement is converted to logical units.

## [0.56.0] - 2026-11-26

### Added

- **Linux: dead keys and the Compose key produce their composed characters** (#562, by @dvoyni). X11 and Wayland text
  input now run each key through libxkbcommon's compose table, loaded for the active locale: a dead key or the Compose
  key on its own types nothing, and the key that completes the sequence types the composed character.
- **`App.OnSurfaceLost` and `App.OnDeviceLost`.** The renderer now reports GPU losses the app could not see before: a
  lost surface (transient — gogpu recreates it; drawing calls match `ErrSurfaceLost` meanwhile) and a lost device
  (terminal — `Run` returns the error after the callback). Both callbacks run on the event-loop goroutine; the
  delivered errors carry the backend cause as well as the gogpu sentinel. Device-loss coverage is per backend: the
  DX12 health check and any backend whose submit reports a lost device; the browser build has no health signal, and
  the `-tags rust` build reports only "destroyed" until the webgpu binding gains lost-device reporting (v0.6.0).
  Three consecutive failed surface recreates escalate to device loss.

### Changed

- **Dependencies: gpucontext v0.32.0 → v0.32.1.** gpucontext's public API is unchanged (its signature golden is
  zero-diff); the release brings gputypes v0.9.2 as its requirement. Its Go floor stays 1.25 — this release keeps every
  consumer at Go 1.25.
- **Dependencies: wgpu v0.35.5 → v0.35.6.** The release adds the software backend's 4-sample multisampled color,
  a distinct `ErrSurfaceZeroArea` for a zero-sized surface configure, and a Metal depth-bias fix. Its Go floor and
  x/sys stay at 1.25 and v0.47.0.
- **Error identity is wired end to end** (v1.0 shape freeze, P2-API-009): `App.NewWindow` and `App.StartDrag` before
  `Run` match `ErrNotInitialized`; a failed adapter or device creation matches `ErrNoGPU` with the backend cause;
  surface-loss drawing errors and the `OnSurfaceLost` error match `ErrSurfaceLost`; the `OnDeviceLost` error and
  `Run`'s return match `ErrDeviceLost`. The root sentinels now live in one place (`errors.go`).

### Removed (breaking)

- **Three sentinels that nothing could return:** `ErrPlatformNotSupported` (an unsupported GOOS fails to build —
  there is no runtime path), `ErrWindowClosed` (every `Window` operation is void; there is no error to carry it), and
  `ErrNotImplemented` (no public path returns it). Pre-1.0, so the removal is allowed; each was a promise to callers
  that the API did not keep.

### Fixed

- **macOS: `Zoom` and `RequestSize` no longer hold the window mutex across AppKit sends** (#559, by @dvoyni). `zoom:`
  delivers `windowWillStartLiveResize:` synchronously, and the delegate callback takes the same mutex the sender held,
  so the window deadlocked. Both methods now read the state under the lock and send the selector after releasing it,
  as `ToggleFullScreen` does.
- **Wayland: one mouse-wheel notch scrolls one line** (#563, by @dvoyni). The wheel read the continuous `axis_value`,
  whose units the compositor chooses, so one notch scrolled an amount that varied by compositor. It now takes the
  notches from `axis_discrete` (v5-v7) or `axis_value120` (v8+, fractional for high-resolution wheels), one notch to a
  line, and falls back to the continuous value when the compositor sends neither. The pointer is bound at its own
  interface version, up to v8, instead of clamping the seat to v7.
- **Wayland: a second window answers an error instead of opening without input** (#564, by @dvoyni). Wayland binds one
  seat to the first connection, so a window on a connection of its own received no keyboard or pointer input while
  looking alive. `NewWindow` now returns an error while the one window is open, and the unused second-connection
  machinery (`secondaryWaylandConn`, `createSecondaryConn`, `setupSecondaryCSD`) is removed.
- **Windows: the window class is registered once per process and never unregistered** (follow-up of #561). #561 made
  `Destroy` unregister `GoGPUWindow`, so whether a later `Init` could register it again depended on no window of the
  class being left anywhere in the process — an `UnregisterClassW` while one exists is refused by Win32 without a
  word, and the next `Init` then failed with `RegisterClassExW failed` (seen as a flaky Windows CI leg). Registration
  is now idempotent, as winit does it: the result is ignored, the class lives as long as the process, and a real
  failure surfaces at `CreateWindowExW`, whose error now carries the Win32 code.

## [0.55.1] - 2026-11-23

### Fixed

- **Windows: a platform can be initialized again after another one is destroyed** (#561, by @dvoyni). The window
  class is unregistered in `Destroy` so the next `Init` can register it, and the window-procedure callback and the
  UTF-16 class name are made once per process instead of per `Init`.
- **macOS: the frame pool owns its OS thread.** An `NSAutoreleasePool` belongs to the thread that creates it, and
  `RunInFramePool` drained it from a goroutine that could be rescheduled onto another thread in between — a rare
  SIGSEGV inside the drain (seen on macOS CI) and a latent crash for any caller not already pinned. The wrapper now
  pins the thread for the pool's lifetime; the render thread and the main goroutine keep their own pins. This also
  covers the public `StartDrag`, which reaches the wrapper on the caller's goroutine.
- **Keyboard and mouse state after a window loses focus** (#571). The release of a key or button held while the
  focus goes away is delivered to the new focus owner, so the state kept it pressed: a stuck Alt or Ctrl broke
  shortcuts after Alt+Tab or a screenshot tool. Losing the focus now clears the pressed keys, modifiers and buttons
  together with their frame history — the lost release cannot surface as a spurious `JustReleased` — while the
  pointer position and scroll stay. Wayland's already-held keys on focus gain follow separately.

## [0.55.0] - 2026-11-23

### Added

- **Windows: input method (IME) support (IMM32)**, based on #462 by @besmpl. `App` implements `gpucontext.IMEController`:
  composition start, update and end reach `EventSource.OnIMEComposition*` with the preedit and UTF-8 byte-offset cursor
  and selection ranges, cancel and disable arrive through the optional `gpucontext.IMEEventSource`, and
  `SetIMECursorArea` places the candidate window at the caret. A window keeps the system IME — its own composition
  window, committed text as ordinary text input — until the app first calls `SetIMEEnabled`, so an app that never uses
  the controller still accepts CJK input; from that call on the app owns composition, the native composition window is
  hidden (the application renders the preedit) and a committed result is delivered exactly once, covering Hangul IMEs
  that send `WM_IME_COMPOSITION` after `WM_IME_ENDCOMPOSITION` and legacy providers that echo the result as `WM_CHAR`.
  Focus loss cancels an active composition and leaves the enabled state alone. A password, hidden or sensitive content
  type keeps IME disabled, and the surrounding text is dropped as soon as input is disabled. Controller methods are safe
  from any goroutine, while the window opens and closes too: the native IMM32 state is applied on the window thread. `IMECapabilities` reports the cursor area only — IMM32 has no surrounding-text or content-hint API; those come
  with the later TSF backend. X11 and Wayland backends follow in their own changes.

- **macOS: input method (IME) support (NSTextInputClient)** (#560, by @lkmavi; issue #331). A custom, invisible `NSTextView` receives AppKit's
  marked-text and commit callbacks while GoGPU renders the preedit. Cocoa UTF-16 ranges are converted to UTF-8 byte
  ranges for `EventSource.OnIMEComposition*`; committed text is dispatched once, cursor geometry follows
  `SetIMECursorArea`. Password, hidden, and sensitive content disables IME. Surrounding-text and delete-surrounding
  capabilities are not advertised. Calls from workers update Go state and wake
  the main-thread event loop for native state changes.

### Performance

- **Textured quads share the frame encoder** (#461, @besmpl). `DrawTexture*` records into the frame's single command
  encoder and batches consecutive quads in one render pass, with per-frame uniform chunks addressed by dynamic offsets.
  One encoder and one submit per frame instead of one per quad. Clear and external passes keep their order.

### Changed

- **Dependencies:** wgpu v0.35.0 → v0.35.5, gputypes v0.9.1 → v0.9.2, naga v0.22.4 → v0.22.7. wgpu v0.35.3 adds
  device-lost and uncaptured-error callbacks and makes error scopes current on every backend; v0.35.4 adds
  `Instance.EnumerateAdapters`; v0.35.5 adds `(*Adapter).Identity()` (device UUID, PCI bus ID, LUID, Metal registry ID,
  where the backend can supply them); v0.35.2 and v0.35.3 cut software-backend allocation and per-draw bytes several
  times over. gputypes v0.9.2 carries the ray-query types and `Limits` helpers. Public API unchanged (the golden
  regenerates with zero diff in all four build contexts).
- **Dependencies:** wgpu v0.34.15 → v0.35.0, gputypes v0.8.2 → v0.9.1. wgpu v0.35.0 moves its implementation into
  internal packages and leaves a thin public `hal` (ADR-070); the Pure Go backends register by default, so gogpu no
  longer imports them and a `wgpu_nosoftware` build simply has no software backend. `GraphicsAPISoftware` now names
  `gputypes.BackendsSoftware` in the instance mask: after ADR-083 a zero mask means the default hardware set, so the
  old zero would have selected Auto instead of the software renderer. `Context.CheckDeviceHealth` uses the public
  `(*wgpu.Device).CheckHealth()`; the `hal.HalDevice` route is gone.
- **Dependencies:** wgpu v0.34.14 → v0.34.15, naga v0.21.10 → v0.21.12. Vulkan tracks the present barrier per
  image and presents on every acquired surface; a surface is configured only on a queue family that can present to
  it; `ErrDeviceLost` comes back from submit and wait-idle, and a lost device's swapchain is destroyed so its window
  can take another device's — the Vulkan half of #548. DX12 `ClearBuffer` clears, and a second surface's
  capabilities come from the adapter.
- **Dependencies:** gpucontext v0.31.3 → v0.32.0. The release replaces the IME interfaces with the single
  `IMEController`/`IMEState` contract from ADR-045; gogpu needs no code change for it, the platform IME backends
  follow in their own change.
- **API cleanup** (#458, @besmpl). `FileDialogOptions` and `FileTypeFilter` are now gogpu-owned types instead of
  aliases into the platform package: the dialog path converts them at the platform boundary and copies the caller's
  slices, so a platform dialog cannot mutate them. Dead event-source dispatch helpers are gone,
  `mapTextureFormat` becomes `allowedSurfaceFormat`, and `doc.go`, the README and ARCHITECTURE.md now describe the
  current platform support and DIP dimensions.
- **Dependencies:** wgpu v0.34.9 → v0.34.14, naga v0.21.4 → v0.21.10. wgpu now accepts command buffers whose
  resources were released after recording, the same way Rust wgpu handles a dropped handle; Vulkan descriptor pools
  always include the dynamic buffer types; and with demote-to-helper support, a discard demotes the invocation
  instead of emitting `OpKill`. naga adds `spirv.CapabilitySet` and fixes MSL code generation — multiple returns,
  packed `vec3` bitcasts, atomic workgroup loads, threadgroup vector stores and the writer error paths. wgpu
  v0.34.14 registers the platform hardware backends by default behind build tags (`wgpu_novulkan`, `wgpu_nodx12`,
  `wgpu_nogles`, `wgpu_nometal` opt out), adds the `wgputest` package and `Device.CheckHealth`, and stops
  registering `hal/noop` in `init`; the Pure Go software backend stays an explicit import until v0.35.0, which
  gogpu keeps.

### Removed

- **Breaking: the legacy backend and provider API is gone** (#458, deprecated in the same cycle). `App.DeviceProvider()`,
  the `gogpu.DeviceProvider` interface, `Config.Backend`, `Config.WithBackend` and the
  `BackendAuto`/`BackendRust`/`BackendNative`/`BackendGo` constants are removed, and `gpu/types.BackendType` with its
  `BackendAuto`/`BackendNative`/`BackendRust`/`BackendGo` constants goes with them.
  Migration:
  - `app.DeviceProvider().Device()` → `wgpu.DeviceFromHandle(app.GPUContextProvider().Device())`;
  - `app.DeviceProvider().Queue()` → the queue of that `*wgpu.Device`;
  - `app.DeviceProvider().SurfaceFormat()` → `app.GPUContextProvider().SurfaceFormat()`;
  - `WithBackend`/`Backend*` → nothing: the implementation is chosen by wgpu build tags (ADR-038);
  - `GraphicsAPI` or `GOGPU_GRAPHICS_API` selects the graphics API; `gputypes.Backends` describes the backend masks.

### Fixed

- **Windows: startup on systems older than Windows 10 1607** (#472, @unxed). `user32!GetDpiForWindow` does not
  exist there, and the lazy call panicked at the first window. The export is now probed once, and the screen DPI
  (`GetDeviceCaps(LOGPIXELSX)`) is the fallback for every call site.
- **Wayland: input stalls until the compositor sends unrelated traffic** (gogpu/ui#240). `WaitEvents` polled the
  display socket without holding libwayland's read intent, so the render thread's Mesa Vulkan WSI could read input
  events into our queue and leave the socket empty: the loop then slept through keyboard and mouse input until a
  refocus or a workspace switch arrived. The wait now follows libwayland's multi-threaded protocol — `prepare_read` →
  `flush` → `poll` → `read_events`/`cancel_read` — and returns at once when the queue already holds events (SDL3
  `Wayland_WaitEventTimeout`, winit's wayland pump thread). No display lock is held across the poll.
- **`EventSource.OnResize` never fired** (found in the #458 review). The callback was stored and nothing dispatched a
  window resize to the event source, so `EventSource` subscribers never heard about one; a resize now reaches them
  with the logical size, the same values `App.OnResize` receives.

## [0.54.1] - 2026-11-08

### Fixed

- **Browser/WASM rendering** (#467, #469, @z46-dev) — browser app loop now uses `requestAnimationFrame`, coalesces redraws, pauses when hidden, resets frame timing on resume, removes JS callbacks on shutdown.
- **Go memory passed to C as `uintptr`** — 39 places on macOS, Linux (Wayland, X11, xkbcommon) and in Windows printing handed a Go address to native code as a plain `uintptr` through a Go wrapper (objc `msgSend`, the Wayland marshal helpers, a goffi argument slot, a func value). Such an address is invisible to the GC and to the stack copier: if the goroutine stack grew on the way to the call, the native side read or wrote the old stack. The objects are now pinned with `runtime.Pinner` or passed as `unsafe.Pointer`. `xkb_rule_names` is built from `unsafe.Pointer` fields, and the `_ = buf` lines that were meant to keep the strings alive (and did not) are gone. `TestFFIPointersArePinned` guards the pattern (39 failures on the old code).
- **`PresentTexture` on the software backend no longer runs a shader** (P1-PRESENT-002). A texture that fills the surface at its size as the frame's only content is read back and presented as pixels at `EndFrame`, the route `ggcanvas` already uses for CPU pixmaps. Any later draw or clear in the same frame draws it through the pipeline first, so the frame is unchanged. Since wgpu v0.34.7 the software backend runs these shaders instead of treating such draws as a plain copy; without this change a 1280×720 present would take seconds per frame. Textured draws that are positioned, scaled or translucent (`DrawTexture`, `DrawTextureEx`) stay on the pipeline: correct, but slow on the software backend until it compiles shaders (wgpu P1-SW-023). On a CPU adapter, gogpu textures now also carry `CopySrc` usage.

- **Windows: `WithFullscreen()` opened a normal decorated window** (#493, #508, @kivutar). The initial fullscreen state is now applied while the window is still hidden, so the first surface is created at monitor size and toggling back restores the configured size and decorations.
- **Wayland: about 20 "still attached" warnings at exit with client-side decorations** (#518, @dvoyni). `Close` now destroys the decoration surfaces, subsurfaces, SHM pools and buffers, the CSD pointer and seats, `wl_shm` and `wl_subcompositor`, and the resize and hide paths free the client proxies they used to leak.
- **macOS: `SetFullscreen` on a running window froze the main thread** (#522, @dvoyni). `ToggleFullScreen` held the window mutex while AppKit delivered the live-resize callbacks synchronously, and those take the same mutex.
- **macOS: the cursor stayed hidden after `SetCursor(CursorNone)`** (#523, @dvoyni). Any other shape now unhides it, and repeated `CursorNone` calls no longer stack hides.
- **Panics inside `Call`/`CallVoid` lost the original stack** (#481, #494, @lkmavi). The worker's stack is captured at `recover` and printed before the re-panic on the caller.

### Changed

- **Windows: keys are reported by physical position (scancode), not by virtual key** (#520, @dvoyni). This matches macOS, X11, Wayland and the browser, and GLFW and winit. On non-US layouts a key now reports the US QWERTY key in its position: on AZERTY the key labelled A reports `KeyQ`. Use `OnTextInput` for the character a key types. Numpad keys report `KeyNumpad0`–`KeyNumpad9` and `KeyNumpadDecimal` with Num Lock off too.
- **Dependencies:** wgpu v0.34.2 → v0.34.9, naga v0.19.0 → v0.21.4, goffi v0.6.3 → v0.6.8, gputypes v0.8.0 → v0.8.2. golang.org/x/sys stays at v0.47.0, the last release that supports Go 1.25. naga v0.21.4 contains the fix for GHSA-887q-cf99-367r (stack overflow in the WGSL parser on untrusted shaders), so `govulncheck` no longer flags gogpu builds.
- **Golden tests:** the `texture` and `hidpi-lowres` goldens were regenerated. Up to wgpu v0.34.6 they recorded the software backend's old full-surface-copy shortcut instead of positioned, scaled, translucent and bilinear-filtered quads. A new hermetic test checks both against a CPU reference of WebGPU semantics, within one 8-bit step.
- **CONTRIBUTING.md** — merge strategy (squash vs regular merge), project structure, AI-assisted contributions (Smart Coding) policy, ecosystem versions, platform support

### Known issues

- A module that requires the latest gogpu **and** the latest gg (v0.52.5) does not build yet, because gg v0.52.5 predates an API change in gogpu (gogpu/ui#239). gg v0.52.6 fixes it.

## [0.54.0] - 2026-08-31

### Added

- **Strided `Texture.UpdateRegion`** (#484) — `image.Rectangle` + `gpucontext.ImageDataLayout` (WebGPU / Go stdlib idiom). Zero-value layout = offset 0, tightly packed rows, region height. Enables zero-copy dirty-band uploads from a full-frame RGBA buffer without `extractRegion` memcpy. wgpu handles 256-byte row-pitch alignment via `alignTextureDataInto`.
- **GPUStats — two-level observability** (#484) — Rust wgpu + Flutter pattern:
  - `Renderer.GetCounters()` — cumulative texture count, allocated bytes, upload totals (device owner)
  - `Context.FrameStats()` — per-frame `UploadBytes`, `UploadRegions`, `PresentSkipped`, `FrameDuration` (frame owner)
  - Feature-gated: `GOGPU_STATS=1` or `EnableStats()` / `DisableStats()`. Zero-cost when off (single atomic load).

### Changed

- **Struct params migration** (ADR-072) — `SetViewport`, `SetScissorRect`, `Draw` use `gputypes.Viewport`, `gputypes.ScissorRect`, `gputypes.DrawArgs` structs instead of positional parameters
- **deps:** wgpu v0.33.0 → v0.34.2 (struct params, type alias removal, pipeline disk cache), gpucontext v0.30.0 → v0.31.3, gputypes v0.7.0 → v0.8.0

### Fixed

- **lint:** darwin goconst (`services` string, `Tink` sound name) and gocognit (print dialog)

## [0.53.2] - 2026-08-30

### Added

- **`DownlevelCapabilities()` on `GPUContextProvider`** (ADR-071) — exposes 27 backend capability flags for graceful degradation. Consumers check `DownlevelFlagsComputeShaders` without importing wgpu. Skia Graphite pattern: one check, one gate, one fallback.

### Fixed

- **lint:** errorlint + nilnil in `print_windows.go`

### Changed

- **deps:** wgpu v0.32.1 → v0.33.0 (DownlevelCapabilities across all 7 backends, RequireDownlevelFlags validation)
- **deps:** gpucontext v0.29.0 → v0.30.0 (DownlevelCapabilities interface method)
- **deps:** gputypes v0.6.0 → v0.7.0 (DownlevelFlags 27 constants, DownlevelCapabilities struct, ShaderModel)

## [0.53.1] - 2026-08-28

### Fixed

- **macOS: Window menu lost after `SetMenu`** (#463, #464) — `applyMenu` preserved only the App Menu item, so Minimize/Zoom/Close (Cmd+W)/Full Screen disappeared from the menu bar. The system Window menu is now detached, retained, and re-inserted after user items (GLFW/Qt6/Electron pattern).
- **macOS: `SetMenu` separators lost between Role items** (#456) — top-level separators were routed to the menu bar (invisible). They now go to the App Menu submenu, matching GLFW `cocoa_init.m`.
- **macOS: About ⓘ icon missing on Role+Action** (#456) — custom `Action` no longer swaps the item to `handleMenuItem:`. Role+Action keeps the system selector (`orderFrontStandardAboutPanel:` etc.) and overrides via `setTarget:` on the app delegate (Electron/Qt pattern), so AppKit still draws role chrome.
- **macOS: `SetMenu` appended to App Menu instead of replacing** (#456) — `applyMenu` now clears the App Menu submenu before applying caller items (`Menu.setApplicationMenu()` replace semantics).
- **macOS: only one separator visible in App Menu** (#456) — `+[NSMenuItem separatorItem]` is a shared singleton; adding it repeatedly moved the same instance. Each separator is now `copy`'d before insert (AppKit requirement).
- **macOS: `RoleServices` was a no-op** (#456) — now creates the Services submenu and registers it with `setServicesMenu:` (GLFW pattern). Default `createAppMenu` also attaches the Services item that was previously missing.
- **macOS: stale `SetMenu` callbacks after replace** (#457) — `menuActionMap` entries are cleared (including nested submenus) before `removeAllItems`, so reused NSMenuItem pointers cannot fire old Go callbacks.

### Added

- **`Features()` on `GPUContextProvider`** — exposes device feature flags (e.g. `FeatureRayQuery`) for RT capability discovery

### Changed

- **deps:** wgpu v0.31.6 → v0.32.1, gpucontext v0.28.0 → v0.29.0, gputypes v0.5.2 → v0.6.0
  - wgpu: Software backend RT features, inline ray queries (experimental), ray tracing docs
  - gpucontext: `Features()` added to `DeviceProvider` interface
  - gputypes: `Features` type + RT feature flags
- **deps:** wgpu v0.31.4 → v0.31.6 (earlier in cycle)
  - Atomic copy usage tracking for all 4 copy commands (#312, @besmpl)
  - `MappedRange.BytesMut()` and `MappedRange.Flush()` cross-backend API parity (#318, @tarmo888)
  - Cross-platform lint exclusions fix (golangci-lint#3833)

## [0.53.0] - 2026-08-13

### Added

- **One-shot presentation synchronization** (#452, @kivutar) — `Context.RequestPresentationSync()` gates rendering after the next successfully presented frame without enabling continuous compositor pacing. Wayland supports forced `wl_surface.frame` callbacks for GPU and software presentation, including secondary windows; failed presentations cancel and retain the request for retry.

### Fixed

- **macOS: outgoing drag crashes with `NSRangeException`** (#429, #453, @lkmavi) — `NSDraggingItem` was created without `setDraggingFrame:contents:`, leaving `draggingFrame` at `{{0,0},{0,0}}`. AppKit aborts the process on zero-size frames (`beginDraggingSessionWithItems:`). Fixed by centering a 32pt frame on the pointer (view coords via `convertPoint:fromView:`) and attaching `NSWorkspace.iconForFile:` preview. Hardening (Qt/JUCE/Flax): local `NSAutoreleasePool`, skip relative paths (`NSPasteboardWriting` rejects them), re-entrancy guard (one active drag per view), HFA return buffer `[4]float64` for `ConvertPointFromView`, defensive `[icon copy]` before `setSize:`. `examples/drag_source` shows OUT/IN panes with HiDPI-correct hit testing.
- **macOS: `SetMenu` leaf items invisible on menu bar** (#449) — `applyMenu` added bare `NSMenuItems` to the main menu bar; macOS only renders items with submenus. Role-based leaf items (About, Quit, Preferences) are now routed to the App Menu submenu automatically. Non-role leaf items log a warning.
- **macOS: `Role + Action` items dropped** (#449) — `addPlatformItem` required `item.Action == nil` for role dispatch. Custom `Action` now takes precedence over the system selector while preserving the role's key equivalent (Cmd+Q, Cmd+W, etc.).
- **macOS: `AddToSystemMenu` inconsistency** (#449) — unified with `addPlatformItem` for a single code path. Role+Action items now work consistently in both `SetMenu` and `GetSystemMenu().AddItem()`.

### Changed

- **deps:** gpucontext v0.27.0 → v0.28.0, wgpu v0.31.2 → v0.31.4
- **ci:** exclude SA5011 false positives in test files (staticcheck limitation with `t.Fatal` + `return`)

## [0.52.1] - 2026-08-11

### Changed

- **refactor: extract `internal/compositor/` package** (ADR-069, #446) — compositor code extracted from root package using Struct Ownership + Callback Interface pattern (Flutter `flow/` + Go stdlib `ssa.Func`). Root package retains public API + thin wiring; compositor owns all implementation.
  - `DamageSource`, `ComputeDamageScissor`, `UnionAllSources` → `internal/compositor/`
  - `OverlayPipeline`, damage/FPS debug overlays → `internal/compositor/`
  - `BlitPipeline` struct (14 fields from Renderer), `BlitResources`, `CompositeState` → `internal/compositor/`
  - `Context.RegisterDamageSource()` return type: `*DamageSource` → `gpucontext.DamageReporter` (interface)
  - Zero type aliases, zero wrapper functions, direct `compositor.*` calls
  - Unidirectional deps: root → compositor (compositor never imports root)
  - `renderer.go` reduced by ~320 LOC
- **deps:** wgpu v0.31.0 → v0.31.2
- **ci:** `go mod tidy` drift check + compositor unidirectional deps guard

## [0.52.0] - 2026-08-10

### Added

- **Compositor-owned render target** (ADR-067, #443) — fundamental architecture redesign. Compositor (gogpu) owns composition texture; drawing library (gg) renders into provided view. Enterprise pattern validated by Chromium cc/, GTK4 GSK, Flutter flow/ source code.
  - `composView`: content cache texture — gg/g3d draw here, persists between frames
  - Overlay draws on swapchain after blit — never accumulates, fade works on idle content
  - `blitPipeline`: passthrough copy (composition → swapchain, no blend)
  - `compositePipeline`: premultiplied alpha blend (MSAA overlay compositing)
  - `tryOverlayOnlyFrame()`: overlay-only frames when content idle
  - `externalContent` flag: separate from `frameCleared` (g3d → gg coordination)
  - Persistent MSAA composite bind group on RenderTarget (not per-frame)
  - `damage_scissor.go`: canonical damage scissor computation (moved from gg)
  - `compositor_blit.go`: `SurfaceCompositor` implementation, `BlitDrawRecorder`, `CompositorBlitResources`
  - 20+ tests for overlay lifecycle, damage scissor, compositor resources

### Changed

- **deps:** gpucontext v0.26.0 → v0.27.0 (SurfaceCompositor interface)

## [0.51.0] - 2026-08-10

### Added

- **Damage source registration** (#437, ADR-065) — multi-renderer damage aggregation. Each renderer registers as a named damage source via `Context.RegisterDamageSource()` and reports per-frame damage rectangles. The compositor unions all sources at present time for `VkPresentRegionsKHR`. Replaces `SetDamageRects` + `MarkExternalContent`. Chromium `cc/DamageTracker` pattern.
- **Pluggable debug overlay system** (ADR-066) — GTK4 Inspector-inspired overlay architecture. `Context.RegisterDebugOverlay()` for N overlays drawn in registration order after content, before present. Self-sustaining render loop via `Draw()` return value + `RequestRedraw()`.
- **Damage debug overlay** — instanced flat-color quad pipeline (~500 LOC). Per-source palette colors, 400ms fade, fill + border in one `Draw(6,N)` call. Activated via `GOGPU_DEBUG_DAMAGE=overlay`.
- **FPS debug overlay** — colored bar (green >55fps, yellow 30-55, red <30). 120-sample ring buffer. `GOGPU_DEBUG_FPS=overlay`.
- **Shared overlay pipeline** — `overlayPipeline` with grow-on-demand instance buffer (gg SDF pattern). Reused by damage and FPS overlays.
- **`Context.MarkPreserveContent()`** — signals that external content (g3d, video) is present and full-surface present is needed even without registered damage sources.

### Fixed

- **Windows: DComp per-pixel alpha for DX12** (#430, @shaolei) — two-tier transparency architecture. Explicit DX12: `WS_EX_NOREDIRECTIONBITMAP` + DirectComposition. Vulkan/GLES/Auto: `DwmEnableBlurBehindWindow` legacy path. A/B tested on Windows 11 + RTX 4060. Enterprise research: winit, wgpu-rs, Ebitengine, Godot, Qt, SDL3, Firefox, VLC.
- **FPS overlay infinite redraw** — `Draw()` returned `true` unconditionally, causing `RequestRedraw()` every frame even when overlay not visible. Now returns `true` only when overlay bar is displayed.

### Changed

- **deps:** gpucontext v0.24.0 → v0.26.0 (damage tracking interfaces ADR-065/066, Key enum redesign)
- **deps:** wgpu v0.30.36 → v0.31.0 (core resource tracker ADR-060, inline present barrier, memory leak fix)

## [0.50.2] - 2026-08-07

### Added

- **12 SystemSound types** (#433, ADR-063) — expanded from 5 to 12: Click, Invoke, Focus, MoveNext, MovePrev, GoBack, Show, Hide, Alert, Error, Warning, Success. UWP ElementSoundPlayer parity.
- **`Config.WithSoundFeedback(true)`** — one-line sound enable in app config, no separate `sound` import needed.

### Fixed

- **X11: connection dual-reader event/reply loss** (#431, #435, @unxed, ADR-062) — single reader goroutine (xgb pattern) replaces two competing socket readers. Events arriving during sync roundtrips were silently discarded; now demuxed to unbounded queue. Fixes: drop position always 0,0, ~60% of incoming drops lost, XDND drag source reliability. `bufio.Reader` eliminates partial-read stream desync.
- **X11: drag source UngrabPointer on release** (#435, @unxed) — pointer ungrabbed immediately on button release, preventing deadlock when target shows modal dialog. Synthetic PointerUp event queued to fix input state after drag.
- **Windows: Click mapped to notification beep** (#433) — `sound.Click` now plays `Windows Navigation Start.wav` (subtle UI click) with fallback to `.Default` registry alias.

## [0.50.1] - 2026-08-06

### Fixed

- **X11: drag source targets never accept drop** (#431, @unxed) — `SendClientMessage` used `SubstructureNotify|SubstructureRedirect` event mask for XDND messages. Target windows don't select `SubstructureRedirect`, so the X server silently dropped XdndEnter/Position/Drop events. Changed to `event_mask=0` per all enterprise references (Qt6 `qxcbdrag.cpp:421`, GTK4 `gdkdrag-x11.c:1005`, SDL3 `SDL_x11events.c:1759`, winit `dnd.rs:93`).
- **X11: drop position always reported as 0,0** (#431, @unxed) — `waitForXdndSelectionNotify` discarded all non-SelectionNotify events, including late `XdndPosition` arriving between `XdndDrop` and `SelectionNotify` due to TCP batching. Position was never written. Additionally, coordinate conversion corrected from `GetGeometry` (parent-relative) to `TranslateCoordinates` (Qt6 pattern).
- **X11: drag source reported DragMoved on failed drops** (#431, @unxed) — `waitForXdndFinished` discarded `SelectionRequest` events, so target got no data and reported "invalid drag type". Session filtering added to prevent stale `XdndFinished` from previous drag from ending the current session.
- **X11: sign extension in XdndPosition for negative multi-monitor coords** (#431, @unxed) — `uint32(rootX)<<16` sign-extends negative `int16`; fixed to `uint32(uint16(rootX))<<16`.
- **X11: `isXDNDAware` called `InternAtom` per motion event** (#431, @unxed) — sync roundtrip on every pointer move during drag. Cached `XdndAware` atom passed as parameter.

## [0.50.0] - 2026-08-06

### Added

- **Outgoing drag-and-drop (drag source)** (#427, ADR-061) — `Window.StartDrag(DragData, callback)` initiates file drag from gogpu window to external apps (desktop, file manager, other windows). All 5 platforms: Windows (COM OLE2 DoDragDrop + IDataObject/IDropSource/IEnumFORMATETC), macOS (NSDraggingSource + beginDraggingSessionWithItems), X11 (XDND v5 protocol), Wayland (wl_data_source + wl_data_device.start_drag), Browser (stub — no drag source API in browsers). Async on macOS, modal on Windows/X11. Enterprise references: Qt6 qwindowsdrag.cpp, SDL3, winit.
- **Drag source example** — `examples/drag_source/` demonstrates click-hold-drag to desktop with file copy result.

### Fixed

- **Windows DoDragDrop returned 0x80004021 (CO_E_NOT_SUPPORTED)** — `OleInitialize` must be the first COM call on the main thread, before `CoInitializeEx`. Moved to platform `initProcess()`.
- **Windows DoDragDrop exited modal loop immediately** — `DRAGDROP_S_USEDEFAULTCURSORS` constant was `0x00040002` (wrong), correct value is `0x00040102`.
- **Windows drag drop target rejected files** — `IDataObject::EnumFormatEtc` returned `E_NOTIMPL`. Explorer requires format enumeration during drag-over. Implemented `IEnumFORMATETC` with CF_HDROP.
- **Windows COM QueryInterface accepted all IIDs** — DoDragDrop queries for optional interfaces (IAsyncOperation); accepting them caused calls to unpopulated vtable offsets. Now returns `E_NOINTERFACE` for unknown IIDs.
- **macOS drag result callback** — added `draggingSession:endedAtPoint:operation:` to GoGPUView for async drag completion.

### Changed

- **deps:** wgpu v0.30.35 → v0.30.36 (Vulkan present semaphore fix)
- Removed `scripts/` directory (CI-only checks now handled by `/release-go` skill)

## [0.49.2] - 2026-08-05

### Fixed

- **Input: JustPressed/JustReleased/Mouse.Delta always false/zero in OnUpdate** (#425) — `inputState.Update()` was called before `onUpdate`, setting `previous = current` before user code could read edge state. Moved `Update()` after `onUpdate` callback, matching Ebiten/Unity/Godot ordering: events → user reads edges → clear for next frame. Reported by @FDUTCH ([#385](https://github.com/gogpu/gogpu/discussions/385)).

### Added

- **38 enterprise-level input tests** — keyboard edge detection (JustPressed, JustReleased, multi-frame lifecycle, same-frame press+release, rapid toggle), mouse (buttons, delta, scroll accumulation, position), app loop ordering regression tests, thread safety (concurrent access), table-driven multi-frame scenarios.

## [0.49.1] - 2026-08-04

### Fixed

- **macOS: menu Role + Action ignored** — when a `MenuItem` had both `Role` (e.g., `RoleAbout`) and a custom `Action` callback, the `Action` was silently ignored because the role handler returned early before reaching the callback path. Now: if `Action` is set, it takes precedence over the system selector. Reported by @jbunds (#423).

## [0.49.0] - 2026-08-04

### Added

- **Per-pixel alpha transparency** (#361, @shaolei) — `Config.WithTransparent(bool)` enables transparent windows for tray popups, overlays, HUDs. Swapchain selects `CompositeAlphaModePremultiplied` with fallback to Opaque. Platform support: Windows (DwmBlurBehind), macOS (NSWindow.isOpaque + clearColor + hasShadow), X11 (32-bit ARGB visual + CWBorderPixel). Wayland/Browser: documented as follow-up.
- **Window control API** (#361, @shaolei) — `Window.Show()`, `Window.Hide()`, `Window.SetPosition(x, y int)`, `Window.SetSize(w, h int)`. Logical DIP coordinates on all platforms. Windows (ShowWindow + SetWindowPos with DPI scaling), macOS (makeKeyAndOrderFront + setFrameOrigin with Y-flip), X11 (MapWindow + MoveWindow). Wayland/Browser: documented no-ops (compositor/page controls placement).

### Fixed

- **X11 ConfigureWindow length** — header + values = 7 words, was incorrectly 8 (@shaolei)
- **macOS lint** — removed unused `//nolint:govet` directive on SendPoint

## [0.48.5] - 2026-08-02

### Changed

- **deps:** wgpu v0.30.34 → v0.30.35 — DX12 DirectComposition path for per-pixel alpha transparency ([wgpu#298](https://github.com/gogpu/wgpu/issues/298)). `CreateSwapChainForComposition` via DirectComposition visual tree when `AlphaMode == Premultiplied`. `GOGPU_DX12_FORCE_HWND=1` env var for RenderDoc compatibility. Unblocks #361 (@shaolei).

## [0.48.4] - 2026-08-02

### Fixed

- **`App.Quit()` does not unblock idle WaitEvents** (reported by @jbunds on [wgpu#294](https://github.com/gogpu/wgpu/pull/294)) — `Quit()` set `running=false` but never woke the event loop. In event-driven mode the main loop stayed blocked in `WaitEvents` until mouse/keyboard input. Fixed: `Quit()` invokes an atomically published `WakeUp` (macOS `PostEmptyEvent` / GLFW-winit pattern). Darwin smoke tests use `WithContinuousRender(true)`.

## [0.48.3] - 2026-08-02

### Fixed

- **macOS `GetAssociatedObject` checkptr crash under `-race`** (#406) — replaced ObjC associated object round-trip with Go-side `sync.Map` lookup for delegate → `*Window` mapping. Eliminates `uintptr → unsafe.Pointer` conversion that checkptr rejects. Same purego pattern as wgpu block callbacks fix ([wgpu#293](https://github.com/gogpu/wgpu/issues/293)). Third and final checkptr source discovered by @jbunds.

## [0.48.2] - 2026-08-02

### Changed

- **deps:** wgpu v0.30.32 → v0.30.34, naga v0.17.16 → v0.18.0, goffi v0.6.2 → v0.6.3, webgpu v0.5.4 → v0.5.5

## [0.48.1] - 2026-08-02

### Fixed

- **Demand-driven idle loop** (#411, @samyfodil) — `renderFrameGPU` unconditionally called `RequestRedraw` when `!frameStarted`, causing infinite render loop (~27% CPU on idle X11) for demand-driven UIs that correctly draw nothing when nothing changed. New `acquireFailed` flag distinguishes "callback drew nothing" (lazy acquire working as designed) from "callback drew but swapchain unavailable" (genuine failure, retry warranted).

## [0.48.0] - 2026-08-01

### Added

- **Runtime DPI/Scale Factor Change** (#409, ADR-059) — `EventScaleChanged` emitted on all 5 platforms when window moves between monitors with different DPI. Windows: `WM_DPICHANGED`. macOS: `lastScale` comparison in PollEvents. Wayland: `lastScale` tracking in PrepareFrame. X11/Browser: `lastScale` tracking. Event ordering: `ScaleChangedEvent` before `ResizeEvent` (winit pattern). Enterprise research: winit, Qt6, SDL3, Flutter.

### Fixed

- **`App.Quit()` thread safety** (#406, @jbunds) — `running` field changed from `bool` to `atomic.Bool` for safe cross-goroutine shutdown.

### Changed

- **deps:** gpucontext v0.23.0 → v0.24.0 (ScaleChangedEvent), wgpu v0.30.31 → v0.30.32

## [0.48.0] - 2026-08-01

### Added

- **Runtime DPI/scale factor change** (#409, ADR-059) — `ScaleChangedEvent` emitted on all 5 platforms when window moves between monitors with different DPI or OS DPI settings change. Windows: `WM_DPICHANGED` → `EventScaleChanged` before `EventResize`. macOS: `lastScale` tracking in PollEvents. Wayland: `lastScale` in PrepareFrame with event queue emission. X11: `lastScale` tracking in PrepareFrame. Browser: `lastScale` for DPR-only changes (zoom). Enterprise research: winit, Qt6, SDL3, Flutter.

### Fixed

- **`App.Quit()` thread safety** (#406, @jbunds) — `running` field changed from `bool` to `atomic.Bool`. Safe to call `Quit()` from any goroutine (timer, signal handler, network callback).

### Changed

- **deps:** gpucontext v0.23.0 → v0.24.0 (ScaleChangedEvent), wgpu v0.30.31 → v0.30.32 (deps)

## [0.47.3] - 2026-08-01

### Changed

- **deps:** wgpu v0.30.30 → v0.30.31 — Metal checkptr fix for `go test -race`: block callbacks use map lookup instead of `unsafe.Pointer` dereference (purego pattern, wgpu#293). Fixes crash on macOS ARM64 with `-race` flag.

## [0.47.2] - 2026-07-31

### Changed

- **deps:** wgpu v0.30.29 → v0.30.30 — memory leak fix: validation maps pinned resources beyond their lifetime (@samyfodil, wgpu#291). Deterministic validation error precedence.

## [0.47.1] - 2026-07-30

### Changed

- **deps:** wgpu v0.30.27 → v0.30.29 — unified resource lifecycle (ADR-056, wgpu#287). BindGroup/Pipeline Release() via ResourceRef.Drop() — use-after-free on shared encoder path eliminated. DestroyQueue deadlock fix (v0.30.29). 6 lifecycle regression tests.

## [0.47.0] - 2026-07-30

### Added

- **`App.PollInputEvent()`** (ADR-058) — SDL-style event queue for game developers. Returns discrete `gpucontext.InputEvent` values via type switch: `KeyEvent`, `PointerEvent`, `ScrollEvent`, `CharEvent`, `FocusEvent`, `ResizeEvent`. Three input models now coexist from the same internal dispatch: callbacks (EventSource), state polling (Input), and event queue (PollInputEvent). Zero overhead when unused. Sealed `InputEvent` interface — exhaustive handling via linters. Research: 7 enterprise frameworks (Qt6, SDL3, winit, Flutter, Bevy, Gio, Ebiten).

### Changed

- **deps:** gpucontext v0.22.0 → v0.23.0 (InputEvent sealed interface), wgpu v0.30.25 → v0.30.27 (GLES depth/stencil fix #284)

## [0.46.0] - 2026-07-29

### Added

- **`App.RequestSize(width, height)`** (#397) — programmatic window resize at runtime. All 5 platforms: Windows (DPI-aware `SetWindowPos`), macOS (`setContentSize:` + unzoom), X11 (`_NET_WM_STATE` remove-maximize + `ConfigureWindow`), Wayland (advisory min=max trick, SDL3 pattern), Browser (CSS + drawingBuffer). Min/max constraint clamping, fullscreen guard, maximized restore (winit pattern). Requested by @unxed for f4 file manager.
- **`Context.CommandEncoder()`** (#393, #394, @besmpl) — frame-owned lazy command encoder. External renderers (g3d) record passes into a borrowed encoder; gogpu remains sole owner of finish/submit/present. Single `queue.Submit()` per frame eliminates Intel Vulkan VK_ERROR_DEVICE_LOST on multi-pass compositing.
- **`ContextRenderTarget.PreserveContent()`** (#390, #391) — exposes `MarkExternalContent` state through the render-target adapter so ggcanvas preserves earlier renderer's surface content.
- **`App.FontSmoothing()`** (#396, ADR-057) — OS text anti-aliasing detection on all 5 platforms. Windows: `SPI_GETFONTSMOOTHING` + `SPI_GETFONTSMOOTHINGTYPE`. macOS: always Grayscale (post-Mojave). X11: `Xft.antialias` + `Xft.rgba` from RESOURCE_MANAGER. Wayland: inferred from SubpixelLayout. Browser: Grayscale. Returns `gpucontext.FontSmoothing{None,Grayscale,Subpixel}`.

### Fixed

- **X11 HiDPI mouse coordinates** (#398) — X11 pointer events delivered physical pixels instead of logical DIP, causing offset clicks on HiDPI displays. Added `physicalToLogical` conversion in all 5 pointer handlers (MotionNotify, ButtonPress, ButtonRelease, EnterNotify, LeaveNotify). All platforms now consistently deliver logical DIP matching `App.Size()`.
- **X11 remote keyboard mapping** (#279, #395, @unxed) — X forwarding, XQuartz, XWayland now prefer server-side XKB keymap over client host config. `serverHasXkb()` probe, fallback to `xcb_key_symbols` when XKB unavailable.
- **macOS `SetSize` content area** — changed from `setFrame:` (outer frame including title bar) to `setContentSize:` (inner content area). Previously, requested size was reduced by the title bar height. winit pattern (window_delegate.rs:1085).

### Changed

- **deps:** gpucontext v0.21.1 → v0.22.0, wgpu v0.30.23 → v0.30.25

## [0.45.1] - 2026-07-27

### Added

- **OS drag-and-drop: macOS + Wayland** (#387) — completes DnD on all 4 platforms. macOS: 5 NSDraggingDestination methods, registerForDraggedTypes (NSFilenamesPboardType + public.file-url), Y-coordinate flip. Wayland: wl_data_offer v3, DnD callbacks on existing wl_data_device, pipe-based data reading, ParseURIList, multi-window surface routing. Combined with v0.45.0 (Windows + X11), DnD now works on Windows, macOS, X11, and Wayland.

## [0.45.0] - 2026-07-27

### Added

- **OS file drag-and-drop** (#387) — Windows `WM_DROPFILES` + X11 XDND v5 protocol. 4 event types (`EventDragEnter`, `EventDragMove`, `EventDragDrop`, `EventDragLeave`) with file paths and physical pixel position. `App.OnDragDrop` callback. Foundation for ui/dnd package. macOS NSDragging + Wayland `wl_data_device` planned as follow-up.

### Fixed

- **Wayland event-driven rendering regression** (#379) — frame callback done handler unconditionally queued synthetic `EventExpose`, creating perpetual 60 FPS render loop even with `ContinuousRender: false`. Frame callback is now a GATE (via `frameCallbackReady()`), not a TRIGGER. Introduced in v0.42.9. winit gate-not-trigger pattern. Two regression tests.
- **macOS window title double render** (#384) — when "Show Tab Bar" is enabled, `NSWindow.title` is now cleared while custom title text field is active. `clearNativeTitle()`/`syncNativeTitle()` coordinate native vs injected title rendering.
- **macOS TabbingMode selectors** (#383) — `setTabbingMode:` and `setTabbingIdentifier:` ObjC selectors registered in `initSelectors()`. Previously declared but never registered, silently no-op.

## [0.44.11] - 2026-07-26

### Added

- **`Context.MarkExternalContent()`** (#341) — signals that an external renderer (e.g., g3d) has submitted GPU commands to the active surface. Subsequent render passes use `LoadOp::Load` instead of `LoadOp::Clear`, preserving the 3D content for UI overlay compositing. Enterprise pattern: Flutter `InlinePassContext` pass counter, Qt6 QRhi `beginExternal/endExternal`.

### Changed

- **deps:** wgpu v0.30.22 → v0.30.23 — 10+ fixes by @besmpl: device teardown GPU drain (#264), Vulkan fail-closed lifecycle (#265), explicit mock construction (#266), surface lifetime ownership (#269), Vulkan nil pipeline layout (#257), Metal autorelease thread pinning (#260), Metal texture array copy (#261), DX12 state reconciliation (#262), nil WritePixels guard (#277)
- **deps:** goffi v0.6.0 → v0.6.2 — Android ARM64 Bionic support (@besmpl, goffi#62), Windows AMD64 scalar float return fix (@besmpl, goffi#65)
- **deps:** naga v0.17.15 → v0.17.16 (transitive via wgpu) — MSL 64-bit atomic validation (@besmpl, naga#82)

## [0.44.10] - 2026-07-20

### Fixed

- **Linux WindowID stamping** (@lkmavi, #381) — all X11/Wayland event types (keyboard, pointer, scroll, char, focus) now carry correct `WindowID`. Previously only Close/Expose were stamped — `getByPlatformID` returned nil for all other events, silently dropping per-window callbacks on Linux.
- **X11 multi-window** (@lkmavi, #381) — secondary windows use independent X11 connections (mirrors Wayland pattern). Each window gets its own atoms, XKB state, cursor cache, event queue. `WaitEvents` budget-split polling: `100ms / (N+1)` keeps latency constant as window count grows.
- **Wayland secondary window Close** (@lkmavi, #381) — `Close()` on secondary window now correctly targets its own connection instead of silently closing the primary.

## [0.44.9] - 2026-07-16

### Changed

- **deps:** wgpu v0.30.21 → v0.30.22 — Metal MSAA texture storage mode crash fix on Intel Mac (@AnyCPU, wgpu#271). `MTLGPUFamilyApple1` detection for correct storage mode selection.

## [0.44.8] - 2026-07-15

### Changed

- **deps:** wgpu v0.30.20 → v0.30.21 — software backend fixes: `CopyTextureToBuffer` row stride alignment, `configureRasterPipeline` blend state extraction (premultiplied alpha compositing), `readTexel` BGRA R/B channel swap

## [0.44.7] - 2026-07-14

### Fixed

- **pixelPresented frame lifecycle** (ADR-052) — `WriteSurfacePixels` via `PresentPixels` bypasses the Acquire→Present cycle, but `endFrameForSurface` had no knowledge of this. Software backend produced PRESENT ERROR every frame and `flushClear` rendered into stale (discarded) textures. New `pixelPresented` flag on `RenderTarget` signals that present already happened — `endFrameForSurface` skips present, resets `hasPendingClear`, and cleans up stale view/texture refs. Event-based (not type-based) — GPU backends unaffected. Enterprise-validated: SDL3 `UpdateWindowSurface` vs `RenderPresent` pattern.

### Changed

- **deps:** wgpu v0.30.19 → v0.30.20 — `PresentPixels` check-before-mutate (preserves acquired texture on GPU backends), DX12 UMA GPU classification fix (@Zeroes1), `CacheCoherentUMA` diagnostic logging

## [0.44.6] - 2026-07-12

### Fixed

- **Wayland flush EAGAIN retry** (#368) — `wl_display_flush` returning -1 with EAGAIN (socket buffer full) no longer kills the app. `flushWithRetry()` uses GLFW pattern: poll(POLLOUT, 4ms) + retry. 8 event-loop callers routed. Enterprise-validated against SDL3, GLFW, Chromium, Qt6. ADR-051.
- **Windows wheel ScrollEvent HiDPI** (#367) — X/Y coordinates now correctly divided by DPI scale factor, matching all other pointer events.
- **Browser wheel ScrollEvent position** (#366) — X/Y populated from DOM `offsetX`/`offsetY` instead of always (0,0).
- **macOS NSTextAlignment x86_64** (#365) — Center/Right constants now selected by `runtime.GOARCH` to match Apple's architecture-dependent enum values.
- **macOS phantom pointer events** (#364) — pointer/scroll events with nil `NSEvent.window` (cursor over desktop) are now discarded before reading `locationInWindow`.

### Changed

- **deps:** wgpu v0.30.18 → v0.30.19

## [0.44.5] - 2026-07-12

### Added

- **Wayland fractional scale support** (@kivutar, #369) — native `wp_fractional_scale_v1` + `wp_viewporter` protocol support. KDE Wayland at 150% scaling now renders the framebuffer at physical resolution instead of blurry upscale. Per-window fractional scale via `libwayland()` helper, viewport destination caching, protocol destroy on cleanup. Enterprise-reviewed against winit, SDL3, GTK4.
- **`ContextRenderTarget.WriteSurfacePixels`** (#370) — implements `ggcanvas.SurfacePixelWriter` interface. Software backend zero-copy present bypasses WebGPU render pass pipeline. ADR-050.

### Changed

- **deps:** wgpu v0.30.13 → v0.30.18 — goffi v0.6.0 errno always-capture (ADR-049), `hal.PixelPresenter`/`hal.PixelWriter`, `Surface.PresentPixels` 3-layer API, Vulkan CmdSetBlendConstants array param fix
- **deps:** goffi v0.5.6 → v0.6.0 — `CallFunction` returns `(syscall.Errno, error)`, assembly-level errno capture
- **deps:** gpucontext v0.21.0 → v0.21.1, golang.org/x/sys v0.46.0 → v0.47.0

## [0.44.3] - 2026-07-08

### Changed

- **deps:** wgpu v0.30.12 → v0.30.13 — software backend Tier 1 fullscreen quad detection (18 → 50+ FPS, wgpu#241). Skips per-pixel SPIR-V interpretation for simple textured quad blits.

## [0.44.2] - 2026-07-08

### Changed

- **deps:** wgpu v0.30.10 → v0.30.12 — fixes `SurfaceTexture.CreateView()` not setting parent texture on view (view.Texture() returned nil)

## [0.44.1] - 2026-07-08

### Fixed

- **macOS live resize IOSurface churn** (@lkmavi, #358) — per-frame `NSAutoreleasePool` drain (`RunInFramePool`) prevents multi-GB memory growth during window resize. Transaction-based present (`presentsWithTransaction`) toggled during drag so Core Animation releases superseded drawables immediately. Enterprise-validated: wgpu-rs, Flutter/Impeller, Skia, Gio all use the same patterns.
- **macOS 0×0 initial surface** — `syncInitialSurfaceSize()` after Show() handles macOS reporting 0×0 PhysicalSize before first layout. Frames no longer skipped at zero size.
- **`InSizeMove` guard restored** in `processEventsMultiThread` — resize events suppressed during modal resize (Windows), fixing regression from PR #352.
- **Pre-Run() `RequestRedraw`** — `pendingRedraw atomic.Bool` stores redraw requests before the invalidator is initialized, consumed on `startRunLoop`.

### Changed

- **Run() refactor** — extracted `shutdown()`, `startRunLoop()`, `runFrame()`, `renderFrameGPU()`, `applyPendingMenus()`, `setupLiveResizeHook()`, `setupLiveResizePhaseHooks()`. Inline Run() reduced from 120+ to ~15 lines.

## [0.44.0] - 2026-07-08

### Changed

- **Multi-backend auto-selection** (#357) — `GraphicsAPIAuto` now enumerates all available backends (DX12 + Vulkan + GLES on Windows, Vulkan + GLES on Linux) and picks the best GPU adapter. Previously Auto hardcoded a single backend (Vulkan on Windows/Linux), so old GPUs without Vulkan fell through to software. Now they get DX12 or GLES hardware acceleration. Matches Rust wgpu multi-backend architecture. Surface created before adapter enumeration to enable GLES participation. Backend name determined from selected adapter, not from config.

- **deps:** wgpu v0.30.9 → v0.30.10

## [0.43.4] - 2026-07-03

### Changed

- **deps:** wgpu v0.30.8 → v0.30.9, goffi v0.5.5 → v0.5.6 — fixes goroutine stack-move corruption in FFI callbacks (@tie, go-webgpu/goffi#59). Return values could be silently lost when a callback grew the stack during a C→Go call.

## [0.43.3] - 2026-07-01

### Fixed

- **Windows WM_PAINT → EventExpose** (#354) — `WM_PAINT` handler now queues `EventExpose` so the event-driven render loop repaints after alt-tab or window uncovering. Previously the window stayed black until a mouse/keyboard event arrived. Matches X11 `Expose` → `RequestRedraw()` pattern.

### Changed

- **deps:** wgpu v0.30.7 → v0.30.8 — software backend: MSAA `SampleCount>1` rejection (#234), BGRA alpha blending swizzle (#235), dynamic uniform buffer offsets (#236). Reported by @ChristianG1984 in ui#158.

## [0.43.2] - 2026-07-01

### Added

- **X11 window icon** (@samyfodil, #353) — `Config.WithIcon(image.Image)` sets the taskbar/decoration icon via EWMH `_NET_WM_ICON`. Converts any `image.Image` to CARDINAL/32 ARGB wire format with correct un-premultiplication. No-op on Windows/macOS (icons come from app resources). Extracted `applyWindowProperties()` from `Init()` for maintainability.

## [0.43.1] - 2026-06-30

### Added

- **Header alignment API** (@lkmavi, #352) — `HeaderAlignment` type with `HeaderAlignCenter/Left/Right` constants. `Config.WithHeaderAlignment()`, `App.SetHeaderAlignment()`, `Window.SetHeaderAlignment()` for cross-platform title bar alignment control. macOS: transparent title bar with NSTextField injection for center/right. Wayland CSD: bitmap font positioning. Windows/X11: stored, no visual effect (OS-controlled).
- **Per-window title API** — `Window.SetTitle()`, `Window.Title()` for independent per-window title management.
- **macOS live resize rendering** — `windowDidResize:` delegate fires render frames during AppKit's modal tracking loop, eliminating stretched frames during resize.

### Fixed

- **macOS multi-window event routing** — all 6 event types (resize, focus, pointer, scroll, key, char) now carry `WindowID`. `WaitEvents()` routes events to the correct window via `[NSEvent window]` matching instead of always using the key window handler.
- **Wayland CSD multi-window** — migrated CSD pointer callbacks from global `csdCallbackHandle` to per-instance `data unsafe.Pointer`, fixing pointer event misrouting when multiple CSD windows are open. Extracted `setupSecondaryCSD()` helper. Secondary windows now support CSD when SSD is unavailable.
- **Windows secondary window modal resize** — `resizeSecondaryWindowsDuringModal()` updates swapchains for secondary windows during Win32 modal drag/resize loop.
- **Live resize hook cleanup** — `SetLiveResizeHook(nil)` on window close prevents use-after-free if AppKit fires stale `windowDidResize:` after surface destruction.

## [0.43.0] - 2026-06-29

### Changed

- **Event-driven rendering by default** — `DefaultConfig()` now sets `ContinuousRender: false` (was `true`). Applications render only on events or `RequestRedraw()` — 0% CPU when idle. Games and animations should use `WithContinuousRender(true)` explicitly. Follows winit 0.29 precedent (`ControlFlow::Poll` → `Wait`). Enterprise refs: Flutter, Qt, GTK4, Iced — all enforce event-driven for UI entry points.

## [0.42.11] - 2026-06-28

### Added

- **Golden tests + RenderToImage** (@lkmavi, #347) — headless GPU rendering infrastructure. `Renderer.RenderToImage(w, h, draw)` renders to offscreen texture and reads back as `*image.RGBA`. Golden tests compare 9 example scenes pixel-by-pixel against reference PNGs with configurable threshold. `-update-golden` flag generates references. Skips automatically without GPU.

## [0.42.10] - 2026-06-28

### Fixed

- **RG16 texture format size bug** (FEAT-GPUTYPES-001) — `RG16Uint/Sint/Float` returned 8 bytes instead of 4 (grouped with RGBA16 in switch). Migrated `bytesPerPixelForFormat()` to `gputypes.TextureFormat.BlockCopySize()` — canonical source of truth verified against Rust wgpu-types (87 formats). Deleted local switch table.

### Changed

- **deps:** gputypes v0.5.0 → v0.5.1 (BlockCopySize), wgpu v0.30.5 → v0.30.7 (format-aware copy/clear + GLES LockOSThread flaky fix)

## [0.42.9] - 2026-06-28

### Fixed

- **Wayland frame callback gating** (ui#152, BUG-WL-006) — add `wl_surface.frame` callback to gate animation frames on Wayland. Without this, the render loop outran the compositor's presentation rate, causing visible CSD desync during animation (visible on camera, not in screen recordings). Implements winit 3-state machine (None/Requested/Received) via C libwayland FFI. `GOGPU_WAYLAND_FRAME_CALLBACK=0` env var to disable for debugging. Enterprise refs: winit `state.rs:273`, SDL3 `SDL_waylandwindow.c:2968`, Gio `os_wayland.go:1779`.

## [0.42.8] - 2026-06-25

### Changed

- **deps:** wgpu v0.30.4 → v0.30.5 (Software backend text rendering fix — @samyfodil)

## [0.42.7] - 2026-06-25

### Changed

- **deps:** wgpu v0.30.3 → v0.30.4 (Metal stencil state translation + stencil pixel format — fixes stencil tests silently inert on macOS)

## [0.42.6] - 2026-06-25

### Fixed

- **Surface-outdated on present** (@samyfodil, #342) — `present()` now reconfigures the
  surface on `wgpu.ErrSurfaceOutdated` (resize/DPI/monitor change) and logs at Debug,
  matching the acquire path (`recoverFromAcquireError`), instead of logging a spurious
  ERROR with no recovery. After reconfiguring, the frame is re-rendered once at the new
  size so resize no longer drops to a blank frame.
- **X11 black flicker on resize** (@samyfodil, #342) — the window was created with a black
  `CWBackPixel`, so the X server painted newly-exposed areas black on every resize before
  the GPU repainted. Use background pixmap `None` instead (X11 default; GLFW/SDL/Chromium
  pattern) so the server no longer fills the window black; `Expose` events now request a
  redraw so revealed regions repaint instead of staying undefined.
- **`ErrSurfaceLost` handling in present** (#338) — `present()` now mirrors `recoverFromAcquireError` for `ErrSurfaceLost` (sets `SurfaceLost` state), completing symmetric error handling between acquire and present paths.
- **`fc-match` subprocess fallback for subpixel detection** (#338) — resolves full fontconfig chain including distro defaults in `/etc/fonts/conf.d/`. 2-second timeout, no-op if fc-match not installed. Detection chain (ADR-047): env var → wl_output.geometry → HiDPI → fontconfig files → fc-match → SubpixelNone.

### Changed

- **deps:** wgpu v0.30.2 → v0.30.3 (SPIR-V tanh + integer clamp, @amery)

## [0.42.5] - 2026-06-24

### Fixed

- **Wayland `wl_output.subpixel` wired to detection chain** (#338) — bind `wl_output` via Pure Go registry during init, roundtrip for geometry event, read compositor-reported subpixel layout (EDID-based). Detection order now: env var → `wl_output.geometry` → fontconfig → None. Matches Qt6 pattern (hardware source primary, config fallback). v0.42.4 parsed but did not wire the value.

## [0.42.4] - 2026-06-24

### Fixed

- **Subpixel layout detection defaults to RGB on unknown displays** (#338) — changed default from SubpixelRGB to SubpixelNone (grayscale AA) on both Wayland and X11. Prevents color fringing on BGR/unknown monitors. Added `GOGPU_SUBPIXEL_LAYOUT` env var override (values: `rgb`, `bgr`, `vrgb`, `vbgr`, `none`). Wayland `wl_output.geometry` subpixel field now parsed and stored (wiring to detection chain in follow-up). X11: fixed nil fallback and all "no data" defaults to SubpixelNone.

## [0.42.3] - 2026-06-24

### Fixed

- **macOS live resize blank square** (@lkmavi, #335) — `CAMetalLayer.contentsGravity = "resize"` stretches last frame to fill expanded area (Chrome/Safari pattern). Eager surface reconfigure in `beginFrame` when physical size changes, before `nextDrawable` acquire — eliminates 1-frame lag
- **`SetTitle` no-op on macOS/X11/Wayland** (@lkmavi, #335) — wired existing stubs to platform implementations: macOS `darwin.Window.SetTitle` (already implemented, not called), X11 `SetWindowTitle` via `_NET_WM_NAME`, Wayland `libwl.SetTitle` + Flush. Added `App.SetTitle(string)` / `App.Title() string`
- **Focus not exposed on App** (@lkmavi, #335) — focus events already flowed through all platforms to `eventSourceAdapter` but lacked App-level API. Added `App.OnFocus(func(bool))` / `App.HasFocus() bool`
- **`Config.WithResizable(bool)` missing** (@lkmavi, #335) — the only Config field without a `With*` setter
- **`AppLifecycle.String()` unknown state** (@lkmavi, #335) — `fmt.Sprintf("AppLifecycle(%d)")` per Go stdlib convention (was `"Unknown lifecycle"`)
- **Window size constraints** (@lkmavi, #336) — `App.SetMinSize(w, h)` / `App.SetMaxSize(w, h)` + `Config.WithMinSize` / `Config.WithMaxSize`. 0×0 clears constraint. All platforms: macOS `NSWindow setMinSize:/setMaxSize:`, Windows `WM_GETMINMAXINFO`, X11 ICCCM `WM_NORMAL_HINTS` (`XSizeHints`), Wayland `xdg_toplevel set_min_size/set_max_size`
- **Menu separator convenience** (@lkmavi, #335) — `NewSeparator()` / `(*Menu).AddSeparator()` (was only `MenuItem{Separator: true}`)
- **Error sentinels** (@lkmavi, #335) — `ErrWindowClosed`, `ErrDeviceLost` (distinct from transient `ErrSurfaceLost`)

## [0.42.2] - 2026-06-23

### Fixed

- **X11/NVIDIA shutdown SIGSEGV** (@samyfodil, #332) — reorder teardown so X11 `XCloseDisplay` runs before Vulkan instance release. NVIDIA ICD registers `XESetCloseDisplay` hook; releasing the instance first unloads the hook code, causing SIGSEGV on every shutdown. Split `Renderer.ReleaseInstance()` from `Destroy()` for correct ordering.
- **initRenderer error path** — ensure `platWindow.Destroy()` is called on renderer init failure (prevents window handle leak on Windows)

## [0.42.1] - 2026-06-21

### Changed

- **deps:** wgpu v0.30.1 → v0.30.2, goffi v0.5.3 → v0.5.5

## [0.42.0] - 2026-06-15

### Changed

- **GPU handles: struct tokens (BREAKING)** — gpucontext v0.21.0 + wgpu v0.30.1. Device/Queue/Adapter changed from interfaces to opaque struct tokens (`unsafe.Pointer`, reflect.Value pattern). Zero `unsafe` in gogpu — all via `wgpu.DeviceToHandle()`/`wgpu.AdapterToHandle()` helpers. 8 bytes, zero alloc, GC-safe, compile-time type distinct.
- **deps:** gpucontext v0.20.0 → v0.21.0 (struct tokens), wgpu v0.29.16 → v0.30.1 (unified API + helpers)

## [0.41.15] - 2026-06-15

### Changed

- **deps:** wgpu v0.29.15 → v0.29.16 (HAL wrapper stubs for all build targets)
- **lint:** removed unused nolint directive in HiDPI test

## [0.41.14] - 2026-06-15

### Fixed

- **Windows HiDPI** (@lkmavi, #306, ADR-044) — unified pre-scale + verify pattern (enterprise research: Qt6, Chromium, winit, SDL3):
  - `MonitorFromPoint` + `GetDpiForMonitor` (shcore.dll) for pre-HWND DPI query
  - `AdjustWindowRectExForDpi` for DPI-aware window frame (fallback to `AdjustWindowRectEx` on pre-Win10 1607)
  - Pre-scaled `CreateWindowExW` — window correct from first frame on primary monitor
  - Post-create verify — `GetDpiForWindow` → `SetWindowPos` if different-DPI monitor
  - `WM_GETDPISCALEDSIZE` handler for smooth multi-monitor transitions (Qt6 pattern)
  - `PlatScaleProvider` + `SystemScaleFactor()` on Windows
- **macOS HiDPI** (@lkmavi, #306) — physical-size tracking for Retina↔1× multi-monitor transitions:
  - `physW`/`physH` tracking on `darwinWindow` — catches scale changes when logical size unchanged
  - `windowDidChangeScreen:` delegate — NSNotification when window moves to different-DPI display
  - `WakeEventLoop()` for prompt resize detection after display transition

## [0.41.13] - 2026-06-15

### Changed

- **deps:** wgpu v0.29.14 → v0.29.15 (naga v0.17.15 — HLSL sampler comparison fix, @georgebuilds first contribution)

## [0.41.12] - 2026-06-15

### Fixed

- **Wayland CSD GNOME artifact** (@lkmavi, #300) — null-attach instead of surface destroy for atomic hide/show via parent commit (fixes one-frame artifact on GNOME)
- **macOS invisible title bar** (@lkmavi) — `setLayer:` before `setWantsLayer:YES` for layer-hosting mode (macOS 15+ compositing fix)
- **KDE SSD detection** (@lkmavi) — `zxdg_toplevel_decoration_v1.configure` listener for compositor decoration mode response
- **CSD state transitions at same resolution** (@lkmavi, #300) — forced `csdPendingResize` on maximize↔fullscreen at same screen size
- **CSD focused state sync** (@lkmavi) — title bar repaint on focus change

### Changed

- **deps:** golang.org/x/sys v0.45.0 → v0.46.0
- **lint:** removed unused nolint directive in darwin/objc.go

## [0.41.11] - 2026-06-14

### Fixed

- **Wayland CSD maximize/fullscreen geometry** (#300) — 5 bugs fixed based on enterprise research (GTK4, winit/SCTK, SDL3/libdecor, GLFW consensus):
  - Title bar at `(0, -tbH)` on maximize instead of `(0, 0)` — no longer covers Vulkan content (winit AdwaitaFrame pattern)
  - Fullscreen state parsed from `xdg_toplevel` states (value 2) — was missing entirely
  - ALL decorations destroyed on fullscreen, recreated on restore (unanimous enterprise pattern)
  - `set_window_geometry` uses negative offset on maximize: `(0, -tbH, W, H+tbH)` (winit/libdecor pattern)
  - `ResizeCSD` triggers on state change even without size change (fullscreen↔maximize at same resolution)

## [0.41.10] - 2026-06-14

### Fixed

- **Wayland multiwindow** (@lkmavi, #292) — 4 bugs fixed:
  - macOS: `Show()` not called for secondary windows (v0.41.5 regression)
  - Wayland: global callback handles overwritten by second window → per-proxy maps (`xdgSurfaceHndls`, `xdgWmBaseHndls`, `toplevelHandles`)
  - Wayland: closing one window closed both → independent connections per secondary window
  - Wayland: `WaitEvents` didn't poll secondary connection FDs
- **Thread panic propagation** (@lkmavi) — `Call`/`CallVoid` re-panic on caller instead of silent goroutine death
- **macOS GetPoint buffer** (@lkmavi) — `[2]float64` → `[4]float64` for goffi HFA return (Go 1.26 checkptr with `-race`)

### Changed

- **docs:** enterprise README/CONTRIBUTING/ROADMAP/SECURITY update, Open Collective sponsorship badges, GoGPU (ecosystem) vs gogpu (library) naming

## [0.41.9] - 2026-06-11

### Changed

- **deps:** wgpu v0.29.13 → v0.29.14 (missing `vertexBuffers` in Linux `CreateRenderPipeline` — all GLES geometry was silently discarded, @lkmavi wgpu#215/#217)

## [0.41.8] - 2026-06-11

### Changed

- **deps:** wgpu v0.29.12 → v0.29.13 (GLES enterprise parity: GLSL version propagation, WindowBit-only EGL config tier, runtime binding fallback GL<4.2, compute barrier, lazy VAO, MSAA validation)
- **deps:** naga v0.17.13 → v0.17.14

## [0.41.7] - 2026-06-08

### Fixed

- **Wayland GLES init** (@lkmavi, #292) — renderer split into 4-phase init: `initInstance` → `createSurface` (GLES only) → `initAdapterDevice(surfaceHint)` → `configureSurface`. EGL requires surface before GL context; without surface hint, adapter had nil glCtx → crash. Follows ADR-026 universal lifecycle.
- **Wayland invisible cursor** — `SetCursor(lastCursor)` in `OnPointerEnter` callback (GLFW `wl_window.c:1322` pattern). Wayland protocol requires client to set cursor after `wl_pointer.enter`.
- **Wayland CSD seat timing** — `wl_seat` added to `WaitForGlobals` required list + extra `display.Roundtrip()` for optional late globals. Fixes intermittent "wl_seat not available" in CSD pointer setup.
- **Wayland CSD hit-test priority** (@lkmavi) — control buttons (close/max/min) now take priority over resize grips at top edge (GNOME/libadwaita pattern).
- **Wayland fallback onDraw** — windows without `OnDraw` callback get `Clear(0,0,0,1)` fallback so compositor receives first buffer commit and shows the window.
- **KDE Plasma Wayland AppMenu** (@lkmavi) — `org_kde_kwin_appmenu` protocol: `set_address` binds D-Bus dbusmenu service to wl_surface. D-Bus `RegisterWindow` alone insufficient on KDE Wayland.
- **D-Bus RegisterWindow flags** (@lkmavi) — flags changed from `NO_REPLY_EXPECTED` to `0` so registrar sends reply for logging. winID kept as 0 on Wayland (KDE matches by sender PID).
- **File dialog key repeat** (@lkmavi) — `cancelAllKeyRepeat()` before blocking dialog prevents accumulated repeats after close.

### Changed

- **deps:** wgpu v0.29.9 → v0.29.12 (GLES Linux FFI pointer convention fix — 30+ GL calls corrected, EGL surfaceless/pbuffer, Wayland nativeDisplay fallback, @lkmavi wgpu#210/#213)

## [0.41.6] - 2026-06-07

### Fixed

- **Window creation: hidden-then-show pattern** — windows are now created hidden and shown only after GPU initialization completes. Eliminates three compounding Win32 bugs:
  - `WM_SETFOCUS` lost during `CreateWindowExW` (window handle not registered yet — [Raymond Chen: "Saving the window handle too late"](https://devblogs.microsoft.com/oldnewthing/20191014-00/?p=102992))
  - Black flash from `BLACK_BRUSH` background visible during GPU adapter/device init
  - `ShowWindow(SW_SHOWNORMAL)` on already-visible window was a no-op for focus
- **Win32: GLFW/Ebiten focus pattern** — `ShowWindow(SW_SHOWNA)` + `BringWindowToTop` + `SetForegroundWindow` + `SetFocus` after handle registration. Matches GLFW, Ebiten, SDL3, winit, Flutter.
- **All platforms unified** — `Show()` added to internal `PlatformWindow` interface. Windows: deferred show + explicit focus. macOS: `Show()` extracted from `CreateWindow`. X11: `MapWindow` deferred from `Init()`. Wayland/Browser: no-op (compositor controls visibility).

- **Wayland SIGSEGV fix (#292)** — `wl_data_device.data_offer` event created proxy with `interface=NULL` because `wl_message.types` array was all-NULL. libwayland's `create_proxies()` read `types[0]=NULL` → proxy with NULL interface → SIGSEGV at `proxy->object.interface->event_count` (offset 0x18). Fix: `dataOfferTypes[0]` points to `wl_data_offer` interface. Root cause found after 30+ research agents, WAYLAND_DEBUG tracing, strace analysis, and libwayland source audit.

### Changed

- **deps:** wgpu v0.29.4 → v0.29.9 (fence ordering, Fence.Signal error, Wayland eager init, display wrapper pattern, SHM triple-buffer freeze fix)

## [0.41.4] - 2026-06-05

### Fixed

- **Wayland Vulkan: app event queue separation** (ADR-041 Phase 4, #292) — moved all app Wayland objects (compositor, surface, xdg_*, input) to a custom `wl_event_queue`. Default queue left for Mesa Vulkan WSI. `DispatchDefaultQueue` now uses `wl_display_prepare_read_queue` + `wl_display_dispatch_queue_pending` on the app queue only. Prevents our dispatch from firing Mesa's internal `wl_buffer.release` callbacks. Enterprise pattern from GLFW/SDL3.
- **Wayland CSD thread safety** — `DispatchCSDEvents()` now holds `displayMu` to serialize CSD `wl_display_flush` with render thread Vulkan WSI calls.

### Changed

- **deps:** wgpu v0.29.1 → v0.29.4 (Wayland GLES wl_egl_window + Software wl_shm present + VK_ERROR_SURFACE_LOST handling), goffi v0.5.2 → v0.5.3

## [0.41.3] - 2026-06-05

### Fixed

- **Wayland SIGSEGV in vkQueuePresentKHR** (ADR-041, #292) — two fixes:
  - **Phase 1: Configure gate** — blocking `WaitForConfigure()` loop matching SDL3/winit pattern. xdg-shell spec requires `xdg_surface.configure` before first buffer attach. Loops roundtrips until received (bounded, 50 iterations max).
  - **Phase 2: Display thread safety** — `displayMu` mutex serializes `wl_display` access between main thread (event dispatch) and render thread (Vulkan WSI present/acquire). `DisplayLocker` optional interface via type assertion — no-op on X11/Windows/macOS/WASM.
  - Fixes crash on all Wayland compositors (GNOME, KDE, Sway) with any GPU vendor.

## [0.41.2] - 2026-06-03

### Fixed

- **D-Bus flag bug** — `NO_REPLY_EXPECTED` was `0x02` (`NO_AUTO_START`), now correct `0x01`. Wrong flag could prevent AppMenu registrar from starting on socket-activated desktop environments.
- **DRY refactor** — `dbusAssembleMsg` extracted as shared function in `dbus_linux.go`, eliminates duplication between file dialog and menu D-Bus code.
- **`stopCh` shutdown logging** — `serve()` now distinguishes intentional shutdown from unexpected connection loss via `select` on `stopCh`.

## [0.41.1] - 2026-06-03

### Added

- **Linux D-Bus AppMenu** (ADR-040 Phase 2, #282, @lkmavi) — native menu bar for KDE Plasma / Unity via `com.canonical.AppMenu.Registrar` + `com.canonical.dbusmenu`. Hand-written D-Bus server: GetLayout, Event/EventGroup dispatch, LayoutUpdated + ItemsPropertiesUpdated (smart signal routing for disabled-only changes). Tested on Fedora 44 ARM (dbus-broker). ~800 LOC + 1070 LOC tests (60 tests). **Native menus now work on all platforms.**

### Fixed

- **D-Bus error handling** — RegisterWindow reply now tracked (serial matching) with Info-level log on registrar rejection. Three silent `_ =` write discards replaced with `logger().Debug`. Dead `stopCh` field removed from `linuxMenuState`.
- **D-Bus wire protocol** — `ErrorName` header field (code 4) now parsed in `dbusMsg` for proper METHOD_ERROR diagnostics.

## [0.41.0] - 2026-06-01

### Added

- **Win32 native menu bar** (ADR-040 Phase 1, #282, @lkmavi) — `HMENU` via user32.dll, `WM_COMMAND` dispatch, thread-safe rebuild via `WM_APP+1`. Supports submenus, separators, disabled items, `RoleQuit` with proper ADR-026 lifecycle. Command IDs from 0x1000 (no systray collision). ~200 LOC + 370 LOC tests (19 tests).

### Fixed

- **Menu lint cleanup** — `sync.Map.Clear()` (Go 1.23+), gocritic truncateCmp fix in tests, uint16 limit comment.

## [0.40.2] - 2026-05-31

### Added

- **Linux file dialogs** (ADR-036 Phase 2, #241, @lkmavi) — xdg-desktop-portal D-Bus client (hand-written wire protocol, SASL EXTERNAL auth, ~1400 LOC) with zenity/kdialog subprocess fallback. Tested on X11 + Wayland (Ubuntu 26.04). D-Bus wire protocol extracted to `dbus_linux.go` for ADR-040 reuse. File dialogs now work on all three platforms.

### Fixed

- **Browser/WASM build** — added missing `SetAppName`, `ShowOpenFileDialog`, `ShowSaveFileDialog` stubs to `browserPlatform`.

## [0.40.1] - 2026-05-31

### Added

- **Native file dialogs** (ADR-036 Phase 1, #241, @lkmavi) — `ShowOpenFileDialog` / `ShowSaveFileDialog` for macOS (NSOpenPanel/NSSavePanel via ObjC runtime) and Windows (IFileOpenDialog COM). Linux stubs. UTType migration for macOS 12+.

### Fixed

- **DrawTexture default clear color** (BUG-RENDERER-001, discussion #276) — default clear changed from opaque black to transparent black.

## [0.40.0] - 2026-05-27

### Removed

- **ADR-038: Rust backend moved to wgpu** — Deleted `gpu/backend/rust/` (1827 LOC), `renderer_rust.go`, `renderer_norust.go`. Rust/Native selection now handled inside wgpu via build tags (browser pattern). gogpu always uses `wgpu.CreateInstance()` — with `-tags rust`, wgpu internally routes to go-webgpu/webgpu → wgpu-native.

### Changed

- **deps:** wgpu v0.28.8 → v0.29.1 (ADR-038 triple-backend), goffi v0.5.2, x/sys v0.45.0
- **renderer:** simplified `initDevice()` — removed Rust/Native branching logic

## [0.39.3] - 2026-05-26

### Added

- **Linux clipboard** (PLAT-009, ADR-037) — `ClipboardRead` and `ClipboardWrite` now work on X11 and Wayland. Full ICCCM selection protocol on X11: SetSelectionOwner, ConvertSelection, SelectionNotify/SelectionRequest handling, TARGETS negotiation, 1s timeout with event pump. Wayland: wl_data_device_manager/source/offer/device protocol, pipe-based transfer, 5s timeout, `send`/`cancelled` event handling. Self-read optimization avoids deadlock. Writes to both CLIPBOARD and PRIMARY on X11. Two MIME types offered on Wayland: `text/plain;charset=utf-8` + `text/plain`.

### Changed

- **deps:** wgpu v0.28.7 → v0.28.8

## [0.39.2] - 2026-05-25

### Added

- **Wayland: cursor shapes via wp_cursor_shape_manager_v1** (PLAT-008, CSD-CURSOR-001) — `SetCursor` on Wayland now works. 12 cursor shapes (arrow, hand, text, crosshair, move, resize, wait, not-allowed) via the modern cursor shape protocol. CSD border subsurfaces show correct resize cursors (N/S/E/W/NW/NE/SW/SE). Shape caching with invalidation on pointer re-enter. Graceful fallback on compositors without the protocol.
- **X11: frameless window drag/resize via _NET_WM_MOVERESIZE** (#270) — `handleButtonPress` invokes `hitTestCallback` on left click. Caption → move, resize edges → WM resize. Standard EWMH protocol.

### Fixed

- **Wayland: damage_buffer before commit** (#272) — `wl_surface.damage_buffer` (opcode 9, v4+) now called before configure-time commit. Compositor receives correct damage regions.
- **Wayland: Activated state → EventFocus** (#273) — `xdg_toplevel` Activated state (4) parsed from configure states array and emitted as `EventFocus`.
- **Windows: DPI-correct MouseLeave coordinates** (#271) — `wmMouseLeave` now applies `scaleFactor()` to cached physical pixel coordinates, matching all other pointer events.
- **Focus events dispatched to UI layer** (BUG-FOCUS-001) — `EventFocus` handler now calls `eventSource.dispatchFocus()`. UI layer receives FocusGained/FocusLost callbacks.

## [0.39.1] - 2026-05-22

### Added

- **AppLifecycle enum** (ADR-026) -- `AppLifecycle` type: Idle, Running, Suspending, Suspended, Resuming. `IsActive()` method. `App.Lifecycle()` getter. Desktop: always Running after init.
- **Surface lifecycle callbacks** -- `OnSurfaceAvailable(func())`, `OnSurfaceDestroyed(func())`. Desktop: OnSurfaceAvailable fires once at init, OnSurfaceDestroyed never. Mobile (future): maps to ANativeWindow creation/destruction.
- **App lifecycle callbacks** -- `OnResumed(func())`, `OnSuspended(func())`, `OnMemoryWarning(func())`. Desktop: no-ops. Mobile (future): maps to Activity/UIApplication lifecycle.

## [0.38.0] - 2026-05-21

### Added

- **macOS system menu API** (#242, @lkmavi) -- `SetMenu()`, `GetSystemMenu()`, `MenuRole` for native macOS menu bar. Role-based item mapping (About, Preferences, Quit, Minimize, Zoom, etc.). `SetAppName()` / `WithAppName()` for menu display. Pending menu support (set before `Run()`). New `examples/menu/` demo.
- **Custom dynamic menus** (#264, @lkmavi) -- `SetCustomMenu(name, menu)` for additional menu bar entries. `NewMenuWithTitle(title)` constructor. `MenuItem.Submenu *Menu` for recursive nested menus. Insertion-order preserved via ordered slice. `NewMenu()` backward compatible (no args).

## [0.37.12] - 2026-05-21

### Fixed

- **GPUContextProvider implements PlatformProvider** (ADR-024) -- `gpuContextAdapter` delegates all 8 `PlatformProvider` methods to `App`. Fixes `ggcanvas.New()` LCD subpixel auto-detection: `provider.(gpucontext.PlatformProvider)` type assertion now succeeds. ClearType rendering works automatically without UI-layer workaround.

### Changed

- **deps:** wgpu v0.28.5 -> v0.28.6 (GLES hidden window pattern — Instance-owned GL context on hidden 1×1 HWND, Rust wgpu parity)

## [0.37.11] - 2026-05-21

### Changed

- **deps:** wgpu v0.28.3 -> v0.28.5 (indirect validation nil guard, Metal present fixes)

## [0.37.10] - 2026-05-19

### Changed

- **Wayland key repeat: timerfd replaces goroutine** (#240, @celer) -- Linux `timerfd_create` integrated into `unix.Poll` set (GLFW/winit pattern). Fixes GUI freeze during key repeat. Eliminates xkb.Handle data race. Zero goroutines, kernel-level timer precision.

## [0.37.9] - 2026-05-17

### Changed

- **deps:** wgpu v0.28.2 -> v0.28.3

## [0.37.8] - 2026-05-17

### Changed

- **deps:** wgpu v0.28.1 -> v0.28.2 (Vulkan swapchain extent diagnostic logging, ActualExtent API)

## [0.37.7] - 2026-05-17

### Fixed

- **Windows: ESC no longer force-closes window** (#254, @unxed) -- removed hardcoded `ESC = close` from platform layer. Applications receive `KeyEscape` as a normal key event and decide what to do. Matches winit/GLFW/SDL3 behavior.

## [0.37.6] - 2026-05-17

### Changed

- **Universal keysym-to-Unicode table** (ADR-034) -- replaced 70-entry hardcoded Cyrillic map with 828-entry public domain table (Markus G. Kuhn, GLFW/xkbcommon). Binary search, 3.3 KB. Covers ALL X11 scripts: Latin, Cyrillic, Arabic, Greek, Hebrew, Thai, Korean, Japanese, math, box-drawing, dead keys. `isLetter` now uses `unicode.IsLetter` instead of hardcoded ranges.

## [0.37.5] - 2026-05-17

### Fixed

- **AltGr / Level3 modifier on X11** (#233, @unxed) -- XkbSelectEvents subscribed to `XkbGroupStateMask` only (group changes). Modifier changes (AltGr press/release) were never delivered to xkbcommon. Added `XkbModifierStateMask` to subscription (SDL3/GTK4 pattern). Guillemets and all Level3 characters now work.

## [0.37.4] - 2026-05-17

### Fixed

- **X11 keyboard layout switching "sticks" on Russian** (#233, @unxed) -- two bugs in XkbStateNotify handling: (1) `lockedGroup` read as int16 but is uint8 in XCB wire format, picking up `compatState` byte as high byte; (2) decomposed baseGroup/latchedGroup/lockedGroup can produce different effective group in xkbcommon due to double-wrapping with different keymap rules. Fix: use Wayland pattern on X11 -- pass effective group (already computed by X server) as layoutLocked with zeros for base/latched. Confirmed by xkbcommon source analysis and 5 reference frameworks.

## [0.37.3] - 2026-05-17

### Fixed

- **X11 initial XKB state sync** (#233, @unxed) -- `xkb_state_new` starts at group=0, but X server may be at group=1 (Russian). Now calls `xkbGetFullState` + `UpdateMask` immediately after state creation (winit FocusIn pattern). Also fixes `handleMappingNotify` to sync full state.
- **XWayland keyboard support** (#233) -- `_XKB_RULES_NAMES` root window property unreliable under XWayland (freedesktop#612). Now detects XWayland via `QueryExtension("XWAYLAND")` (SDL3 pattern), skips RMLVO, uses system defaults. Subscribes to `XkbNewKeyboardNotify` + `XkbMapNotify` for keymap reload on layout changes.
- **Platform detection** -- warns when Wayland session detected but `WAYLAND_DISPLAY` not set (XWayland fallback).

## [0.37.2] - 2026-05-17

### Added

- **Diagnostic logging for presentation layer** (#247) -- `slog.Debug` in `PresentTexture` (texture+surface dims+scale), `drawTexturedQuad` (quad+texture dims, first 3 frames), and `resize` (old->new dimensions). For HiDPI remote debugging (gg#327).

## [0.37.1] - 2026-05-17

### Fixed

- **X11 Russian keyboard input** (#233, @unxed) -- `xkb_keymap_new_from_names(NULL)` loaded only system default layout ("us"). Now reads `_XKB_RULES_NAMES` property from X11 root window for actual RMLVO configuration (e.g., "us,ru,ru"). Zero new dependencies -- uses existing pure Go X11 protocol. Graceful fallback to system defaults if property missing.

## [0.37.0] - 2026-05-17

### Added

- **ScrollPhase + IsMomentum on ScrollEvent** (#239, ADR-032) -- `ScrollPhase` enum (None/Began/Changed/Ended/Canceled) and `IsMomentum bool` on `gpucontext.ScrollEvent`. macOS: maps NSEvent.phase and NSEvent.momentumPhase via new ObjC selectors. Enables apps to distinguish active scroll from trackpad momentum. Zero-value backward compatible. Requires gpucontext v0.19.0.

### Fixed

- **Wayland key repeat** (#240, ADR-033, @celer) -- client-side key repeat timer using `time.AfterFunc` + `time.Ticker` (winit pattern). Compositors send rate/delay via `wl_keyboard.repeat_info`, client generates repeat events. `xkb_keymap_key_repeats` check prevents modifier keys from repeating.
- **X11 spurious KeyRelease during auto-repeat** (ADR-033) -- `XkbSetDetectableAutoRepeat` called during init via Xlib FFI. Eliminates fake KeyRelease events before each repeat KeyPress (GLFW/winit pattern).

### Changed

- **deps:** gpucontext v0.18.0 -> v0.19.0 (ScrollPhase API)

## [0.36.2] - 2026-05-16

### Fixed

- **HiDPI logical window sizing** (#237, ADR-030, @unxed) -- `WithSize(800,600)` now creates 800x600 LOGICAL window (1600x1200 physical at 2x scale). Scale detected before window creation via Xft.dpi. `LogicalSize()` returns physical/scale. `PhysicalSize()` returns raw X11 geometry. Follows winit/Qt6/GTK4 consensus (5 frameworks researched).
- **Event queue memory leak** (#238, ADR-031) -- `w.events = w.events[1:]` slice leak on all platforms replaced with generic ring buffer `EventQueue[T]`. Fixed capacity 256, drops oldest on overflow (SDL3 pattern). Zero allocations after init.

## [0.36.1] - 2026-05-16

### Fixed

- **X11 Russian keyboard input regression** (#233, @unxed) — v0.36.0 broke multi-layout input on X11. Three root causes: (1) xkbcommon state never synced with layout group changes from XkbStateNotify — now extracts all 6 fields (baseMods, latchedMods, lockedMods, baseGroup, latchedGroup, lockedGroup) and calls `UpdateMask` (winit/Qt6 pattern); (2) `xkb_state_update_key` used instead of server-driven `xkb_state_update_mask` — removed, state now driven entirely by XkbStateNotify events; (3) xkbcommon path blocked manual KeycodeToKeysymGroup fallback — added cascading fallback (xkbcommon → manual keysym lookup with group-aware resolution).

### Changed

- **`UpdateMask` signature** — expanded from 4 to 6 parameters matching `xkb_state_update_mask` exactly: `(modsDepressed, modsLatched, modsLocked, layoutDepressed, layoutLatched, layoutLocked)`.

## [0.36.0] - 2026-05-16

### Added

- **Unified XKB text input** (#233, ADR-029) — shared `internal/platform/xkb/` package used by both X11 and Wayland. 15 xkbcommon FFI bindings via goffi. AltGr/ISO_Level3_Shift produces correct characters on all European/international keyboard layouts (guillemets «», @, {, }, € etc). System default keymap via `xkb_keymap_new_from_names` on X11. `ModsIndices` for named modifier resolution (winit pattern). `KeyWithoutModifiers` for shortcut matching (level 0 keysym). Graceful fallback to manual keysym lookup if xkbcommon unavailable. 297 lines of tests.

### Fixed

- **AltGr key combos produced no text on Linux** (#233, @unxed) — naive modifier filter `mods&(Ctrl|Alt|Super)==0` blocked text when AltGr was detected (AltGr maps to Mod1/Alt on most XKB configurations). Filter replaced with `r >= 32` control character check (GLFW pattern). On X11, manual `KeycodeToKeysymGroup` only handled 2 levels (base+Shift), missing Level 3 (AltGr) and Level 4 (Shift+AltGr) entirely — now uses xkbcommon `xkb_state_key_get_utf8` which handles all 4 levels correctly.

### Changed

- **Refactored xkbcommon bindings** — moved from `wayland/xkbcommon.go` (Wayland-only, 366 lines) to shared `internal/platform/xkb/` package (779 lines). Wayland wrapper reduced to thin type alias + `LoadXKBCommon()` delegate. No behavioral change for existing Wayland keyboard support.

## [0.35.0] - 2026-05-15

### Added

- **Browser/WASM platform support** (#70) — `GOOS=js GOARCH=wasm go build`. Full browser PlatformManager/PlatformWindow backed by HTML `<canvas>`. DOM event listeners (keyboard, pointer, wheel, resize). CSS cursor mapping, DPI-aware PrepareFrame, DarkMode/ReduceMotion/HighContrast via `matchMedia`. Fullscreen API. Canvas auto-creation. Graceful audio no-op stubs.

### Fixed

- **X11 keyboard layout: XKB constant was wrong** (#227, @unxed) — `XkbStateMask` was `0x0001` (NewKeyboardNotifyMask) instead of `0x0004` (StateNotifyMask). X server never subscribed us to group changes. Also extract group from bits 13-14 of KeyEvent.state (winit pattern, zero cost).

### Changed

- **deps:** wgpu v0.27.5 → v0.28.1 (Browser WebGPU backend + API compatibility stubs)
- **Renderer refactor:** `initRust()` moved to build-tagged `renderer_rust.go`, `wgpu/hal` import removed from shared `renderer.go`. Enables WASM builds.

## [0.34.8] - 2026-05-15

### Added

- **Wayland keyboard layout support** (#227, FEAT-INPUT-020 Phase 2) — `xkbcommon.so.0` loaded via goffi for keymap parsing and key-to-UTF8 conversion. `OnKeyboardKeymap` parses compositor keymap, `OnKeyboardModifiers` tracks layout group, `OnKeyboardKey` uses `xkb_state_key_get_utf8` for correct characters. Graceful fallback to English-only `evdevKeycodeToRune` if xkbcommon unavailable. 17 new tests.

### Fixed

- **X11 keyboard layout switching not detected at runtime** (#227, @paulie-g) — `XkbSelectEvents` wire format had `selectAll=XkbStateMask` which caused per-event detail pair to be misinterpreted by the server. Fix: `selectAll=0`, rely on explicit per-event details (GLFW/SDL3 pattern). Added `MappingNotify` → `XkbGetState` fallback for X servers that don't send `XkbStateNotify` on layout switch (SDL3 pattern).

## [0.34.7] - 2026-05-14

### Added

- **Multi-keyboard layout support on X11** (#227, ADR-027, @unxed) — XKB extension protocol for keyboard group tracking. `KeycodeToKeysymGroup` with group-aware keysym lookup. `KeysymToRune` with full legacy Cyrillic keysym→Unicode table (70 entries: Russian, Ukrainian, Belarusian). `isLetter` extended for Cyrillic. Graceful fallback when XKB unavailable (group=0). 27 tests.

## [0.34.6] - 2026-05-14

### Fixed

- **Frameless window hit test callback lost before Run()** — `SetHitTestCallback` registered before `Run()` was silently dropped because `platWindow` was nil. Callback now stored on `App` and applied when platform window is created. Same deferred pattern as `EventSource` (v0.32.2). Fixes drag/resize in frameless windows when callback is registered in UI framework init.

### Changed

- **deps:** wgpu v0.27.4 → v0.27.5 (defensive NULL handle guards in TransitionTextures/Buffers)

## [0.34.4] - 2026-05-13

### Added

- **macOS window delegate** (#213, ADR-022 Phase 2, @lkmavi) — `GoGPUWindowDelegate` with `windowShouldClose:` for native close event detection. Per-window `darwinPlatformWindow` owns `*darwin.Window` directly. Multi-window `PollEvents` iterates all windows. `PlatformWindowCloser` optional interface (type assertion, no interface expansion). `safeOnClose` panic recovery. `setDelegate:nil` cleanup in `Destroy()`. 13 tests.

### Fixed

- **macOS TextField text corruption** (ui#101 Thread H, @AnyCPU) — `dispatchCharFromEvent` now stops at null terminator and filters macOS PUA function-key sentinels (U+F700-U+F8FF). Previously, arrow keys, F-keys, and Delete were passed as text characters. Same pattern as SDL/GLFW/winit.
- **Linux EventClose missing WindowID** — X11 and Wayland `EventClose` events now include `WindowID`. Previously all close events had `WindowID=0`, which broke `windowCloseEvent` routing after PR #222 removed the zero-ID fallback. Pre-existing bug, now fixed on both X11 (1 location) and Wayland (4 locations).

### Changed

- **deps:** wgpu v0.27.3 → v0.27.4 (goffi v0.5.1 — struct ABI fix for macOS Intel, XMM return registers)

## [0.34.3] - 2026-05-11

### Changed

- **deps:** wgpu v0.27.2 → v0.27.3

## [0.34.2] - 2026-05-11

### Fixed

- **Window close lifecycle** (#213, ADR-022, @lkmavi) — `SetOnClose(func() bool)` now wired into `classifyEvent` for close rejection (e.g. "Save changes?" dialog). ID pool in `windowManager` for reuse of freed window IDs in long-running tabbed apps. `OnAnyWindowClosed(func(WindowID))` app-level observer. `InternalWindowID` type for compile-time safety between internal and platform IDs.

## [0.34.1] - 2026-05-10

### Changed

- **deps:** wgpu v0.27.1 → v0.27.2

## [0.34.0] - 2026-05-09

### Added

- **`sound/` subpackage** (ADR-025) — platform system sounds for UI feedback. `sound.Play(sound.Click)` plays OS-native sounds asynchronously. Windows: winmm.dll `PlaySoundW` with registry sound scheme. macOS: NSSound via goffi. Linux: canberra-gtk-play with paplay/pw-play/aplay fallback. Zero CGO. Debounce (50ms per sound type). Disabled by default (`SetEnabled(true)` to activate). 5 system sounds (Click, Alert, Error, Warning, Success). 9 tests.
- **`examples/sound_demo`** — demonstrates all 5 system sounds.

## [0.33.0] - 2026-05-09

### Added

- **SubpixelLayout detection** (ADR-024) — auto-detect display subpixel arrangement for LCD/ClearType font rendering. Windows: SystemParametersInfo + Avalon.Graphics registry (Qt6 pattern). macOS: SubpixelNone (dead since Mojave). Linux X11: Xft.rgba from X resources + HiDPI check. Linux Wayland: fontconfig XML + HiDPI env vars. 27+ tests across all platforms. Zero CGO.

### Changed

- **deps:** gpucontext v0.17.0 → v0.18.0 (SubpixelLayout on PlatformProvider)

## [0.32.3] - 2026-05-08

### Added

- **Three-mode render loop** (ADR-023) — `StartAnimation()` no longer forces OnDraw every VSync. Three modes: IDLE (WaitEvents blocks, 0% CPU), ANIMATING (loop active, onUpdate every tick, OnDraw only on `RequestRedraw()`), CONTINUOUS (`WithContinuousRender(true)`, OnDraw every VSync for games). UI spinner: 10% GPU → <1%. Games unchanged. Researched 7 enterprise frameworks (winit, Qt6, Flutter, Gio, Ebiten, SDL3, Chrome).
- **Lazy swapchain acquire** (FEAT-SKIP-PRESENT-001) — `beginFrame` (swapchain acquire) deferred until first draw call via `ensureFrameStarted()`. If `OnDraw` produces no GPU work, no swapchain acquire or present. Defense in depth safety net for three-mode loop. 8 tests.

### Changed

- **deps:** wgpu v0.27.0 → v0.27.1 (ARCH-001, coverage, panic→error), naga v0.17.11 → v0.17.13 (transitive), golang.org/x/sys v0.43.0 → v0.44.0

## [0.32.2] - 2026-05-07

### Fixed

- **EventSource callbacks lost after Run()** — `Run()` unconditionally created a new `eventSourceAdapter`, discarding callbacks that UI frameworks registered via `EventSource()` before `Run()`. Same pattern affected `inputState`. Fixed: `Run()` now uses lazy init (`if nil`) consistent with `EventSource()` and `Input()` getters. Single initialization owner, no overwrites. Regression tests added.

## [0.32.1] - 2026-05-07

### Fixed

- **Multi-window: secondary windows receive no input events** ([#210](https://github.com/gogpu/gogpu/issues/210), ADR-021, @lkmavi) — `setupInputEvents()` wired keyboard/pointer/scroll/char callbacks only on the primary window. Secondary windows created via `NewWindow()` were deaf to all input. Refactored to centralized event dispatch: all input events now flow through `PollEvents()` with `WindowID` tagging (same path as close/resize/focus). Removed per-window callback registration from `PlatformWindow` interface. Matches winit, SDL3, Qt6 enterprise pattern. Researched 6 frameworks (winit, SDL3, Qt6, GTK4, GLFW, Wails 3).

### Added

- **Per-window input callbacks** — `Window.SetOnKeyPress()`, `SetOnKeyRelease()`, `SetOnTextInput()`, `SetOnPointer()`, `SetOnScroll()`. Each window can have its own input handlers. `App.EventSource()` receives events from whichever window is focused.
- **54 new tests** — centralized dispatch routing, multi-window event isolation, per-window callback setters, WindowManager operations.

## [0.32.0] - 2026-05-06

### Added

- **macOS: native system window tabbing** ([#206](https://github.com/gogpu/gogpu/issues/206), [#207](https://github.com/gogpu/gogpu/pull/207), @lkmavi) — `Config.WithTabbingMode()` and `Config.WithTabbingIdentifier()` for native macOS window tab grouping. Values match `NSWindowTabbingMode` directly (0=Automatic, 1=Preferred, 2=Disallowed). Default: `TabbingDisallowed` (GLFW/SDL3/Qt6 enterprise pattern). Researched winit, GLFW, SDL3, Qt6. No-op on Windows/Linux.
- **`GOGPU_RENDER_MODE=auto|cpu|gpu`** (ADR-020) — adapter-aware 2D render mode. `auto`: CPU rasterizer on software adapter (60 FPS vs 0.65 FPS with SPIR-V interpreter), GPU on real hardware. `cpu`: force CPU rasterizer. `gpu`: force GPU path (for shader testing). `Config.WithRenderMode()` builder.
- **`AdapterInfo()`** on gpuContextAdapter — maps wgpu `DeviceType` to gpucontext `AdapterType` (Discrete/Integrated/Software/Unknown).

### Changed

- **deps:** wgpu v0.27.0 (SPIR-V interpreter + blit fix), naga v0.17.11, gpucontext v0.17.0 (AdapterInfo)

## [0.31.1] - 2026-05-05

### Fixed

- **X11: remote display authentication failure** ([#203](https://github.com/gogpu/gogpu/issues/203), ADR-019, @sverrehu) — `.Xauthority` stores `FamilyInternet` (IPv4) addresses as raw 4 bytes, but DISPLAY parser produced ASCII string. Binary comparison always failed for remote X11 connections (`DISPLAY=192.168.0.1:0`). Fixed with libxcb `getpeername()` pattern: extract binary IP from connected socket via `net.Conn.RemoteAddr()`, match against `.Xauthority` entries using `bytes.Equal`. Added `FamilyInternet6` (IPv6) support. First Pure Go X11 library to handle `FamilyInternet` correctly — all others (jezek/xgb, BurntSushi/xgb) have the same bug.

### Changed

- **lint:** fix all goconst issues across 3 platforms — extracted string constants in `config.go`, `gpu/types/enums.go`, `internal/platform/wayland/libwayland.go`. All platforms now pass with 0 lint issues.

## [0.31.0] - 2026-05-01

### Added

- **Runtime fullscreen toggle** (FEAT-FULLSCREEN-001, ADR-018) — `App.SetFullscreen(bool)`, `App.IsFullscreen()`, `App.ToggleFullscreen()`, `Config.WithFullscreen()`. Borderless fullscreen on Windows (Chromium/GLFW pattern with WINDOWPLACEMENT save/restore), native `toggleFullScreen:` on macOS (Cocoa animation + green button), `_NET_WM_STATE_FULLSCREEN` on X11, `xdg_toplevel.set_fullscreen` on Wayland. No swapchain handling needed — existing OnResize pipeline reconfigures automatically. Researched Qt6, SDL3, GLFW, Chromium, Electron, Ebiten. Resolves [ui#88](https://github.com/gogpu/ui/issues/88) (@AgentNemo00).

### Changed

- **deps:** wgpu v0.26.10 → v0.26.12 (test coverage boost, Metal entry point fix, naga v0.17.10), gpucontext v0.15.0 → v0.16.0 (WindowChrome.SetFullscreen/IsFullscreen)

## [0.30.3] - 2026-04-30

### Fixed

- **Multi-window: deadlock on Destroy** (BUG-MW-001, ADR-017) — `windowsPlatform.Destroy()` held write lock while calling `DestroyWindow()`, which synchronously sends WM_DESTROY to `wndProc` needing read lock. Fixed: collect+remove under lock, destroy outside lock (GLFW `RemovePropW` pattern). Researched Qt6, GTK4, SDL3, winit, Chromium, GLFW, Flutter.
- **Multi-window: secondary window events lost** (BUG-MW-001, ADR-017) — `PollEvents()` dequeued events only from primary window. Secondary window close/resize/focus events were silently dropped. Fixed: unified platform event queue — all windows push to single queue, `PollEvents()` dequeues from it. Matches Qt6 (`WindowSystemEventList`), GTK4 (`GdkWin32EventSource`), SDL3 (`SDL_EventQ`), winit (`VecDeque<Event>`).
- **Mouse scroll: zero in OnUpdate** ([#199](https://github.com/gogpu/gogpu/issues/199), [#200](https://github.com/gogpu/gogpu/pull/200), @k-chimi) — `UpdateFrame()` zeroed scroll before `OnUpdate` could read it. Fixed with Ebiten-style accumulate + snapshot: `SetScroll` accumulates (`+=`), `UpdateFrame` snapshots then zeros, `Scroll()` reads snapshot. Researched SDL3, winit, Qt6, GTK4, GLFW, Ebiten.

### Added

- **Multi-stage particle simulation example** ([#198](https://github.com/gogpu/gogpu/pull/198), @snakeru) — 3 compute shaders (interactor, bouncer, renderer) + 1 render shader. Verlet integration, mass-dependent coloring, 3200 particles @ 60 FPS. Multi-step compute pipeline showcase.

### Changed

- **deps:** wgpu v0.26.8 → v0.26.10 (Validation Phase A+B: 23 P0/P1 checks, coverage 22% → 45%), naga v0.17.6 → v0.17.8

## [0.30.2] - 2026-04-29

### Added

- **macOS application menu** (FEAT-DARWIN-002, ADR-016) — standard menu bar with Quit (Cmd+Q), Hide (Cmd+H), Hide Others (Cmd+Opt+H), Show All, Minimize (Cmd+M), Zoom. Matches GLFW/SDL3/winit menu bar pattern. Resolves Cmd+Q not working ([#194](https://github.com/gogpu/gogpu/issues/194)).

## [0.30.1] - 2026-04-29

### Fixed

- **macOS: system beep on key press** (BUG-DARWIN-001, [#194](https://github.com/gogpu/gogpu/issues/194)) — registered custom `GoGPUView` NSView subclass via ObjC runtime API. Overrides `keyDown:`, `keyUp:`, `flagsChanged:`, `doCommandBySelector:` (no-op), `acceptsFirstResponder` (YES). Prevents NSBeep without breaking menu shortcuts (Cmd+Q/C/V) or window chrome. Matches Qt6, Chromium, Flutter, GTK4, winit, GLFW, SDL3 pattern (ADR-015). Graceful fallback to stock NSView if class registration fails.

### Added

- **ObjC runtime class registration API** — `AllocateClassPair`, `ClassAddMethod`, `RegisterClassPair` in `internal/platform/darwin/objc.go`. Foundation for custom NSView and future IME/NSTextInputClient support.

## [0.30.0] - 2026-04-27

### Changed

- **Event-driven frame pacing** (ADR-007) — render loop no longer renders on every platform event. Only `RequestRedraw()` (invalidation) or continuous mode triggers a frame. Resize, focus call `RequestRedraw()` explicitly; mouse moves over static UI produce zero render calls. Matches winit/Flutter/Qt pattern: handlers decide when to invalidate, render loop never guesses. `processEventsMultiThread` no longer returns bool.
- **deps:** update wgpu v0.26.8 — DX12 buffer state tracking (BUG-DX12-012), pipeline overridable constants (FEAT-COMPUTE-001), zero-init workgroup memory (FEAT-COMPUTE-002), 7 Vulkan buffer mapping fixes (BUG-VK-009)

### Fixed

- **Particles example: proper ping-pong** — restored double-buffer ping-pong pattern (compBG0/compBG1 alternation by frame parity). Removed per-frame bind group allocation and unnecessary `CopyBufferToBuffer`. Fixed resource leak: `release()` now frees `BindGroupLayout`, both `PipelineLayout`s.

## [0.29.4] - 2026-04-26

### Changed

- **deps:** update wgpu v0.26.6 — compute dispatch memory barriers (VAL-008), workgroup count validation (VAL-009), workgroup_size pipeline validation (VAL-010)

## [0.29.3] - 2026-04-25

### Changed

- **Type-safe GPU handles** (ADR-018) — `ContextRenderTarget.SurfaceView()` returns
  `gpucontext.TextureView` (opaque struct) instead of `any`. `Texture.TextureView()`
  returns `gpucontext.TextureView`. Compile-time type safety, zero `any` in surface API.
  Breaking: callers must use `.IsNil()` instead of `== nil`.
- **deps:** gpucontext v0.14.0 → v0.15.0 (type-safe TextureView/CommandEncoder handles)

## [0.29.2] - 2026-04-25

### Fixed

- **Vulkan validation error on uniform buffer** (BUG-GOGPU-UNIFORM-TRANSFER-DST-001) — `texQuadUniformBuffer` was created with `Uniform | MapWrite` but `Queue.WriteBuffer()` requires `CopyDst` for PendingWrites staging copy. Fixed to `Uniform | CopyDst`. Also removed dead `MapWrite` and `MappedAtCreation` flags (buffer was never re-mapped after creation).

### Changed

- **deps:** update wgpu v0.26.4 — Vulkan PRESENT_SRC_KHR layout transition fix (BUG-WGPU-VK-006), per-image layout tracking, fence-synchronized barrier pool

## [0.29.1] - 2026-04-25

### Changed

- **deps:** update wgpu v0.26.3 — Vulkan offscreen submit semaphore fix (BUG-WGPU-VK-005), automatic resource cleanup

## [0.29.0] - 2026-04-25

### Added

- **Damage-aware surface presentation** — `Context.SetDamageRects([]image.Rectangle)` passes dirty regions to the platform compositor, allowing it to skip recompositing unchanged pixels. Rects are in physical pixels (top-left origin), consumed after presentation. Works on all wgpu backends: Vulkan (`VK_KHR_incremental_present`), DX12 (`Present1` + dirty rects), GLES (`eglSwapBuffersWithDamageKHR`), Software (partial `BitBlt`/`XPutImage`). `ContextRenderTarget.SetDamageRects()` adapter for ggcanvas integration. ADR-013.
- **`Texture.TextureView()`** — returns `gpucontext.TextureView` for duck-typed access from packages that cannot import gogpu (e.g., gg/ggcanvas uses Go structural typing to call this method without import cycle).

### Changed

- **deps:** update wgpu v0.26.2 — damage-aware `PresentWithDamage` API, automatic Buffer/BindGroup cleanup via `runtime.AddCleanup`, zero-alloc WriteBuffer batching

## [0.28.1] - 2026-04-23

### Added

- **EventFocus** — window focus/blur events on all 4 platforms for multi-window VSync strategy (ADR-010). Win32: `WM_SETFOCUS`/`WM_KILLFOCUS`. X11: `FocusIn`/`FocusOut` with `NotifyPointer`/`NotifyNormal` filtering. Wayland: `keyboard_enter`/`keyboard_leave`. macOS: `IsKeyWindow()` polling. Events carry `WindowID` for multi-window routing. `WindowManager.setFocus()` wired on focus gain. (FEAT-MW-FOCUS-001)
- **WindowID on all Win32 events** — `EventClose`, `EventResize` now include `WindowID` for proper multi-window event routing

## [0.28.0] - 2026-04-23

### Added

- **Multi-window support** — `App.NewWindow(config)` creates additional windows, each with its own GPU surface, swapchain, and per-window callbacks (`SetOnDraw`, `SetOnResize`, `SetOnClose`). Shared GPU device across all windows (one Instance/Adapter/Device, N Surfaces). Multi-window frame loop renders all visible windows per tick. Secondary windows use VSync=false to prevent N × VBlank delay (ADR-010). Verified with two-window demo on Win32 Vulkan.
- **PlatformManager / PlatformWindow interfaces** — process-level operations (`Init`, `CreateWindow`, `PollEvents`, `WaitEvents`, clipboard, system preferences) separated from per-window operations (`GetHandle`, size/scale queries, cursor, input callbacks, lifecycle). Win32 has native implementation with Init()/CreateWindow() split. All platforms implement PlatformManager directly.
- **WindowID** — monotonic `uint32` identifier for each window (SDL3 pattern). Zero is invalid. Assigned by `PlatformManager.CreateWindow()`.
- **WindowManager** — tracks all open windows with `map[WindowID]*Window` + insertion order slice for deterministic render iteration. `App.PrimaryWindow()`, `App.WindowCount()`.
- **Renderer split** — shared GPU state (instance, adapter, device, pipelines, caches) separated from per-window state (`windowSurface`: surface, format, dimensions, frame/clear state). `activeSurface()` pattern for multi-window draw dispatch.
- **examples/multiwindow/** — two-window demo (primary blue, secondary red)

### Removed

- **`Platform` interface** — replaced by `PlatformManager` + `PlatformWindow`. No backward compatibility layers.
- **`platform.New()`** — replaced by `platform.NewManager()`.
- **`window/` package** — dead code (zero imports, all TODO stubs). Removed entirely.
- **Adapter layers** — `legacyPlatformAdapter`, `platformManagerAdapter`, `platformWindowAdapter`, `WrapAsLegacy()` all deleted.

### Changed

- **Dependencies:** wgpu v0.25.3 → v0.25.4, naga v0.17.4 → v0.17.5

## [0.27.3] - 2026-04-23

### Changed

- **Dependencies:** wgpu v0.25.2 → v0.25.3

## [0.27.2] - 2026-04-23

### Changed

- **Dependencies:** wgpu v0.25.1 → v0.25.2, gpucontext v0.12.0 → v0.14.0 (TextureRegionUpdater + TextureView type token), gputypes v0.4.0 → v0.5.0 (BREAKING: PrimitiveState zero value = WebGPU spec default, `*Undefined` constants removed)

## [0.27.1] - 2026-04-21

### Added

- **Adapter power preference** — `Config.PowerPreference` controls GPU selection on dual-GPU systems (laptops with integrated + discrete). `WithPowerPreference()` builder + `GOGPU_POWER_PREFERENCE` env var (`low`/`high`). Default `None` preserves existing behavior. (#176)
- **Wayland pointer lock** — `SetCursorMode()` now works on Wayland via `zwp_pointer_constraints_v1` + `zwp_relative_pointer_v1` protocols. Locked mode hides cursor and delivers relative deltas (`PointerEvent.DeltaX/DeltaY`). Confined mode restricts cursor to surface. Persistent lifetime (auto-relock on focus regain). Graceful degradation if compositor doesn't support the protocols. Completes v0.27.0 platform parity for pointer lock (Win32 + X11 + Wayland). (#175)

### Fixed

- **X11 event loop:** fixed dual-poller race that blocked resize/close events with `ContinuousRender(false)`. Root cause: `unix.Poll()` on dup'd fd competed with Go runtime netpoller on original `net.Conn` fd. Replaced with channel-based wait using `PollEventTimeout` through Go's single runtime poller. (#178)
- **macOS software backend:** added `setNeedsDisplay:` calls after `setContents:` in `BlitPixels` — per Apple docs, Core Animation requires explicit display trigger after setting layer contents. Without this, the window stayed blank until an external recomposite event. (#172)
- **Software backend:** removed redundant `blitSoftwareFramebuffer()` call in `EndFrame()` — was causing flicker and ~12% CPU overhead at fullscreen. `surface.Present()` already handles GDI blit via SurfaceTexture buffer.

### Changed

- **Dependencies:** wgpu v0.24.4 → v0.25.1, naga v0.17.4 (indirect), gpucontext v0.12.0 (CursorMode), golang.org/x/sys v0.43.0
- **Cleanup:** removed dead test files in `tmp/` that caused `go build ./...` failure (multiple `main` declarations) and incorrectly pulled `naga` as a direct dependency

## [0.27.0] - 2026-04-09

### Added

- **Mouse grab / pointer lock** — `App.SetCursorMode()` with three modes matching SDL:
  - `CursorModeLocked` — hidden cursor, confined to window, relative deltas in PointerEvent.DeltaX/DeltaY
    (SDL `SDL_SetRelativeMouseMode` parity). Uses warp-to-center pattern on Win32 and X11.
  - `CursorModeConfined` — visible cursor, confined to window bounds
    (SDL `SDL_SetWindowMouseGrab` parity). Win32 `ClipCursor`, X11 `XGrabPointer` confine_to.
  - `CursorModeNormal` — default behavior
  - Focus loss auto-releases grab, focus gain re-applies
  - Window resize updates clip rect
  - macOS and Wayland: stubs (implementation after deep research)
  (#173, requested by @darkliquid for ironwail-go Quake engine)

## [0.26.4] - 2026-04-08

### Changed

- **Particles example:** orbital dynamics (stable orbits, 1/r³ gravity), periodic FPS counter,
  soft boundary reflection. Tested 43800+ frames at 60 FPS.
- **Dependencies:** wgpu v0.24.2 → v0.24.4 (software backend enterprise Present via GDI,
  core routing for software surface, GLES X11 display use-after-close fix, adapter logging)

## [0.26.3] - 2026-04-07

### Changed

- **Dependencies:** wgpu v0.24.1 → v0.24.2 (Metal SetBindGroup cross-group slot fix — SDF shapes now render on Metal)

## [0.26.2] - 2026-04-07

### Changed

- **Dependencies:** wgpu v0.23.9 → v0.24.1 (Metal texture flicker fix, DX12 encoder pool,
  HEAP_TYPE_CUSTOM, unified encoder lifecycle), naga v0.16.6 → v0.17.0 (DXIL backend)

## [0.26.1] - 2026-04-05

### Fixed

- **Wayland CSD resize** — Complete CSD resize overhaul:
  - Interactive edge resize works correctly (no jump on first click)
  - Maximize: title bar at (0,0) inside window, borders destroyed to clear
    WSLg ghost pixels. Content fills screen below title bar.
  - Restore: borders recreated, title bar returns to normal position.
  - `set_window_geometry` = content area (0,0), no negative origin (WSLg compat).
  - (BUG-CSD-001, BUG-WAYLAND-001)
- **Wayland PollEvents queue pattern** — Replaced `closeEmitted`/`hasResize` flags
  with event queue (same architecture as X11 and Windows platforms).
  Events from Wayland callbacks are queued, PollEvents dequeues one at a time.

### Added

- **Programmatic DPI awareness** — Windows apps are now automatically DPI-aware
  without requiring a manifest file. Uses `SetProcessDpiAwarenessContext`
  (PerMonitorV2, Win10 1703+) with fallback to `SetProcessDPIAware` (Vista+).
  Fixes blurry text on high-DPI displays (200%+). Mouse coordinates converted
  from physical to logical pixels for correct hit-testing on high-DPI.
  (TASK-GOGPU-DPI-001, BUG-GOGPU-DPI-001)

### Changed (Dependencies)

- **wgpu** v0.23.0 → **v0.23.9** (GLES ADJUST_COORDINATE_SPACE, DX12 deferred resource destruction, DRED diagnostics, shader cache, Vulkan validation fixes)
- **naga** v0.15.0 → **v0.16.6** (HLSL 72/72, SPIR-V 164/164, ForceLoopBounding, zero-init loop 330× faster FXC, GLSL zero-init loop)
- **gputypes** v0.3.0 → **v0.4.0** (new vertex format constants, blend constant type)

## [0.26.0] - 2026-03-31

### Added

- **GPU particles example** — Compute + render in one window. 4096 particles
  simulated on GPU, rendered directly from compute buffer (zero CPU readback).
- **GOGPU_LOG env var** — Auto-initialize slog logger from environment variable.
  `GOGPU_LOG=debug|info|warn|error` — no code changes needed.
- **Wayland CSD (client-side decorations)** — Title bar with bitmap font title text,
  close/minimize/maximize/restore buttons with hover highlights. Activates
  automatically when `zxdg_decoration_manager_v1` unavailable. SHM subsurfaces
  via libwayland-client, resize on `xdg_toplevel.configure`. (FEAT-GOGPU-001)
- **Wayland single connection architecture** — Eliminated dual connection
  (Pure Go wire + C libwayland). All Wayland operations through single
  libwayland-client connection via goffi. Input (pointer, keyboard, touch)
  via goffi callbacks. Fixes zero-input on ALL Wayland compositors.
  (BUG-GOGPU-002, fixes gogpu#157, ui#64)
- **TextureCreator on ContextRenderTarget** — Enables universal rendering path
  (CPU pixmap → GPU texture → present) for CPU-only adapters.
- **`Config.WithVSync()`** — Builder method for VSync configuration.
- **Present mode fallback chain** — Capability-based selection:
  VSync on → FifoRelaxed → Fifo, VSync off → Immediate → Mailbox → Fifo.
  Queries driver via `Adapter.GetSurfaceCapabilities()`.
  Follows Rust wgpu `AutoVsync`/`AutoNoVsync` pattern.
- **BlitPixels on macOS and Linux X11** — Software backend pixel blitting.
- **Platform stubs** — macOS + Linux: ScaleFactor, PrepareFrame, PhysicalSize.
- **X11 DPI + Wayland scale factor** — Xft.dpi, wl_output.scale, env fallback.

### Fixed

- **PresentTexture error handling** — Returns error on nil/wrong type instead of
  silent nil. Fixes black screen on CPU adapters (llvmpipe, SwiftShader).
- **X11/macOS window close** — Rewritten PollEvents to queue pattern, fixes
  infinite EventClose loop (#129).
- **X11 poll timing** — Increased deadline from 1μs to 1ms to prevent missed events.
- **Wayland close** — PollEvents no longer returns EventClose infinitely
  (closeEmitted flag). Flush + roundtrip on disconnect for clean compositor cleanup.

### Changed

- **Enterprise fence architecture** — Replaced `FencePool` (per-submission VkFence)
  with `SubmissionTracker` (tracks by submission index from wgpu HAL). No more
  application-level fence management — HAL owns all fences internally. Eliminates
  double `vkQueueSubmit` on binary fence path. (BUG-GOGPU-004, fixes ui#66)
- **deps: wgpu v0.22.2 → v0.23.0** — Enterprise fence architecture, naga v0.15.0,
  GetSurfaceCapabilities
- **deps: naga v0.14.8 → v0.15.0** — Full Rust parity: IR 144/144, SPIR-V 87/87,
  MSL 91/91, HLSL 58/58, GLSL 68/68
- **deps: goffi v0.5.0** — Windows ARM64 / Snapdragon X support
- **deps: webgpu v0.4.3** — Rust FFI backend update
- **deps: gpucontext v0.11.0** — WindowChrome interface

### Known Issues

- Wayland CSD: border subsurface artifacts visible after maximize on WSLg
  (compositor doesn't remove old pixels on subsurface destroy)

## [0.25.1] - 2026-03-25

### Added

- **X11 DPI reading** — `ScaleFactor()` reads `Xft.dpi` from RESOURCE_MANAGER,
  fallback to screen physical dimensions. No longer hardcoded 1.0.
- **Wayland scale factor** — binds `wl_output`, handles scale event, tracks
  per-output scale via surface enter/leave. Env var fallback (GDK_SCALE, QT_SCALE_FACTOR).
- **macOS platform stubs implemented** — ClipboardRead/Write (NSPasteboard),
  SetCursor (12 shapes via NSCursor), DarkMode (NSAppearance),
  ReduceMotion/HighContrast (NSWorkspace accessibility).
- **Linux platform stubs implemented** — DarkMode/HighContrast (GTK_THEME),
  FontScale (GDK_DPI_SCALE), ReduceMotion (GTK_ENABLE_ANIMATIONS),
  X11 SetCursor (CreateGlyphCursor with cursor caching).
- **BlitPixels on macOS** — CoreGraphics CGBitmapContext → CALayer.setContents.
- **BlitPixels on Linux X11** — PutImage with RGBA→BGRA conversion and
  automatic row-strip chunking for >64KB images.

## [0.25.0] - 2026-03-21

### Added

- **Frameless window support** — `Config.Frameless` + `WithFrameless()` builder.
  `App` implements `gpucontext.WindowChrome` (SetFrameless, SetHitTestCallback,
  Minimize, Maximize, IsMaximized, Close). Platform support:
  - **Windows**: JBR approach — WS_OVERLAPPEDWINDOW + WM_NCCALCSIZE (top only) +
    WM_NCACTIVATE + DwmExtendFrameIntoClientArea + DwmFlush sync + BLACK_BRUSH
  - **macOS**: NSWindowStyleMaskBorderless + SetStyleMask
  - **X11**: _MOTIF_WM_HINTS borderless
  - **Wayland**: zxdg_decoration_manager client-side mode

- **`SyncFrame()` platform method** — DwmFlush during modal resize for smoother content

- **`WM_DPICHANGED` handler** — Multi-monitor DPI transitions with SetWindowPos
  to suggested rect

- **`Config.VSync` honored** — PresentModeFifo (VSync on) or PresentModeImmediate
  (VSync off). Previously hardcoded to Fifo.

### Fixed

- **WM_MOUSEWHEEL screen→client coords** — ScreenToClient conversion for scroll events
- **Mouse capture for drag tracking** — SetCapture/ReleaseCapture on button press/release
- **System caption flash on focus loss** — WM_NCACTIVATE + InvalidateRect
- **Delta time clamped after idle** — Max 66ms to prevent animation jumps

### Testing

- **config.go**: 19 subtests (DefaultConfig, builders, env vars, immutability)
- **fence_pool.go**: 22 subtests (acquire/release/reuse, error propagation, concurrency)
- **context.go**: 14 new tests (DPI scales, aspect ratio, surface size, typed-nil safety)
- **window_chrome**: 37 tests (interface, nil-safety, delegation, hit test regions)

## [0.24.5] - 2026-03-18

### Fixed

- **`SetLogger` now propagates to all subsystems** — a single `gogpu.SetLogger()` call
  enables logging across the entire stack (platform + wgpu). Previously each subsystem
  had an isolated logger that was only set during `NewApp()`, so calling `SetLogger`
  before or after `NewApp` had no effect on platform/GPU logging. (#149)

### Testing

- **Test coverage for awesome-go submission** — enterprise-grade tests for app lifecycle,
  texture management, event dispatch, context adapters, config builder, shader helpers.
  Codecov ignore updated to exclude untestable GPU/platform code (renderer.go,
  gpu/backend/native, internal/thread). Effective coverage 80%+ on testable code.

## [0.24.4] - 2026-03-16

### Added

- **`GOGPU_GRAPHICS_API` environment variable** — Select backend without code changes:
  `vulkan`, `dx12`, `metal`, `gles`, `software` (+ short aliases `vk`, `d3d12`, `gl`, `sw`, `cpu`).
  `WithGraphicsAPI()` in code takes precedence.

- **`Context.PresentTexture(tex)`** — Draws a texture filling the entire surface.
  Universal path for presenting pre-rendered content on any backend including software.

- **`Context.RenderTarget()`** — Adapter satisfying `ggcanvas.RenderTarget` interface
  for universal backend-agnostic canvas rendering.

- **Renderer passes `CompatibleSurface` in `RequestAdapter`** — GLES backends
  enumerate adapters using the surface's GL context (WebGPU spec pattern).

### Dependencies

- wgpu v0.21.2 → v0.21.3 (GLES/DX12/software fixes, naga v0.14.8)

## [0.24.3] - 2026-03-16

### Dependencies

- wgpu v0.21.1 → v0.21.2 (core validation layer: Binder, SetBindGroup bounds, draw-time
  compatibility, dynamic offsets, vertex/index buffer checks — fixes AMD/NVIDIA crash)

## [0.24.2] - 2026-03-15

### Fixed

- **Rust backend: adapter limits propagation** — `EnumerateAdapters` now fills
  `Capabilities.Limits` from `adapter.GetLimits()`. Previously zero limits caused
  core validation to reject all textures.

### Dependencies

- wgpu v0.21.0 → v0.21.1 (per-stage resource limit validation)

## [0.24.1] - 2026-03-15

### Fixed

- **X11/Wayland: character dispatch for Unicode text input** — Completes #138
  across all platforms. Previously only Windows and macOS dispatched characters.
  - **X11:** Character dispatch via `KeysymToString` (respects server keyboard mapping)
  - **Wayland:** `evdevKeycodeToRune` US QWERTY fallback table
  - Both skip char dispatch when Ctrl/Alt/Super held (shortcuts, not text input)

## [0.24.0] - 2026-03-15

### Added

- **Platform: SetCharCallback for Unicode text input** — New `Platform.SetCharCallback(func(rune))`
  interface method, wired to `OnTextInput()` callback in app.go. Enables non-Latin text input
  (Cyrillic, CJK, Arabic, etc.) in UI widgets.
  - **Windows:** Full implementation with WM_CHAR + WM_SYSCHAR (AltGr) + WM_UNICHAR (IME),
    UTF-16 surrogate pair decoding for emoji/supplementary characters (GLFW/Ebiten pattern)
  - **macOS:** Basic implementation via `[NSEvent characters]` UTF-8 extraction
  - Fixes [#138](https://github.com/gogpu/gogpu/issues/138)

### Changed

- **Renderer migrated from HAL direct to wgpu public API** — The renderer now uses
  `*wgpu.Device`, `*wgpu.Surface`, `*wgpu.Queue` instead of `hal.Device`, `hal.Surface`,
  `hal.Queue` directly. All GPU operations go through the wgpu public API → wgpu/core →
  wgpu/hal chain. This enables proper surface lifecycle management, PrepareFrame hooks
  for HiDPI/DPI handling, and validation at the core layer. Both native (Pure Go) and
  Rust (FFI) backends continue to work through the unified `gpu.Backend` interface.

- **FencePool migrated to wgpu types** — Uses `*wgpu.Device`, `*wgpu.Fence`,
  `*wgpu.CommandBuffer` instead of hal types. Non-blocking async submission through
  `Queue.SubmitWithFence()`.

- **Texture migrated to wgpu types** — Uses `*wgpu.Texture`, `*wgpu.TextureView`,
  `*wgpu.Sampler`. Resource cleanup through `Release()` pattern instead of
  `device.Destroy*()`.

- **Native backend creates wgpu objects** — `gpu/backend/native/` now creates
  `*wgpu.Instance` → `*wgpu.Adapter` → `*wgpu.Device` instead of hal objects directly.

- **Context.SurfaceView() returns `*wgpu.TextureView`** — Was `any`, now typed.

### Fixed

- **Rust backend: WriteBuffer/WriteTexture return type** — go-webgpu changed
  these methods to void return. Adapted wrapper to match.

### Dependencies

- wgpu v0.20.2 → v0.21.0 (three-layer public API, proper type definitions)
- gpucontext v0.9.0 → v0.10.0 (typed interfaces, HalProvider removed)
- naga v0.14.6 → v0.14.7 (MSL binding index fix)

## [0.23.3] - 2026-03-12

### Fixed

- **Wayland/Sway: SIGSEGV during Vulkan surface initialization** — the xdg_toplevel
  C interface descriptor declared `Version=6` but `EventCount=2`, missing the
  `configure_bounds` (v4) and `wm_capabilities` (v5) events. When Sway sent
  `wm_capabilities` (event opcode 3), libwayland-client could not find the event
  signature in the descriptor array, failed to deserialize the wire message, and
  broke the roundtrip. This left the `wl_surface` in an unconfigured state, causing
  `vkGetPhysicalDeviceSurfaceCapabilitiesKHR` to crash with SIGSEGV (addr=0x18).
  ([ui#45](https://github.com/gogpu/ui/issues/45))

  Fix (following GLFW v3.3 pattern — declare all v6 events, handle selectively):
  - Expanded `toplevelEvents` from 2 to 4 entries with correct wire signatures
  - Added `configure_bounds` and `wm_capabilities` event handling in Pure Go dispatch
  - Added `XdgToplevelBounds`, `XdgToplevelWmCapability*` types and public API
  - Added `HasWmCapability()` for compositor feature detection

### Added

- **xdg-shell v4/v5 event support** — `configure_bounds` (recommended window bounds
  from compositor) and `wm_capabilities` (compositor feature advertisement) events
  are now properly declared in the C interface descriptor and handled in Pure Go
  dispatch. Handlers: `SetConfigureBoundsHandler()`, `SetWmCapabilitiesHandler()`.
  Accessors: `Bounds()`, `WmCapabilities()`, `HasWmCapability()`.

### Changed

- Updated `github.com/gogpu/wgpu` v0.20.0 → v0.20.2 (WSI validation)
- Updated `golang.org/x/sys` v0.41.0 → v0.42.0

## [0.23.2] - 2026-03-11

### Fixed

- **macOS Retina: CAMetalLayer contentsScale not maintained across frames** —
  in layer-hosting mode (`setWantsLayer` + `setLayer`), macOS does not manage
  the layer and may reset `contentsScale` to 1.0 during layout passes. The
  drawable-to-screen mapping then drifts, causing progressive stretching and
  offset of rendered content on Retina displays. Now `contentsScale` is re-set
  from `BackingScaleFactor()` before every `nextDrawable` call, matching Gio's
  `displayLayer:` pattern and Skia's `resize()` approach.
  ([gg#171](https://github.com/gogpu/gg/issues/171))

## [0.23.1] - 2026-03-11

### Fixed

- **macOS Retina: CAMetalLayer frame/bounds not set** — the Metal layer was
  created with zero-sized bounds (`CGRectZero`) and never given spatial dimensions.
  In layer-hosting mode (`setWantsLayer` + `setLayer`), macOS does not automatically
  manage the layer's geometry, so the drawable-to-screen mapping was undefined.
  This caused circles to render as horizontally-stretched ellipses and content
  to appear offset on Retina displays.
  ([gg#171](https://github.com/gogpu/gg/issues/171))

  Fix (following Skia and Gio patterns):
  - Set `autoresizingMask = kCALayerWidthSizable | kCALayerHeightSizable`
    so the layer auto-resizes with the view
  - Set `contentsGravity = kCAGravityTopLeft` to prevent non-uniform stretching
  - Explicitly set layer `frame` to match content view bounds before attaching
  - Update layer frame in `Resize()` and `UpdateSize()` on window resize

## [0.23.0] - 2026-03-11

### Added

- **`App.PhysicalSize()`** — returns GPU framebuffer size in device pixels
- **`Context.FramebufferWidth()`/`FramebufferHeight()`/`FramebufferSize()`** — physical pixel dimensions for GPU rendering
- **`gpuContextAdapter` implements `gpucontext.WindowProvider`** — enables ggcanvas
  and other libraries to auto-detect HiDPI scale via standard ecosystem interface

### Changed

- **Platform API: logical/physical pixel split** — redesigned Platform interface
  to properly distinguish logical points (DIP) from physical pixels (framebuffer).
  New internal methods: `LogicalSize()`, `PhysicalSize()`, `ScaleFactor()`.
  `App.Size()` / `Context.Width()`/`Height()` now return logical dimensions.
  ([gg#171](https://github.com/gogpu/gg/issues/171),
  [gg#175](https://github.com/gogpu/gg/issues/175))
  - macOS: `Window.UpdateSize()` stores logical points (not physical pixels)
  - macOS: new `Window.FramebufferSize()` for physical pixel dimensions
  - Windows: real DPI awareness via `GetDpiForWindow()`
  - Event coordinates are now consistently in logical points on all platforms

### Fixed

- **macOS Retina race condition** — removed `surface.Resize()` from `PollEvents()`
  which ran on the main thread while the render thread operated on the wgpu surface.
  Surface reconfiguration now happens exclusively on the render thread via
  `RequestResize()`. Fixes content disappearing periodically on macOS.
  ([gg#171](https://github.com/gogpu/gg/issues/171))

## [0.22.11] - 2026-03-10

### Changed

- **Update wgpu v0.19.8 → v0.20.0** — enterprise-grade validation layer:
  core validation (30+ WebGPU spec rules), 7 typed error types with `errors.As()`,
  WebGPU deferred error pattern, HAL defense-in-depth.
- **Update gputypes v0.2.0 → v0.3.0** — `TextureUsage.ContainsUnknownBits()`.

## [0.22.10] - 2026-03-10

### Fixed

- **macOS Retina scaling** — window size, pointer coordinates, scroll deltas,
  and Metal surface drawable dimensions now correctly account for
  `backingScaleFactor` on Retina displays (2x). Previously all coordinates
  and sizes used logical points, causing half-resolution rendering and
  misaligned input on HiDPI screens.
  ([gg#171](https://github.com/gogpu/gg/issues/171))
  - `GetSize()` returns physical pixels (bounds × scaleFactor)
  - `CAMetalLayer.contentsScale` set to match backing scale factor
  - Pointer events scaled from logical points to physical pixels
  - Y-coordinate flip computed in points before scaling (correct order)
  - In-window bounds check uses physical pixel dimensions
  - Trackpad scroll deltas scaled for pixel-mode precision

### Changed

- **Update wgpu v0.19.7 → v0.19.8** — Metal buffer storage mode fix for CopyDst
  buffers on Apple Silicon + staging buffer fallback
  ([wgpu#99](https://github.com/gogpu/wgpu/pull/99),
  [gg#170](https://github.com/gogpu/gg/issues/170))

## [0.22.9] - 2026-03-07

### Changed

- **Update wgpu v0.19.6 → v0.19.7** — Queue.WriteTexture public API
  ([wgpu#95](https://github.com/gogpu/wgpu/pull/95) by [@Carmen-Shannon](https://github.com/Carmen-Shannon)),
  naga v0.14.6 MSL pass-through globals fix
  ([naga#40](https://github.com/gogpu/naga/pull/40))

## [0.22.8] - 2026-03-06

### Fixed

- **X11 input handling** — keyboard and mouse events now work under Linux X11
  ([#129](https://github.com/gogpu/gogpu/issues/129))
  - Implement non-blocking `PollEvent()` via `SetReadDeadline` (was a stub returning nil)
  - Add keyboard event handling (`KeyPress`/`KeyRelease`) with X11 keycode → evdev → `gpucontext.Key` mapping
  - Wire `SetKeyCallback` through x11Platform to x11.Platform

## [0.22.7] - 2026-03-05

### Changed

- **Update wgpu v0.19.5 → v0.19.6** — Metal MSAA resolve store action fix
  ([wgpu#94](https://github.com/gogpu/wgpu/pull/94),
  [ui#23](https://github.com/gogpu/ui/issues/23))

## [0.22.6] - 2026-03-05

### Changed

- **Update wgpu v0.19.4 → v0.19.5** — Metal vertex descriptor fix: add
  `MTLVertexDescriptor` to render pipeline creation, complete vertex format
  mapping ([wgpu#93](https://github.com/gogpu/wgpu/pull/93),
  [ui#23](https://github.com/gogpu/ui/issues/23))
- **Update naga v0.14.4 → v0.14.5**

## [0.22.5] - 2026-03-04

### Fixed

- **x86_64 macOS: SIGSEGV in GetRect** — use `objc_msgSend_stret` for NSRect (32-byte)
  struct returns on Intel Macs. The x86_64 SysV ABI requires `_stret` for struct returns
  exceeding 16 bytes; ARM64 is unaffected ([#125](https://github.com/gogpu/gogpu/issues/125))

### Changed

- **Update webgpu v0.4.1 → v0.4.2** — goffi purego compatibility fix (nofakecgo build tag),
  x/sys v0.41.0
- **Update goffi v0.4.1 → v0.4.2**

## [0.22.4] - 2026-03-02

### Changed

- **Update wgpu v0.19.3 → v0.19.4** — fix SIGSEGV on Linux/macOS for Vulkan
  functions with >6 arguments ([goffi#19](https://github.com/go-webgpu/goffi/issues/19),
  [gogpu#119](https://github.com/gogpu/gogpu/issues/119))
- **Update goffi v0.4.0 → v0.4.1** — Unix amd64 stack spill for args 7+
- **Update webgpu v0.4.0 → v0.4.1**

## [0.22.3] - 2026-03-01

### Changed

- **Update wgpu v0.19.0 → v0.19.3** — includes MSL backend fixes for Apple Silicon:
  vertex `[[stage_in]]` for struct-typed arguments, `metal::discard_fragment()` namespace
  ([naga#38](https://github.com/gogpu/naga/pull/38),
  [ui#23](https://github.com/gogpu/ui/issues/23))

### Tests

- Add coverage tests for config, context, fence pool (coverage 25% → 38%+)

## [0.22.2] - 2026-03-01

### Fixed

- **Error propagation for `WriteTexture`** — all 3 call sites in `texture.go` now check
  errors and destroy the texture on upload failure instead of silently continuing with
  uninitialized GPU textures.
- **Error propagation for `WriteBuffer`** — `renderer.go` uniform buffer upload now propagates
  errors instead of silently swallowing them.
- **Rust backend error propagation** — `rustQueue.WriteBuffer` and `rustQueue.WriteTexture`
  now return errors from the underlying wgpu calls instead of discarding them.

### Changed

- Update wgpu v0.18.1 → v0.19.0 — `WriteBuffer` and `WriteTexture` breaking interface changes

## [0.22.1] - 2026-02-27

### Fixed

- **Vulkan: rounded rectangle pixel corruption** — update wgpu v0.18.0 → v0.18.1 which fixes
  buffer-to-image copy row stride corruption on non-power-of-2 width textures. Previously,
  `BytesPerRow / Width` integer division inferred wrong bytes-per-texel when BytesPerRow was
  padded to 256-byte alignment. Affected 126 out of 204 possible widths for RGBA8 textures.
  ([#96](https://github.com/gogpu/gogpu/discussions/96))

## [0.22.0] - 2026-02-27

### Added

- **X11 multi-touch input via XInput2** — pure Go wire protocol implementation of XInput2
  extension for multi-touch support on X11/Linux. Includes QueryExtension infrastructure
  (reusable for any X11 extension), GenericEvent (type 35) variable-length event parsing,
  XIQueryVersion 2.2 negotiation, XISelectEvents for touch subscription, and XIDeviceEvent
  decoding with FP16.16/FP32.32 sub-pixel coordinates. Touch events map to
  `gpucontext.PointerEvent` with `PointerTypeTouch` and multi-touch tracking (primary touch,
  per-touch IDs). Graceful fallback when XInput2 is unavailable.
- **X11 extension query infrastructure** — `Connection.QueryExtension(name)` with result caching,
  enabling future extensions (XRandR, DPMS, etc.) without additional work.
- **GenericEvent support** — fixed `readResponse()` and `WaitForEvent()` to handle variable-length
  X11 GenericEvents (type 35), preventing wire protocol desync when extensions send events.

### Changed

- Update wgpu v0.17.0 → v0.18.0 (public API root package)

## [0.21.0] - 2026-02-27

### Added

- **Wayland Vulkan surface via libwayland-client** — loads `libwayland-client.so.0` dynamically
  via goffi to create real C pointers (`wl_display*`, `wl_surface*`) required by
  `VK_KHR_wayland_surface`. Sets up xdg-shell role (`xdg_surface` + `xdg_toplevel`) with goffi
  callbacks for configure/ping events. Without a role, the compositor won't composite the surface
  and `vkQueuePresentKHR` blocks forever. Falls back to software backend if libwayland-client
  is unavailable.
- **Wayland server-side decorations** — requests window decorations (title bar, close/minimize/maximize
  buttons) from the compositor via `zxdg_decoration_manager_v1` protocol on both pure Go and
  libwayland-client connections. Sets window title and app_id on the C `xdg_toplevel` for
  decoration bar display. Falls back gracefully if the compositor does not support this extension.

### Fixed

- **Wayland non-blocking socket** — fixed fd propagation for multi-message batches. The Wayland
  socket now uses non-blocking I/O to prevent blocking when the compositor sends multiple events
  in a single batch.

### Changed

- **Pure Go Wayland protocol refactored** — object dispatch architecture replaces monolithic
  message handling. Each Wayland object type (compositor, surface, seat, keyboard, pointer, touch,
  xdg_wm_base, xdg_surface, xdg_toplevel) has its own dispatch method.

### Dependencies

- wgpu v0.16.17 → v0.17.0 (Wayland Vulkan surface creation)
- goffi v0.3.9 → v0.4.0 (crosscall2 callback support from any thread)
- webgpu v0.3.2 → v0.4.0 (FFI null handle guards, go vet cleanup, WGPU_NATIVE_PATH)

## [0.20.9] - 2026-02-26

### Dependencies

- wgpu v0.16.16 → v0.16.17 (load platform Vulkan surface creation functions — the real fix for #106)

## [0.20.8] - 2026-02-25

### Fixed

- **X11 Vulkan surface creation (root cause)** — the actual bug was in wgpu's `CreateSurface`:
  `unsafe.Pointer(&display)` passed the Go stack address of the local variable instead of the
  `Display*` value. Vulkan received a Go stack pointer instead of the real Xlib Display, causing
  null surfaces (native) and SIGSEGV (Rust). The v0.20.7 `GetHandle()` fix was necessary but
  insufficient — the Display* value never reached Vulkan due to this pointer indirection bug.
  ([#106](https://github.com/gogpu/gogpu/issues/106))

### Added

- **Platform diagnostic logging** — X11 platform now logs initialization details (platform
  selection, Display* pointer, window ID, GetHandle values) via slog. Silent by default;
  enable with `gogpu.SetLogger(slog.Default())`.

### Dependencies

- wgpu v0.16.15 → v0.16.16 (Vulkan X11/macOS surface pointer fix)

## [0.20.7] - 2026-02-25

### Fixed

- **X11 Vulkan surface creation** — `GetHandle()` now returns a real Xlib `Display*` pointer instead
  of a raw socket file descriptor. `VK_KHR_xlib_surface` requires `Display*` from `XOpenDisplay()`,
  but our pure Go X11 implementation was passing the socket FD, causing null surfaces on the native
  backend and SIGSEGV on the Rust backend. libX11 is loaded dynamically via goffi (no CGO).
  ([#106](https://github.com/gogpu/gogpu/issues/106))

## [0.20.6] - 2026-02-25

### Fixed

- **Software backend selection** — `WithGraphicsAPI(GraphicsAPISoftware)` now correctly selects the
  software backend on all platforms (Windows, Linux, macOS). Previously silently fell back to Vulkan
  due to missing switch case. ([#106](https://github.com/gogpu/gogpu/issues/106))

- **Software backend screen presentation (Windows)** — software-rendered pixels are now displayed
  on screen via GDI `SetDIBitsToDevice`. The renderer detects software surfaces and blits the
  framebuffer to the window after each `Present()`. RGBA→BGRA conversion handled automatically.

### Added

- **PixelBlitter interface** — optional platform interface for direct pixel blitting to a window.
  Implemented on Windows; Linux and macOS platforms gracefully skip blitting (headless mode).

### Dependencies

- wgpu v0.16.14 → v0.16.15 (software backend always compiled, no build tags)

## [0.20.5] - 2026-02-25

### Dependencies

- wgpu v0.16.13 → v0.16.14 (Vulkan null surface handle guard, naga v0.14.3)

## [0.20.4] - 2026-02-24

### Dependencies

- wgpu v0.16.12 → v0.16.13 (fix: load VK_EXT_debug_utils via GetInstanceProcAddr)

## [0.20.3] - 2026-02-23

### Dependencies

- wgpu v0.16.11 → v0.16.12 (Vulkan debug object naming, eliminates false-positive validation errors)

## [0.20.2] - 2026-02-23

### Fixed

- **Renderer: unconfigure surface on window minimize** (VK-VAL-001) — `Resize(0, 0)` previously
  returned early without cleaning up the surface, leaving a stale swapchain that could trigger
  validation errors on restore. Now calls `surface.Unconfigure()` and sets `surfaceConfigured = false`,
  ensuring no rendering is attempted while the window is minimized. `BeginFrame()` already checks
  `surfaceConfigured` and returns false.
  ([#98](https://github.com/gogpu/gogpu/issues/98))

### Dependencies

- wgpu v0.16.10 → v0.16.11 (Vulkan zero-extent swapchain fix, unconditional viewport/scissor)

## [0.20.1] - 2026-02-22

### Added

- **Win32 touch/pen input via WM_POINTER*** — touch events with `PointerTypeTouch`, pen events
  with pressure (0-1024 normalized to 0.0-1.0), tiltX/Y via `GetPointerPenInfo`. Existing
  WM_MOUSE* handlers preserved for mouse input.
- **macOS pen/tablet detection** — detects pen input via NSEvent `subtype == NSEventSubtypeTabletPoint`
  on mouse events. Reads pressure (0.0-1.0), tilt [-1,1] converted to degrees [-90,90],
  rotation as twist, pointing device type (pen/eraser/cursor).
- **Wayland wl_touch support** — full `WlTouch` implementation with down/up/motion/frame/cancel
  handlers. Touch IDs offset +2 from mouse, first touch marked primary. Integrated with
  `WlSeat.GetTouch()`.

### Dependencies

- wgpu v0.16.9 → v0.16.10
- naga v0.14.1 → v0.14.2

## [0.20.0] - 2026-02-20

### Added

- **Automatic GPU resource lifecycle management** — `App.TrackResource(io.Closer)` registers
  resources for automatic cleanup during shutdown. Resources are closed in LIFO (reverse)
  order after GPU idle, before renderer destruction. Eliminates manual `OnClose` callbacks.
- **ResourceTracker interface** — optional interface for auto-registration. ggcanvas.Canvas
  auto-registers when created via a provider that implements ResourceTracker.
- **runtime.AddCleanup safety net on Texture** — GC-triggered cleanup enqueues deferred
  GPU resource destruction, drained at frame boundaries. Catches forgotten `Destroy()` calls.
- **Deferred destruction queue on Renderer** — `EnqueueDeferredDestroy()`/`DrainDeferredDestroys()`
  for thread-safe GPU resource cleanup from arbitrary goroutines.

### Fixed

- **Wayland: missing globals on SOCK_STREAM sockets** ([#74](https://github.com/gogpu/gogpu/issues/74)) —
  `Display.RecvMessage()` only decoded the first message from each `recvmsg()` call. Wayland uses
  `SOCK_STREAM` sockets which don't preserve message boundaries — a single read can contain
  multiple protocol messages. Now decodes all messages and queues extras, preventing loss of
  critical globals like `xdg_wm_base`.

### Dependencies

- wgpu v0.16.6 → v0.16.9 (Metal presentDrawable fix [#89](https://github.com/gogpu/gogpu/issues/89), naga v0.14.1)
- naga v0.13.1 → v0.14.1 (Essential 15/15 reference shaders, HLSL row_major matrices, GLSL namedExpressions fix)

## [0.19.6] - 2026-02-20

### Fixed

- **Rust backend HAL compliance** — implement `CreateQuerySet`, `DestroyQuerySet`,
  `ResolveQuerySet`, and `WaitIdle` in the Rust backend. The HAL interface was extended
  but the Rust backend wasn't updated, causing `-tags rust` compilation failure.
  Reported by @amortaza in [Discussion #47](https://github.com/gogpu/gogpu/discussions/47).

## [0.19.5] - 2026-02-18

### Dependencies

- go-webgpu/webgpu v0.3.0 → v0.3.1 (goffi v0.3.9 — ARM64 callback trampoline fix)

## [0.19.4] - 2026-02-18

### Dependencies

- wgpu v0.16.5 → v0.16.6 (Metal debug logging, goffi v0.3.9)

## [0.19.3] - 2026-02-18

### Dependencies

- wgpu v0.16.4 → v0.16.5 (per-encoder command pools, fixes VkCommandBuffer crash)

## [0.19.2] - 2026-02-18

### Added

- **Enterprise hot-path benchmarks** — 52 benchmarks with `ReportAllocs()` across gmath (31 — Vec2/3/4,
  Mat4, Color operations, batch transforms), input (17 — keyboard/mouse polling, frame update),
  gpu/types (4 — backend enum operations), window (6 — config, events), root (11 — Config, Texture,
  AnimationController). All math operations confirmed **zero-allocation**. Mat4×Vec4 vertex
  transform: 5ns/op, 0 allocs.

### Dependencies

- wgpu v0.16.3 → v0.16.4 (timeline semaphore, FencePool, hot-path allocation optimization)
- naga v0.13.0 → v0.13.1 (OpArrayLength fix, −32% compiler allocations)

## [0.19.1] - 2026-02-16

### Fixed

- **GPU resource cleanup on exit** — `Renderer.Destroy()` now calls `device.WaitIdle()` before
  releasing pipelines, textures, and other GPU resources. Ensures the last frame completes on
  the GPU before destruction. Fixes DX12 crash (Exception 0x87d in `ID3D12PipelineState.Release`)
  on window close when using per-frame fence tracking.

### Dependencies

- wgpu v0.16.2 → v0.16.3 (per-frame fence tracking, GLES VSync fix)

## [0.19.0] - 2026-02-16

### Added
- **Cross-platform Rust backend** — Rust (wgpu-native) backend now supports macOS (Metal)
  and Linux (Vulkan, X11/Wayland) in addition to Windows. Build with `-tags rust`
  on any platform. Platform surface creation delegated to `rust_{windows,darwin,linux}.go`.
  Linux auto-detects Wayland vs X11 via `WAYLAND_DISPLAY` environment variable.

### Dependencies
- wgpu v0.16.1 → v0.16.2 (Metal autorelease pool LIFO fix for macOS Tahoe)

## [0.18.2] - 2026-02-15

### Dependencies
- wgpu v0.16.0 → v0.16.1 (Vulkan framebuffer cache invalidation fix)

## [0.18.1] - 2026-02-15

### Added

- **Event-driven rendering with three-state model** — Main loop now operates in three states:
  - **IDLE**: No activity — blocks on OS events via `WaitEvents` (0% CPU, <1ms response)
  - **ANIMATING**: Active animations — renders at VSync (smooth 60fps)
  - **CONTINUOUS**: `ContinuousRender=true` — renders every frame (game loop)
  - Previous behavior was a 100ms `time.Sleep` poll loop when idle

- **`App.StartAnimation()` / `AnimationToken`** — Token-based animation lifecycle.
  Call `StartAnimation()` to begin VSync rendering, `token.Stop()` when done.
  Thread-safe via `atomic.Int32`. Multiple concurrent animations supported.

- **`Invalidator`** — Goroutine-safe redraw request coalescing (Gio pattern).
  `App.RequestRedraw()` now uses lock-free buffered channel with platform wakeup.
  Multiple concurrent invalidations coalesce into a single redraw.

- **Native `WaitEvents` / `WakeUp`** for all platforms:
  - **Windows**: `MsgWaitForMultipleObjectsEx` + `PostMessageW(WM_NULL)` (already existed)
  - **macOS**: `[NSApp nextEventMatchingMask:]` blocking + `[NSApp postEvent:atStart:]`
  - **Linux X11**: `poll()` on X11 connection fd + `XSendEvent` (ClientMessage)

## [0.18.0] - 2026-02-15

### Added

- **GraphicsAPI selection** — Runtime selection of graphics API, orthogonal to backend choice.
  `Config.WithGraphicsAPI(api)` accepts `GraphicsAPIVulkan`, `GraphicsAPIDX12`, `GraphicsAPIMetal`,
  `GraphicsAPIGLES`, `GraphicsAPISoftware`, or `GraphicsAPIAuto` (default).
  Windows supports Vulkan/DX12/GLES, Linux supports Vulkan/GLES, macOS uses Metal.
  - Re-exported constants: `gogpu.GraphicsAPIVulkan`, `gogpu.GraphicsAPIDX12`, etc.
  - `types.GraphicsAPI` enum type with `String()` method

- **SurfaceView for zero-copy rendering** — `Context.SurfaceView()` exposes the current frame's
  surface texture view for direct GPU rendering. Enables zero-copy integration with gg/ggcanvas
  `RenderDirect`, bypassing the GPU→CPU→GPU readback path.

- **DX12 device health diagnostics** — `Context.CheckDeviceHealth()` returns detailed error
  information when the DX12 device is removed. Uses `DXGI_ERROR_DEVICE_REMOVED` reason codes
  for debugging GPU crashes.

- **Structured logging via log/slog** — `SetLogger(*slog.Logger)` and `Logger()` for
  configurable structured logging. Silent by default (nop handler). Thread-safe via
  `atomic.Pointer`. Log levels: Debug (diagnostics), Info (lifecycle), Warn (non-fatal issues).

- **`App.OnClose()` callback** — registers a cleanup function that runs on the render thread
  before `Renderer.Destroy()`. Ensures GPU resources (textures, bind groups, pipelines) are
  released while the device is still alive, preventing Vulkan validation errors on exit.

- **GLES triangle rendering test example** — `examples/gles_test/` demonstrates GLES backend
  selection via `WithGraphicsAPI(gogpu.GraphicsAPIGLES)`.

### Fixed

- **Rust backend: StencilOperation off-by-one** — HAL `StencilOperation` uses iota (Keep=0),
  gputypes uses WebGPU spec values (Keep=1). Direct cast was off by one, causing incorrect
  stencil operations in the stencil-then-cover pipeline (visible as star rendering artifact).
- **Rust backend: MipLevelCount panic** — HAL uses 0 for "all remaining mip levels",
  wgpu-native expects `math.MaxUint32` (WGPU_MIP_LEVEL_COUNT_UNDEFINED). Was crashing
  on `CreateTextureView`.
- **Rust backend: SetVertexBuffer/SetIndexBuffer panic** — HAL uses size 0 for "whole buffer",
  wgpu-native expects `math.MaxUint64` (WGPU_WHOLE_SIZE). Was crashing during render pass.

- **DX12 deferred clear** — `ClearColor` + `DrawTexture` merged into a single render
  pass via deferred clear pattern. Eliminates the intermediate RT→PRESENT→RT state
  transition that caused content loss on DX12 FLIP_DISCARD swapchains during resize.

### Refactored

- **Complete HAL migration** — Renderer now uses `hal.Device`/`hal.Queue` directly instead
  of going through `gpu.Backend` + `ResourceRegistry` handle maps. This removes ~2700 net
  lines of indirection code and enables proper error propagation.
  - `Renderer` fields changed from `types.*` (uintptr handles) to `hal.*` (Go interfaces)
  - `Texture` uses `hal.Texture`/`hal.TextureView`/`hal.Sampler` directly
  - `FencePool` uses `hal.Device`/`hal.Fence` directly
  - `DeviceProvider` returns `hal.Device`/`hal.Queue` directly
  - All GPU errors propagated via `fmt.Errorf("context: %w", err)` chains
  - Resolves [#84](https://github.com/gogpu/gogpu/issues/84)

- **Rust backend as thin HAL adapter** — Rewritten `gpu/backend/rust/rust.go` from handle-based
  `gpu.Backend` (17 handle maps, 1136 LOC) to thin wrapper structs implementing `hal.*`
  interfaces (24 wrappers, 1580 LOC, zero handle maps). Each `rust*` struct holds a
  `*wgpu.*` pointer and delegates directly — no map lookups, no uintptr handles.
  - `rustDevice` implements `hal.Device` (30+ methods)
  - `rustQueue` implements `hal.Queue` (Submit, WriteBuffer, ReadBuffer, Present)
  - `rustCommandEncoder` implements `hal.CommandEncoder` (barriers are no-ops)
  - `rustRenderPass`/`rustComputePass` implement render/compute pass encoders
  - Fences: stub implementation (wgpu-native uses `device.Poll()`)
  - Backend selection in `renderer.init()`: Auto/Native/Rust via build-tagged files

- **Removed diagnostic logging from renderer** — Replaced ad-hoc `fmt.Printf`/`log.Printf`
  calls with structured `slog` logger. All diagnostic output now goes through the
  configurable logging system (silent by default).

### Dependencies
- **wgpu v0.15.0 → v0.16.0** — GLES pipeline, Metal/DX12/Vulkan fixes, slog, lint cleanup
- **naga v0.12.0 → v0.13.0** — GLSL backend, HLSL/SPIR-V fixes

### Removed

- **`gpu.Backend` interface** — Legacy 40-method interface with uintptr handles, replaced by
  `hal.*` Go interfaces. Deleted `gpu/backend.go` (158 LOC).
- **`gpu/registry.go`** — Legacy backend registration system (RegisterBackend, SelectBestBackend,
  etc.). No longer needed — backends are selected directly in renderer. Deleted 122 LOC + 271 LOC tests.
- **`gpu/types/handles.go`** — Unused uintptr handle type aliases (Instance, Adapter, Device, etc.).
  All code now uses `hal.*` interface types. Deleted 122 LOC.
- **`gpu/types/descriptors.go`** — Unused descriptor types that referenced uintptr handles.
  All code now uses `hal.*` descriptor types. Deleted 175 LOC.
- **`gpu/backend_darwin_test.go`** — Metal integration test using legacy `gpu.Backend` API.
  Deleted 233 LOC.
- **`gpu/sdf` package** — GPU SDF accelerator moved to gg repository where it belongs.
- **Total: -1623 lines** of legacy indirection code removed.

## [0.17.0] - 2026-02-10

### Added

- **HalProvider support** — `GPUContextProvider()` now implements `gpucontext.HalProvider`,
  exposing low-level HAL device and queue for GPU accelerators (e.g. gg SDF compute shaders)
  - `HalDevice() any` — returns `hal.Device` for direct GPU operations
  - `HalQueue() any` — returns `hal.Queue` for command submission
- **HalResourceProvider** — `GetHalDevice()` / `GetHalQueue()` resolve handle-based
  gogpu types to underlying wgpu HAL objects (both Vulkan and Metal backends)
- **Full compute pipeline support in native backend** — compute pipelines, bind groups,
  compute passes, buffer creation with readback — works on both Vulkan and Metal via HAL
- **`MapBufferRead` / `UnmapBuffer`** — GPU→CPU buffer readback via `hal.Queue.ReadBuffer`
  in native backend
- **`CopyBufferToBuffer`** — new Backend interface method for GPU-side buffer copies
- **Full compute support in Rust backend** — CreateComputePipeline, BeginComputePass,
  SetComputePipeline, SetComputeBindGroup, DispatchWorkgroups, EndComputePass,
  MapBufferRead, CreateShaderModuleSPIRV — all implemented via go-webgpu/webgpu v0.3.0

### Refactored

- **Unified native backend** — eliminated ~950 lines of code duplication between
  Vulkan and Metal backends. Single `backend.go` implementation via `hal.Device`/`hal.Queue`
  interfaces, with thin platform files (`hal_vulkan.go`, `hal_metal.go`) for backend selection.
  Metal now gets all compute/buffer/fence operations for free through HAL abstraction.

### Changed

- **gpucontext** dependency updated v0.8.0 → v0.9.0
- **wgpu** dependency updated v0.14.0 → v0.15.0 (ReadBuffer, compute support)
- **go-webgpu/webgpu** dependency updated v0.2.1 → v0.3.0
- **naga** dependency updated v0.11.1 → v0.12.0 (indirect, function calls, SPIR-V fixes)
- **golang.org/x/sys** updated v0.40.0 → v0.41.0

## [0.16.0] - 2026-02-07

### Added

- **WindowProvider interface** — `App` implements `gpucontext.WindowProvider`
  - `ScaleFactor() float64` — DPI scale factor (Windows: GetDpiForWindow, macOS/Linux: stubs)
  - `Size()` and `RequestRedraw()` already existed

- **PlatformProvider interface** — `App` implements `gpucontext.PlatformProvider`
  - `ClipboardRead() / ClipboardWrite()` — system clipboard (Windows: full, macOS/Linux: stubs)
  - `SetCursor(CursorShape)` — 12 standard cursor shapes (Windows: full, macOS/Linux: stubs)
  - `DarkMode()` — system dark mode detection (Windows: registry query)
  - `ReduceMotion()` — accessibility preference (Windows: SystemParametersInfo)
  - `HighContrast()` — high contrast mode (Windows: SystemParametersInfo)
  - `FontScale()` — font size multiplier (Windows: from DPI)

### Changed

- **gpucontext** dependency updated v0.7.0 → v0.8.0

## [0.15.7] - 2026-02-07

### Fixed

- **Vulkan crash on NVIDIA when creating premultiplied alpha pipeline** — Eliminated the
  second GPU render pipeline entirely. Both premultiplied and straight alpha textures now
  use a single pipeline with a uniform-based shader switch (`uniforms.premultiplied`).
  The shader premultiplies straight alpha data before output, so the blend state is always
  `One / OneMinusSrcAlpha`. Fixes `Exception 0xc0000005` crash on NVIDIA RTX 2080
  (Studio Driver 591.74) in `vkCreateGraphicsPipelines`.
  - Removed: `initTexQuadPremulPipeline()`, duplicate shader module, duplicate pipeline layout
  - `Texture.SetPremultiplied()` / `Texture.Premultiplied()` API unchanged
  - Reported by @amortaza in Discussion #47

### Changed

- **naga** dependency updated v0.10.0 → v0.11.0 — fixes SPIR-V `if/else` GPU hang, adds 55 new WGSL built-in functions
- **wgpu** dependency updated v0.13.1 → v0.13.2

## [0.15.6] - 2026-02-06

### Fixed

- **Animation freeze during window drag/resize on Windows** — Rendering now continues
  smoothly during Win32 modal resize/move loop via WM_TIMER callback at ~60fps
  - Added `SetModalFrameCallback` to Platform interface (internal)
  - SetTimer/KillTimer on WM_ENTERSIZEMOVE/WM_EXITSIZEMOVE
  - Full update+render cycle on each timer tick (onUpdate, onDraw, resize propagation)
  - macOS/Linux unaffected (no modal loops on those platforms)
  - Industry-standard approach used by GLFW, SDL, winit

## [0.15.5] - 2026-02-05

### Fixed

- **Dark halos around anti-aliased shapes** — Premultiplied alpha pipeline for correct compositing
  - `Texture.Premultiplied() bool` — Check if texture uses premultiplied alpha
  - `Texture.SetPremultiplied(bool)` — Mark texture as premultiplied
  - `TextureOptions.Premultiplied` — Set during texture creation
  - Auto-set for textures created from Go `image.Image` (always premultiplied)
  - New WGSL fragment shader: `return texColor * uniforms.alpha` (premultiplied variant)
  - Dual render pipeline: `BlendFactorSrcAlpha` (straight) / `BlendFactorOne` (premultiplied)
  - Pipeline selected automatically at draw time based on `texture.premultiplied` flag
  - Fixes dark halos around anti-aliased shapes when compositing from gg/ggcanvas

## [0.15.4] - 2026-02-05

### Added

- **Compile-time check** for `gpucontext.TextureUpdater` on `Texture` type
  - Ensures `Texture.UpdateData([]byte) error` satisfies the shared interface

### Changed

- **Moved `gg_integration` example to gg repo** — gogpu no longer depends on gg
  - Example now lives at [`github.com/gogpu/gg/examples/gogpu_integration`](https://github.com/gogpu/gg/tree/main/examples/gogpu_integration)
  - Fixes inverted dependency: low-level framework should not depend on high-level library
  - Removed `github.com/gogpu/gg` from `go.mod`

## [0.15.3] - 2026-02-03

### Fixed

- **Windows Modifier Keys** — Ctrl, Shift, Alt now work correctly in `Pressed()` and `Modifier()`
  - Implemented GLFW/Ebiten scancode-based pattern for accurate Left/Right detection
  - Windows sends generic VK codes (0x10-0x12), not specific L/R codes — now handled correctly
  - Added AltGr detection for European keyboard layouts (Ctrl+Alt sequence)
  - Thanks to @qq1792569310 for testing and reporting ([#71](https://github.com/gogpu/gogpu/issues/71))

## [0.15.2] - 2026-02-03

### Fixed

- **Input State Initialization** — `app.Input().Keyboard().Pressed()` now works correctly in `OnUpdate`
  - Input state is now initialized before event callbacks are registered
  - Fixes race condition where key events were missed on first frame
  - Follows Ebitengine/GLFW/SDL pattern for eager initialization
  - Thanks to @qq1792569310 for reporting ([#71](https://github.com/gogpu/gogpu/issues/71))

## [0.15.1] - 2026-02-02

### Fixed

- **Windows Alt Key Events** — Alt key now works correctly on Windows
  - Added `WM_SYSKEYDOWN`/`WM_SYSKEYUP` message handlers
  - Windows sends Alt through system key messages, not regular key messages
  - Alt+F4 preserved, menu activation suppressed
  - Thanks to @qq1792569310 for reporting ([#67](https://github.com/gogpu/gogpu/pull/67))

## [0.15.0] - 2026-02-01

### Added

- **Render-on-Demand Mode** — Power-efficient UI rendering
  - `Config.WithContinuousRender(false)` — Only render on events
  - `App.RequestRedraw()` — Explicitly request frame redraw
  - Reduces GPU usage from ~100% to ~8% for static UI

- **Texture.UpdateData Improvements** (INT-003)
  - `Texture.BytesPerPixel()` — Format-aware size calculation
  - Support for 20+ texture formats (1/2/4/8/16 bytes per pixel)
  - Dedicated error types: `ErrTextureUpdateDestroyed`, `ErrInvalidDataSize`, `ErrRegionOutOfBounds`, `ErrInvalidRegion`

- **Fence-based GPU Synchronization** (EVENT-002)
  - `Fence` and `SubmissionIndex` types in `gpu/types`
  - Backend interface extended with fence operations:
    - `CreateFence`, `WaitFence`, `ResetFence`, `DestroyFence`
    - `GetFenceValue` for non-blocking completion check
  - `SubmissionTracker` following wgpu-rs LifetimeTracker pattern
  - Non-blocking `EndFrame` with submission-indexed fence signaling

- **Renderer Memory Optimizations** (EVENT-002)
  - Pre-allocated uniform buffer for texture rendering (eliminates 32 bytes/frame GC)
  - Bind group caching per texture (eliminates per-draw GPU allocations)

- **Unified Event System** — Complete input handling overhaul
  - **W3C Pointer Events Level 3** — Unified mouse/touch/pen input
  - **Gesture Recognition** — Vello-style pinch, rotate, pan detection
  - **Ebiten-style Input Polling** — `app.Input().Keyboard().JustPressed(key)`
  - **Thread-safe InputState** — Safe for game loop polling

- **Platform Keyboard Events** — All platforms
  - Windows: WM_KEYDOWN/WM_KEYUP with full key mapping
  - Linux (Wayland): wl_keyboard events with evdev keycodes
  - macOS: NSEvent keyDown/keyUp with virtual keycodes

- **Platform Pointer Events** — All platforms
  - Windows: WM_MOUSE* events with button/modifier tracking
  - Linux (Wayland): wl_pointer with scroll and button events
  - Linux (X11): MotionNotify, ButtonPress with scroll buttons 4-7
  - macOS: NSEvent mouse events with trackpad detection

### Changed

- **Update gpucontext v0.4.0 → v0.6.0** — Pointer, Scroll, Gesture Events
- **Update naga v0.9.0 → v0.10.0** — Storage textures, switch statements
- **Update wgpu v0.12.0 → v0.13.0** — Format capabilities, array textures, render bundles

## [0.14.0] - 2026-01-30

### Added

- **gpucontext.TextureDrawer implementation** — Cross-package texture rendering
  - `Context.AsTextureDrawer()` — Returns adapter for gpucontext.TextureDrawer interface
  - `TextureCreator.NewTextureFromRGBA()` — Create textures from RGBA pixel data
  - Enables gg/ggcanvas integration without direct gogpu imports

### Changed

- **Update gpucontext v0.3.1 → v0.4.0** — Texture, Touch interfaces
- **Update wgpu v0.11.2 → v0.12.0** — BufferRowLength fix (aspect ratio)
- **Update naga v0.8.4 → v0.9.0** — Shader compiler improvements

## [0.13.3] - 2026-01-29

### Changed

- **Update dependencies** for webgpu.h spec compliance
  - `github.com/gogpu/gpucontext` v0.3.0 → v0.3.1
  - `github.com/gogpu/gputypes` v0.2.0 (webgpu.h spec-compliant enum values)
  - `github.com/gogpu/wgpu` v0.11.1 → v0.11.2 (CompositeAlphaMode naming fix)

### Added

- **gg integration example** (`examples/gg_integration/`) — Demonstrates gg 2D → gogpu GPU pipeline

## [0.13.2] - 2026-01-29

### Changed

#### Clean Architecture: Remove gputypes Re-export Layer
- **BREAKING:** `gpu/types/` no longer re-exports `gputypes` types
- **Direct imports required:** Use `github.com/gogpu/gputypes` directly for WebGPU types
- `gpu/types/` now contains only gogpu-specific types: `BackendType`, handles, `SurfaceStatus`, descriptors
- Deleted `gpu/types/gputypes.go` (~20KB re-export layer)
- Created `gpu/types/descriptors.go` with gogpu-specific descriptors importing gputypes

#### Migration Guide
```go
// Before (v0.13.1)
import "github.com/gogpu/gogpu/gpu/types"
format := types.TextureFormatRGBA8Unorm

// After (v0.13.2)
import "github.com/gogpu/gputypes"
format := gputypes.TextureFormatRGBA8Unorm
```

### Fixed
- **gputypes webgpu.h compliance** — All enum values now match webgpu.h specification exactly
  - TextureFormat values corrected (BC formats 0x32-0x3F, depth/stencil 0x2C-0x31)
  - Added missing formats: R16Unorm, R16Snorm, RG16Unorm, RG16Snorm, RGBA16Unorm, RGBA16Snorm

### Dependencies
- Update `github.com/gogpu/gputypes` v0.1.0 → v0.2.0 (webgpu.h compliance)

## [0.13.1] - 2026-01-29

**Note:** v0.13.0 was cached by Go module proxy without gputypes migration. Use v0.13.1.

### Added

#### DrawTexture API
- **Context.DrawTexture()** — Draw textures directly to the screen
- **Texture.UpdateData()** — Update texture data from CPU
- **Textured quad pipeline** — GPU rendering for textures

#### Multi-Thread Architecture
- **Enterprise-level multi-thread rendering** (Ebiten/Gio pattern)
  - Main thread: Window events only (Win32/Cocoa/X11 message pump)
  - Render thread: All GPU operations (device, swapchain, commands)
  - Deferred resize: `RequestResize()` / `ConsumePendingResize()` pattern
- **internal/thread package** — Thread management for GPU operations

### Changed

#### gputypes Migration
- **Unified WebGPU types** via `github.com/gogpu/gputypes` v0.1.0
- **No more type converters** — HAL uses gputypes directly
- Delete redundant `convert.go` and `convert_darwin.go`
- `gpu/types/` now re-exports gputypes for backward compatibility

### Fixed
- **Window "Not Responding"** during resize/move on Windows
- **Resize cursor stuck** for 5-10 seconds after resize ends

### Dependencies
- Add `github.com/gogpu/gputypes` v0.1.0
- Update `github.com/gogpu/gpucontext` v0.2.0 → v0.3.0
- Update `github.com/gogpu/wgpu` v0.10.2 → v0.11.1

## [0.12.0] - 2026-01-27

### Added

#### gpucontext Integration
- **GPUContextProvider()** — Returns `gpucontext.DeviceProvider` for cross-package integration
  - `Device()` — Returns `gpucontext.Device` interface
  - `Queue()` — Returns `gpucontext.Queue` interface
  - `Adapter()` — Returns `gpucontext.Adapter` interface
  - `SurfaceFormat()` — Returns `gpucontext.TextureFormat`
- **EventSource()** — Returns `gpucontext.EventSource` for UI framework integration
  - `OnKeyPress/OnKeyRelease` — Keyboard events
  - `OnMouseMove/OnMousePress/OnMouseRelease` — Mouse events
  - `OnScroll` — Scroll wheel events
  - `OnResize` — Window resize events
  - `OnFocus` — Focus change events
  - `OnIME*` — Input Method Editor events for international text input
- **Example** (`examples/gpucontext_integration/`) — Demonstrates cross-package integration

### Dependencies
- Add `github.com/gogpu/gpucontext` v0.2.0

## [0.11.2] - 2026-01-24

### Changed

- **wgpu v0.10.2** — FFI build tag fix
  - Clear error message when CGO enabled: `undefined: GOFFI_REQUIRES_CGO_ENABLED_0`
  - See [wgpu v0.10.2 release](https://github.com/gogpu/wgpu/releases/tag/v0.10.2)

### Dependencies
- Update `github.com/gogpu/wgpu` v0.10.1 → v0.10.2
- Update `github.com/go-webgpu/goffi` v0.3.7 → v0.3.8

## [0.11.1] - 2026-01-16

Window responsiveness fix for Pure Go Vulkan backend.

### Added
- **GPU Timing Example** (`examples/gpu_timing`) — Diagnostic tool for frame timing analysis
  - Measures BeginFrame and Draw phases separately
  - Shows avg/max timing per second for performance debugging

### Changed
- **Non-blocking GPU acquire** — Improved window responsiveness
  - Handle `SurfaceStatusTimeout` separately in renderer (skip frame, no reconfigure)
  - Works with wgpu v0.10.1 non-blocking swapchain acquire

### Fixed
- Window lag during resize/drag operations on Windows
- "Not responding" window state during GPU-bound rendering

### Dependencies
- Update `github.com/gogpu/wgpu` v0.10.0 → v0.10.1

## [0.11.0] - 2026-01-16

### Changed
- **BREAKING: Pure Go is now the default backend** ([#40])
  - No build tags needed for Pure Go — just `go build ./...`
  - Rust backend now opt-in with `-tags rust`
  - Unified approach across gogpu ecosystem (same as gg)

### Removed
- `-tags purego` — no longer needed, Pure Go is default
- `rust_stub.go` — no longer needed with opt-in approach

### Refactored
- `renderer.go` — uses registry pattern instead of direct rust import
- Build tags simplified: `rust && windows` for Rust backend files

## [0.10.1] - 2026-01-16

### Fixed
- **Pure Go Build Tags** — `-tags purego` now correctly excludes Rust backend ([#40])
  - `rust.go`: `windows` → `windows && !purego`
  - `rust_stub.go`: `!windows` → `!windows || purego`

### Documentation
- Added quick start tip for `-tags purego` in README
- Added troubleshooting note for `wgpu_native.dll` error

## [0.10.0] - 2026-01-15

### Added

#### DeviceProvider Interface
- **DeviceProvider Interface** — Standardized GPU resource access for external libraries
  - `Backend()` — Access to underlying gpu.Backend
  - `Device()` — GPU device handle
  - `Queue()` — Command queue for submission
  - `SurfaceFormat()` — Texture format for surface rendering
- **App.DeviceProvider()** — Access GPU resources from App instance

#### Compute Shader Support
- **gpu.Backend.CreateComputePipeline()** — Compute pipeline creation
- **gpu.Backend.CreateBindGroupLayout()** — Bind group layout for compute
- **gpu.Backend.CreateBindGroup()** — Bind group with storage buffers
- **gpu.Backend.CreateBuffer()** — Buffer creation with compute usage
- Full compute shader support in both Rust and Native backends

### Changed
- Updated dependency: `github.com/gogpu/wgpu` v0.9.3 → v0.10.0
  - HAL Backend Integration layer

### Removed
- **ggrender package** — Removed to eliminate circular dependency with gg
  - gogpu/gg has its own native GPU backend (`backend/native/`) using gogpu/wgpu
  - Use gg's built-in GPU backend directly instead

## [0.9.3] - 2026-01-10

### Changed
- Updated dependency: `github.com/gogpu/wgpu` v0.9.2 → v0.9.3
  - Intel Vulkan compatibility: VkRenderPass, wgpu-style swapchain sync
  - Triangle rendering works on Intel Iris Xe Graphics
- Updated dependency: `github.com/gogpu/naga` v0.8.3 → v0.8.4
  - SPIR-V instruction ordering fix for Intel Vulkan

## [0.9.2] - 2026-01-05

### Fixed

#### CI
- **Metal Tests on CI** — Skip Metal-dependent darwin tests on GitHub Actions ([#36])
  - Metal unavailable in virtualized macOS runners
  - See: https://github.com/actions/runner-images/discussions/6138

### Changed
- Updated dependency: `github.com/gogpu/wgpu` v0.9.1 → v0.9.2
  - Metal NSString double-free fix on autorelease pool drain

[#36]: https://github.com/gogpu/gogpu/pull/36

## [0.9.1] - 2026-01-05

### Changed
- Updated dependency: `github.com/gogpu/wgpu` v0.9.0 → v0.9.1
  - Fix vkDestroyDevice memory leak
  - Vulkan features mapping (9 features)
  - Vulkan limits mapping (25+ limits)

## [0.9.0] - 2026-01-05

### Changed
- Updated dependency: `github.com/gogpu/wgpu` v0.8.8 → v0.9.0
  - Core-HAL Bridge implementation
  - Snatchable pattern for safe resource destruction
  - TrackerIndex Allocator for state tracking
  - Buffer State Tracker
  - 58 TODO comments replaced with proper documentation

## [0.8.9] - 2026-01-04

### Fixed

#### CI
- **Metal Tests on CI** — Skip Metal-dependent darwin tests on GitHub Actions
  - Metal unavailable in virtualized macOS runners
  - See: https://github.com/actions/runner-images/discussions/6138

### Changed
- Updated dependency: `github.com/gogpu/wgpu` v0.8.7 → v0.8.8
  - Skip Metal tests on CI
  - MSL `[[position]]` attribute fix via naga v0.8.3
- Updated dependency: `github.com/gogpu/naga` v0.8.2 → v0.8.3
  - Fixes MSL `[[position]]` attribute placement (now on struct member, not function)

## [0.8.8] - 2026-01-04

### Fixed

#### macOS ARM64
- **ObjC Typed Arguments** — Proper type-safe wrappers for ARM64 AAPCS64 ABI compliance
- **Triangle Demo** — Fixed shader WGSL and improved error handling
- **Panic Safety** — Fixed segfault on panic with ObjC interop

### Added
- **Darwin ObjC Tests** — Comprehensive test coverage (1000+ lines in `darwin_objc_test.go`)
- **Metal Backend Tests** — Platform-specific Metal tests
- **Backend Registry Tests** — Backend selection and registration tests

### Changed
- Updated dependency: `github.com/go-webgpu/goffi` v0.3.6 → v0.3.7
- Updated dependency: `github.com/go-webgpu/webgpu` v0.1.3 → v0.1.4
- Updated dependency: `github.com/gogpu/wgpu` v0.8.6 → v0.8.7

### Contributors
- @ppoage — ARM64 ObjC fixes, tests, and triangle demo fix

## [0.8.7] - 2025-12-29

### Fixed
- **macOS ARM64 Blank Window** — Final fix for Issue [#24](https://github.com/gogpu/gogpu/issues/24)
  - `GetSize()` now returns correct dimensions on Apple Silicon (M1/M2/M3/M4)
  - Triangle example renders correctly on macOS ARM64

### Changed
- Updated dependency: `github.com/go-webgpu/webgpu` v0.1.2 → v0.1.3
  - Includes goffi v0.3.6 with ARM64 ABI fixes
- Updated dependency: `github.com/go-webgpu/goffi` v0.3.5 → v0.3.6
  - **ARM64 HFA Returns** — `NSRect` (4×float64) correctly returns on Apple Silicon
  - **Large Struct Returns** — Structs >16 bytes use X8 register properly
  - Fixes Objective-C `objc_msgSend` struct return calling convention
- Updated dependency: `github.com/gogpu/wgpu` v0.8.5 → v0.8.6
  - Metal double present fix
  - goffi v0.3.6 integration

## [0.8.6] - 2025-12-29

### Changed
- Updated dependency: `github.com/gogpu/wgpu` v0.8.4 → v0.8.5
  - DX12 backend now auto-registers on Windows
  - Windows backend priority: Vulkan → DX12 → GLES → Software

## [0.8.5] - 2025-12-29

### Changed
- Updated dependency: `github.com/gogpu/wgpu` v0.8.3 → v0.8.4
  - Fixes missing `clamp()` WGSL built-in function (naga v0.8.1)
- Made README version-agnostic (removed hardcoded version numbers)

## [0.8.4] - 2025-12-29

### Fixed
- **macOS Metal Blank Window** — Fixes Issue [#24](https://github.com/gogpu/gogpu/issues/24)
  - Root cause: Metal presentation timing and resource release order
  - Fix: Wire up drawable attachment to command buffer for `presentDrawable:` before `commit`
  - Fix: Reorder `EndFrame()` to present surface before releasing texture resources
  - Added `attachDrawableToCommandBuffer()` helper in native Metal backend
  - Added `GetAnySurfaceTexture()` to registry for Metal drawable access

### Changed
- Updated dependency: `github.com/gogpu/wgpu` v0.8.1 → v0.8.3
  - Metal present timing: schedule `presentDrawable:` before `commit`
  - TextureView NSRange parameters fix
- Updated dependency: `github.com/go-webgpu/webgpu` v0.1.1 → v0.1.2
- Updated dependency: `github.com/go-webgpu/goffi` v0.3.3 → v0.3.5

## [0.8.3] - 2025-12-29

### Changed
- Updated dependency: `github.com/gogpu/wgpu` v0.7.2 → v0.8.1
  - DX12 backend complete
  - Intel GPU COM calling convention fix
- Updated dependency: `github.com/gogpu/naga` v0.6.0 → v0.8.0
  - HLSL backend for DirectX 11/12
  - All 4 shader backends stable

## [0.8.2] - 2025-12-26

### Changed
- Updated dependency: `github.com/gogpu/wgpu` v0.7.1 → v0.7.2
  - Fixes Metal CommandEncoder state bug (wgpu Issue #24)
  - Metal backend now properly tracks recording state via `cmdBuffer != 0`
- Updated dependency: `github.com/gogpu/naga` v0.5.0 → v0.6.0
  - Latest shader compiler with GLSL backend support

### Notes
- This is a maintenance release to pick up critical Metal backend fix
- No API changes, drop-in replacement for v0.8.1

## [0.8.1] - 2025-12-26

### Fixed
- **macOS Zero Dimension Crash** — Fixes Issue [#20](https://github.com/gogpu/gogpu/issues/20)
  - Added `surfaceConfigured` flag to track surface state
  - Deferred surface configuration when window has zero dimensions
  - `BeginFrame()` returns false if surface is not configured
  - `Resize()` properly configures surface when valid dimensions arrive
  - Follows wgpu-core pattern for handling minimized/invisible windows

### Changed
- Updated dependency: `github.com/gogpu/wgpu` v0.7.0 → v0.7.1
  - Uses new `ErrZeroArea` sentinel error from HAL

### Notes
- macOS window visibility is async — initial GetSize() may return 0,0
- Triangle example now properly waits for valid window dimensions

## [0.8.0] - 2025-12-24

### Fixed
- **Metal Backend Blank Window** — Present() was a NO-OP and didn't call HAL's Queue.Present() method
  - Properly wires gogpu's Present() to HAL Queue.Present()
  - Added Surface→Device tracking via registry mappings for correct queue lookup
  - Added zero-dimension guard to skip rendering when window is minimized

### Changed
- Updated dependency: `github.com/gogpu/wgpu` v0.6.1 → v0.7.0
  - WGSL→MSL shader compilation via naga
  - CreateRenderPipeline implementation for Metal

## [0.7.2] - 2025-12-25

### Fixed
- **macOS ARM64 Main Thread Crash** — Fixes `nextEventMatchingMask should only be called from the Main Thread`
  - Added `runtime.LockOSThread()` in darwin platform init to pin main goroutine to main OS thread
  - macOS Cocoa/AppKit requires ALL UI operations on the main thread (thread 0)
  - This is the standard approach used by Gio, Ebitengine, Fyne, and go-gl/glfw
- **CAMetalLayer Initialization Order** — Fixes `CAMetalLayer ignoring invalid setDrawableSize width=0 height=0`
  - Layer is now attached to view before setting drawable size
  - Drawable size is set after window becomes visible
  - Added validation to skip SetDrawableSize if dimensions are 0

### Changed
- Renamed internal `runtime` variable to `objcRT` to avoid conflict with standard library `runtime` package
- Updated darwin package documentation with main thread requirements

### Notes
- Fixes [#10](https://github.com/gogpu/gogpu/issues/10) (macOS ARM64 crash)
- **Community Testing Requested**: Pure Go backend on macOS ARM64 (M1/M2/M3/M4)

## [0.7.0] - 2025-12-24

### Added
- **Cross-Platform Pure Go Backend** — All major platforms now supported!
  - **macOS Metal backend** (`gpu/backend/native/metal.go`) — Pure Go via goffi
  - **Linux Vulkan backend** — Extended from Windows-only
  - Shared `ResourceRegistry` across all platforms
- Platform support matrix (Pure Go backend):
  | Platform | Backend | Status |
  |----------|---------|--------|
  | Windows | Vulkan | ✅ Working |
  | Linux | Vulkan | ✅ Working |
  | macOS | Metal | ✅ Working |

### Changed
- Build tags restructured for cross-platform support:
  - `vulkan.go`: `windows || linux`
  - `metal.go`: `darwin`
  - `native.go`: `!windows && !linux && !darwin` (stub for unsupported)

### Notes
- **Community Testing Requested**: Pure Go backend on macOS and Linux
- Closes [#10](https://github.com/gogpu/gogpu/issues/10)

## [0.6.2] - 2025-12-24

### Changed
- Updated dependency: go-webgpu/webgpu v0.1.0 → v0.1.1
- Updated dependency: go-webgpu/goffi v0.3.2 → v0.3.3
  - Fixes PointerType for ARM64 macOS in Pure Go backends

## [0.6.1] - 2025-12-23

### Fixed
- **macOS Apple Silicon (ARM64) support** — Updated goffi to v0.3.2
  - Fixes runtime failure on M1/M2/M3/M4 Macs
  - HFA structs (NSRect, NSPoint, NSSize) now correctly passed via float registers
  - Resolves: `darwin: failed to create NSAutoreleasePool`

### Changed
- Updated dependency: go-webgpu/goffi v0.3.1 → v0.3.2

## [0.6.0] - 2025-12-23

### Added
- **Linux X11 Platform** (Pure Go, ~5,000 LOC)
  - Full X11 wire protocol implementation (no libX11/libxcb dependency)
  - Connection management with MIT-MAGIC-COOKIE-1 authentication
  - Window creation and management (CreateWindow, MapWindow, DestroyWindow)
  - Event handling: KeyPress, KeyRelease, ButtonPress, ButtonRelease, MotionNotify, Expose, ConfigureNotify, ClientMessage
  - Atom interning with caching for performance
  - Keyboard mapping (keycodes to keysyms)
  - ICCCM/EWMH compliance (WM_DELETE_WINDOW, _NET_WM_NAME)
  - Cross-compilable from Windows/macOS to Linux
- Platform auto-selection: Wayland preferred if `WAYLAND_DISPLAY` set, X11 fallback if `DISPLAY` set

### Changed
- Updated dependency: gogpu/wgpu v0.5.0 → v0.6.0

### Notes
- **Community Testing Requested**: X11 implementation needs testing on real Linux X11 systems (Ubuntu, Fedora, Arch, etc.)

## [0.5.0] - 2025-12-23

### Added
- **macOS Cocoa Platform** (Pure Go, ~950 LOC)
  - Objective-C runtime via goffi (go-webgpu/goffi)
  - NSApplication lifecycle management
  - NSWindow and NSView creation
  - CAMetalLayer integration for GPU rendering
  - Cached selector system for performance
  - Cross-compilable from Windows/Linux to macOS
- **Platform types for macOS**
  - CGFloat, CGPoint, CGSize, CGRect
  - NSWindowStyleMask constants
  - NSBackingStoreType constants

### Changed
- Updated ecosystem: wgpu v0.6.0 (Metal backend), naga v0.5.0 (MSL backend)
- Pre-release check script now uses kolkov/racedetector (Pure Go, no CGO)

### Notes
- **Community Testing Requested**: macOS Cocoa implementation needs testing on real macOS systems (12+ Monterey)
- Metal backend available in wgpu v0.6.0
- MSL shader compilation available in naga v0.5.0

## [0.4.0] - 2025-12-21

### Added
- **Linux Wayland Platform** (Pure Go, ~5,700 LOC)
  - Full Wayland wire protocol implementation (no libwayland-client dependency)
  - Core interfaces: wl_display, wl_registry, wl_compositor, wl_surface
  - XDG Shell: xdg_wm_base, xdg_surface, xdg_toplevel for window management
  - Input handling: wl_seat, wl_keyboard, wl_pointer
  - Frame synchronization via wl_callback
  - Cross-compilable from Windows/macOS to Linux
- **Wayland Wire Protocol**
  - Message encoding/decoding with 24.8 fixed-point support
  - File descriptor passing via Unix sockets (SCM_RIGHTS)
  - Object ID allocation and management
- **Unit Tests** for Wayland package
  - Wire protocol tests
  - Compositor, XDG Shell, Input tests
  - 312 test cases

### Changed
- `platform_linux.go` now implements full Wayland windowing (was stub)
- Updated ecosystem: wgpu v0.5.0, gg v0.9.2

### Notes
- **Community Testing Requested**: Wayland implementation needs testing on real Linux systems with Wayland compositors (GNOME 45+, KDE Plasma 6, Sway, etc.)
- X11 support planned for next release

## [0.3.0] - 2025-12-10

### Added
- **Build Tags for Backend Selection**
  - `-tags rust` — Only Rust backend (production)
  - `-tags purego` — Only Pure Go backend (zero dependencies)
  - Default: both backends compiled, runtime selection
- **Backend Registry System**
  - `gpu/registry.go` — Centralized backend registration
  - Auto-discovery via `init()` functions
  - `RegisterBackend()`, `SelectBestBackend()`, `AvailableBackends()`
- **Native Go Backend Integration**
  - Vulkan backend via gogpu/wgpu
  - Cross-platform support (Windows/Linux/macOS)

### Changed
- Updated ecosystem documentation with wgpu v0.3.0 (software backend)

## [0.2.0] - 2025-12-07

### Added
- **Texture Loading API**
  - `LoadTexture(path)` — Load from PNG/JPEG files
  - `NewTextureFromImage(img)` — Create from image.Image
  - `NewTextureFromRGBA(w, h, data)` — Create from raw RGBA pixels
  - `TextureOptions` — Configure filtering and address modes
- **Dual Backend Architecture** — Choose between Rust and Pure Go
  - `WithBackend(gogpu.BackendRust)` — Maximum performance
  - `WithBackend(gogpu.BackendGo)` — Zero dependencies
- **Backend Abstraction Layer**
  - `gpu/backend.go` — Backend interface definition
  - `gpu/backend/rust/` — Rust backend wrapper (wgpu-native)
  - `gpu/backend/native/` — Native Go backend
- **gpu/types Package** — Standalone types
- **CI/CD Infrastructure**
  - GitHub Actions workflow
  - Codecov integration
  - golangci-lint configuration

### Changed
- Renamed `math/` package to `gmath/` to avoid stdlib conflict

## [0.1.0] - 2025-12-05

### Added
- **First Working Rendering** — Triangle renders on screen!
- **Simple API** — ~20 lines vs 480+ lines of raw WebGPU
  ```go
  app := gogpu.NewApp(gogpu.DefaultConfig())
  app.OnDraw(func(dc *gogpu.Context) {
      dc.DrawTriangleColor(gmath.DarkGray)
  })
  app.Run()
  ```
- **Core Packages**
  - `app.go` — Application lifecycle
  - `config.go` — Configuration with builder pattern
  - `context.go` — Drawing context API
  - `renderer.go` — WebGPU rendering
  - `shader.go` — Built-in WGSL shaders
- **Platform Abstraction**
  - Windows implementation (Win32)
  - macOS/Linux stubs
- **Math Library** (`gmath/`)
  - Vec2, Vec3, Vec4, Mat4, Color
- **Examples**
  - `examples/triangle/` — Simple triangle demo

[Unreleased]: https://github.com/gogpu/gogpu/compare/v0.56.0...HEAD
[0.56.0]: https://github.com/gogpu/gogpu/compare/v0.55.1...v0.56.0
[0.55.1]: https://github.com/gogpu/gogpu/compare/v0.55.0...v0.55.1
[0.55.0]: https://github.com/gogpu/gogpu/compare/v0.54.1...v0.55.0
[0.54.1]: https://github.com/gogpu/gogpu/compare/v0.54.0...v0.54.1
[0.20.5]: https://github.com/gogpu/gogpu/compare/v0.20.4...v0.20.5
[0.20.4]: https://github.com/gogpu/gogpu/compare/v0.20.3...v0.20.4
[0.20.3]: https://github.com/gogpu/gogpu/compare/v0.20.2...v0.20.3
[0.20.2]: https://github.com/gogpu/gogpu/compare/v0.20.1...v0.20.2
[0.20.1]: https://github.com/gogpu/gogpu/compare/v0.20.0...v0.20.1
[0.20.0]: https://github.com/gogpu/gogpu/compare/v0.19.2...v0.20.0
[0.19.2]: https://github.com/gogpu/gogpu/compare/v0.19.1...v0.19.2
[0.19.1]: https://github.com/gogpu/gogpu/compare/v0.19.0...v0.19.1
[0.19.0]: https://github.com/gogpu/gogpu/compare/v0.18.2...v0.19.0
[0.18.2]: https://github.com/gogpu/gogpu/compare/v0.18.1...v0.18.2
[0.18.1]: https://github.com/gogpu/gogpu/compare/v0.18.0...v0.18.1
[0.18.0]: https://github.com/gogpu/gogpu/compare/v0.17.0...v0.18.0
[0.17.0]: https://github.com/gogpu/gogpu/compare/v0.16.0...v0.17.0
[0.16.0]: https://github.com/gogpu/gogpu/compare/v0.15.7...v0.16.0
[0.15.7]: https://github.com/gogpu/gogpu/compare/v0.15.6...v0.15.7
[0.15.6]: https://github.com/gogpu/gogpu/compare/v0.15.5...v0.15.6
[0.15.5]: https://github.com/gogpu/gogpu/compare/v0.15.4...v0.15.5
[0.15.4]: https://github.com/gogpu/gogpu/compare/v0.15.3...v0.15.4
[0.15.3]: https://github.com/gogpu/gogpu/compare/v0.15.2...v0.15.3
[0.15.2]: https://github.com/gogpu/gogpu/compare/v0.15.1...v0.15.2
[0.15.1]: https://github.com/gogpu/gogpu/compare/v0.15.0...v0.15.1
[0.15.0]: https://github.com/gogpu/gogpu/compare/v0.14.0...v0.15.0
[0.14.0]: https://github.com/gogpu/gogpu/compare/v0.13.3...v0.14.0
[0.13.3]: https://github.com/gogpu/gogpu/compare/v0.13.2...v0.13.3
[0.13.2]: https://github.com/gogpu/gogpu/compare/v0.13.1...v0.13.2
[0.13.1]: https://github.com/gogpu/gogpu/compare/v0.13.0...v0.13.1
[0.13.0]: https://github.com/gogpu/gogpu/compare/v0.12.0...v0.13.0
[0.12.0]: https://github.com/gogpu/gogpu/compare/v0.11.2...v0.12.0
[0.11.2]: https://github.com/gogpu/gogpu/compare/v0.11.1...v0.11.2
[0.11.1]: https://github.com/gogpu/gogpu/compare/v0.11.0...v0.11.1
[0.11.0]: https://github.com/gogpu/gogpu/compare/v0.10.1...v0.11.0
[0.10.1]: https://github.com/gogpu/gogpu/compare/v0.10.0...v0.10.1
[0.10.0]: https://github.com/gogpu/gogpu/compare/v0.9.3...v0.10.0
[0.9.3]: https://github.com/gogpu/gogpu/compare/v0.9.2...v0.9.3
[0.9.2]: https://github.com/gogpu/gogpu/compare/v0.9.1...v0.9.2
[0.9.1]: https://github.com/gogpu/gogpu/compare/v0.9.0...v0.9.1
[0.9.0]: https://github.com/gogpu/gogpu/compare/v0.8.9...v0.9.0
[0.8.9]: https://github.com/gogpu/gogpu/compare/v0.8.8...v0.8.9
[0.8.8]: https://github.com/gogpu/gogpu/compare/v0.8.7...v0.8.8
[0.8.7]: https://github.com/gogpu/gogpu/compare/v0.8.6...v0.8.7
[0.8.6]: https://github.com/gogpu/gogpu/compare/v0.8.5...v0.8.6
[0.8.5]: https://github.com/gogpu/gogpu/compare/v0.8.4...v0.8.5
[0.8.4]: https://github.com/gogpu/gogpu/compare/v0.8.3...v0.8.4
[0.8.3]: https://github.com/gogpu/gogpu/compare/v0.8.2...v0.8.3
[0.8.2]: https://github.com/gogpu/gogpu/compare/v0.8.1...v0.8.2
[0.8.1]: https://github.com/gogpu/gogpu/compare/v0.8.0...v0.8.1
[0.8.0]: https://github.com/gogpu/gogpu/compare/v0.7.2...v0.8.0
[0.7.2]: https://github.com/gogpu/gogpu/compare/v0.7.1...v0.7.2
[0.7.1]: https://github.com/gogpu/gogpu/compare/v0.7.0...v0.7.1
[0.7.0]: https://github.com/gogpu/gogpu/compare/v0.6.2...v0.7.0
[0.6.2]: https://github.com/gogpu/gogpu/compare/v0.6.1...v0.6.2
[0.6.1]: https://github.com/gogpu/gogpu/compare/v0.6.0...v0.6.1
[0.6.0]: https://github.com/gogpu/gogpu/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/gogpu/gogpu/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/gogpu/gogpu/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/gogpu/gogpu/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/gogpu/gogpu/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/gogpu/gogpu/releases/tag/v0.1.0
