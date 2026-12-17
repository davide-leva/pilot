package monitor

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// The editor uses the same Italian phrases as outgoing alerts.
//
//go:embed phrases.json
var phrasesJSON []byte

var phrases struct {
	Subjects, Recovery, Amounts, Metrics, Expiry, Expired map[string]string
	States, Percent                                       map[string][2]string
}

func init() {
	if err := json.Unmarshal(phrasesJSON, &phrases); err != nil {
		panic(err)
	}
}

func quantity(n float64, singular, plural string) string {
	if n == 1 {
		return "1 " + singular
	}
	return strings.ReplaceAll(strconv.FormatFloat(n, 'f', -1, 64), ".", ",") + plural
}

func (c Condition) description() string {
	if v, ok := c.Value.(string); ok {
		negative := c.Op == "ne"
		if c.Key == "tls" || c.Key == "image" {
			negative = negative != (v == "no")
			v = c.Key
		}
		pair := phrases.States[v]
		if negative {
			return pair[1]
		}
		return pair[0]
	}
	n := c.Value.(float64)
	switch c.Key {
	case "expiry":
		if n < 0 {
			return phrases.Expired[c.Op] + " " + quantity(-n, "giorno", " giorni")
		}
		if n == 0 && c.Op == "lt" {
			return "è scaduto"
		}
		if n == 0 && c.Op == "lte" {
			return "è scaduto o scade in questo momento"
		}
		return phrases.Expiry[c.Op] + " " + quantity(n, "giorno", " giorni")
	case "offline":
		return "risulta offline da " + phrases.Amounts[c.Op] + " " + quantity(n, "minuto", " minuti")
	case "ram":
		return "usa " + phrases.Amounts[c.Op] + " " + quantity(n, "MiB", " MiB") + " di memoria"
	}
	value := strings.ReplaceAll(strconv.FormatFloat(n, 'f', -1, 64), ".", ",") + "%"
	article := 0
	if strings.HasPrefix(value, "8") || strings.HasPrefix(value, "1%") || strings.HasPrefix(value, "1,") || strings.HasPrefix(value, "11%") || strings.HasPrefix(value, "11,") {
		article = 1
	}
	return "usa " + phrases.Percent[c.Op][article] + value + " " + phrases.Metrics[c.Key]
}

func (r Rule) message(name, transition string) string {
	if transition == "recovery" {
		return "È rientrato l’allarme «" + r.Name + "» per " + phrases.Recovery[r.Group] + " " + name + "."
	}
	parts := make([]string, len(r.Conditions))
	for i, c := range r.Conditions {
		parts[i] = c.description()
	}
	join := " e "
	if r.Join == "any" {
		join = " oppure "
	}
	message := phrases.Subjects[r.Group] + " " + name + " " + strings.Join(parts, join)
	if r.Duration > 0 {
		duration := quantity(float64(r.Duration), "secondo", " secondi")
		if r.Duration%60 == 0 {
			duration = quantity(float64(r.Duration/60), "minuto", " minuti")
		}
		if len(parts) > 1 || r.Conditions[0].Key == "offline" || r.Group == "cert" {
			message += ". La situazione persiste"
		}
		message += " da almeno " + duration
	}
	return fmt.Sprintf("%s. È scattata la regola «%s».", message, r.Name)
}
