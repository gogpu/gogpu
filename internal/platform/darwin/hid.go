//go:build darwin

package darwin

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/go-webgpu/goffi/ffi"
	"github.com/go-webgpu/goffi/types"
)

// ErrHIDUnavailable reports that the IOKit HID functions could not be loaded.
var ErrHIDUnavailable = errors.New("darwin: IOKit HID functions not loaded")

// HID usages for a generic desktop mouse (HID Usage Tables, page 0x01).
const (
	hidPageGenericDesktop = 0x01
	hidUsageMouse         = 0x02
)

// IOHIDCheckAccess results (IOKit/hidsystem/IOHIDLib.h).
const (
	hidAccessGranted = 0
	hidAccessDenied  = 1
)

// hidRequestTypeListenEvent is kIOHIDRequestTypeListenEvent: the Input
// Monitoring permission, which reading a mouse through IOHIDManager needs on
// macOS 10.15 and later.
const hidRequestTypeListenEvent = 1

// hid holds the IOKit and CoreFoundation symbols for raw mouse input.
var hid struct {
	once sync.Once
	err  error

	managerCreate      unsafe.Pointer // IOHIDManagerCreate
	setDeviceMatching  unsafe.Pointer // IOHIDManagerSetDeviceMatching
	registerValueCB    unsafe.Pointer // IOHIDManagerRegisterInputValueCallback
	scheduleRunLoop    unsafe.Pointer // IOHIDManagerScheduleWithRunLoop
	unscheduleRunLoop  unsafe.Pointer // IOHIDManagerUnscheduleFromRunLoop
	setValueMatching   unsafe.Pointer // IOHIDManagerSetInputValueMatching
	managerOpen        unsafe.Pointer // IOHIDManagerOpen
	managerClose       unsafe.Pointer // IOHIDManagerClose
	valueGetElement    unsafe.Pointer // IOHIDValueGetElement
	valueGetInteger    unsafe.Pointer // IOHIDValueGetIntegerValue
	elementUsagePage   unsafe.Pointer // IOHIDElementGetUsagePage
	elementUsage       unsafe.Pointer // IOHIDElementGetUsage
	elementIsRelative  unsafe.Pointer // IOHIDElementIsRelative
	checkAccess        unsafe.Pointer // IOHIDCheckAccess (macOS 10.15+; may be nil)
	runLoopGetMain     unsafe.Pointer // CFRunLoopGetMain
	cfRelease          unsafe.Pointer // CFRelease
	commonModes        uintptr        // kCFRunLoopCommonModes (a CFStringRef constant)
	valueCallback      uintptr        // the IOHIDValueCallback, shared by all managers
	cifPtrU32ToPtr     *types.CallInterface
	cifPtrPtrToVoid    *types.CallInterface
	cifPtrPtrPtrToVoid *types.CallInterface
	cifPtrU32ToI32     *types.CallInterface
	cifPtrToPtr        *types.CallInterface
	cifPtrToI64        *types.CallInterface
	cifPtrToU32        *types.CallInterface
	cifPtrToU8         *types.CallInterface
	cifVoidToPtr       *types.CallInterface
	cifPtrToVoid       *types.CallInterface
	cifU32ToU32        *types.CallInterface
}

func initHID() error {
	hid.once.Do(func() {
		hid.err = loadHID()
	})
	return hid.err
}

