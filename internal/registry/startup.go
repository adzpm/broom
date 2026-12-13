package registry

import "github.com/adzpm/broom/internal/modules/startup"

func init() { Register(startup.New) }
