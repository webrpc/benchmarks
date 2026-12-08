package hist

import "testing"

func TestBucket(t *testing.T) {
	cases := map[int64]int64{
		0:     0,
		99:    99,
		100:   100,
		1234:  1200,
		99999: 99000,
	}
	for in, want := range cases {
		if got := Bucket(in); got != want {
			t.Errorf("Bucket(%d) = %d, want %d", in, got, want)
		}
	}
}
