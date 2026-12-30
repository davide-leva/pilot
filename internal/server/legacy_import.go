package server

import "net/http"

// Pilot Old already provisioned its DNS and proxy. Import only the catalog entry.
func (a api) importLegacyService(w http.ResponseWriter, r *http.Request) {
	var input serviceInput
	if !bodyJSON(w, r, &input) || input.Paths != nil || input.Health != nil {
		fail(w, 400, "Dati del servizio non validi")
		return
	}
	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	var step int
	if tx.QueryRowContext(ctx, "SELECT step FROM pilot_setup").Scan(&step) != nil {
		unavailable(w)
		return
	}
	if step != 7 {
		fail(w, 409, "Completa prima la configurazione iniziale")
		return
	}
	id, status, message := saveService(ctx, tx, 0, &input)
	if status != 200 {
		fail(w, status, message)
		return
	}
	finishCatalog(w, r, tx, "Service imported from Pilot Old · "+input.Name, id)
}
