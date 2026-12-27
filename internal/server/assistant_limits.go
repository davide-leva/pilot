package server

import (
	"errors"
	"strconv"
)

type aiLimit struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Min   int    `json:"min"`
	Max   int    `json:"max"`
	Value int    `json:"value"`
}

func aiLimits() []aiLimit {
	limits := []aiLimit{
		{"MAX_CALLS", "Chiamate agli strumenti", 1, 500, 100},
		{"RETRIES", "Tentativi di recupero per errore", 1, 10, 5},
		{"TIMEOUT_SECONDS", "Durata intervento (secondi)", 1, 7200, 1800},
		{"COMMAND_SECONDS", "Durata comando (secondi)", 1, 1800, 300},
		{"COMMAND_BYTES", "Output comando (byte)", 1024, 1048576, 262144},
		{"INPUT_BYTES", "Dati cumulativi (byte)", 1024, 64000000, 20000000},
		{"OUTPUT_TOKENS", "Token per risposta del modello", 1, 64000, 16000},
		{"HISTORY", "Scambi precedenti", 1, 100, 50},
		{"MESSAGE_CHARS", "Caratteri del messaggio", 1, 32000, 32000},
		{"MONTHLY_CENTS", "Budget mensile OpenAI in centesimi (0 disattivato)", 0, 100000000, 0},
	}
	for i := range limits {
		l := &limits[i]
		l.Value = numberEnv("PILOT_AI_"+l.Key, l.Value, l.Max)
	}
	return limits
}
func aiLimitChanges(values map[string]string) (map[string]string, error) {
	result := map[string]string{}
	for _, l := range aiLimits() {
		raw, ok := values[l.Key]
		if !ok {
			continue
		}
		n, e := strconv.Atoi(raw)
		if e != nil || n < l.Min || n > l.Max {
			return nil, errors.New("Valore non valido per " + l.Label)
		}
		result["PILOT_AI_"+l.Key] = strconv.Itoa(n)
	}
	if len(result) == 0 || len(result) != len(values) {
		return nil, errors.New("Controlla i limiti dell’assistente")
	}
	if cap := result["PILOT_AI_MONTHLY_CENTS"]; cap != "" && cap != "0" {
		if b, err := configuredBudget(); b == nil || err != nil {
			return nil, errors.New("Configura prima le tariffe e il budget per intervento di OpenAI.")
		}
	}
	return result, nil
}
