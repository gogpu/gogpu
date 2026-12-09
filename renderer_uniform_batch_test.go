package gogpu

import (
	"testing"

	"github.com/gogpu/gogpu/gmath"
)

// Quad uniforms are uploaded with one WriteBuffer per run of slots. 150 quads
// span three uniform chunks; each has its own position and alpha, so a
// uniform written to the wrong slot, or not at all, shows in its pixel.
func TestTexturedQuadUniformsBatchedAcrossChunks(t *testing.T) {
	r, err := NewHeadlessRenderer()
	if err != nil {
		t.Skipf("headless renderer unavailable: %v", err)
	}
	t.Cleanup(func() {
		r.Destroy()
		r.ReleaseInstance()
	})
	white, err := r.NewTextureFromRGBA(1, 1, []byte{255, 255, 255, 255})
	if err != nil {
		t.Fatalf("NewTextureFromRGBA: %v", err)
	}
	t.Cleanup(white.Destroy)

	const quads, cols, cell = 150, 15, 4
	if quads <= 2*texQuadUniformChunkSlots {
		t.Fatalf("scene must span more than two chunks of %d slots", texQuadUniformChunkSlots)
	}
	alpha := func(i int) float32 { return float32(1+i%17) / 17 }
	img, err := r.RenderToImage(cols*cell, (quads/cols)*cell, func(dc *Context) {
		dc.ClearColor(gmath.Hex(0x000000))
		for i := 0; i < quads; i++ {
			if err := dc.DrawTextureEx(white, DrawTextureOptions{
				X: float32(i%cols*cell + 1), Y: float32(i/cols*cell + 1),
				Width: 2, Height: 2, Alpha: alpha(i),
			}); err != nil {
				t.Fatalf("DrawTextureEx(%d): %v", i, err)
			}
		}
	})
	if err != nil {
		t.Fatalf("RenderToImage: %v", err)
	}
	for i := 0; i < quads; i++ {
		x, y := i%cols*cell+1, i/cols*cell+1
		got := int(img.Pix[img.PixOffset(x, y)])
		want := int(alpha(i)*255 + 0.5)
		if d := got - want; d < -2 || d > 2 {
			t.Errorf("quad %d (chunk %d): red = %d, want %d", i, i/texQuadUniformChunkSlots, got, want)
		}
	}
}
