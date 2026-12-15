//go:build darwin

package platform

import (
	"testing"

	"github.com/gogpu/gogpu/internal/platform/eventqueue"
	"github.com/gogpu/gpucontext"
)

func TestMacShortcutAndTextDispatch(t *testing.T) {
	const windowID = 7
	for _, tc := range []struct {
		name string
		mods gpucontext.Modifiers
		text string
		want rune
	}{
		{name: "Command shortcut", mods: gpucontext.ModSuper, text: "o"},
		{name: "Command and Shift shortcut", mods: gpucontext.ModSuper | gpucontext.ModShift, text: "O"},
		{name: "Option-produced text", mods: gpucontext.ModAlt, text: "ø", want: 'ø'},
		{name: "ordinary text", text: "o", want: 'o'},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &darwinWindow{id: windowID, events: eventqueue.New[Event](8), modifiers: tc.mods}
			w.dispatchKeyEvent(gpucontext.KeyO, w.modifiers, true, "")
			w.dispatchCharacters([]byte(tc.text + "\x00"))

			key, ok := w.events.Pop()
			if !ok || key.Type != EventKeyDown || key.Key != gpucontext.KeyO || key.Mods != tc.mods || key.WindowID != windowID {
				t.Fatalf("key event = %+v, present = %t", key, ok)
			}
			got, ok := w.events.Pop()
			if tc.want == 0 {
				if ok {
					t.Fatalf("shortcut produced unexpected event %+v", got)
				}
			} else if !ok || got.Type != EventChar || got.Char != tc.want || got.WindowID != windowID {
				t.Fatalf("text event = %+v, present = %t; want %q", got, ok, tc.want)
			}
		})
	}
}
