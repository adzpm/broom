package registry

import "github.com/adzpm/broom/internal/modules/uninstall"

func init() { Register(uninstall.New) }
