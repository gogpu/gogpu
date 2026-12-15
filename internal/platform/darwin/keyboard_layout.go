//go:build darwin

package darwin

import (
	"errors"
	"runtime"
	"sync"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"github.com/go-webgpu/goffi/ffi"
	"github.com/go-webgpu/goffi/types"
)

// Carbon keyboard-layout translation (UCKeyTranslate): the source SDL,
// Chromium and winit read a key's layout text from. It applies Shift and
// Caps Lock as layout modifiers (alphaLock), ignores Option, Control and
// Command, and with kUCKeyTranslateNoDeadKeysMask answers a dead key without
// leaving dead-key state behind.
const (
	ucKeyActionDown              = 0
	ucKeyTranslateNoDeadKeysMask = 1
	carbonShiftKey               = 0x0200
	carbonAlphaLock              = 0x0400
	layoutTextMaxUTF16           = 8
	kCFStringEncodingUTF8        = 0x08000100
)

var (
	errHIToolboxNotLoaded = errors.New("darwin: HIToolbox framework not loaded")

	layoutFFI struct {
		once sync.Once
		err  error

		libHIToolbox      unsafe.Pointer
		libCoreFoundation unsafe.Pointer

		tisCopyCurrent            unsafe.Pointer
		tisGetInputSourceProperty unsafe.Pointer
		cfDataGetBytePtr          unsafe.Pointer
		cfRelease                 unsafe.Pointer
		ucKeyTranslate            unsafe.Pointer
		lmGetKbdType              unsafe.Pointer
		kbGetLayoutType           unsafe.Pointer
		cfStringCreateWithCString unsafe.Pointer
		tisCopyForLanguage        unsafe.Pointer

		// unicodeKeyLayoutData is the CFStringRef value of the exported
		// kTISPropertyUnicodeKeyLayoutData symbol (the symbol's address holds
		// the pointer).
		unicodeKeyLayoutData unsafe.Pointer

		cifCopyCurrent    *types.CallInterface // () -> pointer
		cifGetProperty    *types.CallInterface // (pointer, pointer) -> pointer
		cifGetBytePtr     *types.CallInterface // (pointer) -> pointer
		cifRelease        *types.CallInterface // (pointer) -> void
		cifKbdType        *types.CallInterface // () -> uint8
		cifKbLayoutType   *types.CallInterface // (int16) -> uint32
		cifCFStringCreate *types.CallInterface // (ptr, ptr, uint32) -> ptr
		cifTISCopyForLang *types.CallInterface // (ptr) -> ptr
		cifKeyTranslate   *types.CallInterface
	}
)

// initKeyboardLayout loads the Carbon keyboard-layout symbols once.
func initKeyboardLayout() error {
	layoutFFI.once.Do(func() {
		layoutFFI.err = loadKeyboardLayout()
	})
	return layoutFFI.err
}

