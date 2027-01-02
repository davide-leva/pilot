# Guida a Pilot
[English](USER_GUIDE.md) · [Installazione](../README.md#quick-start) · [Ultima versione stabile](https://github.com/davide-leva/pilot/releases/latest) · [Riferimento tecnico in inglese](REFERENCE.md)

Inizia con un solo host Linux. Quando compare in **Panoramica**, puoi esplorare la rete, controllare i container e scegliere quali servizi monitorare. Le schermate mostrano dati di esempio nella versione di sviluppo. I comandi disponibili dipendono dalla versione, dai permessi e dagli agent collegati.

![Panoramica con un host Docker raggiungibile e due servizi](assets/guide/dashboard-it.png)

| Cosa vuoi fare? | Vai a |
| --- | --- |
| Configurare Pilot | [Primo accesso](#primo-accesso) · [Collegare un agent](#agent) · [Panoramica](#panoramica) |
| Esplorare l’infrastruttura | [Host e file](#host) · [Rete](#rete) · [Proxmox VE](#proxmox-ve) · [Docker](#docker) |
| Rendere disponibile un servizio | [Pubblicazione](#pubblicazione) · [DNS, proxy e certificati](#risorse) |
| Capire cosa non funziona | [Dipendenze](#dipendenze) · [Monitoraggio](#monitoraggio) · [Attività e log](#attività) |
| Rilasciare una versione | [Secret](#secret) · [Git e deployment](#progetti) |
| Amministrare Pilot | [Assistente e MCP](#assistente-e-mcp) · [Backup e ripristino](#backup) |

## Primo accesso

1. Dopo aver [installato il server](../README.md#quick-start), apri [Pilot](http://127.0.0.1:8090) sul server. Inserisci il codice entro dieci minuti e scegli la password di `admin`. Se il codice scade, esegui `docker exec pilot /pilot-server setup-code` sull’host Docker. Il nuovo codice sostituisce il precedente.
2. Per proteggere l’account, lascia attiva la verifica in due passaggi. Scansiona il QR con un’app di autenticazione e conserva separatamente gli otto codici di recupero monouso. Puoi cambiare questa impostazione in **Impostazioni → Amministratore**.
3. Collega i provider che ti servono o rimanda la scelta. Aggiungi un agent, verifica URL e fuso orario e scegli i canali di notifica. Premi **Invia prova** per verificare la consegna.
4. Configura l’assistente facoltativo o salta il passaggio. Controlla il riepilogo e apri la dashboard. Dopo aver creato l’amministratore puoi uscire e riprendere la configurazione in seguito.

**Vedi già la schermata di accesso?** Usa le credenziali dell’amministratore esistente. Se hai attivato la verifica in due passaggi, inserisci le sei cifre dell’app o un codice di recupero. Quando hai finito, esci dalla barra in alto.

**Passi da Pilot Old?** Nelle versioni 0.1.x che supportano la migrazione, carica `config.yml` durante la configurazione dei provider. Verifica le destinazioni prima di collegarle. Poi importa `services.yml` da **Impostazioni → Monitoraggio → Servizi** e controlla i collegamenti ai container. Pilot aggiunge i servizi al catalogo, salta i domini esistenti e lascia invariati DNS e proxy. [Limiti della migrazione](REFERENCE.md#migrating-from-pilot-old-01x-only)

## Agent

L’agent è il programma che invia a Pilot le misure di un host. [Installa il pacchetto](../README.md#2-connect-an-agent) su ogni macchina da controllare, anche sul server di Pilot se vuoi monitorarlo.

![Configurazione dell’agent con indirizzo del server, opzioni di avvio e cartella di deploy](assets/guide/agent-registration-it.png)

1. Apri **Impostazioni → Agent** o usa la procedura iniziale. Inserisci l’indirizzo del server Pilot raggiungibile dall’host. La porta predefinita è `8091`. Per una macchina remota, imposta `PILOT_AGENT_BIND_IP` nel file `.env` del server con il suo IP privato e riesegui `docker compose up -d --wait`. Mantieni la porta sulla rete privata.
2. Lascia attivo **Avvio automatico (systemd)** per avviare l’agent a ogni riavvio. Il comando usa sudo e il servizio gira come root. Abilita la console Linux o AI solo se ti serve. La cartella di deploy predefinita è `/docker`.
3. Premi **Genera comando** ed eseguilo in Bash sull’host. L’invito vale una sola volta per dieci minuti. Proteggi sia il comando sia la cronologia della shell.
4. Attendi **Connesso**. **Registrato** indica che il server ha rilasciato l’identità e attende il primo aggiornamento.

In **Impostazioni → Agent**, **Aggiorna tutti** mostra gli host online e compatibili che non hanno aggiornamenti in corso o in coda. Controlla gli host e il repository, poi conferma. Pilot mostra quante richieste ha accodato e segnala gli errori per host. Verifica la versione installata nelle singole righe.

**Mancano IP e versione?** Esegui `systemctl status pilot-agent` e `sudo journalctl -u pilot-agent -n 30` sull’host. Controlla l’indirizzo del server prima di ripetere la registrazione. [Diagnostica](REFERENCE.md#registered-agent-with-no-ip-or-version)

**Vuoi dismettere un host?** Controlla l’ID prima di rimuovere l’agent. Pilot revoca l’accesso e conserva lo storico. Ferma anche il servizio locale con `sudo systemctl disable --now pilot-agent`. Una nuova registrazione crea una nuova identità.

## Panoramica

- **Trova una risorsa.** Premi **Ctrl+K** o **⌘K**, digita il nome di un host, dominio, container o pagina e scegli il risultato con le frecce e Invio.
- **Scegli cosa vedere.** Premi **Personalizza**, aggiungi indicatori o pannelli, trascinali e ridimensionali dai bordi. Usa l’ingranaggio di ogni pannello per filtrare i dati. Prova un grafico della CPU di un solo host nell’ultima ora. **Salva** conserva la disposizione su tutti i dispositivi. Esc annulla le modifiche.
- **Leggi le novità.** La campanella mostra gli ultimi 100 eventi di monitoraggio. Puoi filtrare allarmi e ripristini. Usa la luna o il sole per il tema e le impostazioni per lingua e integrazioni.

## Host

Scegli un host in **Infrastruttura → Rete** o **Docker**. Controlla l’ora dell’ultimo aggiornamento, poi confronta CPU, memoria, disco, traffico e servizi collegati. Se Docker non risponde, l’agent può continuare a inviare le metriche Linux. Verifica la data dell’elenco dei container prima di usarlo.

### Console Linux

Abilita **Console Linux** sull’agent, apri **Console** nell’host e accedi con le credenziali Linux. I comandi vengono eseguiti su quella macchina. È disponibile una sola sessione per host. Digita `exit` per terminare. [Requisiti della console](REFERENCE.md#linux-host-console)

### File

![Esplora risorse a sinistra e area di lavoro a destra](assets/guide/files-it.png)

1. Come amministratore, apri **Files**, seleziona i singoli file e premi **Aggiungi all’area di lavoro**. La selezione rimane disponibile quando cambi host.
2. Scegli l’host e la cartella di destinazione. Se serve, crea una cartella. Usa **Copia qui** per conservare gli originali o **Sposta qui** per rimuoverli dopo la verifica.
3. Per una copia sul tuo computer, seleziona i file nell’area di lavoro e premi **Scarica ZIP**. Svuotare l’area di lavoro lascia intatti i file sul disco.

Entrambi gli agent devono supportare il trasferimento. L’amministratore può limitare la cartella visibile con `PILOT_FILES_ROOT`. Pilot protegge i file esistenti dalla sovrascrittura. [Limiti dei trasferimenti](REFERENCE.md#files-and-workspace)

## Rete

Apri **Infrastruttura → Rete**. Scegli una rete rilevata o usa i filtri per limitare la mappa a una sottorete. **Interfacce** mostra gli indirizzi. **Traffico** permette di confrontare i dati inviati e ricevuti.

![Topologia con un router e un host Linux ancora da collegare sulla mappa](assets/guide/topology-it.png)

- **Topologia** mostra gli host rilevati e le macchine Proxmox. Con **Modifica topologia** puoi aggiungere uno switch, trascinare i dispositivi, cambiare il tipo di host e collegare i nodi. Salva la disposizione. I collegamenti manuali documentano il cablaggio senza modificare i dispositivi.
- **Reti condivise** aiuta a trovare gli host nella stessa sottorete. Controlla interfaccia e prefisso quando due reti usano indirizzi simili.
- **Porte** mostra quali programmi sono in ascolto. Scegli host e protocollo TCP o UDP, poi cerca un numero o un container. Prima di assegnare una porta libera controlla l’ora del rilevamento.

![Porte occupate e intervalli liberi su un host](assets/guide/ports-it.png)

### Router

Collega un router alla volta in **Impostazioni → Provider → Router** usando il suo IPv4 privato. Per FRITZ!Box abilita TR-064 e usa un account locale con accesso alle impostazioni. Per TP-Link Archer NX200 usa la password del pannello locale. Verifica e importa i dati, poi apri **Rete → Router**.

Consulta i dispositivi connessi, gli indirizzi assegnati e gli inoltri delle porte. Aggiorna i dati se l’ultima lettura è vecchia. Sui firmware NX200 compatibili puoi prenotare un IP o modificare una regola NAT esistente. La prenotazione si applica al rinnovo DHCP. Controlla a parte la destinazione degli inoltri. FRITZ!Box può limitare le modifiche all’indirizzo LAN della macchina su cui gira Pilot.

## Proxmox VE

1. In **Impostazioni → Provider → Proxmox VE**, assegna un nome all’origine e inserisci l’indirizzo HTTPS di un nodo, ad esempio `https://pve.example.org:8006`.
2. Inserisci ID e valore del token API. Se usi un’autorità di certificazione interna, aggiungi il suo certificato pubblico in formato PEM. Premi **Verifica e salva**.
3. Apri **Infrastruttura → Proxmox VE**. Filtra per tipo di risorsa o cerca per nome o ID della macchina. Se vedi solo i nodi, controlla i permessi sia dell’utente sia del token.

![Inventario Proxmox per origine con filtri per nodi, VM, LXC e storage](assets/guide/pve-it.png)

**Controlla la capacità.** Aggiungi alla Panoramica i pannelli per nodi, VM e LXC e spazio di archiviazione. Filtra per origine e nodo. Un trattino indica un dato mancante. Premi **Sincronizza** per una lettura aggiornata.

**Gestisci una macchina.** L’amministratore può abilitare la gestione di VM e LXC per ogni origine. Apri la macchina e controlla i servizi coinvolti prima di avviarla, spegnerla o riavviarla. In base ai permessi puoi consultare lo storico, cambiare CPU, RAM e ordine di avvio, creare backup e gestire snapshot. Il ripristino di uno snapshot può cancellare modifiche successive.

Per la manutenzione programmata, conferma prima nella topologia il collegamento tra macchina e agent. Pilot crea uno snapshot prima del riavvio e poi verifica i servizi associati. Se l’attesa scade, controlla l’attività su Proxmox prima di riprovare. [Permessi necessari](REFERENCE.md#manage-pve-virtual-machines)

## Docker

Apri **Infrastruttura → Docker** e scegli un host. Uno stack Compose raggruppa i container della stessa applicazione. Apri un container per vedere immagine, stato, riavvii, archiviazione, porte e log.

![Container app attivo con comandi e configurazione](assets/guide/docker-it.png)

| Cosa vuoi fare? | Procedura |
| --- | --- |
| Avviare, arrestare o riavviare | Scegli un container o uno stack, seleziona l’azione e verifica tutti i nomi prima di confermare. Segui l’esito in Attività. |
| Controllare le dipendenze | Apri **Dipendenze di rete**. Se alcuni container usano la rete di un altro, ferma prima quelli dipendenti. Avvia il proprietario della rete e attendi che sia in salute prima di avviare gli altri. |
| Gestire lo spazio | In **Volumi**, scegli l’host e verifica l’utilizzo. Controlla i percorsi e i container collegati. Puoi creare volumi locali. Fai un backup prima di eliminare definitivamente un volume inutilizzato. |
| Aggiornare le immagini | In **Operazioni → Aggiornamenti**, confronta le versioni, seleziona i container attivi e conferma il piano. Lascia aperta la pagina e controlla i nuovi container al termine. |

> **Prima di aggiornare**, sposta i dati da conservare su volumi o cartelle montate dall’host. La sostituzione del container elimina i file scritti al suo interno. L’aggiornamento riutilizza la configurazione Docker corrente. Per applicare modifiche a Compose o ai secret, esegui un deploy.

## Pubblicazione

Supponiamo che Studio risponda su `http://10.0.1.1:8080` e che tu voglia aprirlo dalla rete interna su `https://studio.example.com`. Il DNS deve puntare al proxy `10.0.0.2`. Il proxy inoltra le richieste a Studio. Chi apre il sito deve poter raggiungere quell’IP privato.

**Collega prima NPM e almeno un provider DNS** in **Impostazioni → Provider**.

- **Cloudflare** richiede il nome della zona e un token con i permessi Zone Read, DNS Read e DNS Edit per quella zona.
- **Technitium DNS Server**. Inserisci l’URL del pannello senza `/api`, il nome della zona Primary o Forwarder e un token API con i permessi **View**, **Modify** e **Delete** sulla zona. Preferisci HTTPS. Pilot gestisce i record A, AAAA e CNAME in modalità solo DNS. Lascia intatto il commento `pilot-…` che identifica i record creati da Pilot. Per Let’s Encrypt il TXT di verifica deve essere visibile nel DNS pubblico.
- **Nginx Proxy Manager (NPM)** richiede l’URL HTTPS del pannello, le credenziali e i permessi per gestire proxy e certificati. In **IP del proxy** inserisci solo l’indirizzo IP. Verifica che NPM raggiunga Studio.

In **Impostazioni → Provider**, attiva **Domain** per i record dei servizi e i nuovi record statici. Attiva **ACME** per l’emissione e il rinnovo tramite DNS-01. Ad esempio, seleziona Domain su Technitium e ACME su Cloudflare. Puoi attivare ciascuno scope su entrambi i provider. Il nome deve appartenere a tutte le zone selezionate. Pilot scrive lo stesso TXT su tutti i provider ACME e lo rimuove dopo la verifica. Deseleziona entrambi gli scope per la sola lettura. Dopo l’aggiornamento i provider già collegati mantengono entrambi gli scope.

**Risorse → Record DNS** elenca tutti i record dei due inventari, inclusi quelli esterni. Cerca per provider o per nome. La modifica di una riga riguarda solo il provider indicato. Cambiare scope lascia invariati i record esistenti. Ripubblica un servizio per aggiungere i record mancanti su un provider appena abilitato. In caso di pubblicazione parziale verifica i due inventari e ripeti la pubblicazione per completare i passaggi mancanti.

![Nuovo servizio Studio con dominio, destinazione esterna e TLS attivo](assets/guide/publication-it.png)

1. Apri **Infrastruttura → Servizi → Nuovo servizio**. Inserisci nome e dominio. Scegli una destinazione esterna o un container Docker. Puoi anche partire da una porta TCP pubblicata.
2. Inserisci l’URL di destinazione senza percorso. Abilita TLS per HTTPS e WebSocket se l’app lo richiede. Pilot può riutilizzare un certificato valido o richiederne uno a Let’s Encrypt tramite verifica DNS.
3. In **Monitoraggio**, indica un percorso come `/health` e i codici HTTP attesi. In **Avanzate**, aggiungi eventuali percorsi, nomi aggiuntivi, redirect o stream TCP/UDP. Le risorse aggiuntive richiedono i relativi permessi di scrittura.
4. Controlla gli indirizzi prima di premere **Crea e pubblica**. L’operazione modifica i provider. Apri il dominio e controlla **Dipendenze**. Se il DNS fallisce dopo la creazione del proxy, riapri il servizio salvato e seleziona **Configura DNS e proxy**.

**Modificare o rimuovere un servizio.** Modifica la destinazione e salva l’aggiornamento del proxy. Per la rimozione, controlla il record DNS e il proxy elencati. Pilot conserva container, certificati e risorse preesistenti. Se la rimozione riesce solo in parte, ripetila dal servizio salvato.

## Risorse

Apri **Risorse** per consultare record DNS, proxy, percorsi, redirect, stream TCP/UDP e certificati. Prima di intervenire controlla chi gestisce la risorsa.

| Origine | Come intervenire |
| --- | --- |
| Gestita | Modifica il servizio collegato per aggiornare la destinazione del proxy. |
| Statica | Modifica la configurazione attesa in Pilot. Con **Riconciliazione** confrontala con quella del provider. |
| Esterna | Esamina la risorsa esistente. **Prendi in gestione** la registra come statica dopo la verifica. I permessi di scrittura restano invariati. |

In **Riconciliazione**, scegli **Applica stato desiderato a tutti i provider** per aggiornare gli inventari e preparare un’anteprima globale. Pilot ignora i filtri della tabella, include le risorse statiche e quelle dei servizi con permessi di scrittura ed elenca le esclusioni. Per le risorse dei servizi occorre `PILOT_PROVIDER_WRITES=1` e per NPM serve HTTPS. I record DNS seguono lo scope **Domain**. Il comando non ricrea le risorse mancanti. **Anteprima di gruppo** resta disponibile per le sole differenze statiche visibili.

Esamina ogni differenza prima di confermare una modifica o un gruppo. Al primo errore Pilot si ferma e conserva le modifiche riuscite. **Elimina sul provider** rimuove la risorsa in uso. Le risorse statiche sono modificabili senza attivare opzioni aggiuntive. [Permessi del provider](REFERENCE.md#write-access-to-configured-providers)

In **Certificati**, richiedi un nome singolo o un wildcard. Pilot rinnova i certificati che emette tramite DNS-01. Per anticipare il rinnovo usa **Rinnova certificato**. Per un certificato importato, **Migra a DNS-01** mostra quali proxy possono passare al nuovo certificato. Controlla le esclusioni prima di confermare. Il certificato originale rimane in NPM.

## Dipendenze

Apri **Infrastruttura → Servizi** e scegli il servizio con problemi. Seleziona ogni passaggio per esaminarne i dettagli.

![Studio ha dipendenze regolari e il dominio risponde HTTP 200, ma l’applicazione restituisce HTTP 502](assets/guide/dependencies-it.png)

**Da dove conviene iniziare?** Il dominio di Studio risponde con HTTP 200 e il container è attivo. Il controllo dell’applicazione restituisce 502. Apri **Disponibilità → Configura controlli**, verifica il percorso dell’applicazione e leggi i log del container all’ora dell’errore. Un processo attivo può comunque fallire quando riceve una richiesta.

Se il DNS punta all’indirizzo sbagliato, confrontalo con l’IP del proxy. Se il certificato non è valido, controlla il dominio e la scadenza. Se l’host è offline, verifica prima l’agent.

## Monitoraggio

Apri **Operazioni → Monitoraggio → Servizi**. Scegli 24 ore, 7 giorni o 30 giorni. Il verde indica disponibilità, l’arancione interruzioni e il grigio dati mancanti. La percentuale esclude la manutenzione e i periodi senza campioni.

![Disponibilità nelle ultime 24 ore con brevi interruzioni per Studio e Cloud](assets/guide/monitor-it.png)

- **Configura controlli** nei dettagli del servizio. Scegli percorso, codici HTTP attesi, intervallo e soglia di errori. Uno stato degradato può dipendere da un problema a monte. Offline indica un problema di connessione. Un errore può segnalare una risposta inattesa o un certificato non valido. Lo stato è sconosciuto quando mancano dati recenti.
- **Host e traffico** mostra le ultime due ore. Seleziona una singola interfaccia per indagare su un picco.
- **Regole** permette di sorvegliare servizi, host, container e certificati. Prova un avviso per il disco di un host oltre il 90% per 300 secondi. Controlla l’anteprima, scegli il canale e salva. In **Notifiche** trovi l’allarme e il rientro. Telegram, Gotify e webhook richiedono [configurazione](REFERENCE.md#optional-channels) e [token](REFERENCE.md#external-notifications).
- **Manutenzione** sospende i controlli. Premi **Attiva manutenzione** sul servizio, scegli la durata e termina prima se necessario. I proxy compatibili gestiti da Pilot mostrano subito una pagina HTTP 503. Avvisa prima gli utenti per dare loro il tempo di salvare il lavoro.

### Ripristino automatico

È disattivato all’inizio. Per un servizio che può essere riavviato in sicurezza, l’amministratore deve [autorizzare URL e container precisi](REFERENCE.md#automatic-service-recovery). In **Ripristino**, verifica host e ID, scegli il numero di errori, l’attesa minima e il canale. **Sospendi** impedisce i riavvii successivi. Controlla lo storico e i due esiti HTTP. Se sostituisci il container devi autorizzarlo di nuovo. Escludi Pilot e i servizi di amministrazione.

## Attività

![Filtri e risultati di un deploy e di un’operazione Docker](assets/guide/activity-it.png)

**Operazioni → Attività** registra verifiche degli host, operazioni Docker, deploy e altre modifiche. Filtra per nome, tipo o stato. Espandi una riga per vedere il risultato. Un’operazione confermata può proseguire dopo la chiusura della pagina. Controlla l’esito prima di ripeterla.

**Operazioni → Log** riunisce in tempo reale i messaggi del registro Linux e di Docker. Filtra per host, origine e servizio Compose, poi cerca l’errore. Puoi usare [VictoriaLogs](REFERENCE.md#optional-history-with-victorialogs) per i log precedenti e [VictoriaMetrics](REFERENCE.md#optional-channels) per conservare le metriche più a lungo. Prima di condividere i log, controlla che non contengano dati riservati.

## Secret

In **Deployment → Secrets**, premi **Nuovo secret**. Usa `studio` come ambito e `database` come nome. Inserisci la password solo nel campo del valore. Nella configurazione usa il riferimento `secret://studio/database`. Dal browser non potrai rileggere il valore.

Collega il secret allo stack o al servizio di destinazione e alla variabile d’ambiente richiesta. La rotazione cambia il valore mantenendo i collegamenti. Esegui un nuovo deploy per applicare la versione aggiornata. Prima di eliminare un secret rimuovi tutti i collegamenti.

## Progetti

In **Impostazioni → Provider**, apri la sezione Git e scegli **Gitea** o **GitLab**. Se hai già configurato Gitea, apri la scheda Gitea per cambiare provider. Pilot conserva progetti e cronologia del provider precedente e sospende la ricezione delle sue build. Per riattivarlo, selezionalo e verifica di nuovo le credenziali.

Per GitLab inserisci l’URL HTTPS dell’istanza, ad esempio `https://gitlab.com`, e un token con ambito `api`. Per gestire i webhook servono i permessi di Maintainer sul progetto e un URL pubblico HTTPS di Pilot raggiungibile da GitLab. Per le immagini private abilita `read_registry`, imposta `private_registry: true` in `pilot.yml` e configura l’accesso Docker sull’host.

In **Deployment → Repository → Pipeline** puoi proporre una merge request con `.gitlab-ci.yml`. Se il file esiste, integra il job dell’anteprima nel file esistente. Nel campo `workflow` del trigger indica il nome del job, ad esempio `build`. Il job deve pubblicare `release.json` alla radice degli artefatti. Vedi [configurazione GitLab](REFERENCE.md#gitlab).

![Repository con il progetto Studio collegato al ramo main e all’ambiente di produzione](assets/guide/pipeline-it.png)

1. **Prepara il repository.** Aggiungi [pilot.yml](examples/bank/.pilot/production/pilot.yml) e [compose.yml](examples/bank/.pilot/production/compose.yml) in `.pilot/production/`. Controlla host, stack e percorsi dei volumi. Autorizza solo repository fidati perché le cartelle montate possono esporre file dell’host.
2. **Importa.** In **Deployment → Repository**, cerca per nome, premi **Importa** e scegli ramo e ambiente. Deseleziona il deploy automatico per gestire manualmente il primo rilascio. La sola importazione lascia invariati i container.
3. **Collega le build.** Apri **Progetti**, scegli il progetto e registra il webhook. **Verifica build su GitLab** o **Verifica build su Gitea** cerca una versione verificata senza avviare il deploy. Se non ne trovi, controlla il ramo e [l’artefatto della build](REFERENCE.md#recover-a-build-from-gitea).

![Riepilogo di Studio con verifica della build, autorizzazioni, secret e piano di deploy](assets/guide/project-it.png)

4. **Verifica e distribuisci.** Collega i secret e abilita l’host in **Autorizzazioni**. Scegli una build verificata e premi **Verifica e distribuisci**. Controlla l’identificativo dell’immagine, le versioni dei secret e le modifiche ai provider. Conferma entro cinque minuti. Segui **Cronologia** e verifica che il servizio risponda.
5. **Scegli come gestire i prossimi rilasci.** Attiva il deploy automatico in Autorizzazioni per le prossime build verificate. Per aggiungere un ambiente di prova, usa l’importazione di un altro ambiente. Scollegare ed eliminare il progetto cancella storico e permessi in Pilot. Il repository e lo stack attivo rimangono.

Il ritorno a una versione precedente richiede un rilascio compatibile e funzionante. I dati dei volumi restano invariati. Fai un backup prima di migrazioni irreversibili. [Requisiti del deploy](REFERENCE.md#deploy-a-verified-build)

### Variabili di deploy

Per chiedere valori non sensibili a chi esegue il deploy, aggiungi questa sezione a `.pilot/production/pilot.yml`.

```yaml
variables:
  LOG_LEVEL:
    label: Livello di log
  TZ: {}
```

Nel servizio interessato di `.pilot/production/compose.yml` usa i nomi delle variabili.

```yaml
environment:
  LOG_LEVEL: ${LOG_LEVEL}
  TZ: ${TZ}
```

Per scegliere la porta dell’host dalla UI, aggiungi `DEPLOY_PORT: {label: Porta di deploy}` sotto `variables` e usa `ports: ["${DEPLOY_PORT}:8080"]` nel servizio Compose. Inserisci una porta libera da 1 a 65535. La porta interna resta `8080`.

Importa o aggiorna l’ambiente. In **Deployment → Progetti → Riepilogo → Variabili di deploy** trovi i campi **Livello di log** e **TZ**. Se manca la label, Pilot mostra il nome della variabile. Inserisci per esempio `info` e `Europe/Rome`, poi premi **Salva variabili**. Pilot riutilizza i valori per i deploy manuali e automatici di quell’ambiente. Il salvataggio non riavvia i container. Per applicare subito la modifica, ridistribuisci la versione corrente.

Compila tutti i campi prima del deploy. I valori sono visibili in chiaro. Per password e token usa `secrets`. Ogni nome può comparire in una sola delle due sezioni.

## Assistente e MCP

Se disponibile, attiva l’assistente in **Impostazioni → Assistente**. Scegli tra risposte guidate locali, Ollama e OpenAI. Prima di collegare un modello verifica i limiti di utilizzo e la destinazione dei dati. [Configurazione del server](REFERENCE.md#chat)

Apri **AI** e chiedi «Quali host sono online?». Usa `@` per scegliere una risorsa, `/` per vedere i comandi e `/tools` per elencare le azioni disponibili. Prova `/diagnose 1` sostituendo 1 con l’ID del servizio. Controlla la data delle fonti e riapri le conversazioni salvate dalla cronologia.

| Modalità | Cosa permette |
| --- | --- |
| Lettura | Consultare lo stato ed eseguire verifiche. Inizia da qui. |
| Operazioni | Esaminare proposte come `/stack 1 restart studio`. Verifica host, container coinvolti e possibili interruzioni prima di confermare. |
| Full Access | Pilot può intervenire subito ed eseguire comandi su tutti gli host abilitati. Il modello può ricevere l’output. Usa **Revoca** per tornare alla lettura. |

**Interrompi** ferma la richiesta corrente. Le modifiche già applicate restano valide. Evita di condividere credenziali. Per un client esterno, [configura MCP separatamente](REFERENCE.md#mcp-with-delegated-access). Concedi solo le risorse necessarie. I client possono leggere e preparare i piani autorizzati. Conferme e accesso alla shell restano esclusi da MCP.

## Backup

1. Apri **Impostazioni → Backup e ripristino → Crea backup**. Inserisci due volte una frase segreta univoca di almeno 12 caratteri e conferma con la password dell’amministratore.
2. Premi **Scarica** e conserva l’archivio cifrato fuori dal server. Tieni la frase segreta separata. Usa **Verifica** per controllare l’archivio.
3. Sulla stessa installazione scegli un archivio salvato o importa un file `.pilot` già noto a Pilot. Attendi che le operazioni finiscano. **Ripristina** sostituisce lo stato di Pilot e può riattivare vecchie credenziali e automazioni. Inserisci la frase segreta, la password attuale e `RIPRISTINA`. Lascia aperta la pagina e dopo il riavvio accedi con le credenziali ripristinate.

Pilot crea una copia di sicurezza prima del ripristino. L’archivio comprende database, chiave del deposito dei secret e autorità di certificazione degli agent. Salva separatamente `.env`, configurazione Compose, identità degli agent e dati delle applicazioni. Per una nuova installazione segui la [procedura da terminale](BACKUP.md#from-the-terminal).

[Torna all’inizio](#guida-a-pilot) · [Avvio dai sorgenti](REFERENCE.md#build-and-run-locally) · [Riferimento tecnico in inglese](REFERENCE.md)
