package gmath

import (
	"math"
	"runtime"
	"testing"
)

// opaque returns two copies of v behind a pointer the compiler cannot see
// through. Benchmarks index it with i&1 so their inputs are loaded every
// iteration: with plain locals the compiler proved them loop-invariant and
// hoisted the work out of the loop, and most benchmarks reported 0.4 ns,
// the cost of the empty loop.
//
//go:noinline
func opaque[T any](v T) *[2]T {
	return &[2]T{v, v}
}

// ---------------------------------------------------------------------------
// Vec2 benchmarks
// ---------------------------------------------------------------------------

func BenchmarkVec2Add(b *testing.B) {
	b.ReportAllocs()
	v1 := opaque(NewVec2(1.5, 2.5))
	v2 := opaque(NewVec2(3.5, 4.5))
	var result Vec2
	for i := 0; b.Loop(); i++ {
		result = v1[i&1].Add(v2[i&1])
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec2Sub(b *testing.B) {
	b.ReportAllocs()
	v1 := opaque(NewVec2(5.5, 7.5))
	v2 := opaque(NewVec2(2.5, 3.5))
	var result Vec2
	for i := 0; b.Loop(); i++ {
		result = v1[i&1].Sub(v2[i&1])
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec2Mul(b *testing.B) {
	b.ReportAllocs()
	v := opaque(NewVec2(3.0, 4.0))
	var result Vec2
	for i := 0; b.Loop(); i++ {
		result = v[i&1].Mul(2.5)
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec2Dot(b *testing.B) {
	b.ReportAllocs()
	v1 := opaque(NewVec2(1.5, 2.5))
	v2 := opaque(NewVec2(3.5, 4.5))
	var result float32
	for i := 0; b.Loop(); i++ {
		result = v1[i&1].Dot(v2[i&1])
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec2Length(b *testing.B) {
	b.ReportAllocs()
	v := opaque(NewVec2(3.0, 4.0))
	var result float32
	for i := 0; b.Loop(); i++ {
		result = v[i&1].Length()
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec2LengthSquared(b *testing.B) {
	b.ReportAllocs()
	v := opaque(NewVec2(3.0, 4.0))
	var result float32
	for i := 0; b.Loop(); i++ {
		result = v[i&1].LengthSquared()
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec2Normalize(b *testing.B) {
	b.ReportAllocs()
	v := opaque(NewVec2(3.0, 4.0))
	var result Vec2
	for i := 0; b.Loop(); i++ {
		result = v[i&1].Normalize()
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec2Lerp(b *testing.B) {
	b.ReportAllocs()
	v1 := opaque(NewVec2(0, 0))
	v2 := opaque(NewVec2(10, 20))
	var result Vec2
	for i := 0; b.Loop(); i++ {
		result = v1[i&1].Lerp(v2[i&1], 0.5)
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec2Distance(b *testing.B) {
	b.ReportAllocs()
	v1 := opaque(NewVec2(0, 0))
	v2 := opaque(NewVec2(3, 4))
	var result float32
	for i := 0; b.Loop(); i++ {
		result = v1[i&1].Distance(v2[i&1])
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec2Rotate(b *testing.B) {
	b.ReportAllocs()
	v := opaque(NewVec2(1, 0))
	angle := opaque(float32(math.Pi / 4))
	var result Vec2
	for i := 0; b.Loop(); i++ {
		result = v[i&1].Rotate(angle[i&1])
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec2Clamp(b *testing.B) {
	b.ReportAllocs()
	v := opaque(NewVec2(5, -2))
	minV := opaque(NewVec2(0, 0))
	maxV := opaque(NewVec2(3, 3))
	var result Vec2
	for i := 0; b.Loop(); i++ {
		result = v[i&1].Clamp(minV[i&1], maxV[i&1])
	}
	runtime.KeepAlive(result)
}

// ---------------------------------------------------------------------------
// Vec3 benchmarks
// ---------------------------------------------------------------------------

func BenchmarkVec3Add(b *testing.B) {
	b.ReportAllocs()
	v1 := opaque(NewVec3(1.5, 2.5, 3.5))
	v2 := opaque(NewVec3(4.5, 5.5, 6.5))
	var result Vec3
	for i := 0; b.Loop(); i++ {
		result = v1[i&1].Add(v2[i&1])
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec3Sub(b *testing.B) {
	b.ReportAllocs()
	v1 := opaque(NewVec3(5.5, 7.5, 9.5))
	v2 := opaque(NewVec3(2.5, 3.5, 4.5))
	var result Vec3
	for i := 0; b.Loop(); i++ {
		result = v1[i&1].Sub(v2[i&1])
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec3Mul(b *testing.B) {
	b.ReportAllocs()
	v := opaque(NewVec3(3.0, 4.0, 5.0))
	var result Vec3
	for i := 0; b.Loop(); i++ {
		result = v[i&1].Mul(2.5)
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec3Cross(b *testing.B) {
	b.ReportAllocs()
	v1 := opaque(NewVec3(1, 0, 0))
	v2 := opaque(NewVec3(0, 1, 0))
	var result Vec3
	for i := 0; b.Loop(); i++ {
		result = v1[i&1].Cross(v2[i&1])
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec3Dot(b *testing.B) {
	b.ReportAllocs()
	v1 := opaque(NewVec3(1.5, 2.5, 3.5))
	v2 := opaque(NewVec3(4.5, 5.5, 6.5))
	var result float32
	for i := 0; b.Loop(); i++ {
		result = v1[i&1].Dot(v2[i&1])
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec3Length(b *testing.B) {
	b.ReportAllocs()
	v := opaque(NewVec3(3.0, 4.0, 5.0))
	var result float32
	for i := 0; b.Loop(); i++ {
		result = v[i&1].Length()
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec3Normalize(b *testing.B) {
	b.ReportAllocs()
	v := opaque(NewVec3(3.0, 4.0, 5.0))
	var result Vec3
	for i := 0; b.Loop(); i++ {
		result = v[i&1].Normalize()
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec3Lerp(b *testing.B) {
	b.ReportAllocs()
	v1 := opaque(NewVec3(0, 0, 0))
	v2 := opaque(NewVec3(10, 20, 30))
	var result Vec3
	for i := 0; b.Loop(); i++ {
		result = v1[i&1].Lerp(v2[i&1], 0.5)
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec3Reflect(b *testing.B) {
	b.ReportAllocs()
	v := opaque(NewVec3(1, -1, 0).Normalize())
	n := opaque(NewVec3(0, 1, 0))
	var result Vec3
	for i := 0; b.Loop(); i++ {
		result = v[i&1].Reflect(n[i&1])
	}
	runtime.KeepAlive(result)
}

// ---------------------------------------------------------------------------
// Vec4 benchmarks
// ---------------------------------------------------------------------------

func BenchmarkVec4Add(b *testing.B) {
	b.ReportAllocs()
	v1 := opaque(NewVec4(1.5, 2.5, 3.5, 4.5))
	v2 := opaque(NewVec4(5.5, 6.5, 7.5, 8.5))
	var result Vec4
	for i := 0; b.Loop(); i++ {
		result = v1[i&1].Add(v2[i&1])
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec4Sub(b *testing.B) {
	b.ReportAllocs()
	v1 := opaque(NewVec4(5.5, 6.5, 7.5, 8.5))
	v2 := opaque(NewVec4(1.5, 2.5, 3.5, 4.5))
	var result Vec4
	for i := 0; b.Loop(); i++ {
		result = v1[i&1].Sub(v2[i&1])
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec4Mul(b *testing.B) {
	b.ReportAllocs()
	v := opaque(NewVec4(3.0, 4.0, 5.0, 1.0))
	var result Vec4
	for i := 0; b.Loop(); i++ {
		result = v[i&1].Mul(2.5)
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec4Dot(b *testing.B) {
	b.ReportAllocs()
	v1 := opaque(NewVec4(1.5, 2.5, 3.5, 4.5))
	v2 := opaque(NewVec4(5.5, 6.5, 7.5, 8.5))
	var result float32
	for i := 0; b.Loop(); i++ {
		result = v1[i&1].Dot(v2[i&1])
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec4Length(b *testing.B) {
	b.ReportAllocs()
	v := opaque(NewVec4(1.0, 2.0, 3.0, 4.0))
	var result float32
	for i := 0; b.Loop(); i++ {
		result = v[i&1].Length()
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec4Normalize(b *testing.B) {
	b.ReportAllocs()
	v := opaque(NewVec4(1.0, 2.0, 3.0, 4.0))
	var result Vec4
	for i := 0; b.Loop(); i++ {
		result = v[i&1].Normalize()
	}
	runtime.KeepAlive(result)
}

func BenchmarkVec4Lerp(b *testing.B) {
	b.ReportAllocs()
	v1 := opaque(NewVec4(0, 0, 0, 0))
	v2 := opaque(NewVec4(10, 20, 30, 40))
	var result Vec4
	for i := 0; b.Loop(); i++ {
		result = v1[i&1].Lerp(v2[i&1], 0.5)
	}
	runtime.KeepAlive(result)
}

// ---------------------------------------------------------------------------
// Mat4 benchmarks — the core transform pipeline
// ---------------------------------------------------------------------------

func BenchmarkMat4Identity(b *testing.B) {
	b.ReportAllocs()
	var result Mat4
	for b.Loop() {
		result = Identity4()
	}
	runtime.KeepAlive(result)
}

func BenchmarkMat4Mul(b *testing.B) {
	b.ReportAllocs()
	// Realistic scenario: model * view matrix multiplication
	m1 := opaque(Translation(1, 2, 3))
	m2 := opaque(RotationZ(0.5))
	var result Mat4
	for i := 0; b.Loop(); i++ {
		result = m1[i&1].Mul(m2[i&1])
	}
	runtime.KeepAlive(result)
}

func BenchmarkMat4MulChain(b *testing.B) {
	// Simulates typical MVP chain: projection * view * model
	b.ReportAllocs()
	model := opaque(Translation(1, 2, 3))
	view := opaque(LookAt(NewVec3(0, 0, 5), Zero3(), UnitY()))
	proj := opaque(Perspective(float32(math.Pi/4), 16.0/9.0, 0.1, 100))
	var result Mat4
	for i := 0; b.Loop(); i++ {
		result = proj[i&1].Mul(view[i&1].Mul(model[i&1]))
	}
	runtime.KeepAlive(result)
}

func BenchmarkMat4MulVec4(b *testing.B) {
	// Per-vertex transform: the hottest inner loop in GPU frameworks
	b.ReportAllocs()
	mvp := opaque(Perspective(float32(math.Pi/4), 16.0/9.0, 0.1, 100).
		Mul(LookAt(NewVec3(0, 0, 5), Zero3(), UnitY())).
		Mul(Translation(1, 2, 3)))
	v := opaque(NewVec4(1.0, 2.0, 3.0, 1.0))
	var result Vec4
	for i := 0; b.Loop(); i++ {
		result = mvp[i&1].MulVec4(v[i&1])
	}
	runtime.KeepAlive(result)
}

func BenchmarkMat4MulVec3(b *testing.B) {
	b.ReportAllocs()
	m := opaque(Translation(10, 20, 30))
	v := opaque(NewVec3(1, 2, 3))
	var result Vec3
	for i := 0; b.Loop(); i++ {
		result = m[i&1].MulVec3(v[i&1])
	}
	runtime.KeepAlive(result)
}

func BenchmarkMat4Transpose(b *testing.B) {
	b.ReportAllocs()
	m := opaque(Translation(1, 2, 3))
	var result Mat4
	for i := 0; b.Loop(); i++ {
		result = m[i&1].Transpose()
	}
	runtime.KeepAlive(result)
}

func BenchmarkMat4Determinant(b *testing.B) {
	b.ReportAllocs()
	m := opaque(LookAt(NewVec3(0, 0, 5), Zero3(), UnitY()))
	var result float32
	for i := 0; b.Loop(); i++ {
		result = m[i&1].Determinant()
	}
	runtime.KeepAlive(result)
}

func BenchmarkMat4Perspective(b *testing.B) {
	b.ReportAllocs()
	var result Mat4
	for b.Loop() {
		result = Perspective(float32(math.Pi/4), 16.0/9.0, 0.1, 100)
	}
	runtime.KeepAlive(result)
}

func BenchmarkMat4Orthographic(b *testing.B) {
	b.ReportAllocs()
	var result Mat4
	for b.Loop() {
		result = Orthographic(-1, 1, -1, 1, 0.1, 100)
	}
	runtime.KeepAlive(result)
}

func BenchmarkMat4LookAt(b *testing.B) {
	b.ReportAllocs()
	eye := opaque(NewVec3(0, 0, 5))
	target := opaque(Zero3())
	up := opaque(UnitY())
	var result Mat4
	for i := 0; b.Loop(); i++ {
		result = LookAt(eye[i&1], target[i&1], up[i&1])
	}
	runtime.KeepAlive(result)
}

func BenchmarkMat4Translation(b *testing.B) {
	b.ReportAllocs()
	var result Mat4
	for b.Loop() {
		result = Translation(1, 2, 3)
	}
	runtime.KeepAlive(result)
}

func BenchmarkMat4Scale(b *testing.B) {
	b.ReportAllocs()
	var result Mat4
	for b.Loop() {
		result = Scale(2, 3, 4)
	}
	runtime.KeepAlive(result)
}

func BenchmarkMat4RotationX(b *testing.B) {
	b.ReportAllocs()
	var result Mat4
	for b.Loop() {
		result = RotationX(0.5)
	}
	runtime.KeepAlive(result)
}

func BenchmarkMat4RotationY(b *testing.B) {
	b.ReportAllocs()
	var result Mat4
	for b.Loop() {
		result = RotationY(0.5)
	}
	runtime.KeepAlive(result)
}

func BenchmarkMat4RotationZ(b *testing.B) {
	b.ReportAllocs()
	var result Mat4
	for b.Loop() {
		result = RotationZ(0.5)
	}
	runtime.KeepAlive(result)
}

func BenchmarkMat4RotationAxis(b *testing.B) {
	b.ReportAllocs()
	axis := opaque(NewVec3(1, 1, 0))
	var result Mat4
	for i := 0; b.Loop(); i++ {
		result = RotationAxis(axis[i&1], 0.5)
	}
	runtime.KeepAlive(result)
}

// ---------------------------------------------------------------------------
// Color benchmarks
// ---------------------------------------------------------------------------

func BenchmarkColorRGBA(b *testing.B) {
	b.ReportAllocs()
	var result Color
	for b.Loop() {
		result = RGBA(0.5, 0.6, 0.7, 0.8)
	}
	runtime.KeepAlive(result)
}

func BenchmarkColorHex(b *testing.B) {
	b.ReportAllocs()
	b.Run("RGB", func(b *testing.B) {
		b.ReportAllocs()
		var result Color
		for b.Loop() {
			result = Hex(0xFF8000)
		}
		runtime.KeepAlive(result)
	})
	b.Run("RGBA", func(b *testing.B) {
		b.ReportAllocs()
		var result Color
		for b.Loop() {
			result = Hex(0xFF000080)
		}
		runtime.KeepAlive(result)
	})
}

func BenchmarkColorLerp(b *testing.B) {
	b.ReportAllocs()
	c1 := opaque(Black)
	c2 := opaque(White)
	var result Color
	for i := 0; b.Loop(); i++ {
		result = c1[i&1].Lerp(c2[i&1], 0.5)
	}
	runtime.KeepAlive(result)
}

func BenchmarkColorPremultiply(b *testing.B) {
	b.ReportAllocs()
	c := opaque(NewColor(1, 0.5, 0.25, 0.5))
	var result Color
	for i := 0; b.Loop(); i++ {
		result = c[i&1].Premultiply()
	}
	runtime.KeepAlive(result)
}

func BenchmarkColorToVec4(b *testing.B) {
	b.ReportAllocs()
	c := opaque(NewColor(0.1, 0.2, 0.3, 0.4))
	var result Vec4
	for i := 0; b.Loop(); i++ {
		result = c[i&1].ToVec4()
	}
	runtime.KeepAlive(result)
}

func BenchmarkColorWithAlpha(b *testing.B) {
	b.ReportAllocs()
	c := opaque(Red)
	var result Color
	for i := 0; b.Loop(); i++ {
		result = c[i&1].WithAlpha(0.5)
	}
	runtime.KeepAlive(result)
}

// ---------------------------------------------------------------------------
// Batch benchmarks — simulating realistic per-frame workloads
// ---------------------------------------------------------------------------

// BenchmarkTransformBatch simulates transforming 1000 vertices through
// a typical MVP matrix, which is the core per-frame workload.
func BenchmarkTransformBatch(b *testing.B) {
	b.ReportAllocs()

	mvp := Perspective(float32(math.Pi/4), 16.0/9.0, 0.1, 100).
		Mul(LookAt(NewVec3(0, 0, 5), Zero3(), UnitY())).
		Mul(Translation(1, 2, 3))

	const vertexCount = 1000
	vertices := make([]Vec4, vertexCount)
	for i := range vertices {
		f := float32(i)
		vertices[i] = NewVec4(f*0.1, f*0.2, f*0.3, 1.0)
	}
	output := make([]Vec4, vertexCount)

	b.ResetTimer()
	for b.Loop() {
		for i, v := range vertices {
			output[i] = mvp.MulVec4(v)
		}
	}
	runtime.KeepAlive(output)
}

// BenchmarkColorLerpBatch simulates blending 1000 color pairs,
// common in gradient and animation rendering.
func BenchmarkColorLerpBatch(b *testing.B) {
	b.ReportAllocs()

	const count = 1000
	colors1 := make([]Color, count)
	colors2 := make([]Color, count)
	output := make([]Color, count)

	for i := range colors1 {
		f := float32(i) / float32(count)
		colors1[i] = NewColor(f, 1-f, f*0.5, 1)
		colors2[i] = NewColor(1-f, f, 0.5, 0.8)
	}

	b.ResetTimer()
	for b.Loop() {
		for i := range colors1 {
			output[i] = colors1[i].Lerp(colors2[i], 0.5)
		}
	}
	runtime.KeepAlive(output)
}
