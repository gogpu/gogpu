//go:build darwin

package darwin

import (
	"errors"
	"sync"

	"github.com/go-webgpu/goffi/ffi"
)

// ScreenParametersObserver is a registration of
// ObserveScreenParameterChanges.
type ScreenParametersObserver struct {
	observer ID
}

// screenParametersObserverClass is the Objective-C class whose instances
// receive NSApplicationDidChangeScreenParametersNotification, made once.
var screenParametersObserverClass struct {
	once     sync.Once
	class    Class
	selector SEL
	// notificationName is AppKit's NSApplicationDidChangeScreenParametersNotification.
	notificationName uintptr
	err              error
}

// screenParametersObservers maps each observer object to its function. Main
// thread only.
var screenParametersObservers = map[ID]func(){}

// ObserveScreenParameterChanges calls changed each time a screen's mode or
// scale, or the set or arrangement of screens, changes, until Stop: AppKit's
// NSApplicationDidChangeScreenParametersNotification, which the main thread's
// run loop delivers. Call it on the main thread.
func ObserveScreenParameterChanges(changed func()) (ScreenParametersObserver, error) {
	if err := initScreenParametersObserverClass(); err != nil {
		return ScreenParametersObserver{}, err
	}
	observer := ID(screenParametersObserverClass.class).Send(selectors.alloc).Send(selectors.init)
	if observer.IsNil() {
		return ScreenParametersObserver{}, errors.New("darwin: no screen parameters observer")
	}
	screenParametersObservers[observer] = changed
	center := classes.NSNotificationCenter.Send(selectors.defaultCenter)
	center.SendPtrs(selectors.addObserverSelectorNameObject,
		observer.Ptr(), uintptr(screenParametersObserverClass.selector), screenParametersObserverClass.notificationName, 0)
	return ScreenParametersObserver{observer: observer}, nil
}

// Stop ends the observation. A second Stop, or Stop of the zero value, does
// nothing. Call it on the main thread.
func (o ScreenParametersObserver) Stop() {
	if _, ok := screenParametersObservers[o.observer]; !ok {
		return
	}
	delete(screenParametersObservers, o.observer)
	classes.NSNotificationCenter.Send(selectors.defaultCenter).SendPtr(selectors.removeObserver, o.observer.Ptr())
	o.observer.Send(selectors.release)
}

// initScreenParametersObserverClass makes the observer class and reads the
// notification's name once.
func initScreenParametersObserverClass() error {
	screenParametersObserverClass.once.Do(func() {
		if err := initRuntime(); err != nil {
			screenParametersObserverClass.err = err
			return
		}
		initSelectors()
		initClasses()
		address, err := ffi.GetSymbol(objcRT.appKit, "NSApplicationDidChangeScreenParametersNotification")
		if err != nil {
			screenParametersObserverClass.err = errors.Join(ErrSymbolNotFound, err)
			return
		}
		screenParametersObserverClass.notificationName = *(*uintptr)(address)
		class := AllocateClassPair(GetClass("NSObject"), "GoGPUScreenParametersObserver")
		if class == 0 {
			screenParametersObserverClass.err = errors.New("darwin: cannot make the screen parameters observer class")
			return
		}
		selector := RegisterSelector("screenParametersChanged:")
		changedIMP := ffi.NewCallback(func(self, sel, notification uintptr) uintptr {
			if changed := screenParametersObservers[ID(self)]; changed != nil {
				changed()
			}
			return 0
		})
		ClassAddMethod(class, selector, changedIMP, "v@:@")
		RegisterClassPair(class)
		screenParametersObserverClass.class = class
		screenParametersObserverClass.selector = selector
	})
	return screenParametersObserverClass.err
}