func loadKeyboardLayout() error {
	var err error
	// TIS*, UCKeyTranslate and LMGetKbdType live in HIToolbox.framework,
	// carried inside Carbon.framework as a subframework (SDL, Chromium and
	// GLFW read the same source).
	layoutFFI.libHIToolbox, err = ffi.LoadLibrary(
		"/System/Library/Frameworks/Carbon.framework/Frameworks/HIToolbox.framework/HIToolbox")
	if err != nil {
		return errors.Join(errHIToolboxNotLoaded, err)
	}
	layoutFFI.libCoreFoundation, err = ffi.LoadLibrary(
		"/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation")
	if err != nil {
		return err
	}

	symbols := []struct {
		lib  unsafe.Pointer
		name string
		dst  *unsafe.Pointer
	}{
		{layoutFFI.libHIToolbox, "TISCopyCurrentKeyboardLayoutInputSource", &layoutFFI.tisCopyCurrent},
		{layoutFFI.libHIToolbox, "TISGetInputSourceProperty", &layoutFFI.tisGetInputSourceProperty},
		{layoutFFI.libHIToolbox, "UCKeyTranslate", &layoutFFI.ucKeyTranslate},
		{layoutFFI.libHIToolbox, "LMGetKbdType", &layoutFFI.lmGetKbdType},
		{layoutFFI.libHIToolbox, "KBGetLayoutType", &layoutFFI.kbGetLayoutType},
		{layoutFFI.libHIToolbox, "TISCopyInputSourceForLanguage", &layoutFFI.tisCopyForLanguage},
		{layoutFFI.libCoreFoundation, "CFDataGetBytePtr", &layoutFFI.cfDataGetBytePtr},
		{layoutFFI.libCoreFoundation, "CFRelease", &layoutFFI.cfRelease},
		{layoutFFI.libCoreFoundation, "CFStringCreateWithCString", &layoutFFI.cfStringCreateWithCString},
	}
	for _, s := range symbols {
		if *s.dst, err = ffi.GetSymbol(s.lib, s.name); err != nil {
			return err
		}
	}

	// kTISPropertyUnicodeKeyLayoutData is an exported CFStringRef variable:
	// the symbol's address holds the CFStringRef value.
	propSym, err := ffi.GetSymbol(layoutFFI.libHIToolbox, "kTISPropertyUnicodeKeyLayoutData")
	if err != nil {
		return err
	}
	layoutFFI.unicodeKeyLayoutData = *(*unsafe.Pointer)(propSym)

	layoutFFI.cifCopyCurrent = &types.CallInterface{}
	if err := ffi.PrepareCallInterface(layoutFFI.cifCopyCurrent, types.DefaultCall,
		types.PointerTypeDescriptor, nil); err != nil {
		return err
	}
	layoutFFI.cifGetProperty = &types.CallInterface{}
	if err := ffi.PrepareCallInterface(layoutFFI.cifGetProperty, types.DefaultCall,
		types.PointerTypeDescriptor, []*types.TypeDescriptor{
			types.PointerTypeDescriptor,
			types.PointerTypeDescriptor,
		}); err != nil {
		return err
	}
	layoutFFI.cifGetBytePtr = &types.CallInterface{}
	if err := ffi.PrepareCallInterface(layoutFFI.cifGetBytePtr, types.DefaultCall,
		types.PointerTypeDescriptor, []*types.TypeDescriptor{
			types.PointerTypeDescriptor,
		}); err != nil {
		return err
	}
	layoutFFI.cifRelease = &types.CallInterface{}
	if err := ffi.PrepareCallInterface(layoutFFI.cifRelease, types.DefaultCall,
		types.VoidTypeDescriptor, []*types.TypeDescriptor{
			types.PointerTypeDescriptor,
		}); err != nil {
		return err
	}
	layoutFFI.cifKbdType = &types.CallInterface{}
	if err := ffi.PrepareCallInterface(layoutFFI.cifKbdType, types.DefaultCall,
		types.UInt8TypeDescriptor, nil); err != nil {
		return err
	}
	layoutFFI.cifKbLayoutType = &types.CallInterface{}
	if err := ffi.PrepareCallInterface(layoutFFI.cifKbLayoutType, types.DefaultCall,
		types.UInt32TypeDescriptor, []*types.TypeDescriptor{
			types.SInt16TypeDescriptor,
		}); err != nil {
		return err
	}
	layoutFFI.cifCFStringCreate = &types.CallInterface{}
	if err := ffi.PrepareCallInterface(layoutFFI.cifCFStringCreate, types.DefaultCall,
		types.PointerTypeDescriptor, []*types.TypeDescriptor{
			types.PointerTypeDescriptor,
			types.PointerTypeDescriptor,
			types.UInt32TypeDescriptor,
		}); err != nil {
		return err
	}
	layoutFFI.cifTISCopyForLang = &types.CallInterface{}
	if err := ffi.PrepareCallInterface(layoutFFI.cifTISCopyForLang, types.DefaultCall,
		types.PointerTypeDescriptor, []*types.TypeDescriptor{
			types.PointerTypeDescriptor,
		}); err != nil {
		return err
	}
	layoutFFI.cifKeyTranslate = &types.CallInterface{}
	if err := ffi.PrepareCallInterface(layoutFFI.cifKeyTranslate, types.DefaultCall,
		types.SInt32TypeDescriptor, []*types.TypeDescriptor{
			types.PointerTypeDescriptor, // keyboardLayout
			types.UInt16TypeDescriptor,  // virtualKeyCode
			types.UInt16TypeDescriptor,  // keyAction
			types.UInt32TypeDescriptor,  // modifierKeyState
			types.UInt32TypeDescriptor,  // keyboardType
			types.UInt32TypeDescriptor,  // keyTranslateOptions
			types.PointerTypeDescriptor, // deadKeyState
			types.UInt64TypeDescriptor,  // maxStringLength (UniCharCount)
			types.PointerTypeDescriptor, // actualStringLength
			types.PointerTypeDescriptor, // unicodeString
		}); err != nil {
		return err
	}
	return nil
}

