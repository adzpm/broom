package registry

import "github.com/adzpm/broom/internal/modules/undo"

func init() { Register(undo.New) }
