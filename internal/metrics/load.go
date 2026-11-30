package metrics

import "sync/atomic"

// activeConnections is the process-wide count of live upstream connections
// created by the pool outbounds. Background jobs (extension verification,
// periodic health sweeps) read it to yield to real client traffic instead of
// competing with it for bandwidth and sockets.
var activeConnections atomic.Int64

// IncActiveConnection records one live upstream connection.
func IncActiveConnection() { activeConnections.Add(1) }

// DecActiveConnection records the end of one upstream connection. Concurrent
// double releases must not push the gauge negative.
func DecActiveConnection() {
	for {
		current := activeConnections.Load()
		if current <= 0 {
			return
		}
		if activeConnections.CompareAndSwap(current, current-1) {
			return
		}
	}
}

// ActiveConnections returns the current live upstream connection count.
func ActiveConnections() int64 { return activeConnections.Load() }
