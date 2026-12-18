// Package e2etty is the terminal the interface cases of scripts/e2e.sh
// drive broom in, on the macOS runners: it runs a program in a
// pseudo-terminal of a fixed size, keeps what the program draws in a
// terminal emulator (charm.land/cvt), and answers on a unix socket: keys
// to type, and the screen as text. The runner images have no terminal
// multiplexer, and Homebrew builds tmux from source on Intel.
//
// It is a test binary, as tools/designer is a test: it runs a program it
// is given, which no production code of broom may (see
// TestOnlyTheEngineRemovesFiles). Built with
//
//	go test -c -o e2etty ./tools/e2etty
//
// and run as
//
//	e2etty serve  <socket> <cols> <rows> <program> [args...]
//	e2etty key    <socket> <key>...   Enter Escape Space Tab BSpace Up Down Left Right, or one character
//	e2etty type   <socket> <text>
//	e2etty screen <socket>            the screen, one line per row, trailing spaces cut
//	e2etty status <socket>            "running", or "exited <code>"
//	e2etty stop   <socket>            ends the program and the server
//
// serve runs until stop, also after the program ended, so that its last
// screen can still be read. The program gets TERM=xterm-256color, and the
// emulator answers what the program asks the terminal. Without one of
// these verbs the binary runs its tests, as go test does.
package e2etty

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"charm.land/cvt"
	"github.com/creack/pty"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && isVerb(os.Args[1]) {
		if err := run(os.Args[1:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "e2etty:", err)
			os.Exit(1)
		}

		os.Exit(0)
	}

	os.Exit(m.Run())
}

// requestWait is how long the server waits for a request's line.
const requestWait = 5 * time.Second

// Errors of the driver.
var (
	errUsage   = errors.New("usage: e2etty serve, key, type, screen, status or stop, then the socket")
	errKey     = errors.New("unknown key")
	errRefused = errors.New("the server refused")
)

func isVerb(s string) bool {
	switch s {
	case "serve", "key", "type", "screen", "status", "stop":
		return true
	}

	return false
}

func run(args []string, out io.Writer) error {
	if len(args) < 2 {
		return errUsage
	}

	verb, sock, rest := args[0], args[1], args[2:]

	switch verb {
	case "serve":
		return serve(sock, rest)
	case "key":
		var b strings.Builder

		for _, k := range rest {
			seq, err := keyBytes(k)
			if err != nil {
				return err
			}

			b.WriteString(seq)
		}

		return ask(sock, "input "+hex.EncodeToString([]byte(b.String())), io.Discard)
	case "type":
		if len(rest) != 1 {
			return errUsage
		}

		return ask(sock, "input "+hex.EncodeToString([]byte(rest[0])), io.Discard)
	case "screen":
		return ask(sock, "screen", out)
	case "status":
		return ask(sock, "status", out)
	case "stop":
		return ask(sock, "stop", io.Discard)
	default:
		return errUsage
	}
}

// keyBytes is what a terminal sends for a key.
func keyBytes(name string) (string, error) {
	switch name {
	case "Enter":
		return "\r", nil
	case "Escape":
		return "\x1b", nil
	case "Space":
		return " ", nil
	case "Tab":
		return "\t", nil
	case "BSpace":
		return "\x7f", nil
	case "Up":
		return "\x1b[A", nil
	case "Down":
		return "\x1b[B", nil
	case "Right":
		return "\x1b[C", nil
	case "Left":
		return "\x1b[D", nil
	}

	if len([]rune(name)) == 1 {
		return name, nil
	}

	return "", fmt.Errorf("%w %q", errKey, name)
}

// ask sends one request and copies the answer.
func ask(sock, request string, out io.Writer) error {
	conn, err := (&net.Dialer{}).DialContext(context.Background(), "unix", sock)
	if err != nil {
		return err
	}
	defer conn.Close()

	if _, err := io.WriteString(conn, request+"\n"); err != nil {
		return err
	}

	r := bufio.NewReader(conn)

	status, err := r.ReadString('\n')
	if err != nil {
		return fmt.Errorf("no answer to %q: %w", strings.Fields(request)[0], err)
	}

	if status != "ok\n" {
		return fmt.Errorf("%w: %s", errRefused, strings.TrimSpace(status))
	}

	_, err = io.Copy(out, r)

	return err
}

// session is the program, its terminal, and how it ended.
type session struct {
	mu   sync.Mutex
	emu  *cvt.Emulator
	ptmx *os.File
	done bool
	code int
}

func serve(sock string, args []string) error {
	if len(args) < 3 {
		return errUsage
	}

	cols, err := strconv.Atoi(args[0])
	if err != nil {
		return fmt.Errorf("columns: %w", err)
	}

	rows, err := strconv.Atoi(args[1])
	if err != nil {
		return fmt.Errorf("rows: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cmd := exec.CommandContext(ctx, args[2], args[3:]...)

	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})
	if err != nil {
		return fmt.Errorf("start %s: %w", args[2], err)
	}
	defer ptmx.Close()

	s := &session{emu: cvt.NewEmulator(cols, rows), ptmx: ptmx}

	// What the program draws goes into the emulator; what the emulator
	// answers (device attributes, modes, colors) goes back to it.
	go s.draw()
	go s.answer()
	go s.wait(cmd)

	// A fresh name: an old socket is not removed, it is refused.
	ln, err := (&net.ListenConfig{}).Listen(ctx, "unix", sock)
	if err != nil {
		return err
	}
	defer ln.Close()

	for {
		conn, err := ln.Accept()
		if err != nil {
			return err
		}

		if stop := s.handle(conn); stop {
			return nil
		}
	}
}

