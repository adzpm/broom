package registry

import "github.com/adzpm/broom/internal/modules/large"

func init() { Register(large.New) }
