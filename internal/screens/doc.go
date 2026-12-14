// Package screens captures the screens of the terminal interface
// (docs/screens) without a terminal: the real interface is driven in
// the process, over a sandbox, and what it draws is compared with the
// files, or written to them.
//
// It does what scripts/screens.sh does with tmux, in seconds instead
// of half an hour a language: a fixed window size, the same keys, a
// fresh copy of the sandbox for each screen, and the same names. Where
// the script sleeps, this waits for the state it is waiting for (the
// scan is done, the message came). See docs/ARCHITECTURE.md.
//
// All of it is tests (the files are *_test.go): the code that makes and
// removes the sandbox is not part of the program, and the rule that
// only internal/safedelete removes files is about the program. Nothing
// outside the sandbox is read or changed.
package screens
