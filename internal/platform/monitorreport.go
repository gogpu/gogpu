package platform

// monitorReport is what a window last reported with EventMonitorChanged, so a
// backend queues the event only when what MonitorMetrics answers changes.
type monitorReport struct {
	metrics MonitorMetrics
	known   bool
}

// record keeps metrics and known as reported, and answers whether they differ
// from what was reported before. A monitor not known reports no metrics, so
// two unknown answers are the same.
func (r *monitorReport) record(metrics MonitorMetrics, known bool) bool {
	if !known {
		metrics = MonitorMetrics{}
	}
	if metrics == r.metrics && known == r.known {
		return false
	}
	r.metrics = metrics
	r.known = known
	return true
}
