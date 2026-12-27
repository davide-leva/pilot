package server

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"
	"unicode"
)

type archiveSource interface {
	WriteFile(context.Context, int64, string, string, io.Writer) error
}

type archiveItem struct {
	Host          int64
	Path, Version string
}

// Delay the ZIP response until the first bytes are available. An interrupted
// archive must fail the download instead of returning a partial success.
type archiveResponse struct {
	http.ResponseWriter
	started bool
}

func (out *archiveResponse) Write(p []byte) (int, error) {
	if !out.started {
		out.Header().Set("Content-Type", "application/zip")
		out.Header().Set("Content-Disposition", `attachment; filename="Pilot-Files.zip"`)
		out.started = true
	}
	return out.ResponseWriter.Write(p)
}

func (a api) filesZIP(source archiveSource) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Files []archiveItem }
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
		d.DisallowUnknownFields()
		if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF || len(in.Files) < 1 || len(in.Files) > 500 {
			fail(w, 400, "Seleziona da 1 a 500 file")
			return
		}
		seen := map[string]bool{}
		names := make([]string, len(in.Files))
		for i, f := range in.Files {
			name := fmt.Sprintf("host-%d/%s", f.Host, f.Path)
			if f.Host < 1 || !fs.ValidPath(f.Path) || f.Path == "." || len(f.Path) > 2048 || strings.ContainsAny(f.Path, "\\") || strings.IndexFunc(f.Path, unicode.IsControl) >= 0 || f.Version == "" || seen[name] {
				fail(w, 400, "Riferimento non valido o duplicato")
				return
			}
			seen[name] = true
			names[i] = name
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
		defer cancel()
		if _, err := a.db.ExecContext(ctx, "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2)", ctx.Value(userKey{}), fmt.Sprintf("Files · ZIP download requested · Files %d", len(in.Files))); err != nil {
			unavailable(w)
			return
		}
		out := &archiveResponse{ResponseWriter: w}
		archive := zip.NewWriter(out)
		for i, f := range in.Files {
			entry, err := archive.Create(names[i])
			if err == nil {
				err = source.WriteFile(ctx, f.Host, f.Path, f.Version, entry)
			}
			if err != nil {
				if out.started {
					panic(http.ErrAbortHandler)
				}
				fail(w, 409, fmt.Sprintf("ZIP interrotto per %s. Verifica che il file sia disponibile e aggiornato.", names[i]))
				return
			}
		}
		if archive.Close() != nil {
			panic(http.ErrAbortHandler)
		}
	}
}
