// Command broom is a terminal cleaner for macOS.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/adzpm/broom/internal/cli"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
)

// devVersion is the placeholder of a build nobody stamped.
const devVersion = "dev"

// version is stamped by the release build via
// -ldflags "-X main.version=v1.2.3".
var version = devVersion

func main() {
	root := cli.New().Root()
	root.Version = resolveVersion(version, debug.ReadBuildInfo)

	ctx, stop := stopContext()

	err := root.Run(ctx, os.Args)

	stop()

	if err != nil {
		// The text of an error may name a file: nothing in it reaches the
		// terminal as an escape sequence.
		fmt.Fprintln(core.TextWriter(os.Stderr), i18n.T("cli.error", "text", i18n.Text(err.Error())))
		os.Exit(1)
	}
}

// stopSignals end a run. An interrupt cancels the context: a running
// clean finishes the entry in hand, logs the rest as canceled, and
// stops. A closed terminal (SIGHUP) is handled as Ctrl-C and SIGTERM
// are: what runs is let finish and its outcome written.
var stopSignals = []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP}

// stopContext is canceled by the first of stopSignals; none of them
// ends the process by itself.
func stopContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), stopSignals...)
}

// resolveVersion prefers the stamped version and falls back to the
// module version recorded by the Go toolchain, so that binaries from
// "go install ...@v1.2.3" report their real version instead of "dev".
func resolveVersion(stamped string, readBuildInfo func() (*debug.BuildInfo, bool)) string {
	if stamped != devVersion {
		return stamped
	}

	info, ok := readBuildInfo()
	if !ok || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return stamped
	}

	return info.Main.Version
}
