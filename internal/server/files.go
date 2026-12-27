package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"time"

	"pilot/internal/agents"
)

func (a api) hostFiles(hub *agents.Hub) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Action, Path, Destination, Version string
			Host, Target                       int64
			Confirm                            bool
		}
		if !bodyJSON(w, r, &in) || in.Host < 1 || !fs.ValidPath(in.Path) || len(in.Path) > 2048 {
			fail(w, 400, "Percorso non valido")
			return
		}
		switch in.Action {
		case "list", "mkdir":
			in.Target = in.Host
		case "copy", "move":
			if !in.Confirm || in.Target < 1 || in.Version == "" || in.Path == "." || !fs.ValidPath(in.Destination) || len(in.Destination) > 2048 {
				fail(w, 400, "Seleziona file e cartella di destinazione e conferma")
				return
			}
			in.Destination = path.Join(in.Destination, path.Base(in.Path))
			if in.Target == in.Host && in.Destination == in.Path {
				fail(w, 400, "Scegli una cartella diversa dall’origine")
				return
			}
		default:
			fail(w, 400, "Operazione non valida")
			return
		}
		timeout := 20 * time.Second
		if in.Action == "copy" || in.Action == "move" {
			timeout = 10 * time.Minute
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		var auditID int64
		if in.Action != "list" {
			label := map[string]string{"copy": "Copy", "move": "Move", "mkdir": "New folder"}[in.Action]
			msg := fmt.Sprintf("Files · %s · host %d", label, in.Host)
			if in.Action != "mkdir" {
				msg += fmt.Sprintf(" → host %d", in.Target)
			}
			if err := a.db.QueryRowContext(ctx, "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2) RETURNING id", ctx.Value(userKey{}), msg).Scan(&auditID); err != nil {
				unavailable(w)
				return
			}
		}
		result, err := hub.FileAction(ctx, in.Host, in.Target, in.Action, in.Path, in.Destination, in.Version)
		if auditID != 0 {
			state := " · Completed"
			if err != nil {
				state = " · Incomplete or needs verification"
			}
			auditCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			defer stop()
			a.db.ExecContext(auditCtx, "UPDATE catalog_events SET message=message||$2 WHERE id=$1", auditID, state)
		}
		if err != nil {
			fail(w, 409, err.Error())
			return
		}
		json.NewEncoder(w).Encode(result)
	}
}
