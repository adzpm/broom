// Package bench builds the data of the benchmark next to Mole and sums up
// its results (docs/BENCHMARKS.md). It is a test binary, as tools/e2etty
// is: it writes files and runs git, which no production code of broom may
// (see TestOnlyTheEngineRemovesFiles). Built with
//
//	go test -c -o bench ./tools/bench
//
// and run as
//
//	bench home    --home <dir> --apps <dir> --manifest <file> [--seed n] [--scale f]
//	bench cover   --manifest <file> --out <file> <tool>=<findings file>...
//	bench summary --in <dir> --out <dir>
//
// home writes the developer's home of the benchmark into a home folder and
// an applications folder that hold none of it yet, deterministically from
// the seed, and the manifest of what it wrote. cover reads what each tool
// listed and measures, with one walk of its own, how much of every item of
// the manifest each one found. summary reads the timings of every runner
// and writes the tables of the doc. Without one of these verbs the binary
// runs its tests, as go test does.
//
// It never runs a tool it measures; scripts/bench.sh does, on a GitHub-hosted
// runner only.
package bench

import (
	"fmt"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		var err error

		switch os.Args[1] {
		case "home":
			err = homeMain(os.Args[2:])
		case "cover":
			err = coverMain(os.Args[2:])
		case "summary":
			err = summaryMain(os.Args[2:])
		default:
			os.Exit(m.Run())
		}

		if err != nil {
			fmt.Fprintln(os.Stderr, "bench:", err)
			os.Exit(1)
		}

		os.Exit(0)
	}

	os.Exit(m.Run())
}
