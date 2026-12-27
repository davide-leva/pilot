package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"pilot/internal/secrets"
)

func secretError(w http.ResponseWriter, err error) {
	status, message := secretFailure(err)
	fail(w, status, message)
}
func secretFailure(err error) (int, string) {
	switch {
	case errors.Is(err, secrets.ErrDenied):
		return 403, err.Error()
	case errors.Is(err, secrets.ErrInvalid):
		return 400, err.Error()
	case errors.Is(err, secrets.ErrConflict), errors.Is(err, secrets.ErrStale), errors.Is(err, secrets.ErrBound), errors.Is(err, secrets.ErrTarget):
		return 409, err.Error()
	default:
		return 503, "Archivio secret non disponibile"
	}
}

func (a api) secretRoutes(r chi.Router, v *secrets.Vault) {
	for _, path := range []string{"/secrets", "/secrets/targets"} {
		r.Get(path, a.authorized(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			data, err := v.List(ctx, ctx.Value(userKey{}).(int64), path == "/secrets/targets")
			if err != nil {
				secretError(w, err)
				return
			}
			w.Write(data)
		}))
	}
	for _, action := range []string{"create", "rotate", "bind", "unbind", "delete"} {
		path := "/secrets"
		if action != "create" {
			path += "/{id}/" + action
		}
		r.Post(path, a.authorized(func(w http.ResponseWriter, r *http.Request) {
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 100<<10))
			dec.DisallowUnknownFields()
			var body secrets.Change
			if dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF {
				fail(w, 400, "Richiesta non valida")
				return
			}
			ctx := r.Context()
			id, err := v.Apply(ctx, ctx.Value(userKey{}).(int64), chi.URLParam(r, "id"), action, body)
			if err != nil {
				secretError(w, err)
				return
			}
			json.NewEncoder(w).Encode(map[string]string{"id": id})
		}))
	}
}
