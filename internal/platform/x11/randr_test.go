//go:build linux

package x11

import (
	"encoding/binary"
	"testing"
)

func TestDecodeMonitorsReadsEachMonitorPastItsOutputs(t *testing.T) {
	var reply []byte
	reply = append(reply, make([]byte, 32)...) // the reply's header
	reply[0] = 1
	binary.LittleEndian.PutUint32(reply[12:16], 2)
	appendMonitor := func(outputs, x, y, width, height int) {
		info := make([]byte, randrMonitorInfoSize+4*outputs)
		binary.LittleEndian.PutUint16(info[6:8], uint16(outputs))
		binary.LittleEndian.PutUint16(info[8:10], uint16(int16(x)))
		binary.LittleEndian.PutUint16(info[10:12], uint16(int16(y)))
		binary.LittleEndian.PutUint16(info[12:14], uint16(width))
		binary.LittleEndian.PutUint16(info[14:16], uint16(height))
		reply = append(reply, info...)
	}
	appendMonitor(2, -1280, 0, 1280, 800)
	appendMonitor(1, 0, 0, 3840, 2160)

	monitors, err := decodeMonitors(LSBFirst, reply)
	if err != nil {
		t.Fatal(err)
	}
	want := []MonitorRect{{X: -1280, Y: 0, Width: 1280, Height: 800}, {X: 0, Y: 0, Width: 3840, Height: 2160}}
	if len(monitors) != len(want) || monitors[0] != want[0] || monitors[1] != want[1] {
		t.Errorf("decodeMonitors = %+v, want %+v", monitors, want)
	}

	if _, err := decodeMonitors(LSBFirst, reply[:len(reply)-1]); err == nil {
		t.Error("decodeMonitors of a cut reply answered no error")
	}
}

func TestMonitorHoldingAnswersTheMonitorWithMostOfTheWindow(t *testing.T) {
	deck := MonitorRect{X: 0, Y: 0, Width: 1280, Height: 800}
	uhd := MonitorRect{X: 1280, Y: 0, Width: 3840, Height: 2160}
	monitors := []MonitorRect{deck, uhd}
	tests := []struct {
		name                string
		x, y, width, height int
		want                MonitorRect
	}{
		{"inside the first", 100, 100, 640, 480, deck},
		{"mostly on the second", 1000, 100, 640, 480, uhd},
		{"mostly on the first", 900, 100, 640, 480, deck},
		{"off every monitor, nearest the second", 6000, 100, 640, 480, uhd},
		{"off every monitor, nearest the first", -2000, 100, 640, 480, deck},
	}
	for _, test := range tests {
		got, ok := monitorHolding(monitors, test.x, test.y, test.width, test.height)
		if !ok || got != test.want {
			t.Errorf("%s: monitorHolding = %+v, %v; want %+v", test.name, got, ok, test.want)
		}
	}
	if _, ok := monitorHolding(nil, 0, 0, 640, 480); ok {
		t.Error("monitorHolding with no monitor answered one")
	}
}

func TestScreenSizeFromEventReadsAScreenChangeUnrotated(t *testing.T) {
	randr := &RandRExtension{EventBase: 89}
	event := &UnknownEvent{Type: 89}
	binary.LittleEndian.PutUint16(event.Data[23:25], 2560)
	binary.LittleEndian.PutUint16(event.Data[25:27], 1440)
	if width, height, ok := randr.ScreenSizeFromEvent(LSBFirst, event); !ok || width != 2560 || height != 1440 {
		t.Errorf("ScreenSizeFromEvent = %d, %d, %v; want 2560, 1440, true", width, height, ok)
	}
	event.Data[0] = randrRotate90
	if width, height, ok := randr.ScreenSizeFromEvent(LSBFirst, event); !ok || width != 1440 || height != 2560 {
		t.Errorf("ScreenSizeFromEvent turned a quarter = %d, %d, %v; want 1440, 2560, true", width, height, ok)
	}
	if _, _, ok := randr.ScreenSizeFromEvent(LSBFirst, &UnknownEvent{Type: 90}); ok {
		t.Error("ScreenSizeFromEvent of an RRNotify answered a size")
	}
	if !randr.IsEvent(89) || !randr.IsEvent(90) || randr.IsEvent(91) {
		t.Error("IsEvent should answer RandR's two event codes alone")
	}
}
