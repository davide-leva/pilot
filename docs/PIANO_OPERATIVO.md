# Pilot v2 · Piano operativo

Proposta di sviluppo per una singola infrastruttura con più host. Le sigle identificano blocchi di lavoro e le dipendenze indicano cosa serve per collaudarli. I blocchi attraversano server, agent e AvelStudio. Ogni blocco si può consegnare e verificare separatamente.

## Stato attuale

B01–B16 coprono inventario, operazioni, provider, monitoraggio, progetti, deploy, assistente e ripristino automatico circoscritto. La [verifica della demo](AUDIT_DEMO.md) e il [collaudo della build standard](PRODUCTION.md#punto-di-partenza) descrivono le prove già eseguite e i limiti riscontrati. B17 è la prossima fase pianificata.

**Primo traguardo** — Installare Pilot, accedere da AvelStudio e vedere un host reale con le sue interfacce e i container. Scollegare l’agent, osservare il passaggio a offline e ricollegarlo senza duplicare l’host. Questo prova il percorso completo senza concedere ancora comandi Docker.

## Blocchi operativi

### 1. Dal primo accesso all’inventario reale

| ID | Lavoro da consegnare | Dipende da | Prova di accettazione |
| --- | --- | --- | --- |
| B01 | Server Go, PostgreSQL, migrazioni, Compose, build web incorporata, primo amministratore, sessioni e contratto OpenAPI | — | Installazione da zero, login, rifiuto di una sessione scaduta e riavvio senza perdere dati. |
| B02 | Identità di host, agent, interfacce e ambienti Docker. Registrazione monouso, certificato individuale, stream gRPC uscente, versione, capacità e heartbeat | B01 | Un token riutilizzato viene rifiutato. Dopo una disconnessione l’agent riprende la propria identità. |
| B03 | Snapshot datati di rete e Docker, metriche essenziali, inventario container, ispezione filtrata, stack Compose, viste Rete, Host e Docker | B02 | Un host con due interfacce compare una sola volta. Un errore Docker lascia visibili rete e ultimo inventario con data e stato di validità. |

### 2. Operare e osservare

| ID | Lavoro da consegnare | Dipende da | Prova di accettazione |
| --- | --- | --- | --- |
| B04 | Motore operativo comune. Permessi, piano versionato, conferma, job River, eventi, audit, avanzamento, timeout, annullamento e ripresa | B01 | Con un esecutore di prova, due conferme producono un solo job. Un piano obsoleto viene rifiutato. Dopo un’interruzione si verifica l’esito prima di riprovare. |
| B05 | Secrets lato server, cifratura con chiave separata dal database, riferimenti, associazioni, accessi e rotazione. Collegare Deployment → Secrets | B04 | Ruotare un valore di prova, verificare quali servizi lo usano e controllare che il valore sia assente da risposte di lettura, log, piani e audit. |
| B06 | Reti condivise, namespace, dipendenze tra stack, socket e pubblicazioni. Avvio, arresto e riavvio di container e stack con esiti per elemento | B03, B04 | Riavviare un container isolato. Con Gluetun e due applicazioni, distinguere proprietario e utilizzatori e bloccare operazioni se le dipendenze sono incerte. |
| B07 | Log P2 di host, container e servizi via SSE, filtri, pausa e riconnessione. Storico esteso opzionale con VictoriaLogs | B03 | Ricevere gli ultimi 100 messaggi e poi quelli nuovi. Verificare filtro per container, sessione scaduta e interruzione del flusso. Il filtro per servizio si completa con B09. |
| B08 | Aggiornamenti P2, verifica immagini e freschezza dei dati, selezione, esecuzione sequenziale e nuova ispezione | B05, B06 | Distinguere presa in carico ed esito per container. Dopo la ricreazione di Gluetun verificare VPN e nuovo namespace prima di riattivare i dipendenti. Nessun ripiego sulla rete host. |

### 3. Dal servizio al dominio

| ID | Lavoro da consegnare | Dipende da | Prova di accettazione |
| --- | --- | --- | --- |
| B09 | Servizi, upstream Docker o esterni, inventario Cloudflare e Nginx Proxy Manager, record DNS, certificati e proxy. Dashboard con attività e stato parziale | B03, B05 | Collegare un servizio a un container e distinguere risorse gestite, statiche ed esterne. Un provider in errore restituisce stato sconosciuto. |
| B10 | Riconciliazione, differenze, conflitti, modifica delle risorse statiche, esposizione dei servizi, TLS, percorsi, redirect e stream TCP/UDP | B06, B09 | Superare i [casi Studio e Gitea](./ARCHITECTURE.md#reti-condivise-proxy-e-stream). Ripetere il piano a stato convergente produce zero scritture. |
| B11 | Monitoraggio, manutenzione, storico, traffico per interfaccia, regole persistenti e notifiche. VictoriaMetrics opzionale | B03, B04, B05, B09 | Con browser chiuso una soglia persistente genera una sola notifica. Campioni mancanti interrompono la continuità. Verificare manutenzione e rientro. |

Per B10 provare prima una singola regola HTTPS. Poi modificare un percorso di Studio preservando gli altri e verificare il redirect con query. Per Gitea verificare separatamente HTTPS e Git via SSH. Un ascolto generico incompatibile sulla porta 22, dati incompleti o un provider incapace di vincolare l’IP bloccano la modifica. Verificare di nuovo al momento dell’applicazione e preservare l’accesso amministrativo.

### 4. Deployment, AI e MCP

| ID | Lavoro da consegnare | Dipende da | Prova di accettazione |
| --- | --- | --- | --- |
| B12 | Deployment → Progetti. Repository e permessi, webhook Gitea firmati, esito workflow, manifest e Compose allo SHA verificato, digest, riferimenti ai secret e anteprima | B05, B09 | Un evento duplicato identifica una sola release. Una build fallita, un digest non verificabile o un mount non autorizzato impediscono il deploy. |
| B13 | Deploy manuale e da build autorizzata, serializzazione per host e stack, riconciliazione, verifiche, storico e ripristino della release sana se consentito | B08, B10, B11, B12 | Un nuovo commit sul ramo lascia invariata la release selezionata. Simulare un controllo fallito e verificare sia il recupero sia il caso di migrazione irreversibile con intervento manuale. |
| B14 | Catalogo comune di strumenti di lettura, chat lato server, conversazioni, OpenAI/Ollama, MCP Observer con accesso delegato e contesto filtrato | B03, B05 | Chat e client MCP restituiscono lo stesso stato dell’host a parità di permessi. Negare accessi fuori ambito e indicare quando i dati sono vecchi. Aggiungere strumenti man mano che i moduli sono pronti. |
| B15 | Copilot per chat e MCP. Risoluzione tramite Operations B04, conferma in AvelStudio, esecuzione e verifica del servizio. Console interattiva con delega speciale | B06, B14 | Proporre un riavvio, rifiutarlo e verificare zero effetti. Provare scadenza, revoca e doppia conferma. Abilitare proposte su proxy e deploy solo con B10 e B13 rispettivamente. |

### 5. Ripristino e prima installazione in produzione

| ID | Lavoro da consegnare | Dipende da | Prova di accettazione |
| --- | --- | --- | --- |
| B16 | Ripristino automatico preautorizzato di un servizio con verifica Docker e HTTP | B04, B06, B11 | Una sola azione per incidente, sospensione efficace e verifica dell’esito. |
| B17 | Bootstrap guidato, impostazioni a runtime, installazione e gestione sicura di Pilot | B01–B16 | Installare da zero senza compilare il `.env` standard, collegare due agent e ripristinare l’istanza in isolamento. |

### Criteri di accettazione per gli interventi dell’assistente

- **B14** La diagnosi identifica il problema, le azioni disponibili e i permessi mancanti. Observer non può eseguire operazioni o aprire una console.
- **B15 · Operations** Con un servizio fermo, far preparare e seguire all’assistente un intervento autorizzato. Verificare che distingua un job riuscito da un servizio ancora irraggiungibile.
- **B15 · Console host** Verificare che Lettura e Operazioni escludano la shell. Una singola conferma Full Access vale per tutti gli host abilitati nella chat corrente. Provare isolamento dalle altre sessioni, revoca e scadenza.

## Sequenza di consegna proposta

1. **Vedere un host reale** con B01–B03. B04 può procedere in parallelo dopo B01.
2. **Eseguire e verificare un riavvio** con B04 e B06, osservandolo dai log di B07. B05 sblocca le integrazioni con credenziali.
3. **Aggiornare un container ed esporre un servizio**. B08 e B09 possono procedere separatamente. Dopo B09 si possono dividere riconciliazione, monitoraggio e acquisizione delle release tra B10, B11 e B12.
4. **Distribuire da Gitea** con B13. La prima dimostrazione parte da una build riuscita e termina con un servizio raggiungibile e una release identificabile.
5. **Delegare all’assistente** con B14 e B15. La lettura dello stato di un host può essere anticipata appena disponibili B03 e B05.
6. **Verificare il ripristino** con le regole circoscritte di B16.
7. **Preparare la beta controllata** con B17, partendo dal bootstrap guidato e concludendo con una prova su infrastruttura reale.

## Primo ciclo di lavoro

- [x] **B01.1** Creare server, migrazioni, configurazione Compose e controlli di disponibilità. Provare un avvio pulito e un secondo avvio sullo stesso volume.
- [x] **B01.2** Descrivere in OpenAPI login, sessione, errori e letture del primo inventario. Confrontare le risposte con i formati attesi da `frontend/src/api.js`, inclusa l’ispezione Docker.
- [x] **B01.3** Servire la build reale e collegare il login. Rendere esplicite le funzionalità ancora indisponibili. La dashboard integra i dati di provider e servizi da B09.
- [x] **B02.1** Definire in Protobuf registrazione, identità, capacità, heartbeat e snapshot. Provare due agent con nomi host uguali e certificati distinti.
- [x] **B02.2** Collegare un agent di prova, interrompere lo stream e verificare riconnessione e scadenza dello stato online.
- [x] **B03.1** Collegare le letture di `/api/network/nodes`, `/api/agents/metrics`, `/api/docker-envs` e dei relativi container. Confrontare il risultato con l’host di prova.
- [x] **B03.2** Eseguire il percorso da browser con demo disabilitata. Provare anche inventario vuoto, Docker indisponibile e host disconnesso.

## Criterio di completamento comune

Per ogni blocco aggiornare i contratti interessati, verificare permessi e gestione degli errori, eseguire test di integrazione e provare il flusso in AvelStudio senza dati simulati. Per le scritture controllare anche lo stato effettivo dopo l’operazione e correlarlo a richiesta, autore e job. Conservare la demo separata. Aggiornare le caselle della [roadmap](./IDEAS.md) solo dopo queste verifiche.

## Perimetro rinviato

B17 include il backup di Pilot, le impostazioni, la gestione degli accessi e il ciclo di vita degli agent. Restano nel [backlog](IDEAS.md#idee-senza-priorità-assegnata) i backup generalizzati dei carichi applicativi, le automazioni visuali, lo storage, la cronologia unificata, il catalogo e la gestione avanzata di più provider. Il rollback di una release applicativa B13 e il ripristino di Pilot B17 sono procedure distinte.

## Verifica del primo ciclo

B01–B03 sono stati provati su un host Linux con più interfacce e uno stack Compose. L’identità dell’host rimane unica e gli ID dei container corrispondono all’elenco Docker. La suite di integrazione usa PostgreSQL temporaneo per verificare inventario vuoto, conservazione dell’ultima lettura, perdita di contatto e filtri dell’ispezione. Le prove nel browser usano il server reale per l’inventario e risposte simulate per gli stati di errore. Vedi le [istruzioni di avvio e i limiti](../README.md#inventario).

## B03.1 · Rilevamento automatico delle reti

- [x] Classificare le interfacce Linux e separare indirizzi locali e rotte dei tunnel.
- [x] Mostrare automaticamente le reti fisiche e VPN IPv4 con VLAN e bond attivi. Rendere selezionabili IPv6 e adattatori virtuali.
- [x] Conservare le preferenze nel browser e separare reti con prefissi uguali su host o interfacce differenti.

## B04 · Motore operativo

- [x] Conferme concorrenti della stessa versione producono un solo job River. La transazione include conferma, evento e accodamento.
- [x] Un secondo piano sullo stesso host rimane in attesa di conferma durante la verifica. Una versione errata, un piano scaduto o una variazione dell’inventario bloccano l’esecuzione.
- [x] L’esecutore di prova verifica il campione successivo. Il test di ripresa interrompe il flusso tra verifica e completamento e simula una nuova consegna dello stesso job.
- [x] AvelStudio mostra piano, annullamento, avanzamento ed eventi in **Operazioni → Piani e job**.

Per ogni blocco successivo, eseguire le prove di accettazione, la suite di test e i controlli del diff prima di creare il relativo commit semantico.

## B05 · Secrets

- [x] Cifrare i valori con una chiave separata dal database e verificare la riapertura con la chiave originale.
- [x] Associare riferimenti a stack e servizi Compose dell’inventario. Richiedere la destinazione autorizzata e la versione esatta per la risoluzione interna.
- [x] Verificare che la rotazione mantenga le associazioni e invalidi la versione precedente. Rifiutare modifiche concorrenti ed eliminazione di secret ancora associati.
- [x] Collaudare dal browser creazione, associazione, rotazione, scollegamento ed eliminazione. Controllare risposte, audit, log e piani con valori di prova.

Il deploy risolve i riferimenti approvati solo durante l’esecuzione, nel rispetto delle autorizzazioni del progetto B12 e del piano B13.

## B06 · Docker e reti condivise

- [x] Risolvere i riferimenti per servizio Compose, nome e ID. Distinguere le reti bridge dai namespace condivisi e mostrare le dipendenze tra stack.
- [x] Separare i socket TCP/UDP dell’host dalle porte pubblicate dal proprietario. L’applicazione che risponde rimane da verificare.
- [x] Preparare e confermare avvio, arresto e riavvio di container e stack. Controllare identità, stato e dipendenze prima dell’invio e verificare ogni esito con un nuovo inventario.
- [x] Provare il riavvio isolato e l’arresto e avvio di due utilizzatori reali con namespace condiviso. Bloccare il riavvio del proprietario con utilizzatori attivi. Il test usa un proprietario di prova con healthcheck, senza tunnel VPN.

La ricreazione coordinata del proprietario e la verifica specifica del tunnel VPN rientrano in B08.

## B07 · Log in diretta

- [x] Leggere dal journal Linux e dalle sorgenti stdout e stderr di Docker tramite l’agent. Separare il canale mTLS dei log dagli heartbeat e dai comandi.
- [x] Unire le ultime 100 righe delle sorgenti selezionate e continuare con gli eventi SSE. Chiudere il flusso alla revoca della sessione o alla disconnessione dell’agent.
- [x] Verificare nel browser ricerca, filtri per host, servizio Compose, container e livello, pausa, ripresa e riconnessione dopo il riavvio dell’agent.
- [x] Verificare l’archiviazione opzionale con dati sintetici su VictoriaLogs e la lettura delle ultime 24 ore.

Da B09 i filtri includono i servizi Pilot collegati a un container. I servizi Compose sono già identificati dalle etichette Docker.

## Estensione di B07 · Console host

- [x] Integrare l’accesso dal dettaglio host in Rete e Docker mantenendo intestazione e due indicatori compatti a 15 minuti.
- [x] Abilitare la console per host con `--console` e riutilizzare il canale mTLS dell’agent. Riservare il terminale all’amministratore e delegare l’accesso al sistema operativo.
- [x] Verificare la modalità disabilitata, l’accesso interattivo su Linux isolato, il ridimensionamento del PTY, l’esclusività per host e la revoca della sessione. Mantenere la demo simulata.

La console è un’estensione fuori dalla numerazione iniziale.

## B08 · Aggiornamenti Docker

- [x] Confrontare i digest sul tag in uso e distinguere dati scaduti, registro non verificabile e agent senza supporto.
- [x] Preparare i piani dalla vista Aggiornamenti, mostrare i dipendenti e attendere la verifica di ogni job prima della conferma successiva.
- [x] Verificare immagine e configurazione prima della sostituzione, coordinare i consumatori del namespace e bloccare il riavvio se rete o VPN non sono verificabili.
- [x] Verificare il nuovo inventario e mantenere lo storico in Piani e job.

## B09 · Servizi e provider

- [x] Registrare, modificare e rimuovere un servizio con upstream Docker o esterno. Mostrare le associazioni in Docker, Rete e Log.
- [x] Collegare i secret del vault ai provider. Leggere i record della zona Cloudflare e gli host proxy e certificati di Nginx Proxy Manager.
- [x] Distinguere le risorse esterne, statiche e gestite con associazioni locali esplicite. Un errore di lettura o la scadenza dello snapshot produce stato sconosciuto.
- [x] Integrare nella panoramica lo stato parziale delle fonti, l’attività recente e la gestione degli agent.

Il collaudo usa PostgreSQL e risposte simulate dei provider, senza credenziali di produzione. La scrittura sui provider è prevista in B10.

## B10 · Riconciliazione ed esposizione

- [x] **B10.1** Confrontare gli inventari con le associazioni locali. Mostrare differenze, conflitti, oggetti mancanti e dati sconosciuti. Modificare localmente i valori statici A, AAAA, CNAME e le destinazioni proxy.
- [x] **B10.2** Nel laboratorio, pianificare e confermare la prima regola HTTPS con TLS, verificare nuovamente lo stato prima della scrittura e collaudare la convergenza senza scritture ripetute. Integrare le modifiche DNS e le verifiche di esito.
- [x] **B10.3** Gestire percorsi e redirect di Studio preservando le altre regole, le direttive personalizzate e la query.
- [x] **B10.4** Verificare le capacità di binding, gli ascolti effettivi e le pubblicazioni Docker. Gestire stream TCP/UDP e collaudare Gitea senza alterare SSH amministrativo.

## B11 · Monitoraggio e notifiche

- [x] Campionare lato server e mostrare disponibilità, manutenzione e storico dei servizi.
- [x] Selezionare l’interfaccia nel grafico di traffico e gestire reset dei contatori e cambi di agent.
- [x] Salvare regole e stato per risorsa, interrompere la continuità su dati mancanti e registrare allarme e rientro.
- [x] Verificare un unico avviso sul pannello a browser chiuso. Collaudare Telegram e l’esportazione VictoriaMetrics con destinatari di test locali.

## B12 · Progetti e release

- [x] **B12.1** Nel lab mostrare Studio in Deployment → Progetti. Verificare identità, firma, deduplica e lettura dei due file allo SHA ricevuto. Confrontare le dichiarazioni con i permessi di Pilot e segnalare i riferimenti mancanti.
- [x] **B12.2** Verificare la disponibilità di `workflow_run` completo sul connettore, gestire successo e fallimento e verificare la provenienza del digest per il commit. Deduplicare le release e collaudare un avanzamento di ramo durante la build.
- [x] **B12.3** Estendere la configurazione dei repository e dei permessi fuori dal lab, validare le risorse e il Compose risolto e presentare l’anteprima della release verificata.


## B13 · Deploy

- [x] **B13.1** Piano con conferma a scadenza, controllo delle dipendenze e rilascio vincolato a SHA e digest.
- [x] **B13.2** Compose eseguito dall’agent su Docker dedicato, con secret verificati e consegnati tramite mTLS.
- [x] **B13.3** Verifica delle risorse gestite nel lab, controllo HTTPS e monitoraggio periodico.
- [x] **B13.4** Storico, notifica sul pannello e ripristino verificato. Collaudati HTTP 503 e blocco per migrazione irreversibile.
- [x] **B13.5** Avvio da workflow verificato, esclusione delle operazioni concorrenti sul nodo e scarto delle build automatiche superate.

## B14 · Assistente e MCP Observer

- [x] **B14.1** Catalogo comune con permessi per ambito e risorsa, origine, data del campione, indicazione di dati obsoleti e audit.
- [x] **B14.2** Conversazioni persistenti per proprietario, contesto ricostruito dal server, scadenza e protezione degli invii concorrenti.
- [x] **B14.3** OpenAI Responses e Ollama con strumenti, limiti di consumo e verifica delle capacità. Adattatori collaudati con server di prova.
- [x] **B14.4** Pannello di AvelStudio, fonti, ripresa delle conversazioni e risposte guidate nel lab.
- [x] **B14.5** MCP Observer su Streamable HTTP con token OAuth delegati. Verificate parità delle letture con la chat, scadenza, firma, audience, identità del client e isolamento tra risorse.

## B15 · Copilot

- [x] Proposte per Operations, DNS, proxy e deploy con conferma amministrativa e controlli di validità.
- [x] Console delegata con privilegi distinti, revoca, esecuzione controllata e rilettura dell’esito.
- [x] Diagnosi per servizio, ripristino mirato del container fermo e resoconto persistente.

Il [confronto con la demo](AUDIT_DEMO.md) distingue le verifiche di navigazione dalle prove operative e dalle validazioni ancora necessarie fuori dal lab.

## B16 · Ripristino automatico circoscritto

- [x] **B16.1** Rilevamento dei guasti HTTP, vincolo a host e container, soglie, manutenzione, autorizzazione revocabile, esecuzione tramite River e agent, verifica Docker e HTTP. Resoconto con metriche, categorie dei log host e modifiche recenti. Notifica nel pannello e canale opzionale.
- [x] **B16.2** Configurazione in Operations, sospensione e ultimi 20 resoconti. [Guida operativa](../README.md#ripristino-automatico-di-un-servizio).

Il riavvio non cambia la versione distribuita e non ha un’operazione inversa. Il rollback di un deploy fallito segue B13. La sostituzione autonoma di una release già accettata resta fuori dal perimetro di questa regola.

## B17 · Preparazione alla produzione

**Stato pianificato.** Il [percorso di prima installazione](PRODUCTION.md) definisce l’esperienza in AvelStudio, i requisiti e le prove di accettazione. La configurazione standard deve richiedere **zero modifiche manuali al file `.env`**.

- [ ] **B17.1 · Bootstrap guidato.** Creare il primo amministratore, collegare i provider e aggiungere uno o più agent con indicatore di connessione per host. Proseguire con monitoraggio, integrazioni facoltative e riepilogo. Verificare codice monouso, ripresa dopo interruzione e primo heartbeat reale.
- [ ] **B17.2 · Impostazioni a runtime.** Riutilizzare i moduli del bootstrap, migrare i valori esistenti, proteggere le credenziali nel vault e registrare le modifiche. Verificare applicazione immediata e persistenza al riavvio.
- [ ] **B17.3 · Installazione e accessi.** Predisporre profilo di produzione, HTTPS, rete privata, ruoli, MFA e recupero amministrativo. Verificare gli accessi consentiti e negati anche tramite API.
- [ ] **B17.4 · Distribuzione agent.** Installazione systemd, riavvio automatico, aggiornamento, rinnovo e revoca dei certificati. Verificare riconnessione senza perdere l’identità e rifiuto del certificato revocato.
- [ ] **B17.5 · Backup di Pilot.** Pianificare copie cifrate fuori host di PostgreSQL, stato e configurazione necessaria al recupero. Definire conservazione e avvisi. Ripristinare su una macchina pulita e verificare login, risoluzione di un secret di prova e riconnessione degli agent.
- [ ] **B17.6 · Aggiornamento e rollback di Pilot.** Versionare gli artefatti, controllare migrazioni e compatibilità degli agent, provare un aggiornamento fallito e il ritorno alla versione precedente con dati coerenti.
- [ ] **B17.7 · Salute e beta controllata.** Monitorare dall’esterno la disponibilità di Pilot e verificare code, errori, spazio, certificati e backup. Eseguire la [prova graduale](PRODUCTION.md#primo-giro-in-produzione) su uno o due host, registrare gli esiti e decidere se estendere l’installazione.