// CorrectISOKeyCode compensates for UCKeyTranslate swapping the ISO Section
// (0x0A) and ANSI Grave (0x32) key codes on ISO keyboards, as SDL does.
func CorrectISOKeyCode(keyCode uint16, layoutType uint32) uint16 {
	const (
		kvkISOSection = 0x0A
		kvkANSIGrave  = 0x32
		isoSum        = kvkISOSection + kvkANSIGrave
		keyboardISO   = 1
	)
	if layoutType == keyboardISO && (keyCode == kvkISOSection || keyCode == kvkANSIGrave) {
		return isoSum - keyCode
	}
	return keyCode
}

// keyboardLayoutType answers KBGetLayoutType(LMGetKbdType()): 0 ANSI,
// 1 ISO, 2 JIS. A layout without the API answers ANSI (no correction).
func keyboardLayoutType() uint32 {
	var kbdType uint8
	if _, err := ffi.CallFunction(layoutFFI.cifKbdType, layoutFFI.lmGetKbdType,
		unsafe.Pointer(&kbdType), nil); err != nil {
		return 0
	}
	script := int16(kbdType)
	var layoutType uint32
	if _, err := ffi.CallFunction(layoutFFI.cifKbLayoutType, layoutFFI.kbGetLayoutType,
		unsafe.Pointer(&layoutType), []unsafe.Pointer{unsafe.Pointer(&script)}); err != nil {
		return 0
	}
	return layoutType
}

// releaseCF calls CFRelease on a retained CoreFoundation reference.
func releaseCF(ref unsafe.Pointer) {
	if ref == nil {
		return
	}
	var discard uintptr
	_, _ = ffi.CallFunction(layoutFFI.cifRelease, layoutFFI.cfRelease,
		unsafe.Pointer(&discard), []unsafe.Pointer{unsafe.Pointer(&ref)})
}

// layoutTextFromSource translates keyCode through the input source's keyboard
// layout. dead reports a dead-key start; its spacing character, when the
// layout has one, is the text. ok is false when the source has no layout data.
func layoutTextFromSource(inputSource unsafe.Pointer, keyCode uint16, flags NSEventModifierFlags) (text string, dead bool, ok bool) {
	prop := layoutFFI.unicodeKeyLayoutData
	var layoutData unsafe.Pointer
	getArgs := [2]unsafe.Pointer{unsafe.Pointer(&inputSource), unsafe.Pointer(&prop)}
	if _, err := ffi.CallFunction(layoutFFI.cifGetProperty, layoutFFI.tisGetInputSourceProperty,
		unsafe.Pointer(&layoutData), getArgs[:]); err != nil || layoutData == nil {
		return "", false, false
	}
	var layoutPtr unsafe.Pointer
	byteArgs := [1]unsafe.Pointer{unsafe.Pointer(&layoutData)}
	if _, err := ffi.CallFunction(layoutFFI.cifGetBytePtr, layoutFFI.cfDataGetBytePtr,
		unsafe.Pointer(&layoutPtr), byteArgs[:]); err != nil || layoutPtr == nil {
		return "", false, false
	}
	var kbdType uint8
	if _, err := ffi.CallFunction(layoutFFI.cifKbdType, layoutFFI.lmGetKbdType,
		unsafe.Pointer(&kbdType), nil); err != nil {
		return "", false, false
	}
	keyCode = CorrectISOKeyCode(keyCode, keyboardLayoutType())

	var modifierBits uint32
	if flags&NSEventModifierFlagShift != 0 {
		modifierBits |= carbonShiftKey
	}
	if flags&NSEventModifierFlagCapsLock != 0 {
		modifierBits |= carbonAlphaLock
	}
	modifierKeyState := (modifierBits >> 8) & 0xFF

	var (
		deadKeyState uint32
		actualLength uint64
		virtualKey   = keyCode
		keyAction    = uint16(ucKeyActionDown)
		keyboardType = uint32(kbdType)
		options      = uint32(ucKeyTranslateNoDeadKeysMask)
		maxStringLen = uint64(layoutTextMaxUTF16)
		unicodeBuf   [layoutTextMaxUTF16]uint16
		status       int32
	)
	deadKeyPtr := unsafe.Pointer(&deadKeyState)
	actualLengthPtr := unsafe.Pointer(&actualLength)
	unicodePtr := unsafe.Pointer(&unicodeBuf[0])
	args := [10]unsafe.Pointer{
		unsafe.Pointer(&layoutPtr),
		unsafe.Pointer(&virtualKey),
		unsafe.Pointer(&keyAction),
		unsafe.Pointer(&modifierKeyState),
		unsafe.Pointer(&keyboardType),
		unsafe.Pointer(&options),
		unsafe.Pointer(&deadKeyPtr),
		unsafe.Pointer(&maxStringLen),
		unsafe.Pointer(&actualLengthPtr),
		unsafe.Pointer(&unicodePtr),
	}
	if _, err := ffi.CallFunction(layoutFFI.cifKeyTranslate, layoutFFI.ucKeyTranslate,
		unsafe.Pointer(&status), args[:]); err != nil || status != 0 {
		return "", false, true
	}
	if actualLength == 0 || actualLength > layoutTextMaxUTF16 {
		return "", deadKeyState != 0, true
	}
	return layoutTextFromUTF16(unicodeBuf[:actualLength]), deadKeyState != 0, true
}