// answer passes what the emulator answers the program back to it. It
// never stops reading, also when the program is gone and the write
// fails: the emulator writes its answers into a pipe while draw holds
// the lock, and an answer nobody read would hold the lock for good, and
// with it every screen.
func (s *session) answer() {
	buf := make([]byte, 4096)

	for {
		n, err := s.emu.Read(buf)
		if n > 0 {
			_, _ = s.ptmx.Write(buf[:n])
		}

		if err != nil {
			return
		}
	}
}

// draw puts what the program writes into the emulator. The lock is held
// for a whole write, so that a screen is never read half drawn.
func (s *session) draw() {
	buf := make([]byte, 1<<16)

	for {
		n, err := s.ptmx.Read(buf)
		if n > 0 {
			s.mu.Lock()
			_, _ = s.emu.Write(buf[:n])
			s.mu.Unlock()
		}

		if err != nil {
			return
		}
	}
}

func (s *session) wait(cmd *exec.Cmd) {
	err := cmd.Wait()
	code := 0

	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		code = exit.ExitCode()
	}

	s.mu.Lock()
	s.done, s.code = true, code
	s.mu.Unlock()
}

// handle answers one request; it reports whether the server must stop.
func (s *session) handle(conn net.Conn) bool {
	defer conn.Close()

	// A client that connects and sends nothing does not hold the server.
	_ = conn.SetReadDeadline(time.Now().Add(requestWait))

	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return false
	}

	verb, arg, _ := strings.Cut(strings.TrimSpace(line), " ")

	switch verb {
	case "input":
		data, err := hex.DecodeString(arg)
		if err != nil {
			fmt.Fprintf(conn, "bad input: %v\n", err)

			return false
		}

		if _, err := s.ptmx.Write(data); err != nil {
			fmt.Fprintf(conn, "cannot type: %v\n", err)

			return false
		}

		fmt.Fprint(conn, "ok\n")
	case "screen":
		s.mu.Lock()
		text := screenText(s.emu)
		s.mu.Unlock()
		fmt.Fprint(conn, "ok\n"+text)
	case "status":
		s.mu.Lock()
		done, code := s.done, s.code
		s.mu.Unlock()

		if done {
			fmt.Fprintf(conn, "ok\nexited %d\n", code)
		} else {
			fmt.Fprint(conn, "ok\nrunning\n")
		}
	case "stop":
		fmt.Fprint(conn, "ok\n")

		return true
	default:
		fmt.Fprintf(conn, "unknown request %q\n", verb)
	}

	return false
}

// screenText is every row of the screen as text: a wide character once,
// the cell it covers skipped, trailing spaces cut.
func screenText(emu *cvt.Emulator) string {
	var b strings.Builder

	for y := range emu.Height() {
		var row strings.Builder

		for x := 0; x < emu.Width(); {
			c := emu.CellAt(x, y)
			if c == nil || c.Content == "" {
				row.WriteByte(' ')

				x++

				continue
			}

			row.WriteString(c.Content)

			x += max(c.Width, 1)
		}

		b.WriteString(strings.TrimRight(row.String(), " "))
		b.WriteByte('\n')
	}

	return b.String()
}

func TestKeys(t *testing.T) {
	for name, want := range map[string]string{
		"Enter": "\r", "Escape": "\x1b", "Space": " ", "Down": "\x1b[B", "j": "j", "/": "/", "ö": "ö",
	} {
		got, err := keyBytes(name)
		require.NoError(t, err, name)
		assert.Equal(t, want, got, name)
	}

	_, err := keyBytes("Hyper")
	assert.Error(t, err)
}

func TestScreenTextKeepsWideCharactersOnce(t *testing.T) {
	emu := cvt.NewEmulator(10, 2)
	// Two characters of two cells each, and a row with trailing spaces.
	_, err := emu.Write([]byte("◼ \u65e5\u672c\r\nab   "))
	require.NoError(t, err)

	assert.Equal(t, "◼ \u65e5\u672c\nab\n", screenText(emu))
}

// TestServeRunsTypesAndShows drives a shell that echoes what it reads:
// the whole way, socket included, in a real pseudo-terminal.
func TestServeRunsTypesAndShows(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "s")

	done := make(chan error, 1)

	go func() {
		done <- serve(sock, []string{"40", "5", "/bin/sh", "-c",
			`printf 'ready\n'; read -r line; printf 'got <%s>\n' "$line"`})
	}()

	screen := func() string {
		var b strings.Builder

		_ = run([]string{"screen", sock}, &b)

		return b.String()
	}

	require.Eventually(t, func() bool { return strings.Contains(screen(), "ready") }, 30*time.Second, 50*time.Millisecond)
	require.NoError(t, run([]string{"type", sock, "hello world"}, io.Discard))
	require.NoError(t, run([]string{"key", sock, "Enter"}, io.Discard))
	require.Eventually(t, func() bool { return strings.Contains(screen(), "got <hello world>") }, 30*time.Second,
		50*time.Millisecond)

	require.Eventually(t, func() bool {
		var b strings.Builder

		return run([]string{"status", sock}, &b) == nil && b.String() == "exited 0\n"
	}, 30*time.Second, 50*time.Millisecond)

	require.NoError(t, run([]string{"stop", sock}, io.Discard))
	require.NoError(t, <-done)
}
