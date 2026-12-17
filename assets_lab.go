//go:build pilotlab

package pilot

import "embed"

//go:embed migrations/*.sql frontend/dist-lab
var Assets embed.FS

const WebRoot = "frontend/dist-lab"
