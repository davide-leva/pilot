# Collaudo del frontend sul server

Verifica del 18 dicembre 2026 sul laboratorio locale. Sono state aperte 19 viste del server a 1366 × 850 e le cinque schede di dettaglio del progetto. Sono stati controllati intestazioni, presenza di contenuto, comandi visibili, richieste HTTP, errori JavaScript, dialog nativi e larghezza della pagina. Un controllo della navigazione non certifica ogni operazione di scrittura.

| Area | Riscontro | Limite o differenza |
| --- | --- | --- |
| Dashboard, servizi | Le viste mostrano inventario, stato e dettagli. Il server include la configurazione dei servizi. | Le fonti scadute restano sconosciute. |
| Docker, rete, reti condivise | Pagine accessibili nel laboratorio. | Il lab ha due agent, uno solo con Docker. La console dedicata non espone il socket. |
| Risorse | Il server separa proxy, percorsi, redirect e stream, con inventari DNS, TLS e provider. | Una sincronizzazione manuale è necessaria dopo 15 minuti. Le scritture esterne sono opzionali. |
| Riconciliazione | Il server dispone di anteprime singole e di gruppo. | Aggiunti al server la ricerca e i filtri di stato. L’anteprima di gruppo considera solo le differenze visibili. Gli oggetti esterni sono consultabili nelle pagine Risorse. |
| Monitoraggio | I grafici e le notifiche sono raggiungibili. Il server aggiunge stato persistente, campionamento, manutenzione e regole. | La consegna verso Telegram, Webhook e Gotify richiede configurazione. |
| Log e aggiornamenti | Filtri, sorgenti e selezione delle immagini presenti. | Le viste interrogavano anche il daemon Docker assente. Corretto il caricamento quando l’inventario indica che il daemon non è raggiungibile. |
| Progetti e Secrets | Riepilogo, Manifest, Secrets, Cronologia e Autorizzazioni navigabili. | Il server usa Gitea, digest, vault e agent. Non è stato lanciato un deploy di produzione. |
| Operations e assistente | Il server espone piani e job, chat, revisioni e console delegata. | I test del ciclo precedente coprono avvio di un container temporaneo, diagnosi, mancata prova HTTP e revoca. Le simulazioni locali non equivalgono a verifiche su infrastruttura esterna. |

Dopo la sincronizzazione dei due provider di lab e la correzione Docker, il controllo di navigazione non ha rilevato risposte HTTP di errore, eccezioni JavaScript, finestre native o pagine con scorrimento orizzontale. Restano da verificare i flussi distruttivi su risorse dedicate, i certificati pubblici, le destinazioni reali di notifica e le varianti di dispositivo. Il piano operativo comprendeva B15 senza una sezione di consuntivo dedicata.
