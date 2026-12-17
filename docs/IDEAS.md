# AvelStudio · Idee per Pilot

## P2 — Log e aggiornamenti Docker

- [x] **Log centralizzati** — Consultare in tempo reale journal, container e servizi Compose, con ricerca e filtri. Il filtro include i servizi Pilot collegati a Docker.
- [x] **Aggiornamenti Docker** — Riunire gli aggiornamenti Docker in una vista unica, confrontare le versioni installate con quelle disponibili e scegliere quali container aggiornare.

## P3 — GitOps, Secrets e reti avanzate

Pilot gestisce una sola infrastruttura con più host, reti, interfacce e provider.

Nella demo locale, **Deployment** contiene **Progetti** e **Secrets**. Le reti condivise si trovano in **Rete**. Le regole avanzate e gli stream si trovano in **Risorse → Proxy e stream**. Le caselle indicano il completamento operativo, inclusa l’integrazione con il backend. Gli eventi Gitea, i manifest e i deploy sono simulati e i controlli di rete usano l’inventario di esempio. L’archivio cifrato locale serve solo per valori di prova.

- [ ] **Progetti (GitOps)** — Collegare le build di Gitea Actions ai manifest in `.pilot/` e ai digest delle immagini. Verificare autorizzazioni, secret e dipendenze di rete prima del deploy, registrare gli esiti e ripristinare l’ultima release sana quando consentito.
- [ ] **Secrets** — Cifrare i segreti, associarli a stack e servizi tramite riferimenti e consentirne la rotazione senza esporre i valori in Git, anteprime, log o cronologia.
- [ ] **Reti condivise** — Mostrare in Docker e Rete i container che condividono la rete di Gluetun, le porte pubblicate e le applicazioni che le utilizzano. Evidenziare le dipendenze prima di aggiornamenti o ricreazioni.
- [x] **Proxy e stream** (laboratorio, regole esistenti) — Gestire più regole per servizio, instradamento per percorso, redirect e stream TCP/UDP. Selezionare l’indirizzo di ascolto e verificare i conflitti con le porte dell’host prima di applicare modifiche.

Vedi i [casi di verifica per Gluetun, Studio e Gitea](./ARCHITECTURE.md#reti-condivise-proxy-e-stream).

## Assistente AI

- [x] Chat accessibile da tutte le pagine della demo, con domande sullo stato della rete e proposte di modifica da rivedere nell’editor.
- [x] Risposte guidate con i dati locali e collegamento opzionale a Ollama per lo sviluppo.
- [ ] Integrare l’assistente con il server Pilot, limitare le letture ai dati autorizzati e registrare le approvazioni delle modifiche.

## Idee senza priorità assegnata

- [ ] **Backup** — Pianificare i backup, scegliere le destinazioni, definire i tempi di conservazione, consultare lo storico e ripristinare i dati.
- [ ] **Automazioni** — Creare flussi di lavoro con un editor visuale per eventi di avvio, condizioni e azioni.
- [ ] **Storage** — Gestire volumi Docker e bind mount, controllare lo spazio occupato e individuare i volumi inutilizzati.
- [ ] **Eventi** — Consultare in un’unica cronologia le operazioni eseguite sull’infrastruttura.
- [ ] **Provider** — Configurare più account Cloudflare, istanze di Nginx Proxy Manager e ambienti Docker.
- [ ] **Agent** — Registrare gli agent, verificarne stato e versione e gestirne la configurazione.
- [ ] **Impostazioni** — Gestire la configurazione generale di Pilot, le credenziali e i canali di notifica.
- [ ] Creare un catalogo di applicazioni self-hosted.
- [ ] Introdurre l’accesso multiutente con ruoli e permessi.
- [ ] Automatizzare gli aggiornamenti con rollback in caso di errore.

## Idee future

Proposte da rivalutare in futuro, senza priorità o scadenze assegnate.

- [ ] **Analisi dell’impatto** — Mostrare prima di una modifica o di un riavvio quali container, reti e servizi dipendono dalla risorsa interessata, ad esempio da Gluetun.
- [ ] **Diagnostica end-to-end** — Verificare da host diversi ogni passaggio della richiesta, dal DNS e dal TLS al reverse proxy, al servizio a monte e allo stato del container.
- [ ] **Gestione IP e porte** — Tenere un inventario degli indirizzi assegnati, riservati e liberi per interfaccia e segnalare conflitti sulle porte TCP e UDP.
- [ ] **Ricerca globale e comandi rapidi** — Aprire con `Ctrl + K` una ricerca per trovare risorse e avviare azioni contestuali.
- [ ] **Importazione dell’infrastruttura esistente** — Rilevare in sola lettura le risorse Docker, Compose, Cloudflare e Nginx Proxy Manager e i certificati. Proporre i collegamenti da confermare manualmente.
- [ ] **Versionamento delle configurazioni** — Confrontare le revisioni di una singola risorsa e ripristinare manualmente una versione precedente.
- [ ] **Consumi e capacità** — Confrontare i consumi prima e dopo un deploy, valutare la distribuzione dei carichi e stimare quando le risorse potrebbero saturarsi.
- [ ] **DNS interno ed esterno (split DNS)** — Gestire risposte diverse per lo stesso dominio a seconda della rete di origine, con possibili integrazioni per Pi-hole, AdGuard Home o Technitium.
- [ ] **Documentazione automatica** — Esportare mappe, inventario, dipendenze e procedure in Markdown o PDF escludendo i valori dei secret.
- [ ] **Pagina di stato** — Mostrare disponibilità, latenze e manutenzioni programmate dei soli servizi selezionati, con pubblicazione facoltativa.
