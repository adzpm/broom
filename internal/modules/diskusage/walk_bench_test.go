package diskusage

import (
	"io"
	"os"
	"runtime"
	"runtime/pprof"
	"strconv"
	"testing"
	"time"
)

// BenchmarkScan measures the tree BROOM_BENCH_TREE names, read only,
// and writes its JSON report (without the volume) to nowhere, as
// 'broom scan --module diskusage --json' does:
//
//	BROOM_BENCH_TREE=<a generated tree> go test -run - -bench Scan ./internal/modules/diskusage
//
// Never point it at a home folder someone uses: it only reads, but the
// figures of a real home are nobody's business. tools/bench writes a
// tree to measure (docs/BENCHMARKS.md).
func BenchmarkScan(b *testing.B) {
	tree := os.Getenv("BROOM_BENCH_TREE")
	if tree == "" {
		b.Skip("BROOM_BENCH_TREE names no tree to measure")
	}

	for b.Loop() {
		res, err := scanWith(b.Context(), tree, nil, time.Now, benchOptions())
		if err != nil {
			b.Fatal(err)
		}

		err = reportJSONTo(io.Discard, res, 0, Volume{}, false, Space{})
		if err != nil {
			b.Fatal(err)
		}

		b.ReportMetric(float64(res.Root.Items), "entries")

		// What the tree holds: the live heap with the result kept, and,
		// with BROOM_BENCH_HEAP, its profile.
		runtime.GC()

		var ms runtime.MemStats

		runtime.ReadMemStats(&ms)
		b.ReportMetric(float64(ms.HeapAlloc)/float64(res.Root.Items), "live-B/entry")
		b.ReportMetric(float64(ms.HeapAlloc)/1e6, "live-MB")
		b.ReportMetric(float64(ms.HeapInuse)/1e6, "inuse-MB")
		b.ReportMetric(float64(ms.HeapIdle-ms.HeapReleased)/1e6, "idle-kept-MB")
		b.ReportMetric(float64(ms.Sys)/1e6, "sys-MB")

		if path := os.Getenv("BROOM_BENCH_HEAP"); path != "" {
			f, err := os.Create(path)
			if err != nil {
				b.Fatal(err)
			}

			_ = pprof.Lookup("heap").WriteTo(f, 0)
			_ = f.Close()
		}

		runtime.KeepAlive(res)
	}
}

// benchOptions: BROOM_BENCH_WORKERS sets the number of workers,
// BROOM_BENCH_BYNAME=1 lists by name.
func benchOptions() walkOptions {
	workers, _ := strconv.Atoi(os.Getenv("BROOM_BENCH_WORKERS"))

	return walkOptions{workers: workers, byName: os.Getenv("BROOM_BENCH_BYNAME") == "1"}
}
