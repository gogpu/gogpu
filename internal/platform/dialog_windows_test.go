//go:build windows

package platform

import (
	"testing"
	"unsafe"
)

func TestDlgBuildFilterSpec(t *testing.T) {
	tests := []struct {
		name string
		exts []string
		want string
	}{
		{
			name: "already glob-prefixed",
			exts: []string{"*.png", "*.jpg"},
			want: "*.png;*.jpg",
		},
		{
			name: "bare extensions",
			exts: []string{"png", "jpg"},
			want: "*.png;*.jpg",
		},
		{
			name: "dot-prefixed",
			exts: []string{".png", ".gif"},
			want: "*.png;*.gif",
		},
		{
			name: "mixed formats",
			exts: []string{"*.png", "jpg", ".gif"},
			want: "*.png;*.jpg;*.gif",
		},
		{
			name: "single extension",
			exts: []string{"pdf"},
			want: "*.pdf",
		},
		{
			name: "nil slice falls back to wildcard",
			exts: nil,
			want: defaultFilterPattern,
		},
		{
			name: "empty slice falls back to wildcard",
			exts: []string{},
			want: defaultFilterPattern,
		},
		{
			name: "blank entries are skipped",
			exts: []string{"", "*.", "."},
			want: defaultFilterPattern,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := dlgBuildFilterSpec(tt.exts)
			if got != tt.want {
				t.Errorf("dlgBuildFilterSpec(%v) = %q, want %q", tt.exts, got, tt.want)
			}
		})
	}
}

func TestComVtblReadsFirstWord(t *testing.T) {
	// The full 64-entry array: comVtbl converts the vtable pointer to
	// *[64]uintptr, and checkptr under -race rejects that when the backing
	// allocation is smaller. Real COM vtables live in GlobalAlloc'd memory.
	vtbl := [64]uintptr{2: 0x3333, 3: 0x4444}
	obj := struct{ vtbl unsafe.Pointer }{vtbl: unsafe.Pointer(&vtbl[0])}
	got := comVtbl(unsafe.Pointer(&obj))
	if got[2] != 0x3333 || got[3] != 0x4444 {
		t.Fatalf("comVtbl = %#v, want the vtable words", got[:4])
	}
}

func TestComNilObject(t *testing.T) {
	if p := shellItemPath(nil); p != "" {
		t.Fatalf("shellItemPath(nil) = %q, want empty", p)
	}
	comRelease(nil) // a nil interface pointer must not reach Release
}
