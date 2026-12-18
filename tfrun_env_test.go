package main

import (
	"slices"
	"testing"
)

func TestWithDefaultEnvAddsWhenMissing(t *testing.T) {
	got := withDefaultEnv([]string{"A=1"}, "B", "2")
	if !slices.Equal(got, []string{"A=1", "B=2"}) {
		t.Fatalf("got %v", got)
	}
}

func TestWithDefaultEnvKeepsCallerValue(t *testing.T) {
	got := withDefaultEnv([]string{"B=0"}, "B", "1")
	if !slices.Equal(got, []string{"B=0"}) {
		t.Fatalf("got %v", got)
	}
}