// LayoutTextForKey answers the LayoutText of a key event: the text the active
// keyboard layout assigns to keyCode with Shift and Caps Lock from flags
// applied and Option, Command and Control ignored. Control text the layout
// assigns is kept (Return "\r", Tab "\t", Escape "\x1b"); dead keys with
// spacing text answer it; macOS Private Use Area function-key sentinels are
// not text and are dropped.
func LayoutTextForKey(keyCode uint16, flags NSEventModifierFlags) string {
	if err := initKeyboardLayout(); err != nil {
		return ""
	}
	var inputSource unsafe.Pointer
	if _, err := ffi.CallFunction(layoutFFI.cifCopyCurrent, layoutFFI.tisCopyCurrent,
		unsafe.Pointer(&inputSource), nil); err != nil || inputSource == nil {
		return ""
	}
	defer releaseCF(inputSource)
	text, _, _ := layoutTextFromSource(inputSource, keyCode, flags)
	return text
}

// LayoutTextForLanguage translates keyCode through the keyboard layout that
// serves language (e.g. "es") without switching the active input source. It
// reports dead for a key that starts a dead-key sequence; ok is false when
// the system has no keyboard layout for the language.
func LayoutTextForLanguage(language string, keyCode uint16, flags NSEventModifierFlags) (text string, dead bool, ok bool) {
	if err := initKeyboardLayout(); err != nil {
		return "", false, false
	}
	cstr := make([]byte, len(language)+1)
	copy(cstr, language)
	var alloc unsafe.Pointer
	cstrPtr := unsafe.Pointer(&cstr[0])
	encoding := uint32(kCFStringEncodingUTF8)
	var cfLang unsafe.Pointer
	createArgs := [3]unsafe.Pointer{
		unsafe.Pointer(&alloc),
		unsafe.Pointer(&cstrPtr),
		unsafe.Pointer(&encoding),
	}
	if _, err := ffi.CallFunction(layoutFFI.cifCFStringCreate, layoutFFI.cfStringCreateWithCString,
		unsafe.Pointer(&cfLang), createArgs[:]); err != nil || cfLang == nil {
		return "", false, false
	}
	runtime.KeepAlive(cstr)
	defer releaseCF(cfLang)
	var inputSource unsafe.Pointer
	srcArgs := [1]unsafe.Pointer{unsafe.Pointer(&cfLang)}
	if _, err := ffi.CallFunction(layoutFFI.cifTISCopyForLang, layoutFFI.tisCopyForLanguage,
		unsafe.Pointer(&inputSource), srcArgs[:]); err != nil || inputSource == nil {
		return "", false, false
	}
	defer releaseCF(inputSource)
	return layoutTextFromSource(inputSource, keyCode, flags)
}

// layoutTextFromUTF16 decodes translated layout text into LayoutText,
// dropping the macOS Private Use Area function-key sentinels (U+F700-U+F8FF:
// arrows, F-keys, Home, End and the like) as layoutTextFromUTF8 did.
func layoutTextFromUTF16(units []uint16) string {
	var b []byte
	for _, r := range utf16.Decode(units) {
		if r == 0 {
			break
		}
		if r >= 0xF700 && r <= 0xF8FF {
			continue
		}
		b = utf8.AppendRune(b, r)
	}
	return string(b)
}
