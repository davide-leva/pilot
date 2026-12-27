package secrets

import "context"

const GiteaRef = "secret://pilot/gitea"
const legacyGiteaRef = "secret://git-pilot_setup/reader"

func (v *Vault) GiteaToken(ctx context.Context) ([]byte, error) {
	return v.readSystem(ctx, GiteaRef)
}