func loadHID() error {
	iokit, err := ffi.LoadLibrary("/System/Library/Frameworks/IOKit.framework/IOKit")
	if err != nil {
		return errors.Join(ErrHIDUnavailable, err)
	}
	cf, err := ffi.LoadLibrary("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation")
	if err != nil {
		return errors.Join(ErrHIDUnavailable, err)
	}
	for _, s := range []struct {
		lib  unsafe.Pointer
		name string
		dst  *unsafe.Pointer
	}{
		{iokit, "IOHIDManagerCreate", &hid.managerCreate},
		{iokit, "IOHIDManagerSetDeviceMatching", &hid.setDeviceMatching},
		{iokit, "IOHIDManagerRegisterInputValueCallback", &hid.registerValueCB},
		{iokit, "IOHIDManagerScheduleWithRunLoop", &hid.scheduleRunLoop},
		{iokit, "IOHIDManagerUnscheduleFromRunLoop", &hid.unscheduleRunLoop},
		{iokit, "IOHIDManagerSetInputValueMatching", &hid.setValueMatching},
		{iokit, "IOHIDManagerOpen", &hid.managerOpen},
		{iokit, "IOHIDManagerClose", &hid.managerClose},
		{iokit, "IOHIDValueGetElement", &hid.valueGetElement},
		{iokit, "IOHIDValueGetIntegerValue", &hid.valueGetInteger},
		{iokit, "IOHIDElementGetUsagePage", &hid.elementUsagePage},
		{iokit, "IOHIDElementGetUsage", &hid.elementUsage},
		{iokit, "IOHIDElementIsRelative", &hid.elementIsRelative},
		{cf, "CFRunLoopGetMain", &hid.runLoopGetMain},
		{cf, "CFRelease", &hid.cfRelease},
	} {
		if *s.dst, err = ffi.GetSymbol(s.lib, s.name); err != nil {
			return errors.Join(ErrHIDUnavailable, err)
		}
	}
	// The run loop functions compare the mode with kCFRunLoopCommonModes by
	// pointer, not by value: a string with the same text would name a mode
	// of its own that never runs. The managers also keep the mode without
	// retaining it, and the constant lives as long as the process.
	commonModes, err := ffi.GetSymbol(cf, "kCFRunLoopCommonModes")
	if err != nil {
		return errors.Join(ErrHIDUnavailable, err)
	}
	hid.commonModes = *(*uintptr)(commonModes)
	if hid.commonModes == 0 {
		return ErrHIDUnavailable
	}
	// IOHIDCheckAccess exists from macOS 10.15, where Input Monitoring began.
	// Before that no permission is needed.
	hid.checkAccess, _ = ffi.GetSymbol(iokit, "IOHIDCheckAccess")

	ptr, u32, i32 := types.PointerTypeDescriptor, types.UInt32TypeDescriptor, types.SInt32TypeDescriptor
	for _, c := range []struct {
		cif  **types.CallInterface
		ret  *types.TypeDescriptor
		args []*types.TypeDescriptor
	}{
		{&hid.cifPtrU32ToPtr, ptr, []*types.TypeDescriptor{ptr, u32}},
		{&hid.cifPtrPtrToVoid, types.VoidTypeDescriptor, []*types.TypeDescriptor{ptr, ptr}},
		{&hid.cifPtrPtrPtrToVoid, types.VoidTypeDescriptor, []*types.TypeDescriptor{ptr, ptr, ptr}},
		{&hid.cifPtrU32ToI32, i32, []*types.TypeDescriptor{ptr, u32}},
		{&hid.cifPtrToPtr, ptr, []*types.TypeDescriptor{ptr}},
		{&hid.cifPtrToI64, types.SInt64TypeDescriptor, []*types.TypeDescriptor{ptr}},
		{&hid.cifPtrToU32, u32, []*types.TypeDescriptor{ptr}},
		{&hid.cifPtrToU8, types.UInt8TypeDescriptor, []*types.TypeDescriptor{ptr}},
		{&hid.cifVoidToPtr, ptr, nil},
		{&hid.cifPtrToVoid, types.VoidTypeDescriptor, []*types.TypeDescriptor{ptr}},
		{&hid.cifU32ToU32, u32, []*types.TypeDescriptor{u32}},
	} {
		*c.cif = &types.CallInterface{}
		if err := ffi.PrepareCallInterface(*c.cif, types.DefaultCall, c.ret, c.args); err != nil {
			return errors.Join(ErrHIDUnavailable, err)
		}
	}

	// void (*IOHIDValueCallback)(void *context, IOReturn result, void *sender,
	// IOHIDValueRef value). One callback serves every manager: context is
	// the token of the HIDMouse it belongs to.
	hid.valueCallback = ffi.NewCallback(func(context, _, _, value uintptr) uintptr {
		if m, ok := hidMice.Load(context); ok {
			m.(*HIDMouse).deliver(value)
		}
		return 0
	})
	return nil
}

// hidCall calls fn with the given argument values and returns the result,
// widened to 64 bits. The result buffer is 8 bytes whatever the return type,
// so that a narrow return cannot write past it; scalar results are read
// from its low bytes (little-endian on both darwin targets).
func hidCall(cif *types.CallInterface, fn unsafe.Pointer, args ...unsafe.Pointer) uint64 {
	var result uint64
	if _, err := ffi.CallFunction(cif, fn, unsafe.Pointer(&result), args); err != nil {
		return 0
	}
	return result
}

