//go:build windows

package platform

import (
	"bytes"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The tests below call the COM vtable callbacks directly: they are plain Go
// functions behind syscall.NewCallback, so the whole drag-source state machine
// runs without OLE. Constructing the objects also registers every callback
// with syscall.NewCallback; a parameter type the runtime rejects would panic
// there.

func TestBuildDropFilesHGlobal(t *testing.T) {
	paths := []string{`C:\alpha.txt`, `D:\beta.txt`}
	h, err := buildDropFilesHGlobal(paths)
	if err != nil {
		t.Fatalf("buildDropFilesHGlobal: %v", err)
	}
	defer procGlobalFree.Call(h)

	ptr := globalLock(h)
	if ptr == nil {
		t.Fatal("GlobalLock returned nil")
	}
	defer procGlobalUnlock.Call(h)

	headerSize := uint32(unsafe.Sizeof(dropFiles{}))
	hdr := (*dropFiles)(ptr)
	if hdr.pFiles != headerSize {
		t.Fatalf("pFiles = %d, want %d", hdr.pFiles, headerSize)
	}
	if hdr.fWide != 1 {
		t.Fatalf("fWide = %d, want 1 (Unicode)", hdr.fWide)
	}

	// The wide string list after the header: each path null-terminated, then
	// the final null (the double-null terminator).
	var want []uint16
	for _, p := range paths {
		u16, err := windows.UTF16FromString(p)
		if err != nil {
			t.Fatalf("UTF16FromString(%q): %v", p, err)
		}
		want = append(want, u16...)
	}
	want = append(want, 0)

	got := unsafe.Slice((*uint16)(unsafe.Add(ptr, uintptr(headerSize))), len(want))
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("path data[%d] = %d, want %d", i, got[i], want[i])
		}
	}
}

