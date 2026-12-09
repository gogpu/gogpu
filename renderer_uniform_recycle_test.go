package gogpu

import (
	"testing"

	"github.com/gogpu/gputypes"
)

// A steady frame loop reuses its textured-quad uniform chunk instead of
// creating a buffer and bind group every frame, and a full release still
// frees the recycled chunks.
func TestTexQuadUniformChunksRecycledAcrossFrames(t *testing.T) {
	ctx, target, _ := newSharedEncoderTestContext(t)
	target.renderer.surfaceFormat = gputypes.TextureFormatBGRA8Unorm
	target.format = gputypes.TextureFormatBGRA8Unorm
	target.width, target.height = 1, 1
	tex, err := target.renderer.NewTextureFromRGBA(1, 1, []byte{255, 0, 0, 255})
	if err != nil {
		t.Fatalf("NewTextureFromRGBA: %v", err)
	}
	t.Cleanup(tex.Destroy)

	frame := func() {
		t.Helper()
		target.frameCleared = false
		if err := ctx.DrawTextureEx(tex, DrawTextureOptions{Width: 1, Height: 1, Alpha: 1}); err != nil {
			t.Fatalf("DrawTextureEx: %v", err)
		}
		target.submitFrameEncoder(target.renderer)
		target.renderer.pollSubmissions()
	}

	frame()
	if len(target.texQuadUniformChunks) != 1 {
		t.Fatalf("chunks after frame 1 = %d, want 1", len(target.texQuadUniformChunks))
	}
	first := target.texQuadUniformChunks[0].buffer
	target.recycleTexQuadUniformChunks()
	if len(target.texQuadUniformChunks) != 0 || len(target.texQuadUniformFree) != 1 {
		t.Fatalf("after recycle: in use %d, free %d; want 0, 1",
			len(target.texQuadUniformChunks), len(target.texQuadUniformFree))
	}

	frame()
	if got := target.texQuadUniformChunks[0].buffer; got != first {
		t.Fatal("frame 2 created a new uniform buffer instead of reusing frame 1's")
	}
	if got := target.texQuadUniformChunks[0].nextSlot; got != 1 {
		t.Fatalf("reused chunk nextSlot = %d, want 1 (reset to 0, then one draw)", got)
	}

	target.recycleTexQuadUniformChunks()
	target.releaseTexQuadUniformChunks()
	if len(target.texQuadUniformChunks) != 0 || len(target.texQuadUniformFree) != 0 {
		t.Fatalf("after release: in use %d, free %d; want 0, 0",
			len(target.texQuadUniformChunks), len(target.texQuadUniformFree))
	}
}
