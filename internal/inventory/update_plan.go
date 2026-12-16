package inventory

import (
	"errors"
	"strings"

	pb "pilot/api/proto"
)

const UpdateAction = "docker.update"

var ErrImage = errors.New("immagine non verificata, invariata o obsoleta. Ripeti la verifica")

type UpdatePlan struct {
	Target     Step   `json:"target"`
	Dependents []Step `json:"dependents,omitempty"`
	Image      string `json:"image"`
	Current    string `json:"current"`
	Digest     string `json:"digest"`
}

func PlanUpdate(rows []Container, id string) (*UpdatePlan, error) {
	steps, err := Steps(rows, UpdateAction, id, "")
	if err != nil {
		return nil, err
	}
	for _, c := range rows {
		if c.ID != id {
			continue
		}
		u := c.Update
		if _, _, ok := imageTag(c.Detail.Config.Image); !ok || u == nil || !u.Fresh() || !u.Available || u.Problem != "" || !digestPattern.MatchString(u.Latest) || !digestPattern.MatchString(u.Current) || u.Latest == u.Current {
			return nil, ErrImage
		}
		return &UpdatePlan{steps[0], append([]Step(nil), steps[1:]...), c.Detail.Config.Image, u.Current, u.Latest}, nil
	}
	return nil, ErrTarget
}

func (p UpdatePlan) Verified(rows []Container, r *pb.DockerResult) bool {
	if !fullID.MatchString(r.Replacement) || r.Replacement == p.Target.ID {
		return false
	}
	steps, err := Steps(rows, UpdateAction, r.Replacement, "")
	if err != nil || len(steps) != 1+len(p.Dependents) {
		return false
	}
	target := steps[0]
	if target.Name != p.Target.Name || target.Stack != p.Target.Stack || target.Owner != p.Target.Owner || target.State != "running" {
		return false
	}
	if target.Owner == "" && target.Mode != p.Target.Mode || target.Owner != "" && target.Mode != "container:"+target.Owner {
		return false
	}
	verified := false
	for _, c := range rows {
		if c.ID == r.Replacement {
			h := c.Detail.State.Health
			verified = c.Detail.Config.Image == p.Image && c.Update != nil && c.Update.Current == p.Digest && c.Update.Fresh() && (h == nil || h.Status == "healthy")
		}
	}
	for _, old := range p.Dependents {
		found := false
		for _, child := range steps[1:] {
			if child.Name == old.Name && child.Stack == old.Stack && child.ID != old.ID && child.Mode == "container:"+r.Replacement && child.Owner == r.Replacement && ((old.State == "running" && child.State == "running") || (old.State != "running" && child.State == "created")) {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return verified
}

func isVPN(ref string) bool {
	name, _, _ := strings.Cut(ref, "@")
	repo, _, _ := imageTag(name)
	return repo == "gluetun" || strings.HasSuffix(repo, "/gluetun")
}