// HIDAccessDenied reports whether the user denied the Input Monitoring
// permission that reading the mouse through IOKit HID needs (macOS 10.15+).
// It is false when the permission was granted, has not been asked for yet,
// or does not exist (before macOS 10.15), and when IOKit cannot be loaded.
func HIDAccessDenied() bool {
	if initHID() != nil || hid.checkAccess == nil {
		return false
	}
	req := uint32(hidRequestTypeListenEvent)
	access := uint32(hidCall(hid.cifU32ToU32, hid.checkAccess, unsafe.Pointer(&req)))
	return access == hidAccessDenied
}

// HIDAvailable reports whether the IOKit HID functions are loaded.
func HIDAvailable() bool {
	return initHID() == nil
}

// HIDMouse reads relative motion from every mouse through an IOHIDManager
// scheduled on the main run loop. Its handler is called on the main thread,
// while the run loop runs (inside the event pump), once per HID value:
// usagePage and usage name the element (X is 0x01/0x30, Y is 0x01/0x31),
// relative tells a relative element from an absolute one, and value is the
// integer value in device units.
type HIDMouse struct {
	manager uintptr
	token   uintptr
	handler func(usagePage, usage uint32, relative bool, value int64)
}

// hidMice maps a HIDMouse's token (the callback context) to the HIDMouse.
var (
	hidMice      sync.Map
	hidNextToken atomic.Uintptr
)

// ErrHIDNotPermitted reports that IOHIDManagerOpen was refused for lack of
// the Input Monitoring permission (kIOReturnNotPermitted).
var ErrHIDNotPermitted = errors.New("darwin: Input Monitoring permission not granted")

// ioReturnNotPermitted is kIOReturnNotPermitted.
const ioReturnNotPermitted = 0xe00002e2

// OpenHIDMouse creates an IOHIDManager that matches generic desktop mice,
// opens it and schedules it on the main run loop. Main thread only.
//
// Opening needs the Input Monitoring permission on macOS 10.15 and later.
// The first attempt makes macOS ask the user; until the permission is
// granted (and the app relaunched, which macOS requires), it fails with
// kIOReturnNotPermitted, and OpenHIDMouse returns ErrHIDNotPermitted and no
// HIDMouse. IOHIDManagerOpen reports the first error of any matched device:
// for another error (a mouse seized by another driver, say) the other mice
// still opened, so the HIDMouse is returned along with the error.
func OpenHIDMouse(handler func(usagePage, usage uint32, relative bool, value int64)) (*HIDMouse, error) {
	if err := initHID(); err != nil {
		return nil, err
	}
	var alloc uintptr // kCFAllocatorDefault
	options := uint32(0)
	manager := uintptr(hidCall(hid.cifPtrU32ToPtr, hid.managerCreate,
		unsafe.Pointer(&alloc), unsafe.Pointer(&options)))
	if manager == 0 {
		return nil, errors.New("darwin: IOHIDManagerCreate failed")
	}
	m := &HIDMouse{manager: manager, token: hidNextToken.Add(1), handler: handler}

	// Devices: generic desktop mice. Values: only the generic desktop page
	// (X, Y, wheel), so that buttons do not cost a callback each.
	devices := matchingDictionary(map[string]int64{"DeviceUsagePage": hidPageGenericDesktop, "DeviceUsage": hidUsageMouse})
	values := matchingDictionary(map[string]int64{"UsagePage": hidPageGenericDesktop})
	if devices.IsNil() || values.IsNil() {
		for _, d := range []ID{devices, values} {
			if !d.IsNil() {
				d.Send(selectors.release)
			}
		}
		m.release()
		return nil, errors.New("darwin: HID matching dictionary not created")
	}
	// The manager keeps its own copy of the matching dictionaries.
	devicesRef, valuesRef := devices.Ptr(), values.Ptr()
	hidCall(hid.cifPtrPtrToVoid, hid.setDeviceMatching, unsafe.Pointer(&manager), unsafe.Pointer(&devicesRef))
	hidCall(hid.cifPtrPtrToVoid, hid.setValueMatching, unsafe.Pointer(&manager), unsafe.Pointer(&valuesRef))
	devices.Send(selectors.release)
	values.Send(selectors.release)

	callback, token := hid.valueCallback, m.token
	hidCall(hid.cifPtrPtrPtrToVoid, hid.registerValueCB,
		unsafe.Pointer(&manager), unsafe.Pointer(&callback), unsafe.Pointer(&token))

	// Opened before it is scheduled: scheduling retains the manager until its
	// first run loop pass, so a manager scheduled and then closed at once,
	// here, would leak.
	result := uint32(hidCall(hid.cifPtrU32ToI32, hid.managerOpen,
		unsafe.Pointer(&manager), unsafe.Pointer(&options)))
	if result == ioReturnNotPermitted {
		closeOptions := uint32(0)
		hidCall(hid.cifPtrU32ToI32, hid.managerClose, unsafe.Pointer(&manager), unsafe.Pointer(&closeOptions))
		m.release()
		return nil, ErrHIDNotPermitted
	}
	hidMice.Store(m.token, m)
	m.schedule(hid.scheduleRunLoop)
	if result != 0 {
		return m, fmt.Errorf("darwin: IOHIDManagerOpen: IOReturn %#x (some mice may not report raw motion)", result)
	}
	return m, nil
}

