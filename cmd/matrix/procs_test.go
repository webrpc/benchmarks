package main

import (
	"reflect"
	"testing"
)

func TestTreeWalksDescendantsOnly(t *testing.T) {
	ps := "  100    1\n  200  100\n  201  200\n  300    1\n  301  300\nbad line\n"
	got := tree(100, ps)
	want := []int{100, 200, 201}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tree(100) = %v, want %v", got, want)
	}
	if got := tree(999, ps); !reflect.DeepEqual(got, []int{999}) {
		t.Errorf("tree(999) = %v, want just the root", got)
	}
}

func TestMeterKeepsCPUOfExitedPids(t *testing.T) {
	m := newMeter(1)
	m.merge(map[int]float64{10: 2.5, 11: 1.0})
	m.merge(map[int]float64{11: 1.5}) // pid 10 exited before this sample
	if got := m.total(); got != 4.0 {
		t.Errorf("total = %v, want 4.0", got)
	}
}

func TestWithEnvReplacesPresetValue(t *testing.T) {
	got := withEnv([]string{"A=1", "GOMAXPROCS=99", "B=2", "GOMAXPROCSX=7"}, "GOMAXPROCS=4")
	want := []string{"A=1", "B=2", "GOMAXPROCSX=7", "GOMAXPROCS=4"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("withEnv = %v, want %v", got, want)
	}
}
