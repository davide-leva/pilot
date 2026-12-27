package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

const recoveryInstructions = `
Per un disservizio verifica i sintomi, individua la causa e intervieni solo nei limiti del permesso corrente. Prima di modificare configurazioni prepara una copia ripristinabile se possibile. Verifica di nuovo servizio e raggiungibilità prima di dichiarare risolto il problema.
Quando un risultato contiene recovery, usa l'estratto disponibile. Se manca un dato necessario correggi la richiesta e riprova con una lettura mirata. Un risultato tagliato non implica che il comando abbia fallito. Non ripetere modifiche già tentate. Non aggirare permessi o oscuramenti. Se il risultato basta, concludi senza riprovare.`

type recoveryHint struct {
	Code      string `json:"code"`
	Advice    string `json:"advice"`
	Limit     int    `json:"limit,omitempty"`
	Remaining int    `json:"retries_remaining"`
}
type recoveryState struct {
	max      int
	attempts int
	reason   string
	blocked  map[string]string
}

func (s *recoveryState) note(code string) bool {
	if code != s.reason {
		s.reason = code
		s.attempts = 0
	}
	s.attempts++
	return s.attempts <= s.max
}
func (s *recoveryState) reset()    { s.reason = ""; s.attempts = 0 }
func (s *recoveryState) left() int { return max(0, s.max-s.attempts+1) }

// Do not echo rejected credentials into subsequent model requests.
func sensitiveConsoleCall(name string, args json.RawMessage) bool {
	var a struct{ Command string }
	return name == "host_console" && json.Unmarshal(args, &a) == nil && sensitiveInput.MatchString(a.Command)
}

func commandKey(call modelCall) string {
	if call.name != "host_console" {
		return ""
	}
	var a struct{ Resource, Command string }
	if json.Unmarshal(call.args, &a) != nil {
		return ""
	}
	return a.Resource + "\x00" + strings.TrimSpace(a.Command)
}

// Older agents return a prefix only. PTY agents keep both ends of a long result.
func consoleOutputLimit() int { return numberEnv("PILOT_AI_COMMAND_BYTES", 262144, 1048576) }
func excerpt(text string, n int) string {
	if n < 2 {
		return ""
	}
	if len(text) <= n {
		return text
	}
	left, right := n/2, len(text)-n/2
	for left > 0 && !utf8.RuneStart(text[left]) {
		left--
	}
	for right < len(text) && !utf8.RuneStart(text[right]) {
		right++
	}
	return text[:left] + "\n[… output omesso …]\n" + text[right:]
}

func (s *recoveryState) feedback(call modelCall, obs *observation) bool {
	var hint recoveryHint
	key := commandKey(call)
	switch {
	case obs.Recovery != nil:
		hint = *obs.Recovery
	case key != "" && len(obs.Items) == 1 && obs.Items[0]["truncated"] == true:
		item := obs.Items[0]
		if item["redacted"] == true {
			return false
		}
		hint = recoveryHint{Code: "output_limit", Advice: "Comando già eseguito. Usa exit_code. Per i dati mancanti limita le righe o le colonne, filtra per servizio o restringi l’intervallo temporale. Non ripetere il comando originale."}
		hint.Limit, _ = item["limit_bytes"].(int)
		obs.Partial = true
	case obs.Partial:
		hint = recoveryHint{Code: "partial_result", Advice: "Risultato parziale. Se necessario seleziona un solo ID o riduci intervallo e numero di righe."}
	default:
		s.reset()
		return false
	}
	if key != "" {
		if s.blocked == nil {
			s.blocked = map[string]string{}
		}
		s.blocked[key] = hint.Code
	}
	retry := s.note(hint.Code)
	hint.Remaining = s.left()
	obs.Recovery = &hint
	return !retry
}
func (s *recoveryState) correction(code string, limit int) string {
	if !s.note(code) {
		return ""
	}
	switch code {
	case "batch_limit":
		return fmt.Sprintf("Il gruppo precedente non è stato eseguito. Restano %d chiamate. Chiedi solo la verifica più importante.", limit)
	case "token_limit":
		return fmt.Sprintf("La risposta precedente è stata interrotta al limite di %d token. Riduci ragionamento e risposta. Usa una sola chiamata mirata o concludi in poche righe. Non ripetere azioni già eseguite.", limit)
	default:
		return "La risposta precedente supera la lunghezza massima. Riassumi in meno di 2000 caratteri senza nuovi comandi."
	}
}

// Keep tool call IDs and exit codes intact when the provider needs less context.
func compactObservations(input []object) bool {
	changed := false
	for _, row := range input {
		key := "output"
		if row["role"] == "tool" {
			key = "content"
		} else if row["type"] != "function_call_output" {
			continue
		}
		raw, ok := row[key].(string)
		if !ok || len(raw) < 4096 {
			continue
		}
		var obs observation
		if json.Unmarshal([]byte(raw), &obs) != nil {
			continue
		}
		for _, item := range obs.Items {
			if output, ok := item["output"].(string); ok && len(output) > 2048 {
				item["output"] = excerpt(output, 2048)
				item["truncated"] = true
			}
		}
		if len(obs.Items) > 3 {
			obs.Items = obs.Items[:3]
		}
		obs.Partial = true
		encoded, _ := json.Marshal(obs)
		if len(encoded) < len(raw) {
			row[key] = string(encoded)
			changed = true
		}
	}
	return changed
}
