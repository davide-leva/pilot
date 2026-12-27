package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os/exec"
	"time"

	"pilot/internal/secrets"
)

func pollRouter(ctx context.Context, db *sql.DB, v *secrets.Vault) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		if err := syncRouter(ctx, db, v, false, readRouter); err != nil {
			log.Print("Router: sincronizzazione non disponibile")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Only one local panel session at a time, including setup and manual reads.
// Claim before contacting the router. A saved password rejection stops polling.
func syncRouter(parent context.Context, db *sql.DB, v *secrets.Vault, manual bool, read func(context.Context, routerLogin, bool) (routerInfo, error)) error {
	select {
	case routerBusy <- struct{}{}:
		defer func() { <-routerBusy }()
	default:
		return nil
	}
	ctx, cancel := context.WithTimeout(parent, 35*time.Second)
	defer cancel()
	var config, sealed []byte
	err := db.QueryRowContext(ctx, `UPDATE pilot_setup SET router_attempt=now()
 WHERE router_login IS NOT NULL AND ($1 OR (router_error IS DISTINCT FROM 'auth'
 AND (router_attempt IS NULL OR router_attempt < now()-interval '3 minutes')))
 RETURNING router,router_login`, manual).Scan(&config, &sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var saved routerInfo
	if json.Unmarshal(config, &saved) != nil || !supportedRouter(saved.Model) || routerOrigin(saved.URL) == "" {
		return errors.New("router non valido")
	}
	raw, err := v.OpenRouter(saved.URL, sealed)
	if err != nil {
		return err
	}
	login := routerLogin{saved.Model, saved.URL, saved.Username, string(raw), saved.GCM}
	clear(raw)
	remote, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	info, err := read(remote, login, true)
	if err != nil || !info.matches(saved.Model) || len(info.Inventory) == 0 || string(info.Inventory) == "null" || len(info.Inventory) > 2<<20 {
		reason := "offline"
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 12 {
			reason = "auth"
		}
		_, err = db.ExecContext(ctx, "UPDATE pilot_setup SET router_error=$1 WHERE router_login=$2", reason, sealed)
		return err
	}
	return storeRouterReading(ctx, db, sealed, info)
}
func storeRouterReading(ctx context.Context, db *sql.DB, sealed []byte, info routerInfo) error {
	res, err := db.ExecContext(ctx, `UPDATE pilot_setup SET router_error=NULL,router_attempt=now(),
 router_snapshot=jsonb_build_object('checked_at',now(),'data',$1::jsonb),
 router=router||jsonb_build_object('hardware',$2::text,'firmware',$3::text,'checked_at',now())
 WHERE router_login=$4`, info.Inventory, info.Hardware, info.Firmware, sealed)
	if err == nil {
		if n, _ := res.RowsAffected(); n != 1 {
			return errors.New("router cambiato")
		}
	}
	return err
}

func (a api) routerStatus(v *secrets.Vault) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && syncRouter(r.Context(), a.db, v, true, readRouter) != nil {
			unavailable(w)
			return
		}
		a.sendRouterStatus(w, r)
	}
}
func (a api) sendRouterStatus(w http.ResponseWriter, r *http.Request) {
	var out []byte
	if a.db.QueryRowContext(r.Context(), `SELECT json_build_object('router',router-'username'-'gcm',
 'snapshot',router_snapshot,'error',router_error) FROM pilot_setup`).Scan(&out) != nil {
		unavailable(w)
		return
	}
	w.Write(out)
}
