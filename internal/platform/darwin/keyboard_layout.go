//go:build darwin

package darwin

import (
	"errors"
	"runtime"
	"strings"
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
		tisCreateInputSourceList  unsafe.Pointer
		cfArrayGetCount           unsafe.Pointer
		cfArrayGetValueAtIndex    unsafe.Pointer
		cfStringGetCString        unsafe.Pointer

		// unicodeKeyLayoutData and inputSourceIDProp are the CFStringRef values
		// of the exported kTISPropertyUnicodeKeyLayoutData and
		// kTISPropertyInputSourceID symbols (each symbol's address holds the
		// pointer).
		unicodeKeyLayoutData unsafe.Pointer
		inputSourceIDProp    unsafe.Pointer

		cifCopyCurrent        *types.CallInterface // () -> pointer
		cifGetProperty        *types.CallInterface // (pointer, pointer) -> pointer
		cifGetBytePtr         *types.CallInterface // (pointer) -> pointer
		cifRelease            *types.CallInterface // (pointer) -> void
		cifKbdType            *types.CallInterface // () -> uint8
		cifKbLayoutType       *types.CallInterface // (int16) -> uint32
		cifCFStringCreate     *types.CallInterface // (ptr, ptr, uint32) -> ptr
		cifTISCopyForLang     *types.CallInterface // (ptr) -> ptr
		cifTISCreateList      *types.CallInterface // (ptr, uint8) -> ptr
		cifCFArrayCount       *types.CallInterface // (ptr) -> int64
		cifCFArrayValueAt     *types.CallInterface // (ptr, int64) -> ptr
		cifCFStringGetCString *types.CallInterface // (ptr, ptr, int64, uint32) -> uint8
		cifKeyTranslate       *types.CallInterface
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
		{layoutFFI.libHIToolbox, "TISCreateInputSourceList", &layoutFFI.tisCreateInputSourceList},
		{layoutFFI.libCoreFoundation, "CFDataGetBytePtr", &layoutFFI.cfDataGetBytePtr},
		{layoutFFI.libCoreFoundation, "CFRelease", &layoutFFI.cfRelease},
		{layoutFFI.libCoreFoundation, "CFStringCreateWithCString", &layoutFFI.cfStringCreateWithCString},
		{layoutFFI.libCoreFoundation, "CFArrayGetCount", &layoutFFI.cfArrayGetCount},
		{layoutFFI.libCoreFoundation, "CFArrayGetValueAtIndex", &layoutFFI.cfArrayGetValueAtIndex},
		{layoutFFI.libCoreFoundation, "CFStringGetCString", &layoutFFI.cfStringGetCString},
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

	idSym, err := ffi.GetSymbol(layoutFFI.libHIToolbox, "kTISPropertyInputSourceID")
	if err != nil {
		return err
	}
	layoutFFI.inputSourceIDProp = *(*unsafe.Pointer)(idSym)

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
	layoutFFI.cifTISCreateList = &types.CallInterface{}
	if err := ffi.PrepareCallInterface(layoutFFI.cifTISCreateList, types.DefaultCall,
		types.PointerTypeDescriptor, []*types.TypeDescriptor{
			types.PointerTypeDescriptor,
			types.UInt8TypeDescriptor,
		}); err != nil {
		return err
	}
	layoutFFI.cifCFArrayCount = &types.CallInterface{}
	if err := ffi.PrepareCallInterface(layoutFFI.cifCFArrayCount, types.DefaultCall,
		types.SInt64TypeDescriptor, []*types.TypeDescriptor{
			types.PointerTypeDescriptor,
		}); err != nil {
		return err
	}
	layoutFFI.cifCFArrayValueAt = &types.CallInterface{}
	if err := ffi.PrepareCallInterface(layoutFFI.cifCFArrayValueAt, types.DefaultCall,
		types.PointerTypeDescriptor, []*types.TypeDescriptor{
			types.PointerTypeDescriptor,
			types.SInt64TypeDescriptor,
		}); err != nil {
		return err
	}
	layoutFFI.cifCFStringGetCString = &types.CallInterface{}
	if err := ffi.PrepareCallInterface(layoutFFI.cifCFStringGetCString, types.DefaultCall,
		types.UInt8TypeDescriptor, []*types.TypeDescriptor{
			types.PointerTypeDescriptor,
			types.PointerTypeDescriptor,
			types.SInt64TypeDescriptor,
			types.UInt32TypeDescriptor,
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

// isTextKeyCode reports whether the layout can assign text to keyCode:
// character keys, the layout control keys (Return, Tab, Space, Backspace,
// Escape) and the keypad keys. Modifiers, function keys, arrows, navigation
// and media keys answer no LayoutText: UCKeyTranslate returns their legacy
// control codes there (0x10 for F1, 0x1C for the left arrow), which are not
// text.
func isTextKeyCode(keyCode uint16) bool {
	switch {
	case keyCode <= 0x33: // ANSI keys, ISO Section, Return, Tab, Space, Backspace
		return true
	case keyCode == 0x34 || keyCode == 0x35: // keypad Enter on portables, Escape
		return true
	case keyCode == 0x41 || keyCode == 0x43 || keyCode == 0x45 ||
		keyCode == 0x4B || keyCode == 0x4C || keyCode == 0x4E ||
		keyCode == 0x51 || (keyCode >= 0x52 && keyCode <= 0x59) ||
		keyCode == 0x5B || keyCode == 0x5C || (keyCode >= 0x5D && keyCode <= 0x5F):
		return true // keypad: . * / + Enter - = 0-9 8 9 and the ISO/JIS extra keys
	}
	return false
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

// cfStringToGo copies a CFString into a Go string ("" when it does not fit or
// is not convertible).
func cfStringToGo(ref unsafe.Pointer) string {
	buf := make([]byte, 64)
	refSlot := ref
	bufPtr := unsafe.Pointer(&buf[0])
	size := int64(len(buf))
	encoding := uint32(kCFStringEncodingUTF8)
	var ok uint8
	args := [4]unsafe.Pointer{
		unsafe.Pointer(&refSlot),
		unsafe.Pointer(&bufPtr),
		unsafe.Pointer(&size),
		unsafe.Pointer(&encoding),
	}
	if _, err := ffi.CallFunction(layoutFFI.cifCFStringGetCString, layoutFFI.cfStringGetCString,
		unsafe.Pointer(&ok), args[:]); err != nil || ok == 0 {
		return ""
	}
	for i, b := range buf {
		if b == 0 {
			return string(buf[:i])
		}
	}
	return string(buf)
}

// findInputSource returns an installed input source whose identifier is one
// of ids, borrowed from owner (a retained CFArray the caller releases).
func findInputSource(ids ...string) (source, owner unsafe.Pointer, ok bool) {
	var props unsafe.Pointer // NULL: every input source
	includeAll := uint8(1)
	var sources unsafe.Pointer
	listArgs := [2]unsafe.Pointer{unsafe.Pointer(&props), unsafe.Pointer(&includeAll)}
	if _, err := ffi.CallFunction(layoutFFI.cifTISCreateList, layoutFFI.tisCreateInputSourceList,
		unsafe.Pointer(&sources), listArgs[:]); err != nil || sources == nil {
		return nil, nil, false
	}
	var count int64
	countArgs := [1]unsafe.Pointer{unsafe.Pointer(&sources)}
	if _, err := ffi.CallFunction(layoutFFI.cifCFArrayCount, layoutFFI.cfArrayGetCount,
		unsafe.Pointer(&count), countArgs[:]); err != nil || count <= 0 {
		releaseCF(sources)
		return nil, nil, false
	}
	propKey := layoutFFI.inputSourceIDProp
	for i := int64(0); i < count; i++ {
		var src unsafe.Pointer
		idx := i
		valueArgs := [2]unsafe.Pointer{unsafe.Pointer(&sources), unsafe.Pointer(&idx)}
		if _, err := ffi.CallFunction(layoutFFI.cifCFArrayValueAt, layoutFFI.cfArrayGetValueAtIndex,
			unsafe.Pointer(&src), valueArgs[:]); err != nil || src == nil {
			continue
		}
		var idRef unsafe.Pointer
		propArgs := [2]unsafe.Pointer{unsafe.Pointer(&src), unsafe.Pointer(&propKey)}
		if _, err := ffi.CallFunction(layoutFFI.cifGetProperty, layoutFFI.tisGetInputSourceProperty,
			unsafe.Pointer(&idRef), propArgs[:]); err != nil || idRef == nil {
			continue
		}
		id := cfStringToGo(idRef)
		for _, want := range ids {
			if id == want {
				return src, sources, true
			}
		}
	}
	releaseCF(sources)
	return nil, nil, false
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
	if !isTextKeyCode(keyCode) {
		return "", false, true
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
		options      = uint32(0) // 0 lets UCKeyTranslate report dead-key starts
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
	dead = deadKeyState != 0
	if dead && actualLength == 0 {
		// A dead key started a sequence with no output. Translating it again
		// with a fresh state and kUCKeyTranslateNoDeadKeysMask answers its
		// spacing text (when the layout has one) without arming any state:
		// the mask prevents setting a new dead-key state, and the state is a
		// local variable, so the next call starts clean.
		deadKeyState = 0
		actualLength = 0
		options = ucKeyTranslateNoDeadKeysMask
		if _, err := ffi.CallFunction(layoutFFI.cifKeyTranslate, layoutFFI.ucKeyTranslate,
			unsafe.Pointer(&status), args[:]); err != nil || status != 0 ||
			actualLength > layoutTextMaxUTF16 {
			return "", true, true
		}
		return layoutTextFromUTF16(unicodeBuf[:actualLength]), true, true
	}
	if actualLength == 0 || actualLength > layoutTextMaxUTF16 {
		return "", dead, true
	}
	return layoutTextFromUTF16(unicodeBuf[:actualLength]), dead, true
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

// layoutTextFromInputSourceIDs translates keyCode through the first installed
// input source whose identifier is one of ids. ok is false when none of them
// is installed or the source has no layout data.
func layoutTextFromInputSourceIDs(ids []string, keyCode uint16, flags NSEventModifierFlags) (text string, dead bool, ok bool) {
	if err := initKeyboardLayout(); err != nil {
		return "", false, false
	}
	source, owner, found := findInputSource(ids...)
	if !found {
		return "", false, false
	}
	defer releaseCF(owner)
	return layoutTextFromSource(source, keyCode, flags)
}

// LayoutTextForInputSourceID translates keyCode through the installed
// keyboard layout with the given input-source identifier (for example
// "com.apple.keylayout.US" or "com.apple.keylayout.Spanish-ISO") without
// switching the active input source. It reports dead for a key that starts a
// dead-key sequence; ok is false when that input source is not installed or
// has no layout data.
func LayoutTextForInputSourceID(id string, keyCode uint16, flags NSEventModifierFlags) (text string, dead bool, ok bool) {
	return layoutTextFromInputSourceIDs([]string{id}, keyCode, flags)
}

// LayoutTextForLanguage translates keyCode through the keyboard layout that
// serves language (e.g. "es") without switching the active input source. It
// reports dead for a key that starts a dead-key sequence; ok is false when
// the system has no keyboard layout for the language.
func LayoutTextForLanguage(language string, keyCode uint16, flags NSEventModifierFlags) (text string, dead bool, ok bool) {
	if err := initKeyboardLayout(); err != nil {
		return "", false, false
	}
	// Spanish resolves by its installed layout identifiers: the standard
	// Spanish layout is the ISO one, and the language lookup can answer a
	// different layout when no Spanish source is enabled.
	if strings.EqualFold(language, "es") {
		return layoutTextFromInputSourceIDs(
			[]string{"com.apple.keylayout.Spanish-ISO", "com.apple.keylayout.Spanish"}, keyCode, flags)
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
