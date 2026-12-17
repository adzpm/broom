package cli

import (
	"context"
	"errors"

	"github.com/urfave/cli/v3"

	"github.com/adzpm/broom/internal/module"
)

// Errors of removing snapshots.
var (
	// ErrSnapshotNotHere is returned for --snapshot with a module that
	// removes no snapshot.
	ErrSnapshotNotHere = errors.New("--snapshot is for --module diskusage, which lists the snapshots " +
		"('broom scan --module diskusage')")
	// ErrSnapshotAlone is returned when --snapshot comes with what
	// chooses files: a snapshot is removed on its own.
	ErrSnapshotAlone = errors.New("--snapshot cannot be combined with --path, --rule or --include-running: " +
		"remove snapshots in a command of their own")
)

// snapshotFlag names a local Time Machine snapshot to remove, by date.
var snapshotFlag = &cli.StringSliceFlag{
	Name: "snapshot",
	Usage: "remove this local Time Machine snapshot for good, by its date as 'broom scan --module diskusage' " +
		"lists it (2026-12-17-174129); repeat for several, all of them or none (--module diskusage only)",
}

// cleanSnapshots is 'broom clean --module diskusage --snapshot <date>':
// the module removes the snapshots named, all of them or none. The
// settings guard it as they guard every removal.
func (a *App) cleanSnapshots(ctx context.Context, s session, cmd *cli.Command, dates []string) error {
	remover, ok := s.module.(module.SnapshotRemover)
	if !ok {
		return ErrSnapshotNotHere
	}

	if len(cmd.StringSlice(pathFlag.Name)) > 0 || len(ruleIDs(cmd)) > 0 || cmd.Bool(includeRunningFlag.Name) {
		return ErrSnapshotAlone
	}

	if !cmd.Bool(dryRunFlag.Name) {
		err := s.mayRemove()
		if err != nil {
			a.about(s)

			return err
		}
	}

	a.about(s)

	return remover.RemoveSnapshots(ctx, module.SnapshotRequest{
		Env: s.env, Config: s.cfg, Values: s.values,
		Dates:       dates,
		DryRun:      cmd.Bool(dryRunFlag.Name),
		Yes:         cmd.Bool(yesFlag.Name),
		Out:         a.raw,
		In:          a.in,
		Interactive: a.interactive,
	})
}
