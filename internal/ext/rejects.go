package ext

const rejectRingSize = 200

// RejectRecord is one per-node verification rejection kept for diagnostics.
// It never contains credentials: node is the display name, error is sanitized.
type RejectRecord struct {
	At        string `json:"at"`
	Node      string `json:"node"`
	Reason    string `json:"reason"`
	Score     int    `json:"score"`
	MinScore  int    `json:"min_score"`
	Reachable bool   `json:"reachable"`
	Error     string `json:"error,omitempty"`
}

func (o *Orchestrator) appendRejectLocked(record RejectRecord) {
	if len(o.rejects) >= rejectRingSize {
		copy(o.rejects, o.rejects[1:])
		o.rejects[len(o.rejects)-1] = record
		return
	}
	o.rejects = append(o.rejects, record)
}

// RecentRejects returns the newest-first copy of the rejection ring.
func (o *Orchestrator) RecentRejects() []RejectRecord {
	o.mu.RLock()
	defer o.mu.RUnlock()
	out := make([]RejectRecord, 0, len(o.rejects))
	for i := len(o.rejects) - 1; i >= 0; i-- {
		out = append(out, o.rejects[i])
	}
	return out
}
