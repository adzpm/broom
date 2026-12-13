package registry

import "github.com/adzpm/broom/internal/modules/diskusage"

func init() { Register(diskusage.New) }
