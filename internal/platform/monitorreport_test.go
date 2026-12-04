package platform

import "testing"

func TestMonitorReportRecordsChangesOnly(t *testing.T) {
	fullHD := MonitorMetrics{Width: 1920, Height: 1080, Scale: 1}
	retina := MonitorMetrics{Width: 3024, Height: 1964, Scale: 2}
	var report monitorReport
	steps := []struct {
		metrics MonitorMetrics
		known   bool
		changed bool
	}{
		{MonitorMetrics{}, false, false},
		{fullHD, true, true},
		{fullHD, true, false},
		{retina, true, true},
		{MonitorMetrics{Width: 3024, Height: 1964, Scale: 1.5}, true, true},
		{retina, false, true},
		{fullHD, false, false},
		{fullHD, true, true},
	}
	for i, step := range steps {
		if got := report.record(step.metrics, step.known); got != step.changed {
			t.Errorf("step %d: record(%v, %v) = %v, want %v", i, step.metrics, step.known, got, step.changed)
		}
	}
}
