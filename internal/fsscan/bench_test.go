package fsscan

import (
	"context"
	"os"
	"testing"
)

// BenchmarkMeasure measures the tree BROOM_BENCH_TREE names, read
// only, the way the uninstaller sizes an application:
//
//	BROOM_BENCH_TREE=/Applications/Xcode.app go test -run - -bench Measure ./internal/fsscan
func BenchmarkMeasure(b *testing.B) {
	tree := os.Getenv("BROOM_BENCH_TREE")
	if tree == "" {
		b.Skip("BROOM_BENCH_TREE names no tree to measure")
	}

	for b.Loop() {
		if _, err := Measure(context.Background(), tree, nil); err != nil {
			b.Fatal(err)
		}
	}
}
