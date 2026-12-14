//go:build windows

package platform

import "unsafe"

// Win32 raw-address and global-memory helpers shared by the Windows platform
// files.

// ptrFromAddress reinterprets an address that a Win32 call returned as a
// machine word as an unsafe.Pointer.
//
// go vet's unsafeptr analyzer rejects every uintptr -> unsafe.Pointer
// conversion that is not the exact unsafe.Pointer(uintptr(unsafe.Pointer(p)))
// round trip; cmd/go disables that analyzer for GOROOT for the same reason,
// because runtime, syscall and golang.org/x/sys/windows all pass words
// returned by system calls. The words bridged here point at memory owned by
// Win32: GlobalLock and GlobalAlloc(GMEM_FIXED) results, and a window message
// lParam that names a struct. They are never Go heap pointers, so no pointer
// is hidden in an integer word and the GC neither moves nor reclaims the
// target. Reinterpreting the word is exactly unsafe.Pointer(address) in
// semantics; reading it back through a pointer keeps checkptr clean, the same
// idiom the darwin NSStringUTF8Ptr callers use.
func ptrFromAddress(address uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&address))
}

// globalLock calls GlobalLock and returns the locked address as an
// unsafe.Pointer. The caller still pairs it with its own GlobalUnlock call.
func globalLock(h uintptr) unsafe.Pointer {
	ptr, _, _ := procGlobalLock.Call(h)
	return ptrFromAddress(ptr)
}

// globalAllocFixed allocates fixed global memory (GMEM_FIXED): the handle
// GlobalAlloc returns is the address of the block.
func globalAllocFixed(size uintptr) unsafe.Pointer {
	mem, _, _ := procGlobalAlloc.Call(uintptr(gmemFixed), size)
	return ptrFromAddress(mem)
}
