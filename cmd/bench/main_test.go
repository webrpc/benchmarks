package main

import (
	"math/rand"
	"reflect"
	"testing"
)

func TestShuffledIsDeterministicPerSeed(t *testing.T) {
	in := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	seq := func(seed int64) [][]string {
		rng := rand.New(rand.NewSource(seed))
		var out [][]string
		for range 5 {
			out = append(out, shuffled(rng, in))
		}
		return out
	}
	if !reflect.DeepEqual(seq(42), seq(42)) {
		t.Fatal("same seed must give the same orders")
	}
	if reflect.DeepEqual(seq(42), seq(43)) {
		t.Fatal("different seeds should differ")
	}
	if !reflect.DeepEqual(in, []string{"a", "b", "c", "d", "e", "f", "g", "h"}) {
		t.Fatal("input must not be modified")
	}
}

func TestParseCPUTime(t *testing.T) {
	for in, want := range map[string]float64{"0:12.34": 12.34, "1:02.50": 62.5, "1:00:01.00": 3601, "": 0, "x": 0} {
		if got := parseCPUTime(in); got != want {
			t.Errorf("%q: got %v want %v", in, got, want)
		}
	}
}
