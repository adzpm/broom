package registry

import "github.com/adzpm/broom/internal/modules/artifacts"

func init() { Register(artifacts.New) }
