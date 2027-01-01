package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"strings"

	"pilot/internal/catalog"
)

// A single statement reads service settings and provider snapshots at the same instant.
func (a api) reconcile(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.QueryContext(r.Context(), `SELECT p.kind,p.revision, coalesce((`+currentProvider+`) AND p.endpoint=CASE p.kind WHEN 'npm' THEN $1 WHEN 'cloudflare' THEN $2 ELSE $3 END,false),
 coalesce(p.snapshot,'{}'),coalesce((SELECT json_agg(json_build_object('kind',b.kind,'desired',b.desired,'service_id',s.id,'service',s.name,'upstream',s.upstream,'tls',s.tls,'websocket',s.websocket) ORDER BY b.kind,b.resource)
 FROM resource_bindings b LEFT JOIN services s ON s.id=b.service_id WHERE b.provider=p.kind),'[]')
 FROM providers p WHERE p.kind='npm' OR p.domain_scope ORDER BY p.kind`, providerURL("npm"), catalog.Cloudflare, catalog.TechnitiumURL())
	if err != nil {
		unavailable(w)
		return
	}
	defer rows.Close()
	type report struct {
		ServiceWritable bool                 `json:"service_writable"`
		Kind            string               `json:"kind"`
		Revision        string               `json:"revision"`
		Writable        bool                 `json:"writable"`
		Ready           bool                 `json:"ready"`
		Items           []catalog.Comparison `json:"items"`
	}
	reports := []report{}
	for rows.Next() {
		var p report
		var raw, bindings []byte
		var state catalog.Snapshot
		var rules []catalog.Binding
		if rows.Scan(&p.Kind, &p.Revision, &p.Ready, &raw, &bindings) != nil || json.Unmarshal(bindings, &rules) != nil || (p.Ready && json.Unmarshal(raw, &state) != nil) {
			unavailable(w)
			return
		}
		p.ServiceWritable = catalog.Writable(providerURL(p.Kind))
		p.Writable = catalog.StaticWritable(providerURL(p.Kind))
		p.Items = catalog.Compare(state, rules, p.Ready)
		reports = append(reports, p)
	}
	if rows.Err() != nil {
		unavailable(w)
		return
	}
	json.NewEncoder(w).Encode(reports)
}

func (a api) editStatic(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind, Key, Revision, Value string
		Previous                   json.RawMessage
		TLS                        *bool
		Code                       int
		Preserve                   *bool
		Listen                     string
	}
	if !bodyJSON(w, r, &in) || len(in.Previous) == 0 || in.Key == "" || (!catalog.IngressKind(in.Kind) && in.Kind != "records") {
		fail(w, 400, "Risorsa non valida")
		return
	}
	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	provider := "npm"
	if in.Kind == "records" {
		provider = recordProvider(ctx, tx, in.Revision)
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT b.desired FROM resource_bindings b JOIN providers p ON p.kind=b.provider
 WHERE p.kind=$1 AND p.endpoint=$2 AND p.revision=$3 AND `+currentProvider+`
 AND b.kind=$4 AND b.resource=$5 AND b.service_id IS NULL AND b.desired=$6::jsonb
 AND EXISTS(SELECT 1 FROM jsonb_array_elements(p.snapshot->$4::text) item WHERE item->>'key'=$5)
 FOR UPDATE OF b,p`, provider, providerURL(provider), in.Revision, in.Kind, in.Key, in.Previous).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		unavailable(w)
		return
	}
	if err != nil {
		fail(w, 409, "Risorsa cambiata o inventario scaduto. Aggiorna il confronto.")
		return
	}
	var desired catalog.Resource
	if json.Unmarshal(raw, &desired) != nil {
		unavailable(w)
		return
	}
	value := strings.TrimSpace(in.Value)
	switch {
	case in.Kind == "streams":
		desired.Upstream = catalog.StreamTarget(value)
		value = desired.Upstream
		if in.Listen != "" {
			if _, e := netip.ParseAddrPort(in.Listen); e != nil {
				value = ""
			}
			desired.Listen = in.Listen
		}
	case in.Kind == "redirects":
		desired.Upstream = catalog.RedirectTarget(value)
		value = desired.Upstream
		if in.Code != 0 {
			desired.Code = in.Code
		}
		if in.Preserve != nil {
			desired.Preserve = *in.Preserve
		}
		if !catalog.RedirectCode(desired.Code) {
			value = ""
		}
	case in.Kind == "routes" || in.Kind == "locations":
		if in.Kind == "routes" && in.TLS != nil && catalog.StaticWritable(providerURL("npm")) {
			desired.TLS = *in.TLS
		}
		desired.Upstream = catalog.ProxyOrigin(value)
		value = desired.Upstream
	case desired.RecordType == "CNAME":
		value = zoneName(value)
		if value == desired.Name {
			value = ""
		}
		desired.Value = value
	case desired.RecordType == "A" || desired.RecordType == "AAAA":
		ip, e := netip.ParseAddr(value)
		if e != nil || ip.Zone() != "" || ip.Is4() != (desired.RecordType == "A") {
			value = ""
		} else {
			desired.Value = ip.String()
		}
	default:
		value = ""
	}
	if value == "" {
		fail(w, 400, "Destinazione non valida per questa risorsa")
		return
	}
	data, _ := json.Marshal(desired)
	if _, err = tx.ExecContext(ctx, "UPDATE resource_bindings SET desired=$1 WHERE provider=$2 AND kind=$3 AND resource=$4", data, provider, in.Kind, in.Key); err != nil {
		unavailable(w)
		return
	}
	finishCatalog(w, r, tx, "Static configuration updated · "+in.Kind, in.Key)
}
