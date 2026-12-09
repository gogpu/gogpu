package gogpu

import (
	"bytes"
	"strings"
	"testing"

	"github.com/gogpu/gogpu/internal/platform"
	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
)

func TestPickSurfaceFormat(t *testing.T) {
	for _, testCase := range []struct {
		name         string
		capabilities *wgpu.SurfaceCapabilities
		want         gputypes.TextureFormat
		wantErr      bool
	}{
		{name: "both offered takes BGRA8Unorm", capabilities: &wgpu.SurfaceCapabilities{Formats: []gputypes.TextureFormat{
			gputypes.TextureFormatRGBA8Unorm, gputypes.TextureFormatBGRA8Unorm,
		}}, want: gputypes.TextureFormatBGRA8Unorm},
		{name: "RGBA8Unorm alone, as Android offers", capabilities: &wgpu.SurfaceCapabilities{Formats: []gputypes.TextureFormat{
			gputypes.TextureFormatRGBA8UnormSrgb, gputypes.TextureFormatRGBA8Unorm, gputypes.TextureFormatRGB10A2Unorm,
		}}, want: gputypes.TextureFormatRGBA8Unorm},
		{name: "no capabilities keeps BGRA8Unorm", want: gputypes.TextureFormatBGRA8Unorm},
		{name: "no formats keeps BGRA8Unorm", capabilities: &wgpu.SurfaceCapabilities{}, want: gputypes.TextureFormatBGRA8Unorm},
		{name: "neither offered", capabilities: &wgpu.SurfaceCapabilities{Formats: []gputypes.TextureFormat{
			gputypes.TextureFormatRGB10A2Unorm, gputypes.TextureFormatRGBA16Float,
		}}, wantErr: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := pickSurfaceFormat(testCase.capabilities, preferredSurfaceFormats)
			if testCase.wantErr {
				if err == nil || !strings.Contains(err.Error(), gputypes.TextureFormatRGB10A2Unorm.String()) {
					t.Errorf("pickSurfaceFormat = %v, %v; want an error naming what the surface offers", got, err)
				}
				return
			}
			if err != nil || got != testCase.want {
				t.Errorf("pickSurfaceFormat = %v, %v; want %v", got, err, testCase.want)
			}
		})
	}
}

// offerSurfaceFormats makes every surface for the rest of the test offer formats
// alone, its other capabilities as the adapter answers them.
func offerSurfaceFormats(t *testing.T, formats ...gputypes.TextureFormat) {
	t.Helper()
	query := surfaceCapabilitiesFn
	surfaceCapabilitiesFn = func(adapter *wgpu.Adapter, surface *wgpu.Surface) *wgpu.SurfaceCapabilities {
		capabilities := query(adapter, surface)
		if capabilities == nil {
			return nil
		}
		offered := *capabilities
		offered.Formats = formats
		return &offered
	}
	t.Cleanup(func() { surfaceCapabilitiesFn = query })
}

func TestHostLoop_NewWindowTakesBGRA8UnormWhenItsSurfaceOffersIt(t *testing.T) {
	_, loop, window := startedHostLoop(t, &mockWindow{windowID: 1, width: 4, height: 2})
	defer loop.Stop()

	if got := window.SurfaceFormat(); got != gputypes.TextureFormatBGRA8Unorm {
		t.Errorf("SurfaceFormat = %v, want BGRA8Unorm", got)
	}
}

func TestHostLoop_ASurfaceOfferingRGBA8UnormAloneDrawsInIt(t *testing.T) {
	offerSurfaceFormats(t, gputypes.TextureFormatRGBA8Unorm)
	app, loop, _ := startedHostLoopWithNoWindow(t, []platform.PlatformWindow{&mockWindow{windowID: 1, width: 4, height: 2}})
	defer loop.Stop()
	// An image rendered before the first window builds the pipelines in the
	// format the renderer had then, which the window's must replace.
	if _, err := app.renderer.RenderToImage(2, 2, func(context *Context) {
		context.Clear(0, 0, 1, 1)
		if err := context.DrawTriangle(0, 0, 0, 1); err != nil {
			t.Errorf("DrawTriangle: %v", err)
		}
	}); err != nil {
		t.Fatalf("RenderToImage: %v", err)
	}

	window, err := loop.NewWindow(DefaultConfig())
	if err != nil {
		t.Fatalf("NewWindow: %v", err)
	}
	window.Show()

	if got := window.SurfaceFormat(); got != gputypes.TextureFormatRGBA8Unorm {
		t.Errorf("SurfaceFormat = %v, want RGBA8Unorm", got)
	}
	// The software backend draws with a pipeline of another format, so the
	// release is checked, not the draw.
	if app.renderer.trianglePipeline != nil || app.renderer.texQuadPipeline != nil {
		t.Error("the pipelines built in BGRA8Unorm were kept for the RGBA8Unorm window")
	}
	drawFilledFrame(t, loop, window, 255, 0, 0)
	context, ok, err := loop.BeginFrame(window)
	if !ok {
		t.Fatalf("BeginFrame: got ok=false, error %v", err)
	}
	if err := context.DrawTriangle(1, 0, 0, 1); err != nil {
		t.Errorf("DrawTriangle: %v", err)
	}
	if err := loop.EndFrame(context); err != nil {
		t.Errorf("EndFrame: %v", err)
	}
	if presented := readSurface(t, window.surface); !bytes.Equal(presented[:4], []byte{255, 0, 0, 255}) {
		t.Errorf("the triangle's background presented %v, want red", presented[:4])
	}
	// The offscreen render now draws in RGBA8Unorm, read back unswapped.
	image, err := app.renderer.RenderToImage(2, 2, func(context *Context) { context.Clear(1, 0, 0, 1) })
	if err != nil {
		t.Fatalf("RenderToImage: %v", err)
	}
	if !bytes.Equal(image.Pix[:4], []byte{255, 0, 0, 255}) {
		t.Errorf("RenderToImage read back %v, want red", image.Pix[:4])
	}
}

func TestHostLoop_NewWindowWhoseSurfaceLacksTheFirstsFormatFails(t *testing.T) {
	_, loop, _ := startedHostLoopWithNoWindow(t, []platform.PlatformWindow{
		&mockWindow{windowID: 1, width: 4, height: 2},
		&mockWindow{windowID: 2, width: 4, height: 2},
	})
	defer loop.Stop()
	if _, err := loop.NewWindow(DefaultConfig()); err != nil {
		t.Fatalf("NewWindow: %v", err)
	}
	offerSurfaceFormats(t, gputypes.TextureFormatRGBA8Unorm)

	if _, err := loop.NewWindow(DefaultConfig()); err == nil || !strings.Contains(err.Error(), gputypes.TextureFormatBGRA8Unorm.String()) {
		t.Errorf("NewWindow = %v, want an error naming BGRA8Unorm, the first surface's format", err)
	}
}
