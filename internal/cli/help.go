package cli

import (
	"os"
	"strings"
	"sync"

	"github.com/urfave/cli/v3"

	"github.com/adzpm/broom/internal/i18n"
)

// The help of the commands is written in English, as data (see
// i18n.Text): translateHelp puts it in the language in force when the
// command tree is built. The flags are shared between trees, so what
// they said in English is kept, and a tree built later in another
// language starts from it again.
var (
	englishMu sync.Mutex
	english   = map[any]string{}
)

// original is the English text a field held when it was first seen.
func original(key any, now string) string {
	englishMu.Lock()
	defer englishMu.Unlock()

	if text, ok := english[key]; ok {
		return text
	}

	english[key] = now

	return now
}

// translateHelp translates the usage and description of a command, of
// its flags and of its subcommands.
func translateHelp(cmd *cli.Command) {
	cmd.Usage = i18n.Text(original(&cmd.Usage, cmd.Usage))
	cmd.Description = i18n.Text(original(&cmd.Description, cmd.Description))

	for _, f := range cmd.Flags {
		switch f := f.(type) {
		case *cli.StringFlag:
			f.Usage = i18n.Text(original(&f.Usage, f.Usage))
		case *cli.BoolFlag:
			f.Usage = i18n.Text(original(&f.Usage, f.Usage))
		case *cli.IntFlag:
			f.Usage = i18n.Text(original(&f.Usage, f.Usage))
		case *cli.StringSliceFlag:
			f.Usage = i18n.Text(original(&f.Usage, f.Usage))
		}
	}

	for _, sub := range cmd.Commands {
		translateHelp(sub)
	}
}

// langArgument is the value of --lang among the arguments of the
// process, read before they are parsed: the help is built before that.
func langArgument(args []string) string {
	for i, arg := range args {
		if v, ok := strings.CutPrefix(arg, "--lang="); ok {
			return v
		}

		if arg == "--lang" && i+1 < len(args) {
			return args[i+1]
		}
	}

	return ""
}

// osArgs are the arguments of the process; a variable for the tests.
var osArgs = func() []string { return os.Args }
