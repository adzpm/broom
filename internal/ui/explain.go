package ui

import "github.com/adzpm/broom/internal/why"

// Explain turns an error of the engine into a short phrase in the
// language in force (see why.Explain).
func Explain(err error) string { return why.Explain(err) }
