package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"pilot/internal/inventory"
	"pilot/internal/operations"
)

type userKey struct{}

func (a api) operations(r chi.Router, e *operations.Engine) {
	r.Get("/operations", a.authorized(func(w http.ResponseWriter, r *http.Request) {
		rows, err := e.List(r.Context(), r.Context().Value(userKey{}).(int64))
		if err != nil {
			unavailable(w)
			return
		}
		w.Write(rows)
	}))
	for _, path := range []string{"/operations", "/operations/{id}/confirm", "/operations/{id}/cancel"} {
		r.Post(path, a.authorized(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			user := ctx.Value(userKey{}).(int64)
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
			dec.DisallowUnknownFields()
			var p operations.Plan
			var err error
			if path == "/operations" {
				var body struct {
					operations.Target
					Host   int64  `json:"host_id"`
					Action string `json:"action"`
				}
				if dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF || body.Host <= 0 || body.Action == "" {
					fail(w, 400, "Piano non valido")
					return
				}
				p, err = e.PrepareTarget(ctx, user, body.Host, body.Action, body.Target)
			} else {
				var body struct {
					Version string `json:"version"`
				}
				if dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF || body.Version == "" {
					fail(w, 400, "Versione richiesta")
					return
				}
				if path == "/operations/{id}/confirm" {
					var client, grant, host string
					if a.db.QueryRowContext(ctx, "SELECT proposed_by,grant_id,host_id::text FROM operations WHERE id=$1 AND owner_id=$2", chi.URLParam(r, "id"), user).Scan(&client, &grant, &host) != nil || !proposalAllowed(client, grant, "docker:plan", host) {
						fail(w, 403, "Delega revocata")
						return
					}
				}
				p, err = e.Decide(ctx, user, chi.URLParam(r, "id"), body.Version, path == "/operations/{id}/cancel")
			}
			switch {
			case err == nil:
				json.NewEncoder(w).Encode(p)
			case errors.Is(err, operations.ErrForbidden):
				fail(w, 403, err.Error())
			case errors.Is(err, operations.ErrMissing):
				fail(w, 404, err.Error())
			case errors.Is(err, inventory.ErrImage), errors.Is(err, inventory.ErrHealth), errors.Is(err, inventory.ErrTarget), errors.Is(err, inventory.ErrDependency), errors.Is(err, operations.ErrDocker), errors.Is(err, operations.ErrConflict), errors.Is(err, operations.ErrBusy), errors.Is(err, operations.ErrOffline):
				fail(w, 409, err.Error())
			default:
				unavailable(w)
			}
		}))
	}
}