func TestSimpleDataObjectCallbacks(t *testing.T) {
	hGlobal, err := buildDropFilesHGlobal([]string{`C:\drag.txt`})
	if err != nil {
		t.Fatalf("buildDropFilesHGlobal: %v", err)
	}
	obj := newSimpleDataObject(hGlobal)
	if obj == nil {
		procGlobalFree.Call(hGlobal)
		t.Fatal("newSimpleDataObject returned nil")
	}
	this := unsafe.Pointer(obj)

	var out unsafe.Pointer
	if hr := dataObjQueryInterface(this, unsafe.Pointer(&iidIUnknown), unsafe.Pointer(&out)); hr != 0 {
		t.Fatalf("QueryInterface(IUnknown) = 0x%X, want S_OK", hr)
	}
	if out != this {
		t.Fatalf("QueryInterface(IUnknown) out = %p, want %p", out, this)
	}
	if obj.refCount != 2 {
		t.Fatalf("refCount after QueryInterface = %d, want 2", obj.refCount)
	}
	out = this
	if hr := dataObjQueryInterface(this, unsafe.Pointer(&iidIDropSource), unsafe.Pointer(&out)); hr != 0x80004002 {
		t.Fatalf("QueryInterface(IDropSource) = 0x%X, want E_NOINTERFACE", hr)
	}
	if out != nil {
		t.Fatal("QueryInterface(E_NOINTERFACE) did not null the out pointer")
	}
	if hr := dataObjQueryInterface(this, unsafe.Pointer(&iidIUnknown), nil); hr != 0x80070057 {
		t.Fatalf("QueryInterface(nil out) = 0x%X, want E_INVALIDARG", hr)
	}

	fmtEtc := formatETC{cfFormat: cfHDROP, dwAspect: dvaspectContent, lindex: -1, tymed: tymedHGlobal}
	if hr := dataObjQueryGetData(this, unsafe.Pointer(&fmtEtc)); hr != 0 {
		t.Fatalf("QueryGetData(CF_HDROP) = 0x%X, want S_OK", hr)
	}
	other := formatETC{cfFormat: 1, tymed: tymedHGlobal}
	if hr := dataObjQueryGetData(this, unsafe.Pointer(&other)); hr != 0x80040064 {
		t.Fatalf("QueryGetData(other) = 0x%X, want DV_E_FORMATETC", hr)
	}

	// GetData duplicates the HGLOBAL into the STGMEDIUM for the caller.
	var med stgMedium
	if hr := dataObjGetData(this, unsafe.Pointer(&fmtEtc), unsafe.Pointer(&med)); hr != 0 {
		t.Fatalf("GetData = 0x%X, want S_OK", hr)
	}
	if med.tymed != tymedHGlobal || med.hGlobal == 0 || med.pUnkForRelease != 0 {
		t.Fatalf("STGMEDIUM = %+v, want hGlobal with tymedHGlobal", med)
	}
	defer procGlobalFree.Call(med.hGlobal)

	srcSize, _, _ := procGlobalSize.Call(hGlobal)
	dstSize, _, _ := procGlobalSize.Call(med.hGlobal)
	if srcSize == 0 || dstSize != srcSize {
		t.Fatalf("GlobalSize: source %d, copy %d — want equal, non-zero", srcSize, dstSize)
	}
	srcLock := globalLock(hGlobal)
	dstLock := globalLock(med.hGlobal)
	if srcLock == nil || dstLock == nil {
		t.Fatal("GlobalLock failed while comparing the copy")
	}
	if !bytes.Equal(unsafe.Slice((*byte)(dstLock), dstSize), unsafe.Slice((*byte)(srcLock), srcSize)) {
		t.Fatal("GetData copy differs from the source HGLOBAL")
	}
	procGlobalUnlock.Call(hGlobal)
	procGlobalUnlock.Call(med.hGlobal)

	// EnumFormatEtc hands out an enumerator for the same single format.
	var enumOut unsafe.Pointer
	if hr := dataObjEnumFormatEtc(this, 1, unsafe.Pointer(&enumOut)); hr != 0 || enumOut == nil {
		t.Fatalf("EnumFormatEtc(DATADIR_GET) = 0x%X, out=%p", hr, enumOut)
	}
	if hr := dataObjEnumFormatEtc(this, 2, unsafe.Pointer(&enumOut)); hr != 0x80004001 {
		t.Fatalf("EnumFormatEtc(DATADIR_SET) = 0x%X, want E_NOTIMPL", hr)
	}

	// The last Release frees the HGLOBAL.
	if rc := dataObjRelease(this); rc != 1 {
		t.Fatalf("Release = %d, want 1", rc)
	}
	if rc := dataObjRelease(this); rc != 0 {
		t.Fatalf("Release = %d, want 0", rc)
	}
	if obj.hGlobal != 0 {
		t.Fatal("final Release did not free the HGLOBAL")
	}
}

