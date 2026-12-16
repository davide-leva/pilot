package pilot

import "embed"

//go:embed migrations/*.sql frontend/dist
var Assets embed.FS