// matchingDictionary returns a dictionary of integer values. NSDictionary is
// toll-free bridged to CFDictionary. The caller owns it and releases it.
// Nothing here is autoreleased, so no autorelease pool is needed.
func matchingDictionary(entries map[string]int64) ID {
	initSelectors()
	dictClass, numberClass := GetClass("NSMutableDictionary"), GetClass("NSNumber")
	if dictClass == 0 || numberClass == 0 {
		return 0
	}
	dict := dictClass.Send(selectors.alloc).Send(selectors.init)
	if dict.IsNil() {
		return 0
	}
	setObject := RegisterSelector("setObject:forKey:")
	initWith := RegisterSelector("initWithLongLong:")
	for k, v := range entries {
		key := NewNSString(k)
		number := numberClass.Send(selectors.alloc).SendInt(initWith, v)
		if key == nil || number.IsNil() {
			if key != nil {
				key.Release()
			}
			if !number.IsNil() {
				number.Send(selectors.release)
			}
			dict.Send(selectors.release)
			return 0
		}
		// The dictionary retains the value and copies the key.
		dict.SendPtrs(setObject, number.Ptr(), key.ID().Ptr())
		number.Send(selectors.release)
		key.Release()
	}
	return dict
}

// schedule schedules or unschedules the manager on the main run loop, in the
// common modes, so that motion keeps coming during live resize and menu
// tracking.
func (m *HIDMouse) schedule(fn unsafe.Pointer) {
	runLoop := uintptr(hidCall(hid.cifVoidToPtr, hid.runLoopGetMain))
	manager, mode := m.manager, hid.commonModes
	hidCall(hid.cifPtrPtrPtrToVoid, fn,
		unsafe.Pointer(&manager), unsafe.Pointer(&runLoop), unsafe.Pointer(&mode))
}

// deliver reads one IOHIDValue and passes it to the handler.
func (m *HIDMouse) deliver(value uintptr) {
	if value == 0 || m.handler == nil {
		return
	}
	element := uintptr(hidCall(hid.cifPtrToPtr, hid.valueGetElement, unsafe.Pointer(&value)))
	if element == 0 {
		return
	}
	page := uint32(hidCall(hid.cifPtrToU32, hid.elementUsagePage, unsafe.Pointer(&element)))
	usage := uint32(hidCall(hid.cifPtrToU32, hid.elementUsage, unsafe.Pointer(&element)))
	relative := uint8(hidCall(hid.cifPtrToU8, hid.elementIsRelative, unsafe.Pointer(&element))) != 0
	v := int64(hidCall(hid.cifPtrToI64, hid.valueGetInteger, unsafe.Pointer(&value)))
	m.handler(page, usage, relative, v)
}

// Close stops the callbacks, closes and releases the manager. Main thread
// only; m may be nil.
func (m *HIDMouse) Close() {
	if m == nil || m.manager == 0 {
		return
	}
	hidMice.Delete(m.token)
	m.schedule(hid.unscheduleRunLoop)
	manager, options := m.manager, uint32(0)
	hidCall(hid.cifPtrU32ToI32, hid.managerClose, unsafe.Pointer(&manager), unsafe.Pointer(&options))
	m.release()
}

func (m *HIDMouse) release() {
	manager := m.manager
	m.manager = 0
	hidCall(hid.cifPtrToVoid, hid.cfRelease, unsafe.Pointer(&manager))
}
