package module

import (
	"bufio"
	"context"
	"strings"

	"github.com/adzpm/broom/internal/i18n"
)

// Answer reads one line of an answer from in: what was typed after a
// question, with its line feed.
//
// It returns when the line is there or when ctx ends, whichever comes
// first. A question in a terminal must not keep a run alive that was
// interrupted: Ctrl-C cancels the context of the command, and the
// read of the answer knows nothing of that by itself. An answer typed
// after the interruption would then be taken, and the run would go on
// as a canceled one.
//
// Once ctx has ended, nothing is read any more, by this call or by a
// later one on the same reader: the read that was under way is left
// where it is, and the command is on its way out.
func Answer(ctx context.Context, in *bufio.Reader) (string, error) {
	err := ctx.Err()
	if err != nil {
		return "", err
	}

	type line struct {
		text string
		err  error
	}

	read := make(chan line, 1)

	go func() {
		text, err := in.ReadString('\n')
		read <- line{text: text, err: err}
	}()

	select {
	case got := <-read:
		return got.text, got.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// Yes reports whether an answer to a [y/N] question is yes: y or yes,
// and the words for yes of the language in force (д and да in Russian).
// Anything else is no.
func Yes(answer string) bool {
	a := strings.ToLower(strings.TrimSpace(answer))
	if a == "" {
		return false
	}

	if a == "y" || a == "yes" {
		return true
	}

	for word := range strings.SplitSeq(i18n.T("cli.yes_answers"), ",") {
		if a == strings.ToLower(strings.TrimSpace(word)) {
			return true
		}
	}

	return false
}
