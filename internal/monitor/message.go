package monitor

import (
	"fmt"
	"strconv"
	"strings"
)

var subjects = map[string]string{"service": "Servizio", "host": "Host", "container": "Container", "cert": "Certificato TLS"}
var labels = map[string]string{
	"status": "Stato", "online": "Stato", "state": "Stato", "tls": "HTTPS", "cpu": "CPU", "memory": "Memoria", "ram": "Memoria", "disk": "Disco", "offline": "Tempo offline", "image": "Aggiornamento", "expiry": "Scadenza",
}
var units = map[string]string{"cpu": "%", "memory": "%", "disk": "%", "ram": " MiB", "offline": " min", "expiry": " giorni"}
var comparisons = map[string]string{"eq": "è", "ne": "non è", "gte": "≥", "gt": ">", "lte": "≤", "lt": "<"}
var values = map[string]string{
	"down": "offline", "up": "online", "error": "errore", "yes": "attivo", "no": "disattivato", "running": "attivo", "exited": "terminato", "paused": "in pausa", "restarting": "in riavvio", "dead": "errore",
}

func (c Condition) description() string {
	var text string
	switch v := c.Value.(type) {
	case string:
		text = values[v]
		if c.Key == "image" {
			if v == "yes" {
				text = "disponibile"
			} else {
				text = "assente"
			}
		}
	case float64:
		text = strings.ReplaceAll(strconv.FormatFloat(v, 'f', -1, 64), ".", ",") + units[c.Key]
	}
	return labels[c.Key] + " " + comparisons[c.Op] + " " + text
}
func (r Rule) message(name, transition string) string {
	prefix := r.Name + " · " + subjects[r.Group] + " " + name + " · "
	if transition == "recovery" {
		return prefix + "condizione di allarme rientrata"
	}
	parts := make([]string, len(r.Conditions))
	for i, c := range r.Conditions {
		parts[i] = c.description()
	}
	join := " e "
	if r.Join == "any" {
		join = " oppure "
	}
	message := prefix + strings.Join(parts, join)
	if len(r.Conditions) == 1 && labels[r.Conditions[0].Key] == "Stato" {
		c := r.Conditions[0]
		state := values[c.Value.(string)]
		if state == "errore" {
			state = "in errore"
		}
		subject := map[string]string{"service": "Il servizio", "host": "L’host", "container": "Il container"}[r.Group]
		message = r.Name + " · " + subject + " " + name + " " + comparisons[c.Op] + " " + state
	}
	if r.Duration > 0 {
		duration, unit := r.Duration, "s"
		if duration%60 == 0 {
			duration /= 60
			unit = "min"
		}
		message += fmt.Sprintf(" da almeno %d %s", duration, unit)
	}
	return message + "."
}
