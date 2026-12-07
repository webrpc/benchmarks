package proccpu

import "testing"

func TestParseCPUTime(t *testing.T) {
	for in, want := range map[string]float64{"0:12.34": 12.34, "1:02.50": 62.5, "1:00:01.00": 3601, "": 0, "x": 0} {
		if got := ParseCPUTime(in); got != want {
			t.Errorf("%q: got %v want %v", in, got, want)
		}
	}
}
