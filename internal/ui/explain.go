package ui

import (
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/why"
)

// Explain turns an error of the engine into a short phrase in the
// language in force (see why.Explain).
func Explain(err error) string { return why.Explain(err) }

// ExplainFor is Explain for the entry that err stopped (see why.For).
func ExplainFor(f core.Finding, err error) string { return why.For(f, err) }
