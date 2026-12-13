package module

import (
	"bufio"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAnswerReadsALine(t *testing.T) {
	in := bufio.NewReader(strings.NewReader("yes\nno\n"))

	first, err := Answer(t.Context(), in)
	require.NoError(t, err)
	assert.Equal(t, "yes\n", first)

	second, err := Answer(t.Context(), in)
	require.NoError(t, err)
	assert.Equal(t, "no\n", second, "the reader is one for every question: nothing it buffered is lost")

	_, err = Answer(t.Context(), in)
	require.ErrorIs(t, err, io.EOF)
}

// From the integration review of main: Ctrl-C at a [y/N] question did
// not end the command, and a "y" typed afterwards was taken. The read
// ends with the context.
func TestAnswerEndsWhenTheRunIsInterrupted(t *testing.T) {
	// A terminal nobody types in.
	nobody, typing := io.Pipe()
	defer func() { _ = typing.Close() }()

	in := bufio.NewReader(nobody)

	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)

	start := time.Now()

	_, err := Answer(ctx, in)
	require.ErrorIs(t, err, context.Canceled)
	assert.Less(t, time.Since(start), 5*time.Second, "it did not wait for a line")

	// What is typed afterwards is not an answer to any question.
	go func() { _, _ = typing.Write([]byte("y\n")) }()

	answer, err := Answer(ctx, in)
	require.ErrorIs(t, err, context.Canceled)
	assert.Empty(t, answer)
}