func TestFormatEnumeratorCallbacks(t *testing.T) {
	enum := newFormatEnumerator()
	if enum == nil {
		t.Fatal("newFormatEnumerator returned nil")
	}
	this := unsafe.Pointer(enum)

	var out unsafe.Pointer
	if hr := enumFmtQueryInterface(this, unsafe.Pointer(&iidIEnumFORMATETC), unsafe.Pointer(&out)); hr != 0 || out != this {
		t.Fatalf("QueryInterface(IEnumFORMATETC) = 0x%X, out=%p", hr, out)
	}

	var etc formatETC
	var fetched uint32
	if hr := enumFmtNext(this, 1, unsafe.Pointer(&etc), unsafe.Pointer(&fetched)); hr != 0 {
		t.Fatalf("Next(first) = 0x%X, want S_OK", hr)
	}
	if fetched != 1 || etc.cfFormat != cfHDROP || etc.dwAspect != dvaspectContent || etc.lindex != -1 || etc.tymed != tymedHGlobal {
		t.Fatalf("Next(first) filled %+v, fetched %d", etc, fetched)
	}

	fetched = 0
	if hr := enumFmtNext(this, 1, unsafe.Pointer(&etc), unsafe.Pointer(&fetched)); hr != 1 {
		t.Fatalf("Next(past end) = 0x%X, want S_FALSE", hr)
	}
	if fetched != 0 {
		t.Fatalf("Next(past end) fetched = %d, want 0", fetched)
	}

	// Asking for two entries yields one and reports S_FALSE.
	if hr := enumFmtReset(this); hr != 0 {
		t.Fatalf("Reset = 0x%X, want S_OK", hr)
	}
	var two [2]formatETC
	if hr := enumFmtNext(this, 2, unsafe.Pointer(&two[0]), unsafe.Pointer(&fetched)); hr != 1 {
		t.Fatalf("Next(2) = 0x%X, want S_FALSE", hr)
	}
	if fetched != 1 || two[0].cfFormat != cfHDROP || two[1].cfFormat != 0 {
		t.Fatalf("Next(2) fetched %d, entries %+v", fetched, two)
	}
	if hr := enumFmtNext(this, 1, nil, nil); hr != 0x80070057 {
		t.Fatalf("Next(nil rgelt) = 0x%X, want E_INVALIDARG", hr)
	}

	// Skip clamps at the single entry.
	if hr := enumFmtReset(this); hr != 0 {
		t.Fatalf("Reset = 0x%X, want S_OK", hr)
	}
	if hr := enumFmtSkip(this, 1); hr != 0 {
		t.Fatalf("Skip(1) = 0x%X, want S_OK", hr)
	}
	if hr := enumFmtSkip(this, 1); hr != 1 {
		t.Fatalf("Skip past end = 0x%X, want S_FALSE", hr)
	}

	// Clone returns an independent enumerator at the same position.
	if hr := enumFmtReset(this); hr != 0 {
		t.Fatalf("Reset = 0x%X, want S_OK", hr)
	}
	if hr := enumFmtSkip(this, 1); hr != 0 {
		t.Fatalf("Skip(1) = 0x%X, want S_OK", hr)
	}
	var cloneOut unsafe.Pointer
	if hr := enumFmtClone(this, unsafe.Pointer(&cloneOut)); hr != 0 || cloneOut == nil {
		t.Fatalf("Clone = 0x%X, out=%p", hr, cloneOut)
	}
	clone := (*formatEnumerator)(cloneOut)
	if clone.index != 1 {
		t.Fatalf("clone index = %d, want 1", clone.index)
	}
	fetched = 0
	if hr := enumFmtNext(cloneOut, 1, unsafe.Pointer(&etc), unsafe.Pointer(&fetched)); hr != 1 || fetched != 0 {
		t.Fatalf("clone Next = 0x%X, fetched %d — want S_FALSE, 0", hr, fetched)
	}
}

func TestDropSourceCallbacks(t *testing.T) {
	src := newSimpleDropSource()
	if src == nil {
		t.Fatal("newSimpleDropSource returned nil")
	}
	this := unsafe.Pointer(src)

	var out unsafe.Pointer
	if hr := dropSrcQueryInterface(this, unsafe.Pointer(&iidIDropSource), unsafe.Pointer(&out)); hr != 0 || out != this {
		t.Fatalf("QueryInterface(IDropSource) = 0x%X, out=%p", hr, out)
	}
	if hr := dropSrcQueryInterface(this, unsafe.Pointer(&iidIDataObject), unsafe.Pointer(&out)); hr != 0x80004002 {
		t.Fatalf("QueryInterface(IDataObject) = 0x%X, want E_NOINTERFACE", hr)
	}

	if hr := dropSrcQueryContinueDrag(this, 1, 0); hr != dragdropSCancel {
		t.Fatalf("QueryContinueDrag(escape) = 0x%X, want DRAGDROP_S_CANCEL", hr)
	}
	if hr := dropSrcQueryContinueDrag(this, 0, 0); hr != 0x00040100 {
		t.Fatalf("QueryContinueDrag(no button) = 0x%X, want DRAGDROP_S_DROP", hr)
	}
	if hr := dropSrcQueryContinueDrag(this, 0, 0x0001); hr != 0 {
		t.Fatalf("QueryContinueDrag(left held) = 0x%X, want S_OK", hr)
	}
	if hr := dropSrcGiveFeedback(this, 0); hr != 0x00040102 {
		t.Fatalf("GiveFeedback = 0x%X, want DRAGDROP_S_USEDEFAULTCURSORS", hr)
	}

	// One reference from construction plus one from QueryInterface.
	if rc := dropSrcRelease(this); rc != 1 {
		t.Fatalf("Release = %d, want 1", rc)
	}
	if rc := dropSrcRelease(this); rc != 0 {
		t.Fatalf("Release = %d, want 0", rc)
	}
}
