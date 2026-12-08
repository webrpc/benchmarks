// Package hist buckets latencies for the matrix drivers and orchestrator.
package hist

// Hist counts calls per latency bucket, keyed by µs.
type Hist map[int64]int64

// Bucket rounds a latency in µs down to 2 significant digits; v < 100 is kept as is.
func Bucket(us int64) int64 {
	if us < 0 {
		return 0
	}
	if us < 100 {
		return us
	}
	scale := int64(1)
	for us/scale >= 100 {
		scale *= 10
	}
	return us / scale * scale
}

// Add counts one call that took us µs.
func (h Hist) Add(us int64) {
	h[Bucket(us)]++
}

// Merge adds the counts of o into h.
func (h Hist) Merge(o Hist) {
	for k, v := range o {
		h[k] += v
	}
}
