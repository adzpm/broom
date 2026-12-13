package registry

import "github.com/adzpm/broom/internal/modules/junk"

func init() { Register(junk.New) }
