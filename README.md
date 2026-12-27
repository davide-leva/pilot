# Pilot v2

[Architettura](docs/ARCHITECTURE.md) · [Piano operativo](docs/PIANO_OPERATIVO.md) · [OpenAPI](api/openapi/pilot.yaml) · [Release Docker e pacchetto Debian di pilot-agent](docs/RELEASE.md)

Il setup guidato è disponibile per le nuove installazioni locali. Il [piano per la produzione](docs/PRODUCTION.md) descrive anche le fasi successive.

## Avvio locale

Servono Docker Compose, Go compatibile con `go.mod`, Node.js con npm, Make e OpenSSL. Il pacchetto `@avel/ui` è incluso in `frontend/vendor`. Per `npm ci` non serve raggiungere Gitea. La build web precede la compilazione Go perché il server incorpora `frontend/dist`.

```sh
npm ci --prefix frontend
make up
curl -fsS http://127.0.0.1:8090/api/health
```

Per aggiornare `@avel/ui` esegui `npm install` in `frontend`. Lo script `preinstall` controlla il registro configurato in `.npmrc` e scarica una nuova versione stabile compatibile con il vincolo precedente (`^0.5.0`, quindi `0.5.x`). Se il registro è irraggiungibile conserva la copia locale valida. Con `npm install --offline` salta il controllo remoto. Dopo un aggiornamento includi nello stesso commit il nuovo archivio `.tgz`, `package.json` e `package-lock.json`. Usa `npm ci` per riprodurre le versioni fissate.

Aprire [Pilot](http://127.0.0.1:8090). Per modificare il frontend con aggiornamento automatico eseguire anche `npm run dev --prefix frontend` e aprire [Vite](http://127.0.0.1:5173). Vite inoltra le richieste API alla porta 8090. È possibile cambiare destinazione con `PILOT_API`.

Se manca `.env`, `make up` crea un file privato con una password PostgreSQL casuale. Su un database vuoto senza `PILOT_ADMIN_PASSWORD`, apri il server reale e segui la procedura.

1. Dalla cartella del progetto esegui `make setup-code`. Incolla il codice entro dieci minuti. Rieseguire il comando invalida il codice precedente. Scegli la password di `admin`. L’OTP è facoltativo e preselezionato. Se lo mantieni attivo, scansiona il QR con un’app TOTP e conserva separatamente gli otto codici di recupero monouso.
2. Apri i provider che vuoi collegare oppure rimanda.
   - **Cloudflare** richiede il nome della zona DNS (es. `example.com`) e il token API con Zone Read e DNS Read sulla zona indicata. Per pubblicare serve anche DNS Edit.
   - **Router** consente di collegare un router alla volta anche dopo il bootstrap da **Impostazioni → Provider → Router**. Usa un IPv4 privato raggiungibile dal server e HTTP solo su una rete fidata. Pilot cifra la password dopo la verifica.
     - **FRITZ!Box**. Abilita l’accesso per le applicazioni tramite TR-064 e inserisci un utente locale autorizzato alle impostazioni del router e la relativa password. L’indirizzo proposto è `http://192.168.178.1:49000`. Senza porta esplicita Pilot usa 49000 per HTTP e 49443 per HTTPS con certificato verificabile. Il connettore legge modello e firmware tramite `DeviceInfo:GetInfo`. Per i dispositivi attivi e la mappa di rete serve anche [Hosts:X_AVM-DE_GetHostListPath](https://fritz.support/resources/TR-064_Hosts.pdf). Pilot aggiorna i dati ogni tre minuti e su richiesta da **Infrastruttura → Rete → Router**. Se esposti dal firmware, Pilot legge anche WAN, Wi-Fi, pool DHCP e inoltri IPv4. Per [le restrizioni TR-064](https://fritz.support/resources/TR-064_WAN_IP_Connection.pdf), la gestione riguarda gli inoltri permanenti verso lo stesso indirizzo LAN di Pilot. Con un bridge Docker o un indirizzo non verificabile la vista può essere di sola lettura. Per prenotazioni DHCP e altri destinatari apri il pannello del FRITZ!Box.
     - [TP-Link Archer NX200](https://www.tp-link.com/it/home-networking/3g-4g-router/archer-nx200/). Inserisci la password del pannello locale. Pilot rileva il profilo di accesso dalla pagina del pannello. **Verifica e importa** legge modello, hardware e firmware prima di salvare la password cifrata. **Aggiorna dati** ripete la verifica. **Infrastruttura → Rete → Router** mostra il segnale mobile, il traffico, la LAN, i dispositivi attivi, i lease e le prenotazioni DHCP. Il server legge i dati ogni tre minuti anche a browser chiuso. **Aggiorna** richiede una nuova lettura. In caso di errore di connessione rimane visibile l’ultima rilevazione. Una password respinta sospende i tentativi automatici. **Scollega** elimina il collegamento e la password. La sincronizzazione automatica è in sola lettura. Su NX200 con interfaccia compatibile, **Porte NAT** consente di modificare, disattivare o eliminare inoltri IPv4 esistenti. **Prenota IP** associa un IP della LAN al MAC di un dispositivo tramite DHCP. Pilot verifica la configurazione prima della scrittura e la rilegge dopo la conferma. L’IP effettivo cambia al rinnovo DHCP del dispositivo. Gli inoltri NAT rimangono sulla destinazione configurata finché non li modifichi esplicitamente. L’immagine Docker include Python 3.12 e [tplinkrouterc6u](https://github.com/AlexandrErohin/TP-Link-Archer-C6U) 5.47.0, necessari anche per l’esecuzione del connettore fuori da Docker. Loghi vettoriali di [TP-Link](https://commons.wikimedia.org/wiki/File:TPLINK_Logo_2.svg) e [FRITZ!](https://commons.wikimedia.org/wiki/File:Fritz!_Logo_2025.12.svg) da Wikimedia Commons.
   - **Nginx Proxy Manager** richiede l’URL del pannello se non è già configurato, email e password. Pilot rinnova la sessione in background e conserva email e password cifrate per riconnettersi dopo un fermo prolungato. Per i collegamenti precedenti con token già scaduto serve un ultimo accesso.
   - **Gitea** usa un solo token del provider per importazione, lettura di Actions e gestione dei webhook dei progetti importati.
3. In **Agent** inserisci l’indirizzo gRPC raggiungibile dagli host, scegli le opzioni e premi **Genera comando**. Copia il comando in Bash sull’host con `pilot-agent` installato. Lo stesso flusso vale per la macchina che ospita Pilot. Attendi **Connesso** per continuare oppure scegli **Aggiungi host**.
4. Conferma nome, URL e fuso orario. Aggiungi eventuali servizi e canali. Solo **Invia prova** invia una notifica di test. Pilot controlla automaticamente i servizi pubblicati tramite il proxy configurato.
5. Imposta l’assistente facoltativo in lettura o rimanda. La verifica del modello interroga solo i metadati.
6. Rivedi il riepilogo e scegli **Apri dashboard**. Le integrazioni restano disponibili tramite l’icona **Impostazioni** nella barra superiore.

Dopo la creazione di `admin` puoi uscire e riprendere dal passo salvato. Le installazioni già inizializzate conservano il login precedente. Per l’avvio non interattivo su un database nuovo, impostare esplicitamente `PILOT_ADMIN_PASSWORD` crea l’account legacy e salta il wizard. Cambiare la variabile in seguito lascia invariata la password salvata.

- Inserisci nome utente e password. Se l’OTP è attivo, nella schermata successiva inserisci il codice a sei cifre dell’app oppure scegli **Usa un codice di recupero**. Hai cinque minuti e cinque tentativi prima di dover reinserire le credenziali.
- Da **Impostazioni → Amministratore** puoi attivare o disattivare l’OTP. Conferma con la password attuale e il codice dell’app. Per disattivarlo puoi anche usare un codice di recupero al posto del codice dell’app. La modifica chiude le altre sessioni e annulla le verifiche di accesso in corso.
- La sessione dura 12 ore. **Esci** richiede la revoca al server e rimuove il token locale. Se il server è irraggiungibile il token può restare valido sul server fino alla scadenza.
- Pilot mostra agent, rete, host e Docker e permette di confermare operazioni sui container.

`make up` ricompila frontend e server e aggiorna i container. `docker compose down` ferma il progetto mantenendo il volume PostgreSQL. Il server è pubblicato solo su loopback. Questa configurazione HTTP è destinata allo sviluppo locale.

## Backup e ripristino

[Guida al backup cifrato e al ripristino](docs/BACKUP.md). Prima di sovrascrivere i dati, Pilot crea e verifica una copia automatica dello stato attuale.

## Collaudo

`make test` compila il progetto, esegue i test Go su un PostgreSQL temporaneo isolato e avvia i test del frontend. Il test di integrazione verifica anche doppia inizializzazione, credenziali errate, scadenza e revoca delle sessioni.

## Pubblicazione automatica dei servizi

In **Impostazioni → Provider → Nginx Proxy Manager** inserisci l’**IP del proxy** senza protocollo o porta. Se il pannello è già collegato, scegli **Salva IP del proxy** senza reinserire le credenziali. Il nuovo valore si applica ai servizi che pubblicherai in seguito. I record esistenti restano invariati.

In **Infrastruttura → Servizi → Nuovo servizio** scegli una destinazione esterna o un container Docker. Puoi anche partire da una porta TCP pubblicata nella pagina Docker. Con **Crea e pubblica** Pilot verifica la zona e gli eventuali conflitti, crea il proxy host su NPM e lo rilegge. Poi crea su Cloudflare un record A per IPv4 o AAAA per IPv6 in modalità Solo DNS, con TTL di 300 secondi. Pilot controlla i dati restituiti da Cloudflare. Se sono incompleti, verifica il record per ID e ripete solo le letture senza duplicare la creazione.

Nel dettaglio del servizio, **Dipendenze** mostra il DNS, il proxy, il certificato TLS e, per i servizi Docker, l’host e il container. Seleziona un passaggio per confrontare i dati previsti con quelli rilevati e aprire la risorsa.

Quando modifichi un servizio con un proxy gestito, **Salva e aggiorna proxy** applica a NPM la destinazione completa (protocollo, host e porta), TLS e WebSocket. Pilot verifica la configurazione prima di salvare il servizio. Il dominio associato rimane fisso e il DNS continua a puntare all’IP del proxy. Se un altro amministratore ha modificato il proxy, se è condiviso tra più domini o se contiene direttive personalizzate, Pilot interrompe l’aggiornamento. I proxy esterni restano di proprietà del provider.

Con **Rimuovi servizio**, Pilot mostra le risorse che eliminerà. Alla conferma verifica gli identificativi e la configurazione sui provider, quindi rimuove il record Cloudflare e il proxy NPM creati per quel servizio. Mantiene i container, i certificati e le risorse preesistenti. Se la rimozione riesce solo in parte, il servizio resta nel catalogo. Ripeti **Rimuovi servizio** per completare le operazioni rimaste.

Per riallineare una destinazione salvata in precedenza, riapri **Modifica** e salva oppure esegui `docker compose exec -T server /pilot-server sync-service-proxy ID_SERVIZIO`. Pilot rilegge il proxy e scrive solo i campi diversi. Il comando richiede un’associazione NPM già presente.

Ad esempio, con pannello `http://admin.example.net:81`, IP del proxy `10.0.0.2` e destinazione `http://10.0.1.1:8080`, il dominio `app.example.org` risolve a `10.0.0.2`. NPM inoltra le richieste a `10.0.1.1:8080`. La destinazione deve essere raggiungibile da NPM. Un IP privato richiede connettività alla rete privata.

- Servono permessi di gestione proxy e certificati in NPM e Zone Read e DNS Edit per la zona Cloudflare. Usa HTTPS per il pannello NPM. Con HTTP, la chiave privata del certificato e le credenziali NPM viaggiano in chiaro.
- Con TLS attivo, Pilot riutilizza un certificato valido in NPM, dando precedenza al nome esatto rispetto a un wildcard di un livello. Se manca, Pilot richiede un certificato a Let’s Encrypt tramite DNS-01 prima di creare il proxy o quando abiliti TLS. Crea un TXT temporaneo sotto `_acme-challenge`, attende che sia visibile e rimuove il record tramite il suo ID anche in caso di errore di validazione. Non occorre esporre la porta 80.
- Il token Cloudflare e la chiave dell’account ACME restano nel vault di Pilot. Pilot invia a NPM il certificato, la catena e la chiave TLS. Il rinnovo automatico riguarda solo i certificati emessi da Pilot e mantiene lo stesso ID in NPM. Inizia quando resta un terzo della validità, al massimo 30 giorni prima della scadenza. In caso di errore Pilot riprova dopo sei ore. La rimozione di un servizio conserva il certificato e il suo rinnovo.
- L’IP configurato abilita la pubblicazione per il pannello collegato. Se `PILOT_SERVICE_PUBLISH_ORIGIN` è valorizzato, deve corrispondere all’URL del pannello. I permessi generali di scrittura restano separati.
- Un conflitto interrompe la creazione prima delle scritture. Una risorsa esterna identica conserva la sua provenienza. Se il DNS fallisce dopo la creazione del proxy, il servizio e il proxy verificato restano salvati. Per completare la pubblicazione o pubblicare un servizio preesistente, apri il dettaglio e usa **Configura DNS e proxy**.
- Da terminale locale, `docker compose exec -T server /pilot-server publish-service ID_SERVIZIO` prepara l’anteprima. Ripetere il comando aggiungendo l’identificativo del piano conferma l’operazione come amministratore.

## Collegare un agent

1. Su Debian e Ubuntu installa il [pacchetto pilot-agent](docs/RELEASE.md) per usare systemd. Per l’esecuzione manuale installa il binario aggiornato nel PATH di ciascun host Linux. Ad esempio, dopo aver copiato il binario prodotto da `make build`, usa `install -Dm755 deploy/pilot-agent ~/.local/bin/pilot-agent` se `~/.local/bin` è nel PATH.
2. In Compose la porta gRPC 8091 resta su loopback per impostazione predefinita. Per raggiungerla dalla rete di gestione, imposta `PILOT_AGENT_BIND_IP` in `.env` sull’IP privato del server e riesegui `make up`, oppure usa un tunnel. Non esporre la porta su Internet.
3. Dal setup, dalle impostazioni o dalla dashboard scegli l’indirizzo gRPC con porta e le opzioni. Copia il comando generato in Bash sull’host. Il token monouso scade dopo dieci minuti. La sintassi `<<<` lo passa su stdin, ma la cronologia della shell può conservare il comando. Proteggila. Chiudere il pannello non revoca un invito.
4. Con **Avvio automatico (systemd)** attivo, il comando usa sudo e avvia il servizio come root dopo la registrazione. Identità e opzioni restano in `/var/lib/pilot-agent/identity.json`. Verifica lo stato con `systemctl status pilot-agent` e i log con `sudo journalctl -u pilot-agent -f`. Per disabilitarlo usa `sudo systemctl disable --now pilot-agent`. L’agent invia il nome host automaticamente. L’IP è quello visto dal server e può riflettere NAT o tunnel. Senza accesso al socket Docker l’agent continua a raccogliere le metriche dell’host.
5. Per eseguire il binario in primo piano disattiva **Avvio automatico (systemd)** prima di copiare il comando. Per interromperlo usa Ctrl+C. Per riconnetterti esegui `pilot-agent --server pilot.example.com:8091` dalla stessa directory, con il tuo indirizzo e le opzioni già selezionate, omettendo la registrazione e il token. Proteggi `.pilot-agent/identity.json` o il file selezionato con `--identity`. Ogni host deve avere un’identità distinta.

Il codice contiene l’impronta SHA-256 della CA e il token. Prima di inviare il token, l’agent verifica l’impronta e il certificato TLS del server. La connessione operativa usa anche il certificato individuale dell’agent. Il volume Docker `agentca` conserva la CA privata e va preservato insieme a `pgdata`. I certificati degli agent durano un anno. Il rinnovo dei certificati è manuale.

Per rimuovere un agent, in **Impostazioni → Agent** o nella dashboard scegli **Rimuovi** e conferma dopo aver verificato nome, ID e IP dell’host. Pilot revoca l’identità, chiude le connessioni e registra la rimozione nelle attività. Lo storico e i servizi restano salvati. Il programma resta installato e può continuare a tentare la riconnessione finché non lo fermi sull’host. Per registrarlo di nuovo genera un nuovo invito e usa `--register`. Se il file di identità esiste, dopo la registrazione il client ne conserva una copia privata con suffisso `.bak-…` e salva la nuova identità nello stesso percorso. Un invito respinto lascia il file invariato. Il nuovo host avrà un ID diverso e non erediterà i collegamenti del precedente.

Usa `--register` solo per una nuova registrazione. Per riavviare l’agent da una cartella diversa specifica il percorso dell’identità già registrata con `--identity`. Se Pilot rifiuta l’identità, l’agent si ferma e indica il file usato.

Il [protocollo v1](api/proto/agent.proto) trasporta anche gli snapshot B03. Gli agent B02 possono continuare a inviare il solo heartbeat. I file Go generati sono inclusi nel progetto. Per rigenerarli con `protoc`, `protoc-gen-go` e `protoc-gen-go-grpc` nel PATH usare il comando seguente.

```sh
protoc --go_out=paths=source_relative:. --go-grpc_out=paths=source_relative:. api/proto/agent.proto
```

## Ricerca e notifiche

Apri la lente o premi **Ctrl+K** (**⌘K** su Mac) per trovare pagine, servizi, host, apparati della topologia, container e risorse dei provider. Seleziona un risultato con le frecce e premi Invio. La campanella raccoglie gli ultimi 100 eventi del monitoraggio, con filtri per avvisi e ripristini. La lettura è personale. La scheda **Attività** mostra le ultime 25 operazioni registrate.

## Panoramica personalizzata

Tra i pannelli puoi aggiungere gli storici di CPU, memoria, disco e traffico di rete. Scegli un host e un intervallo di 15 minuti, un’ora o due ore in ciascun grafico.

Apri **Panoramica → Personalizza**. Nella barra a destra, a tutta altezza, scegli i pannelli e gli indicatori da mostrare. Trascina le card nella rispettiva sezione per riordinarle o usa la × per rimuoverle. Trascina un bordo laterale per cambiare larghezza o fai doppio clic sul bordo per alternare larghezza minima e massima. Usa il pulsante in alto a destra per ridurre la barra e riaprirla senza perdere le modifiche, anche su mobile. Mantieni almeno una card visibile.

Usa l’ingranaggio su ogni card per filtrare i dati in modo indipendente. Puoi ad esempio mostrare tutti gli host nello stato e calcolare la CPU media solo su due host. La scelta «Tutti» include anche i nuovi elementi. I filtri si applicano anche ai conteggi e ai grafici. Per le attività scegli le fonti, per l’inventario i tipi di risorse e per il router i dispositivi da conteggiare.

**Salva** applica filtri, selezione e ordine al tuo account su tutti i dispositivi. **Annulla** o **Esc** scarta le modifiche. **Ripristina** seguito da **Salva** riporta alla vista predefinita.

I pannelli di dettaglio includono lo stato dei servizi, la copertura HTTPS configurata, i tempi di risposta, le scadenze dei certificati, la disponibilità degli host Docker, i container per host, lo spazio libero e l’inventario di rete. Le classifiche mostrano fino a sei voci. Le scadenze vengono richieste solo quando il relativo pannello è visibile.

Gli indicatori Docker di CPU, memoria e disco usano le misure disponibili sugli host Docker raggiungibili. La CPU è una media per host, memoria e disco sono calcolati sulla capacità complessiva misurata. La card router mostra l’ultima lettura disponibile.

## Inventario

Dalla panoramica reale selezionare il nome dell’host oppure aprire **Infrastruttura → Rete** e **Infrastruttura → Docker**. Le viste si aggiornano ogni 15 secondi quando la scheda è visibile. L’agent invia un campione ogni 10 secondi. Il grafico del traffico e la CPU dei container richiedono due letture. Lo storico dell’host copre due ore.

L’agent Linux legge le interfacce locali, i contatori di rete, le informazioni di sistema e l’uso della partizione radice. Per Docker interroga con GET il socket Unix `/var/run/docker.sock`. L’accesso al socket è privilegiato anche quando il client esegue solo letture. Il server non monta il socket. Sono esclusi variabili d’ambiente, comandi, log degli healthcheck e label diverse da progetto e servizio Compose. Le ispezioni comprendono percorsi dei mount e indirizzi di rete.

Se la lista Docker non è leggibile, Pilot segnala l’indisponibilità e conserva l’ultimo elenco valido con la sua data. Una risposta valida vuota invece svuota l’elenco. Le statistiche e le ispezioni individuali sono facoltative. Il limite corrente è di 3 MiB per l’inventario Docker filtrato.

## Attività

**Operazioni → Attività** raccoglie gli esiti di Docker, inventario, deploy, catalogo e console AI. Si può filtrare per testo, tipo e stato. Per avviare un controllo aprire la scheda host e premere **Verifica inventario**. Il controllo `host.inventory.check` confronta l’identità dell’agent, l’indirizzo e le interfacce con un campione ricevuto dopo la conferma. La verifica registra l’esito in Pilot senza impartire comandi all’host.

- Il piano è immutabile e scade dopo dieci minuti. Prepararne uno nuovo se cambia lo stato di partenza. La conferma richiede la versione completa del piano e una sessione amministrativa valida.
- Pilot accoda un solo job River per piano e consente una sola verifica attiva per host. Il job continua anche chiudendo il browser. Un piano in attesa può essere annullato, così come un job fino alla registrazione della verifica.
- Il worker attende fino a 25 secondi per tentativo, con tre tentativi al massimo. Dopo un’interruzione controlla prima se l’esito è già registrato. La cronologia mostra l’autore e l’avanzamento delle ultime 50 operazioni dell’utente.
- Il server applica le migrazioni River all’avvio dopo le migrazioni applicative. River usa lo stesso PostgreSQL e gira nel processo di Pilot. I test di integrazione creano e rimuovono schemi isolati nel database temporaneo.

## Proxmox VE

Durante la **Configurazione iniziale**, al passaggio **2 · Provider**, espandi **Proxmox VE**. Il collegamento è facoltativo. Il riepilogo finale mostra le origini collegate.

Dopo il primo avvio puoi usare **Impostazioni → Provider → Proxmox VE** (`#/settings/pve`) per collegare un’origine, aggiungerne altre o aggiornare il token. Da **Infrastruttura → Proxmox VE** puoi anche consultare l’inventario, sincronizzarlo e scollegare un’origine. Queste operazioni sono riservate all’amministratore.

Configura un’origine per cluster o server autonomo.

1. Assegna un nome e inserisci l’indirizzo HTTPS di un nodo raggiungibile dal server Pilot, ad esempio `https://pve.example.org:8006`. Usa un nome DNS o un indirizzo IP presente tra i nomi alternativi del certificato del nodo.
2. Inserisci l’ID di un token API dedicato, ad esempio `pilot@pve!inventario`, e il valore del token. Concedi la lettura sui nodi, sulle VM, sui container LXC e sugli storage da censire. Pilot vede solo le risorse autorizzate e richiede almeno un nodo visibile.
3. Per una CA interna incolla il certificato pubblico della CA in formato PEM. Se lasci il campo vuoto, Pilot usa le CA di sistema. La verifica TLS è sempre attiva.
4. Premi **Verifica e salva**. Pilot legge `GET /api2/json/cluster/resources` e completa la mappa con le interfacce dei nodi, la configurazione delle schede degli ospiti e le VNet SDN visibili. Salva il token cifrato nel vault dopo la prima lettura riuscita. Il token non è rileggibile dall’interfaccia o disponibile ai deploy.

Se la sincronizzazione riesce ma compaiono solo i nodi, verifica in **Datacenter → Permissions** i permessi dell’utente e, con **Privilege Separation** attiva, anche quelli del token. Per vedere tutte le VM e gli LXC assegna al token il ruolo di lettura **PVEAuditor** su `/vms` con propagazione attiva. Per gli storage usa `/storage`. L’utente deve avere almeno i permessi corrispondenti. Poi premi **Sincronizza** in Pilot.

La pagina raggruppa le risorse per origine. Puoi filtrare per tipo e cercare per nome, nodo o VMID. Pilot identifica VM e LXC con la coppia origine e VMID, anche quando cambiano nodo. I template sono indicati nell’elenco.

Pilot aggiorna l’inventario circa ogni tre minuti anche a browser chiuso. **Sincronizza** richiede una lettura immediata. Dopo un errore o dopo 15 minuti senza sincronizzazione riuscita, Pilot conserva i dati precedenti e li indica come obsoleti. **Aggiorna accesso** richiede di reinserire il token. **Scollega** rimuove il token e l’inventario locale senza modificare Proxmox.

In **Deployment → Secrets** trovi il token cifrato come `pilot/pve`. Pilot trasferisce automaticamente le credenziali esistenti. Se il riferimento è già occupato, ogni nuova origine usa `pilot/pve-<id>`. Per cambiare solo il valore del token usa **Ruota** in Secrets. Per modificare anche l’ID usa **Aggiorna accesso** sull’origine. I token PVE sono riservati al provider e non sono associabili agli stack.

### Metriche PVE in Panoramica

Da **Panoramica → Personalizza → Pannelli** puoi aggiungere tre card, ciascuna ridimensionabile da una a quattro colonne. Apri le impostazioni della singola card per scegliere i nodi per origine e premi **Salva**. Senza filtro sono inclusi anche i nodi futuri.

- **Nodi PVE** mostra stato, utilizzo CPU e RAM fisica per nodo.
- **VM e LXC PVE** mostra stato, vCPU, RAM e disco assegnati a ciascun ospite. Per gli ospiti in esecuzione mostra anche CPU e RAM in uso, se disponibili. Espandi la riga per vedere le risorse assegnate anche nelle card strette. I template sono esclusi.
- **Storage PVE** mostra stato, spazio usato e capacità di ciascuno storage per nodo. La barra diventa arancione dall’80% di utilizzo e rossa dal 90%. Pilot evita di sommare le capacità perché più nodi possono condividere lo stesso storage.

I pannelli richiedono l’accesso amministratore e usano l’ultima sincronizzazione PVE. Il trattino indica un valore non disponibile. Dopo l’aggiornamento di Pilot attendi la prima sincronizzazione o usa **Sincronizza** in **Proxmox VE**.

### Gestione delle VM PVE

In **Infrastruttura → Proxmox VE** seleziona una card per filtrare l’inventario per tipo di risorsa. Premi di nuovo la card o scegli **Tutti** per rimuovere il filtro. Puoi cercare per nome, nodo o VMID e filtrare per stato. Su desktop seleziona l’intestazione di una colonna per ordinare le righe. Per VM e LXC la colonna Disco indica la capacità assegnata.

Apri la riga di una VM o di un LXC per accedere al pannello laterale. I template sono esclusi. Le letture dipendono dai permessi dello stesso token usato per l’inventario.

- **Impatto** elenca agent, stack, container, servizi e domini conosciuti da Pilot. Verifica le corrispondenze automatiche per nome prima di intervenire.
- **Protezione** mostra la cronologia degli snapshot e le copie visibili sugli storage di backup del nodo. Pilot segnala le copie più vecchie di sette giorni. Puoi creare o eliminare snapshot, ripristinarli a ospite spento e avviare un [backup](https://github.com/proxmox/pve-manager/blob/master/PVE/API2/VZDump.pm). Il ripristino elimina le modifiche successive allo snapshot.
- **Risorse** permette di modificare core, RAM, avvio automatico e ordine di avvio. Alcune modifiche si applicano al prossimo avvio.
- **Storico** usa i campioni RRD di Proxmox per ora, giorno, settimana o mese. I suggerimenti su CPU e RAM sono indicativi e non modificano le risorse.

Solo gli amministratori possono inviare comandi. Sulle nuove origini scegli **Origine → Abilita gestione VM e LXC → Verifica e abilita**. Nello stesso pannello trovi **Aggiorna accesso** e **Scollega**. Le origini già abilitate mantengono l’impostazione. Assegna i permessi sul singolo ospite, ad esempio `/vms/101`. Pilot controlla `VM.PowerMgmt` per avvio, spegnimento ordinato e riavvio, `VM.Snapshot` per creare o eliminare snapshot, `VM.Snapshot.Rollback` per il ripristino, `VM.Backup` per il backup e `VM.Config.CPU`, `VM.Config.Memory` o `VM.Config.Options` per le singole modifiche. Proxmox verifica anche i permessi sulle risorse coinvolte, incluso lo storage. Vedi le API [VM](https://github.com/proxmox/qemu-server/blob/master/src/PVE/API2/Qemu.pm) e [LXC](https://github.com/proxmox/pve-container/blob/master/src/PVE/API2/LXC/Status.pm).

Per **Manutenzione** conferma prima l’associazione con un agent online in **Modifica topologia → Risorsa PVE**. Verifica i servizi coinvolti. Pilot sospende gli avvisi, attiva le pagine di manutenzione gestite e crea uno snapshot prima di riavviare. Lo snapshot viene conservato. Pilot attende il ritorno dell’agent e dei container associati ai servizi, chiude la finestra e verifica le risposte HTTP.

Controlla **Attività → Proxmox VE** per l’esito. Se scade l’attesa di dieci minuti, verifica il [task su Proxmox](https://github.com/proxmox/pve-manager/blob/master/PVE/API2/Tasks.pm) prima di riprovare. Pilot non ripete automaticamente i comandi.

**Disabilita gestione** lascia attivi il token e l’inventario. Se cambi la CA o l’ID del token devi riabilitare la gestione.

## Apparati e collegamenti nella topologia

In **Infrastruttura → Rete → Topologia**, l’amministratore può scegliere **Modifica topologia** anche su una mappa vuota. **Aggiungi apparato** inserisce uno switch, un router, un firewall, un access point, un NAS o un altro dispositivo. Indica un nome e, se utili, IP e note. Puoi scegliere una sottorete anche per uno switch senza IP. Con la selezione automatica Pilot usa l’indirizzo IP. Senza IP né sottorete l’apparato compare in **Infrastruttura**.

Seleziona un host registrato tramite agent e scegli **Modifica tipo**. Puoi indicare, per esempio, **Proxmox VE (PVE)** per il server e **Macchina virtuale (VM)** per ogni ospite. **Automatico (inventario)** ripristina il tipo originale. La modifica riguarda solo la mappa.

Con un’origine Proxmox collegata, in **Infrastruttura** l’amministratore vede anche i nodi PVE e gli ospiti VM e LXC senza agent. Le linee arancioni indicano quale nodo ospita ciascuna risorsa. Dopo una migrazione, alla successiva sincronizzazione Pilot aggiorna il nodo di destinazione e conserva posizione e collegamenti manuali dell’ospite.

Le linee turchesi mostrano i collegamenti delle [interfacce PVE](https://github.com/proxmox/pve-manager/blob/master/PVE/API2/Network.pm). La topologia apre la prima rete PVE disponibile, altrimenti la prima sottorete IP o la vista **Infrastruttura**. Seleziona una rete dalla barra in alto. Ogni bridge, VLAN e VNet ha una vista dedicata. Per gli ospiti con più schede, ciascuna vista mostra solo i collegamenti della rete selezionata. Un apparato inserito da una vista PVE viene collegato alla rete nella mappa di Pilot. I bridge omonimi su nodi diversi restano separati. Le VNet SDN sono condivise all’interno dell’origine. La mappa descrive la configurazione visibile al token. Non deduce cablaggi esterni o sottoreti prive di indirizzi dichiarati.

Pilot associa gli host in base al tipo e al VMID, se impostato, altrimenti cerca una corrispondenza esatta del nome senza distinguere maiuscole e minuscole. Se la corrispondenza è ambigua, scegli **Modifica topologia**, seleziona l’host con l’indicazione **Da associare** e scegli l’origine e la risorsa in **Risorsa PVE**. Premi **Salva topologia** per confermare. Puoi anche scegliere **Nessuna associazione** per tenere separati i due elementi.

Trascina un nodo per allinearlo alla griglia di 20 px. Pilot mostra il router senza collegarlo automaticamente agli host rilevati sulla LAN. Con **Collega** scegli due nodi e, se vuoi, indica una porta o un’etichetta. Su HTTPS o localhost puoi anche trascinare dal punto destro di un nodo al punto sinistro di un altro. Le linee tratteggiate sono manuali. Seleziona un nodo per vedere i collegamenti e rimuovere quelli manuali. Rimuovere un apparato elimina anche i suoi collegamenti. **Salva topologia** salva la mappa condivisa sul server, **Annulla** scarta la bozza.

Gli apparati manuali sono annotazioni della mappa. Pilot non invia comandi alla rete e mantiene separati i dati rilevati da router e agent. I collegamenti sono visibili quando entrambe le estremità sono nella vista corrente.

## Rilevamento automatico delle reti

Nella modalità reale, **Infrastruttura → Rete** mostra automaticamente le reti IPv4 attive su Ethernet, Wi-Fi, VPN, tunnel, VLAN e bond. **Filtri** consente di abilitare IPv6, adattatori inattivi e virtuali, correggere la classificazione di un’interfaccia o nasconderla. Le preferenze valgono per il browser corrente. Le interfacce senza indirizzo rimangono consultabili nella classificazione. Gli indirizzi link-local, multicast e non specificati sono esclusi dalla mappa.

L’agent Linux dalla versione 0.3.1 legge il tipo di collegamento e le rotte tramite Netlink. Le destinazioni unicast dei tunnel sono mostrate nel dettaglio della rete, separate dagli indirizzi locali. Lo stato attivo indica lo stato dell’interfaccia. La raggiungibilità del peer VPN non viene verificata. I bridge Docker sono riconosciuti tramite tipo e convenzioni di nome. Per un bridge con nome personalizzato si può scegliere la categoria manualmente.

Pilot separa le reti rilevate per host, interfaccia e prefisso. Per le VPN raggruppa gli indirizzi del tunnel per famiglia IP. Gli host che condividono un CIDR rimangono distinti finché non vengono associati esplicitamente con **Modifica rete**. Le preferenze di visibilità non modificano l’inventario raccolto dall’agent.

## Deployment → Secrets

Sul server reale, accedere come amministratore e scegliere **Nuovo secret**. Ambito e nome formano il riferimento pubblico, ad esempio `secret://studio/database`. Usare soltanto il campo **Valore** per i dati sensibili. Il valore viene trasmesso al server e non è rileggibile dal browser. Mantenere l’accesso HTTP su loopback e usare HTTPS prima di esporre Pilot in rete.

Con **Associa** scegliere un ambiente Docker, uno stack Compose o un suo servizio e la variabile richiesta. Sono selezionabili le destinazioni dell’inventario recente. **Ruota** sostituisce il valore e incrementa la versione lasciando intatte le associazioni. La modifica di un’associazione incrementa la revisione usata per prevenire scritture concorrenti. Per eliminare un secret scollegarlo prima da ogni destinazione.

B05 registra le associazioni in Pilot. I container in esecuzione restano invariati. Pilot applica le variabili alla release confermata durante il deploy.

### Chiave dell’archivio

Al primo avvio il server genera una chiave di 32 byte in `/state/secrets.key` nel volume Docker `agentca`, con permessi 0600. PostgreSQL conserva l’impronta della chiave, i metadati e i valori cifrati con AES-256-GCM. **Conservare una copia protetta della chiave separatamente dal backup di PostgreSQL.** Se la chiave viene persa i valori diventano irrecuperabili. Il server rifiuta l’avvio se un archivio già inizializzato non trova la propria chiave. Non usare `docker compose down -v` per un normale riavvio.

## Volumi Docker

In **Docker → Volumi** scegli un host e cerca per volume, percorso o container. Pilot mostra anche i bind mount e distingue lettura e scrittura. Con un agent che dichiara `docker.volumes.v1`, un amministratore può usare **Verifica utilizzo** per cercare volumi inutilizzati e controllare dimensioni e riferimenti, se disponibili dal daemon. La vista usa l’ultima verifica manuale.

Puoi creare volumi locali e rimuovere volumi locali senza opzioni e senza riferimenti, digitandone il nome. L’eliminazione è definitiva. Prima di procedere controlla i backup anche per i volumi di stack momentaneamente assenti. L’agent ricontrolla la data di creazione e richiede a Docker la rimozione senza forzatura. I bind mount restano in sola consultazione.

## Comandi Docker e reti condivise

Aggiornare l’agent alla versione 0.6.0 mantenendo il file di identità. L’agent dichiara `docker.control.v1` e riceve i comandi tramite lo stream mTLS. Le operazioni richiedono l’accesso in scrittura al socket Docker locale. Il server non riceve accesso diretto al socket.

Da **Docker** aprire un container o uno stack Compose e scegliere **Avvia**, **Arresta** o **Riavvia**. Controllare nomi e ID nel dialog di conferma. La conferma riguarda solo i container elencati. L’avvio include i container creati o arrestati, l’arresto e il riavvio quelli in esecuzione. Il piano agisce sui container esistenti senza ricrearli o applicare secret.

L’annullamento è disponibile fino al primo invio. Pilot controlla nuovamente lo stato prima di ciascun comando e interrompe la sequenza al primo errore. I passi già completati restano applicati. Se manca la risposta entro 45 secondi, controllare lo stato prima di preparare un altro piano. Il comando inviato non viene ripetuto automaticamente.

**Docker → Dipendenze di rete** mostra il proprietario del namespace, gli utilizzatori anche di altri stack, le pubblicazioni e i socket dell’host. Un bridge comune non crea questa dipendenza. Il riavvio del proprietario richiede prima l’arresto degli utilizzatori. Per un arresto di stack, gli utilizzatori inclusi vengono fermati prima del proprietario. Quelli attivi esterni bloccano l’operazione. Per riattivare il gruppo avviare prima il proprietario e attendere un healthcheck Docker `healthy`. L’healthcheck non costituisce una verifica indipendente del tunnel VPN.

## Log in diretta

Con l’agent 0.7.0 aprire **Operazioni → Log** oppure seguire il collegamento dal dettaglio di un host o container. Il journal richiede Linux, `journalctl` e i permessi di lettura dell’utente dell’agent. Per Docker occorrono il socket locale e un driver che consenta di leggere i log. Le sorgenti disponibili dipendono dall’inventario. **Riconnetti** aggiorna anche l’elenco dei container.

La vista unisce gli ultimi 100 messaggi delle sorgenti selezionate, poi segue quelli nuovi. I filtri per host, sorgente e servizio Compose agiscono sul flusso. Testo e livello filtrano le 500 righe più recenti nel browser. **Pausa** congela la vista e la ricezione continua. Dopo un’interruzione il browser si riconnette e scarta le ripetizioni. Messaggi usciti dalla finestra di recupero possono andare persi.

L’agent usa un canale gRPC mTLS indipendente dai comandi. Il browser riceve SSE con token di sessione nell’header Authorization. Pilot ricontrolla la sessione ogni due secondi. I proxy devono consentire risposte senza buffering. Senza archivio, l’ultima disconnessione libera i buffer e ferma le letture delle sorgenti. Nessuna riga di log viene salvata in PostgreSQL.

### Storico opzionale con VictoriaLogs

Per attivarlo impostare `PILOT_VICTORIALOGS_URL` con l’URL base di un’istanza dedicata e raggiungibile dal server, poi eseguire `make up`. Lasciare la variabile vuota per disabilitarlo. Con lo storico abilitato Pilot raccoglie i nuovi messaggi anche a browser chiuso. Non importa retroattivamente il contenuto dei file. Il pulsante **Storico 24 ore** richiede fino a 500 righe dalle sorgenti attuali. La conservazione dipende da VictoriaLogs. L’invio è asincrono e può perdere messaggi se la coda si riempie o l’archivio non risponde.

Le righe sono limitate a circa 4 KiB. L’agent oscura alcuni formati comuni di password, token, cookie e credenziali negli URL. Il filtro non può riconoscere ogni dato sensibile. Evitare di scrivere segreti nei log applicativi e proteggere l’accesso all’archivio.

## Files e area di lavoro

Da **Rete** o **Docker** apri un host, poi **Files** accanto a **Console**. In **Esplora risorse** seleziona i file e premi **Aggiungi all’area di lavoro**. Ripeti in altre cartelle o su altri host. L’area conserva fino a 500 riferimenti nella sessione della scheda e mantiene la selezione anche dopo un aggiornamento della pagina. **Svuota** e la rimozione di un elemento lasciano intatti gli originali.

Per trasferire gli elementi selezionati, apri l’host e la cartella di arrivo in **Esplora risorse**, quindi scegli **Copia qui** o **Sposta qui**. Dopo una copia i riferimenti restano disponibili. Ogni spostamento riuscito rimuove il riferimento corrispondente. Se un file cambia, aggiungilo di nuovo per aggiornare la versione.

**Scarica ZIP** raccoglie i file selezionati in un unico archivio, organizzato per `host-<id>/percorso`. Per scaricarli tutti spunta **Tutti**. Il server produce lo ZIP a blocchi senza salvare copie permanenti. Il download ha un limite di 30 minuti.

Sul server reale serve l’amministratore di Pilot. Installa l’agent con `files.v1` su entrambi gli host mantenendo le identità esistenti. La console Linux può restare disattivata. Per impostazione predefinita Esplora risorse parte da `/` dell’host selezionato. Con il servizio systemd eseguito come root l’amministratore di Pilot può trasferire anche file di sistema e dati riservati. Le directory virtuali `/proc`, `/sys` e `/dev` sono escluse. Per limitare l’accesso a una cartella dedicata imposta facoltativamente `PILOT_FILES_ROOT` sull’agent. Per esempio, con `sudo systemctl edit pilot-agent` puoi impostare

```ini
[Service]
Environment=PILOT_FILES_ROOT=/srv/scambio
```

Dopo aver creato la directory riavvia l’agent con `sudo systemctl restart pilot-agent`. Per l’avvio in primo piano passa la stessa variabile d’ambiente al processo. Ogni host può usare una radice diversa.

Pilot trasferisce i dati a blocchi tramite i canali mTLS degli agent. La destinazione rilegge la copia temporanea e confronta SHA-256 prima di pubblicarla senza sovrascrivere file esistenti. Serve un filesystem con supporto ai collegamenti fisici. Per **Sposta**, l’agent rimuove l’originale solo dopo la conferma della destinazione e un nuovo controllo della versione di origine. I nuovi file appartengono all’utente dell’agent con permessi 0600. Proprietario, permessi originali e altri metadati non vengono trasferiti.

La selezione riguarda file normali con un solo collegamento. Cartelle, link simbolici e file speciali non sono trasferibili. Limiti di 4000 voci per cartella, una operazione alla volta per host e dieci minuti per file. Al primo errore Pilot interrompe la sequenza e mantiene le operazioni già completate. In caso di interruzione verifica entrambi i percorsi prima di riprovare.

## Console Linux dell’host

Pilot è uno strumento di amministrazione per una rete privata. Non esporlo su Internet. Aprire il frontend da localhost oppure tramite HTTPS nella rete di gestione. Il proxy deve supportare WebSocket su `/api/console/` e preservare l’header Host.

L’agent 0.7.1 offre la console solo se avviato con `--console`. Per un host già registrato riavviare l’agent conservando la stessa identità e gli eventuali parametri `--server` e `--identity`.

```sh
pilot-agent --server pilot.example.com:8091 --console
```

Da **Rete** o **Docker** aprire il dettaglio dell’host e premere **Console**. CPU e RAM mostrano gli ultimi 15 minuti. L’aggiornamento delle metriche mantiene la sessione interattiva. Con un agent non privilegiato il terminale indica l’account locale dell’agent e usa `su --login`. Al prompt Password inserire la password Linux di quell’account. Se l’agent gira come root, il programma di sistema `login` richiede il nome utente e applica l’autenticazione locale. Sono necessari un PTY e il programma di accesso del sistema. Non serve un demone SSH.

Una sola sessione per host. **Disconnetti**, l’uscita dalla vista e la revoca della sessione amministrativa chiudono il collegamento. Il limite è di 15 minuti senza input e un’ora complessiva. La riconnessione è manuale e apre una nuova sessione. Per disabilitare la funzione riavviare l’agent senza il flag.

## Aggiornamenti Docker

In **Operazioni → Aggiornamenti** Pilot mostra gli ultimi confronti disponibili. Con gli agent compatibili, la verifica parte automaticamente ogni 10 minuti anche a pagina chiusa. **Verifica di nuovo** avvia un controllo manuale. Se un host o il registro non risponde, i risultati precedenti rimangono consultabili con la data della verifica. La scansione contatta i registri attraverso Docker e confronta i digest dello stesso tag. I risultati durano 15 minuti. Le immagini fissate a digest e i registri che richiedono credenziali non sono aggiornabili da questa vista.

Selezionare i container attivi, controllare il piano e confermare. Pilot attende la nuova ispezione di ciascun container prima di passare al successivo. Tenere aperta la pagina durante la sequenza. I job confermati sono consultabili in **Attività**. Aggiornare in due passaggi distinti l’immagine di un proprietario di rete e quelle dei suoi dipendenti.

La ricreazione riprende la configurazione corrente di Docker. Non rilegge i file Compose e non applica nuovi secret. I dati nello strato scrivibile del container vengono persi alla sostituzione. Usare volumi nominati o bind mount per i dati persistenti. Configurazioni con volumi anonimi, IP statici, rimozione automatica o volumi ereditati vengono bloccate. Se il job si interrompe controllare i container e le eventuali copie arrestate `pilot-old-…` prima di intervenire. Per Gluetun mantenere attivo il controllo di salute della VPN. L’agent verifica anche la presenza del tunnel e il collegamento al nuovo namespace.

## Servizi e provider

Da **Infrastruttura → Servizi** registrare un dominio, un upstream HTTP o HTTPS e, se necessario, un container Docker. Una porta TCP pubblicata in Docker permette di precompilare il servizio. Il dettaglio mostra il container, il collegamento ai log e il numero di risorse associate. «Container attivo» descrive lo stato Docker. La disponibilità applicativa si consulta in Monitoraggio.

1. In **Impostazioni → Provider** espandere il provider da collegare. Per Cloudflare inserire il nome della zona, per esempio `example.com`, e il token API con permessi **Zone Read** e **DNS Read**, più **DNS Edit** per la pubblicazione. Pilot cerca il nome esatto e conserva l’ID per le letture successive.
2. Per Nginx Proxy Manager inserire l’URL del pannello senza `/api`, l’IP del proxy, email e password. Sono accettati HTTP e HTTPS. Su HTTP le credenziali viaggiano in chiaro. Pilot rinnova la sessione in background e conserva email e password cifrate per riconnettersi dopo un fermo prolungato. Per i collegamenti precedenti con token già scaduto serve un ultimo accesso. Le scritture generali sui proxy richiedono HTTPS. La pubblicazione dei servizi può usare il pannello HTTP configurato.
3. Pilot aggiorna automaticamente gli inventari ogni tre minuti circa e riprova ogni 30 secondi in caso di errore. **Verifica** forza una lettura immediata. Dopo 15 minuti senza una lettura riuscita o se la verifica manuale fallisce, l’ultimo inventario resta consultabile in sola lettura con la sua data. La rotazione del token nasconde i dati precedenti fino a una nuova verifica riuscita.
4. Da **Risorse** scegli record DNS, proxy, percorsi, redirect, stream TCP/UDP o certificati. Gli elementi creati a mano in Pilot sono **Statici**, quelli creati dal servizio sono **Gestiti** e gli elementi preesistenti sul provider sono **Esterni**. Apri una risorsa esterna e scegli **Prendi in gestione** per renderla statica. Pilot rilegge la configurazione sul provider e registra il riferimento locale solo se coincide con quello visualizzato. I permessi di scrittura restano invariati. Ogni risorsa viene importata singolarmente. Per modificare un percorso sul provider occorre prendere in gestione anche il proxy padre. Le risorse gestite rimangono associate al servizio.

Pilot supporta una zona Cloudflare e un’istanza Nginx Proxy Manager. Per cambiare zona o destinazione scollegare il provider e configurarlo nuovamente. Lo scollegamento elimina anche le associazioni locali di quel provider. La rotazione del secret le conserva.

### Laboratorio locale dei provider

Su Linux, con Docker locale, Compose, OpenSSL, Python 3, iproute2 e le dipendenze di sviluppo installate, eseguire `make lab`. Il progetto Compose `pilot-lab` usa un database, un vault e volumi separati. Le password vengono generate in `deploy/lab/.env` al primo avvio. Conservare il file insieme ai volumi e usare solo dati di prova.

| Interfaccia | Accesso |
| --- | --- |
| [Pilot · Impostazioni](http://127.0.0.1:8190/#/settings) | `admin` e password `LAB_ADMIN` |
| [Nginx Proxy Manager](http://127.0.0.1:8181) | `admin@pilot.test` e password `LAB_NPM` |
| [Gitea · pilotlab/studio](http://127.0.0.1:8191/pilotlab/studio) | `pilotlab` e password `LAB_GITEA` |
| [Lookalyke](http://127.0.0.1:4100) | Al primo accesso creare un account locale. Usare il sandbox `main`. |

Il server compilato con il tag `pilotlab` usa l’API Cloudflare simulata da [Lookalyke](https://lookalyke.dev/docs/services/cloudflare/). Nginx Proxy Manager gira nel container ufficiale. I servizi sono su una rete Docker interna. Solo il gateway pubblica le quattro interfacce su loopback. Non vengono pubblicate le porte proxy 80 e 443. Il laboratorio non modifica il DNS pubblico e non può emettere certificati Let's Encrypt.

`make lab` rende accessibile Pilot solo dopo aver verificato entrambi i provider e sincronizzato gli inventari. Lo script di avvio configura i secret, la zona `pilot.test`, quattro record DNS, i proxy Studio, Studio Release e Gitea, due percorsi, un redirect e due stream. Dopo una modifica nei pannelli locali, premere **Verifica** in Pilot per aggiornare l’inventario. Ripetere `make lab` per rinnovare il token NPM scaduto e ripristinare gli esempi mancanti. `make lab-stop` arresta il laboratorio conservando i volumi.

### Confrontare gli inventari

In **Risorse → Riconciliazione** premere **Verifica inventari** per rileggere i provider. Il confronto include solo risorse statiche o associate a un servizio. Per una prova crea un record statico in laboratorio, apri **Modifica** e salva un nuovo valore atteso. In **Riconciliazione** verifica la differenza e conferma l’eventuale applicazione sul provider.

I proxy gestiti ereditano dal servizio destinazione, TLS e WebSocket. Per i certificati viene verificata la presenza dell’associazione nell’inventario. I record DNS gestiti conservano come riferimento i dati della prima associazione. Per le risorse statiche, il salvataggio aggiorna solo il valore atteso in Pilot. Per applicare le differenze nella versione standard abilitare le [scritture sui provider](#scritture-sui-provider-configurati).

### Applicare una modifica nel laboratorio

Con `make lab` il setup genera un certificato autofirmato per `studio.pilot.test` e lo carica in NPM se manca o è scaduto. Il certificato resta nel laboratorio. Per provare HTTPS, impostare il proxy di Studio come **Statico**, aprire **Risorse → Riconciliazione**, premere **Modifica**, selezionare **TLS con certificato locale** e salvare. Per DNS si può usare l’esempio precedente.

Premere **Anteprima** per rileggere il provider. Controllare le differenze e premere **Conferma e applica** entro cinque minuti. Ogni piano riguarda una sola risorsa esistente e può essere confermato una sola volta. Un’altra verifica dell’inventario invalida il piano. Le modifiche alla radice dei proxy con più domini o direttive avanzate e i cambiamenti DNS diversi dal valore A, AAAA o CNAME sono esclusi da questo flusso.

Pilot rilegge l’inventario dopo la scrittura. Per i proxy verifica anche Nginx e invia una richiesta HEAD interna alla radice del dominio, senza seguire redirect. Per HTTPS controlla il nome e il certificato. Una risposta 4xx indica che il proxy risponde, senza attestare la salute dell’applicazione. In caso di errore del controllo proxy Pilot tenta di ripristinare i campi modificati se conservano i valori appena scritti. Se l’esito rimane incerto, controllare il pannello del provider prima di riprovare.

### Studio e Git nel laboratorio

In **Risorse → Percorsi**, **Redirect** e **Stream TCP/UDP** si consultano le regole NPM. In **Riconciliazione** si modificano i valori statici e si confermano le differenze. Il laboratorio prepara questi casi.

- **Studio** ha due percorsi con header personalizzati. Cambiare `/api/` da `http://studio:9000` a `http://studio:9001` lascia invariati la radice e `/assets/`. Pilot rilegge l’intero elenco e controlla la porta che ha risposto.
- **www.pilot.test** risponde con un redirect 302 verso Studio. Si possono cambiare destinazione, codice e conservazione di percorso e query. NPM gestisce questi ultimi con un’unica opzione. Pilot verifica la risposta senza seguire la destinazione.
- **UDP** inoltra da `npm:19000` a `studio:9000`. La porta 9001 offre una seconda destinazione di prova. Il controllo invia un datagramma e identifica la porta dalla risposta.
- **Gitea** è nel catalogo con DNS, proxy HTTPS, certificato e stream Git SSH interno `npm:2222 → gitea:2222`. Il dettaglio del servizio **Gitea** mostra separatamente l’esito HTTPS, il banner SSH e il commit verificato. L’accesso dal browser usa il gateway HTTP locale sulla porta 8191. Le porte 22 e 2222 non sono pubblicate sull’host.

Il comando `node --env-file=deploy/lab/.env deploy/lab/check.mjs` collauda le regole iniziali dopo `make lab`. Usa un laboratorio senza modifiche concorrenti. Il test modifica temporaneamente le fixture, le riporta ai valori iniziali e provoca un errore controllato per verificare il ripristino.

In [Deployment → Progetti](http://127.0.0.1:8190/#/deployment/projects) il lab mostra l’ultimo push distinto di Studio, lo SHA verificato, i permessi e l’esito del controllo sui file. Su un progetto nuovo il setup aggiunge i quattro file in `.pilot/` su `main`. Il riferimento `secret://studio/api-key` può risultare mancante. Il setup lascia a chi gestisce il lab la scelta del valore.

Gitea conserva il repository di prova nei volumi del lab. Il primo avvio crea un commit su `main`. Il webhook firmato usa la chiave `LAB_HOOK`. Le API interne viaggiano in HTTP sulla rete Docker isolata. Usare esclusivamente dati di prova. Il runner dedicato a Studio pubblica un’immagine nel registro interno e un artefatto Gitea Actions. Un push da solo non autorizza un deployment.

## Deployment → Progetti

In **Deployment → Repository** puoi cercare per repository, ramo o progetto. Pilot legge i repository con il token di Gitea configurato nelle impostazioni e mostra anche le destinazioni già collegate. **Importa** mostra i rami e gli ambienti importabili. Pilot registra automaticamente il webhook alla conferma.

Per un progetto importato, **Scollega** apre una conferma con repository, ramo e ambiente. **Scollega ed elimina** rimuove da Pilot il progetto selezionato, le autorizzazioni, le associazioni del progetto ai secret e lo storico delle build e dei deploy. Durante un deploy attivo lo scollegamento è bloccato. Pilot revoca la chiave del webhook e prova a rimuovere da Gitea solo il webhook registrato per il progetto. Se Gitea non conferma la rimozione, Pilot mostra un avviso. Il repository, i valori nel vault, gli altri ambienti e gli stack già distribuiti restano invariati.

Per aggiungere un altro ambiente dello stesso repository, apri il progetto e scegli **Importa o aggiorna ambiente**.

### Importazione da Gitea

1. Aggiorna il binario `pilot-agent` sugli host. Alla registrazione scegli **Cartella di deploy**. Il valore predefinito è `/docker`. L’opzione `--deploy-root /srv/stacks` viene salvata nell’identità locale. L’utente dell’agent deve poter creare la directory e scriverci. Le identità precedenti usano `/docker` dopo l’aggiornamento.
2. Nel ramo scelto crea `.pilot/<ambiente>/pilot.yml` e `.pilot/<ambiente>/compose.yml`. Vedi [pilot.yml](docs/examples/bank/.pilot/production/pilot.yml) e [compose.yml](docs/examples/bank/.pilot/production/compose.yml) per due servizi dello stesso stack. Con l’estensione YAML di VS Code aggiungi come prima riga del manifest la direttiva seguente, adattando l’origine di Pilot.

   ```yaml
   # yaml-language-server: $schema=http://127.0.0.1:8090/api/schemas/pilot.json
   ```

3. In **Deployment → Repository → Importa** scegli ramo e ambiente. Pilot mostra le cartelle valide al commit selezionato. Il ramo deve coincidere con il trigger. Con **Importa e autorizza** confermi anche il deploy automatico sull’host indicato da `deploy.host` e, se presente, la gestione del dominio mostrato. Deseleziona la casella per importare senza autorizzare il deploy. Ogni ambiente ha un nome di progetto univoco. La coppia host e stack è riservata a quel progetto.
4. Con il deploy automatico, dalla prossima build verificata Pilot legge i file al commit della build e aggiorna servizi, immagini, porte, mount e controlli dello stack. Se l’host è occupato attende e privilegia la build verificata più recente. Per un progetto già importato puoi attivare questa modalità in **Autorizzazioni**. Per cambiare host, stack, dominio, provider, workflow, riferimenti ai secret o registro privato occorre una nuova autorizzazione esplicita. In modalità manuale la configurazione resta quella importata. L’importazione non avvia container. Il cambio di stack o host non elimina i container nella posizione precedente.

L’agent compone tutti i servizi in un’unica operazione. Dopo il successo salva `<cartella>/<deploy.stack>/compose.yml` con immagini per digest e segnaposto per i secret. La directory dell’esempio è `/docker/bank`. I valori vengono passati in memoria. Il file locale da solo non basta a riavviare servizi che richiedono secret. Un Compose preesistente senza intestazione Pilot blocca la scrittura.

Il formato accetta da 1 a 32 servizi con `image` senza tag, una pubblicazione TCP facoltativa per servizio in formato `"8080:80"` e `environment` con riferimenti `NOME: ${NOME}` dichiarati in `secrets`. Ogni immagine deve essere prodotta dalla stessa esecuzione. Per registri privati tutte le immagini devono usare lo stesso registro. Per l’ingresso HTTPS è supportata una sola destinazione proxy con porta pubblicata. Sono supportati anche i mount in `services.<servizio>.volumes` e la sezione globale `volumes`. Gli altri campi Compose, incluse le reti personalizzate, restano esclusi.

### Volumi del deploy

Dichiara i mount in `.pilot/<ambiente>/compose.yml`. Il manifest `pilot.yml` continua a indicare `deploy.compose: compose.yml`. Pilot accetta la sintassi breve e quella estesa di Compose, incluse le opzioni dei driver e i volumi esterni.

```yaml
services:
  backend:
    image: registry.example.org/team/backend
    volumes:
      - ./data:/app/data
      - /mnt/shared:/app/shared:ro
      - cache:/app/cache
      - type: bind
        source: /srv/config
        target: /app/config
        read_only: true
        bind:
          create_host_path: false
volumes:
  cache: {}
```

Con la cartella predefinita e lo stack `bank`, il percorso `./data` indica `/docker/bank/data` sull’host Docker. Il checkout del repository non viene copiato sull’host. Compose risolve i nomi dei volumi nel progetto dello stack. Per riusare un volume esistente usa `external: true` e, se necessario, `name`. I valori dei mount sono letterali e non interpolano le variabili dell’agent.

**Autorizza solo repository fidati.** I bind mount non hanno una lista di percorsi consentiti. Un container può leggere o modificare i file montati secondo i permessi concessi e può ottenere il controllo dell’host. Non inserire credenziali nelle opzioni dei volumi, che compaiono nel Compose salvato. Il deploy automatico accetta anche nuovi mount dal repository. Per questi stack serve un agent con `compose.deploy.v3`. Il rollback non ripristina i dati dei volumi.

Per le monorepo il workflow deve produrre un unico artefatto `pilot-release` contenente `release.json` nel formato seguente. Sostituisci i segnaposto con SHA completo del commit e digest effettivi. Pilot verifica ogni immagine e rifiuta servizi mancanti, inattesi o duplicati.

```json
{
  "run_id": 42,
  "sha": "<commit>",
  "images": [
    {"service": "backend", "image": "registry.example.org/team/bank-api", "digest": "sha256:<digest-api>"},
    {"service": "frontend", "image": "registry.example.org/team/bank-web", "digest": "sha256:<digest-web>"}
  ]
}
```

### Recuperare una build da Gitea

Nel riepilogo di un progetto importato premi **Verifica build su Gitea**. Pilot cerca `pilot-release` fra gli ultimi 50 artefatti restituiti per il ramo e verifica che il workflow configurato abbia completato un push sul commit attuale. Controlla manifest, digest e revisione OCI. La verifica manuale usa il token di lettura del provider Gitea della stessa origine. Per i pacchetti pubblici sullo stesso server può richiedere un token anonimo di sola lettura. Per i pacchetti privati sullo stesso server, se necessario, Pilot scambia il token del provider con un token di pull limitato al pacchetto. Il token del provider non viene trasmesso a registri esterni o agli agent. Per scaricare immagini private Docker sull’host deve avere accesso al registro.

Il recupero registra soltanto release verificate, senza avviare deploy automatici. È disponibile anche con `docker compose exec -T server /pilot-server check-build NOME_PROGETTO`. Le build successive vengono ricevute tramite il webhook. Gitea deve poter raggiungere l’indirizzo di Pilot.

### Credenziali e autorizzazioni

1. In **Impostazioni → Provider → Gitea** usa un token con accesso al repository e ad Actions, `write:repository` e permessi di gestione webhook. Per i pacchetti privati Gitea abilita anche `read:user` e `read:package`. Il server conserva il token del provider nel vault, senza duplicarlo per progetto.
2. In **Impostazioni → Istanza** verifica l’**URL pubblico**. Pilot registra un [webhook Gitea](https://docs.gitea.com/usage/webhooks/) per `push` e `workflow_run` all’indirizzo `<URL pubblico>/api/projects/<nome>/gitea`. La chiave HMAC viene generata internamente e salvata cifrata. Usa un URL HTTPS raggiungibile da Gitea. Su un server remoto `localhost` punta al server Gitea stesso. Il cambio di URL o il salvataggio del provider avvia la sincronizzazione dei progetti importati. Nel riepilogo verifica la data dell’ultimo evento firmato. Se la registrazione fallisce, correggi le impostazioni e premi **Registra webhook** senza ripetere l’importazione. Per i progetti già importati puoi anche eseguire `docker compose exec -T server /pilot-server register-hook NOME_PROGETTO`. I progetti legacy esterni all’importazione mantengono le credenziali dedicate.
3. Nel repository aggiungere i due file seguenti. Il workflow `.gitea/workflows/build.yml` deve pubblicare l’immagine con l’etichetta OCI `org.opencontainers.image.revision` uguale allo SHA completo. Pubblicare l’artefatto v4 `pilot-release` con il solo file `release.json` secondo il [contratto B12.2](docs/ARCHITECTURE.md#b122--identità-della-release). Un esempio funzionante per il lab si trova in [publish.mjs](deploy/lab/runner/publish.mjs).
4. In **Riepilogo** scegliere la release da esaminare oppure aprire **Cronologia** per consultare le ultime 30 esecuzioni. Una modifica della policy del repository richiede una nuova build.
5. In **Secrets** creare o ruotare il valore del progetto. Per riusare un secret già associato allo stack o al servizio di destinazione, selezionarlo accanto alla variabile. In **Autorizzazioni** abilitare la destinazione e, se necessario, le risorse del progetto. Le autorizzazioni sono persistenti. Salvarle non avvia il deploy.
6. **Verifica iniezione** ricontrolla la release, le autorizzazioni e le versioni nel vault. Il server prepara in memoria le variabili `NOME=valore`, senza interpolare né restituire i valori. La verifica non modifica container o file. Durante il deploy Pilot ricontrolla le autorizzazioni e invia le variabili all’agent su mTLS.

Per collaudare anche il passaggio a un container temporaneo senza rete, eseguire `PILOT_TEST_INJECTION_DOCKER=1 make test` con l’immagine locale `node:24-bookworm-slim`. Il test usa un vault temporaneo, un valore sintetico e il client Docker della macchina di sviluppo.

```yaml
# .pilot/production/pilot.yml
version: 1
name: studio
deploy:
  host: harbor
  stack: studio
  compose: compose.yml
  triggers:
    - {event: build.success, workflow: build, branch: main}
secrets:
  API_KEY: secret://studio/api-key
```

```yaml
# .pilot/production/compose.yml
services:
  studio:
    image: registry.example.org/team/studio
    environment:
      API_KEY: ${API_KEY}
```

## Monitoraggio

Aprire **Operazioni → Monitoraggio** sul server reale. Il campionamento continua a browser chiuso. L’editor salva le regole in PostgreSQL. Il pannello **Notifiche** riporta gli ultimi 100 eventi.

- **Servizi** mostra la disponibilità degli ultimi 1, 7 o 30 giorni. Per i servizi associati a una rotta NPM con IP del proxy configurato, Pilot verifica il dominio dalla rete del server ogni 30 secondi. Controlla che il DNS risolva verso l’IP atteso, poi esegue GET su HTTP o HTTPS. Verifica anche il DNS ogni minuto, la porta e la configurazione NPM ogni 30 secondi e il certificato TLS ogni 5 minuti, con avviso negli ultimi 30 giorni di validità.
- **Servizi → dettaglio → Disponibilità → Configura controlli** permette di scegliere percorso (predefinito `/`), codici HTTP (`200-399`), frequenza dell’applicazione (15 s) e del dominio (30 s), timeout (3 s) e soglia (3 errori consecutivi sul dominio). Per un upstream HTTPS puoi selezionare **Ignora il certificato TLS dell’origine**. Pilot mantiene la cifratura e i controlli HTTP, ma non autentica il server di origine. La verifica TLS del dominio pubblico resta attiva. L’eccezione è disattivata per impostazione predefinita e si azzera quando cambi upstream. Le richieste non inviano credenziali e non seguono redirect. Usa un percorso di sola lettura. Pilot interroga direttamente l’applicazione solo se l’inventario NPM recente conferma dominio e destinazione della rotta abilitata. Per i servizi collegati a Docker valuta agent, inventario, stato del container ed eventuale healthcheck ogni 5 secondi.
- **Degradato** segnala una dipendenza in anomalia oppure un errore sul dominio ancora sotto soglia. Raggiunta la soglia, un errore di connessione dà **Offline**, una risposta HTTP inattesa o un certificato non valido dà **Errore**. La disponibilità storica segue la risposta effettiva del dominio fin dal primo errore. La manutenzione sospende i controlli del servizio ed esclude il periodo dallo storico. Senza campioni recenti lo stato è **Sconosciuto**.
- Per i servizi senza pubblicazione tramite Pilot restano disponibili i dati Docker, le verifiche di release e le sonde HEAD esplicitamente autorizzate tramite `PILOT_MONITOR_URLS` (URL esatti separati da virgole). I controlli automatici del dominio non autorizzano riavvii.
- **Monitoraggio** mostra lo stato della manutenzione. Seleziona il nome del servizio per aprirne il dettaglio e scegliere **Attiva manutenzione** o **Termina manutenzione**. Puoi scegliere una durata rapida o inserire da 1 a 10080 minuti. Alla ripresa, il conteggio della durata riparte dal primo campione valido.
  - Un intervento automatico sovrapposto termina indipendentemente dalla finestra manuale.
  - Pilot apre una finestra durante riavvii, arresti e aggiornamenti Docker dei container associati, incluse le dipendenze di rete ricreate, e durante l’applicazione di Compose e il rollback. Ripristina il proxy prima delle verifiche di release. Dopo un arresto, un container rimasto spento viene segnalato. Un guasto imprevisto non apre una finestra.
  - Su un proxy NPM attivo creato da Pilot, con un solo dominio e senza configurazioni personalizzate, i visitatori ricevono la pagina illustrata con HTTP 503, Retry-After di 60 secondi e cache disabilitata. Il DNS resta invariato. Senza proxy gestito la finestra riguarda solo il monitoraggio.
  - Pilot aggiunge alle pagine HTML dei servizi gestiti un piccolo script sullo stesso dominio. OpenResty (verificato con NPM 2.17.1) comunica lo stato via SSE. Le schede aperte mostrano un conto alla rovescia di 10 secondi, configurabile da 0 a 120 nel dialogo di attivazione. La scelta resta valida anche per gli interventi automatici. Il proxy entra subito in manutenzione, quindi le modifiche non salvate possono andare perse. Se la manutenzione finisce durante il conto alla rovescia, l’avviso scompare. Alla riapertura del servizio le schede in manutenzione ricaricano l’URL originale.
  - Il passaggio automatico richiede JavaScript e una pagina caricata dopo l’installazione dello script. Pilot rispetta la Content Security Policy e lascia invariati allegati, risposte non HTML, dati già compressi e pagine con Cache-Control no-transform. Le richieste POST non vengono reinviate. I percorsi /.pilot/maintenance.js e /.pilot/maintenance-events sono riservati sul proxy.
  - Attivazione e ripristino richiedono che Pilot raggiunga NPM. In caso di errore Pilot mostra lo stato nel dettaglio e riprova automaticamente. Le configurazioni personalizzate vengono preservate.
- **Host e traffico** apre lo storico delle ultime due ore. Il selettore del traffico permette di passare dal totale delle interfacce fisiche a una singola interfaccia, incluse quelle virtuali.
- **Regole** supporta servizi, host, container e certificati. L’anteprima mostra il testo dell’avviso. Pilot sostituisce `{service}`, `{host}`, `{container}` o `{domain}` con la risorsa interessata quando scatta la regola. Per esempio, scegliere un host, disco maggiore di 90%, durata 300 secondi e canale Pannello. Un episodio genera un solo allarme e un rientro. I campioni mancanti interrompono la durata e non producono un rientro. I certificati richiedono un inventario NPM verificato da meno di 15 minuti.

Il laboratorio avvia un agent senza console, con il solo socket del daemon Docker dedicato, e controlla `http://gitea:3000` dalla rete interna. L’agent osserva il proprio ambiente containerizzato. Dopo due campioni è possibile selezionare `eth0` nella scheda dell’host.

### Canali opzionali

Per Telegram creare il secret `secret://monitor/telegram` con il token del bot nel vault e impostare `PILOT_TELEGRAM_CHAT_ID` in `.env`. Dopo `make up` scegliere esplicitamente Telegram nella regola. Gli invii includono nome della regola, risorsa, gravità e tipo di evento. Una risposta persa lascia la consegna con esito incerto e non causa una seconda spedizione automatica.

Per estendere la conservazione delle metriche impostare `PILOT_VICTORIAMETRICS_URL` con la base HTTP o HTTPS dell’istanza e rilanciare `make up`. Il server esporta le metriche numeriche disponibili e la disponibilità dei servizi tramite `/api/v1/import/prometheus`. L’interfaccia di Pilot consulta PostgreSQL. Lo storico esteso si consulta in VictoriaMetrics.


### Deploy di Studio

Con `make lab` il servizio `runtime` avvia Docker in un container **privilegiato** dedicato al laboratorio. Non monta il socket Docker dell’host. Solo l’agent condivide il volume del socket. Il runner rimane sulla rete CI. Usare esclusivamente codice e dati di prova fidati. Il setup aggiorna il manifest originale di B12 se corrisponde ancora esattamente alla fixture. In presenza di modifiche confrontare i quattro file con la scheda Manifest.

1. In [Progetti → Studio](http://127.0.0.1:8190/#/deployment/projects/studio/overview) configurare il secret di prova `secret://studio/api-key`. Abilitare destinazione e risorse in **Autorizzazioni**.
2. Scegliere una build verificata, premere **Verifica e distribuisci** e controllare il digest, le versioni dei secret e le differenze dei provider nel dialog. La conferma vale una volta e scade dopo cinque minuti.
3. Seguire l’esito nello storico. Pilot controlla via NPM la risposta HTTPS di `release.pilot.test/api/health` sulla rete interna e ripete la verifica ogni minuto. Il DNS del lab è simulato da Lookalyke. Il servizio di prova originario `studio.pilot.test` rimane indipendente.
4. Per distribuire le prossime build attivare il deploy automatico. Un nuovo push da solo lascia invariata la release. Le build in attesa vengono confrontate per numero di esecuzione e tentativo.

Per un agent esterno servono Docker CLI, il plugin Compose v2 con supporto per `--wait` e l’accesso al socket locale. Per registri privati predisporre l’autenticazione di lettura sul nodo. Il token del connettore resta sul server. L’ambiente del container è accessibile agli amministratori Docker. Il deploy con dominio richiede provider abilitati e risorse gestite già associate al servizio, compreso un certificato valido. Senza dominio il deploy Compose è indipendente dai provider.

Per una migrazione irreversibile impostare `deploy.irreversible: true` nel manifest della release. In caso di errore Pilot richiede un intervento manuale. Un ripristino automatico riguarda l’immagine, le versioni dei secret ancora disponibili e i campi gestiti modificati dalla singola esecuzione. Dati e volumi restano invariati.

## Assistente e MCP

Nel [laboratorio](http://127.0.0.1:8190/#/dashboard) aprire **AI** nell’intestazione. La modalità guidata predefinita usa i dati reali di Pilot senza chiamare modelli esterni. Provare «Qual è l’ultima release sana di Studio?» e «Quali host sono online?». Il selettore riapre una conversazione salvata. Ogni fonte riporta la data dei dati e segnala risultati mancanti, parziali o obsoleti.

Le due funzioni sono indipendenti e disabilitate per impostazione iniziale nell’installazione ordinaria. Configurare il servizio server e ricrearlo dopo le modifiche. La chat è riservata all’amministratore Pilot. Con `PILOT_AI_MODE=copilot` (predefinito) può preparare piani. Per limitare la chat alla diagnosi impostare `PILOT_AI_MODE=observer` e ricreare il server. Le regole automatiche in Monitoraggio sono indipendenti dalla chat.

### Operazioni dalla chat

Chiedere «Prepara un piano per riavviare lo stack studio» a un modello con strumenti. In alternativa `/stack 1 restart studio` prepara direttamente il piano senza inviare la richiesta al modello. Sostituire 1 con l’ID dell’host. Le azioni disponibili sono `start`, `stop` e `restart`.

1. In modalità **Operazioni** controllare destinazione, ordine dei container, possibili interruzioni e scadenza nel messaggio. Premere **Annulla** o **Conferma**.
2. Seguire il job nella conversazione. Il server aggiorna la chat tramite SSE e recupera lo stato alla riapertura. Il job prosegue anche chiudendo la chat.
3. Per avvio e riavvio controllare il risultato HTTP separato. Occorre un servizio associato al container e un controllo della release oppure l’upstream esatto in `PILOT_MONITOR_URLS`. Senza una prova successiva al job Pilot segnala che la raggiungibilità resta da verificare.

La chat può creare record A, AAAA e CNAME nella zona Cloudflare configurata, con gli stessi permessi di scrittura del catalogo. In Lettura chiede di passare a Operazioni. In Operazioni mostra nome, tipo, destinazione, TTL e proxy prima della conferma. In Full Access esegue la richiesta esplicita e rilegge il provider. Per gli IP privati usa solo DNS. Il record è comunque visibile nel DNS pubblico. Il TTL predefinito è automatico.

Il Copilot può anche proporre il riallineamento di un singolo record DNS o di una rotta già gestiti dai provider di laboratorio. Per i deploy seleziona l’ultima build verificata, applica i controlli del progetto e vincola le versioni dei secret. I valori dei secret restano nel vault. Le proposte compaiono in chat, con scadenza di cinque minuti. Per Docker il piano scade dopo dieci minuti.

### Console host

Digita `@` per cercare host, servizi, progetti, stack, container, record DNS, proxy, percorsi, redirect, stream e certificati. Puoi menzionare più risorse nella stessa domanda. Con `/diagnose @` e `/recover @` compaiono solo servizi, con `/console @` e `/stack @` solo host. Pilot verifica i riferimenti al momento dell’invio. Una menzione non concede permessi.

Digita `/` nella chat per aprire il menu dei comandi. Usa le frecce e Tab per completare, Esc per chiudere. Usa `/tools` per elencare le funzioni operative della chat nella modalità corrente. Puoi filtrare per nome o descrizione con `/tools docker` o `/tools DNS`. Questo comando locale non interroga il provider AI.

In Lettura puoi chiedere un controllo immediato HTTP, TLS, DNS o TCP di un servizio pubblicato. Pilot usa le stesse destinazioni e le stesse regole del monitoraggio, senza registrare campioni o azzerare i contatori. Per una porta specifica confronta gli ascolti dell’host con le pubblicazioni Docker. Puoi anche consultare lo storico delle prestazioni, i metadati dei secret, i progetti importati e gli ambienti validi in `.pilot` su un ramo Gitea.

In Operazioni puoi preparare creazione e rimozione di proxy, percorsi, redirect, stream e record DNS statici. Sono disponibili emissione e rinnovo dei certificati DNS-01 e la richiesta di aggiornamento dell’inventario host. Si applicano i controlli del catalogo, inclusi proprietà, conflitti, validità del piano e verifica sul provider. Full Access applica direttamente gli interventi richiesti. Le nuove funzioni della chat non estendono le deleghe MCP.

Sotto il messaggio trovi il modello configurato e il permesso corrente. Ogni nuova chat parte in **Lettura**. Nella stessa scheda, Pilot ricorda il permesso scelto per ciascuna conversazione fino alla fine della sessione. L’assistente può consultare gli strumenti di lettura e chiedere un permesso quando serve. **Operazioni** permette di preparare piani che richiedono la conferma nel messaggio. La console è disponibile esclusivamente in **Full Access**.

Per creare un nuovo stack Compose da chat, indica applicazione e host. In **Full Access** Pilot può usare la console dell’agent se l’account Linux ha accesso a Docker e alla directory di installazione. Per gli stack esistenti restano attivi i piani Docker. Se chiedi anche la pubblicazione HTTPS, Pilot verifica prima il backend e usa la creazione di un servizio con il relativo container. Il servizio gestisce il proxy e il record DNS che crea e utilizza un certificato valido o ne richiede uno quando necessario. Puoi ancora chiedere esplicitamente risorse statiche separate. Se l’applicazione richiede la creazione del primo amministratore, completa la configurazione in un ambiente privato prima di esporla.

Nelle chat con un modello AI, lo strumento `page_title` propone un titolo breve al primo messaggio e lo rivaluta dopo ogni cinque nuovi messaggi dell’utente (1, 6, 11, …). Il titolo cambia solo se cambia l’argomento principale. La verifica usa una richiesta separata conteggiata nei consumi, con il titolo corrente e fino a cinque domande recenti. Se il modello non propone un titolo valido, Pilot mantiene quello attuale o usa un estratto della prima domanda. I comandi gestiti direttamente da Pilot e la modalità guidata non inviano richieste al modello.

Durante una risposta, apri l’indicatore sopra il campo di scrittura per vedere i passaggi in ordine e il tempo trascorso. Se chiudi la chat, il pulsante flottante riapre il dettaglio. In **Analisi della risposta** rimangono gli ultimi 100 passaggi, con etichette sintetiche senza argomenti o output dei comandi.

**Attenzione.** Full Access esegue direttamente le nuove richieste Docker, di ripristino, deploy, DNS e proxy della conversazione. Le proposte precedenti mantengono lo stato originale. La stessa autorizzazione consente al modello di eseguire comandi shell senza ulteriori conferme su **tutti** gli host abilitati, compresi quelli che si collegano durante la conversazione. I comandi possono cancellare dati. Il modello riceve l’output che può contenere informazioni riservate. Il filtro automatico non riconosce tutte le credenziali.

Per abilitare un host installa l’agent aggiornato e avvialo con `--assistant-shell pilot-ai`, indicando un account Linux esistente con i privilegi necessari. Il nome dell’account si configura localmente. Il vecchio flag `--assistant-console` da solo non abilita la shell. L’accesso interattivo umano resta separato. Per verificare la configurazione nel lab usa `/console 2 id -un` se 2 è l’ID di pilot-console-lab. L’ID indica dove eseguire quel comando. La conferma vale per tutti gli host abilitati. Nel lab l’account è `pilot-ai`.

**Console agente** mostra in tempo reale la stessa sessione Bash usata dall’AI. Si apre al primo comando su ciascun host con Bash e un agent che espone `console.shell.pty.v1`. I comandi condividono directory e variabili. La tastiera agisce sull’account dell’AI. Durante un comando di Pilot puoi interromperlo con Ctrl+C. Nascondere il pannello mantiene la shell attiva e occupa il canale console dell’host. Usa `exit` per liberarlo. Gli agent precedenti eseguono ancora comandi singoli senza console condivisa. Con **Revoca** torni in Lettura e cancelli il Full Access memorizzato per quella chat. Chiudendo il pannello, l’intervento in corso prosegue finché la pagina resta connessa. A intervento concluso, se la chat è chiusa, Pilot rilascia la console. Anche passando a un’altra chat rilasci la console. Riaprendo la conversazione in Full Access, Pilot richiede una nuova delega al server in automatico. La delega scade alla fine del login o dopo 90 secondi senza contatto. Le modifiche già applicate restano. Con `/outcome` puoi recuperare l’ultimo resoconto degli interventi della conversazione.

### Chat

Le risposte nuove e quelle salvate supportano Markdown, tabelle e blocchi di codice. OpenAI e Ollama ricevono [istruzioni ed esempi](internal/server/assistant_format.md) per inserire blocchi JSON `avel-ui` nel testo. Pilot mostra lo stato di una risorsa con `StatusPanel`, confronta più risorse con `Card` e `Badge`, segnala problemi con `Alert` e visualizza percentuali con `Progress`. Per provare il confronto chiedere «Confronta gli host in una scheda con un badge per ciascuno».

Il client verifica tipo, campi, toni e dimensioni. I blocchi sconosciuti o non validi rimangono codice leggibile. Le schede rappresentano la risposta del modello e possono contenere errori. Per verificare i dati usare i collegamenti alle fonti aggiunti dal server. Il modello non può creare azioni, caricare immagini o inserire collegamenti attivi.

Per provare OpenAI nel laboratorio impostare `PILOT_AI_ENABLED=1`, `PILOT_AI_PROVIDER=openai` e `PILOT_AI_MODEL` in `deploy/lab/.env`, quindi eseguire `make lab`. Solo con questo provider il server usa una rete privata aggiuntiva e un relay CONNECT limitato a `api.openai.com:443`. La verifica TLS rimane sul server. Creare la chiave di prova nel vault del lab sotto **Deployment → Secrets**, ambito `pilot`, nome `openai`. Non occorre riavviare il server dopo aver salvato la chiave. Per tornare alle risposte locali impostare `PILOT_AI_PROVIDER=guided` e rieseguire `make lab`. Usare un progetto OpenAI di test e dati di laboratorio privi di informazioni riservate.

Impostare `PILOT_AI_ENABLED=1` e scegliere `PILOT_AI_PROVIDER`.

- `guided` usa le risposte locali predefinite, senza modello.
- `ollama` richiede `PILOT_AI_MODEL` e un indirizzo `PILOT_OLLAMA_URL` raggiungibile **dal server**, per esempio `http://ollama:11434` su una rete Docker privata. Pilot verifica le capacità del modello. Senza supporto per gli strumenti, il modello può spiegare la lettura scelta da Pilot.
- `openai` richiede `PILOT_AI_MODEL` compatibile con Responses e function calling. Creare la chiave nel vault con il riferimento riservato `secret://pilot/openai`. Pilot usa l’endpoint ufficiale con `store=false`. Scegliendo questo provider si autorizza l’invio della domanda, di un massimo di tre scambi precedenti e dei risultati filtrati al servizio esterno. Non avviene alcun passaggio automatico da Ollama a OpenAI.

In **Impostazioni → Assistente** puoi configurare i limiti degli interventi. I valori iniziali sono 30 minuti e 100 chiamate agli strumenti per domanda (`PILOT_AI_TIMEOUT_SECONDS` e `PILOT_AI_MAX_CALLS`), 20 MB cumulativi inviati al provider (`PILOT_AI_INPUT_BYTES`) e 16000 token generati per chiamata (`PILOT_AI_OUTPUT_TOKENS`). La console condivisa prevede 5 minuti e 256 KiB per comando. Gli agent precedenti possono applicare limiti inferiori.

Se l’output è troncato Pilot fornisce al modello un estratto, il codice di uscita e indicazioni per restringere la verifica. Blocca la ripetizione del comando identico sullo stesso host durante l’intervento. Sono previsti fino a 5 tentativi per errore consecutivo (`PILOT_AI_RETRIES`), entro i limiti dell’intervento. Per errori temporanei del provider viene ripetuta solo la richiesta al modello. **Interrompi** ferma la richiesta senza annullare eventuali modifiche già applicate. Gli interventi in corso non sopravvivono al riavvio del server.

Il budget mensile OpenAI (`PILOT_AI_MONTHLY_CENTS`, mese UTC) è disattivato con valore zero. Quando esaurisce le chiamate agli strumenti, Pilot chiede al modello di concludere con i dati già raccolti. Se il budget si esaurisce prima della sintesi, la chat conserva le fonti e i codici di uscita dei comandi. Per limitare il costo stimato di ogni domanda OpenAI impostare `PILOT_AI_MAX_CENTS` e i prezzi del modello in centesimi per milione di token `PILOT_AI_INPUT_CENTS_PER_MILLION` e `PILOT_AI_OUTPUT_CENTS_PER_MILLION`. Usare interi positivi, arrotondando i prezzi per eccesso. Prima di ogni chiamata Pilot stima un token per byte più 1024 token di margine e riserva tutta l’uscita massima. Il conteggio effettivo dipende dal provider. Impostare anche i limiti di spesa presso il provider.

La chat conserva domande, risposte e riferimenti in PostgreSQL. `PILOT_AI_RETENTION_DAYS` indica i giorni di inattività prima della scadenza, 30 per impostazione iniziale. La pulizia è oraria. Il filtro riconosce le forme comuni di credenziali, ma non può identificarle tutte. Evitare di incollare dati riservati. L’audit separato conserva metadati delle chiamate agli strumenti.

### MCP con accesso delegato

Pilot agisce come resource server OAuth. Serve un authorization server esterno che gestisca autenticazione, consenso e rilascio dei token di accesso. Esporre Pilot dietro HTTPS, conservare l’header Host originale e limitare l’accesso diretto alla porta HTTP interna. Esempio di configurazione per un singolo client in `.env`:

```dotenv
PILOT_MCP_ENABLED=1
PILOT_MCP_ORIGIN=https://pilot.example.org
PILOT_MCP_ISSUER=https://identity.example.org
PILOT_MCP_PUBLIC_KEY=<chiave pubblica RSA SPKI in DER codificata in base64>
PILOT_MCP_CLIENTS='[{"client_id":"diagnosi","sub":"utente-123","username":"admin","resources":{"hosts:read":["1"],"services:read":["4"],"projects:read":["studio"]}}]'
```

Per ottenere il valore della **chiave pubblica** da un file PEM usare `openssl pkey -pubin -in issuer-public.pem -outform DER | openssl base64 -A`. La chiave privata rimane presso l’emittente. Per ruotare la chiave o revocare una delega aggiornare la configurazione e ricreare il servizio server. Usare token di breve durata. La verifica è locale con una chiave pubblica fissa, senza introspezione o aggiornamento JWKS.

Il client usa `https://pilot.example.org/mcp` con Streamable HTTP, POST JSON-RPC e risposte JSON. Versioni supportate `2025-11-25` e `2025-06-18`. I metadati sono in `/.well-known/oauth-protected-resource/mcp`. Il token Bearer deve essere un JWT di accesso con `typ=at+jwt`, firma RS256, chiave di almeno 2048 bit, `iss`, `aud` contenente l’URL completo di /mcp, `sub`, `client_id`, `iat`, `exp` e `scope` separati da spazi. Se presente, Pilot verifica anche `nbf`. I client browser devono avere la stessa origine.

| Ambito delegato | Risorse ammesse |
| --- | --- |
| `hosts:read`, `network:read`, `docker:read`, `logs:read` | ID host |
| `services:read` | ID servizio |
| `dns:read`, `certs:read`, `proxy:read` | Dominio esatto |
| `projects:read` | Nome progetto |
| `operations:read` | ID operazione dell’utente |
| `docker:plan` | ID host con `docker:read` |
| `dns:plan`, `proxy:plan` | Dominio con il rispettivo permesso di lettura |
| `deploy:plan` | Nome progetto con `projects:read`. Se gestisce un dominio servono anche `dns:plan`, `proxy:plan` e `certs:read` sul dominio |

I client MCP partono in lettura. Aggiungere i permessi di pianificazione sia alla delega sia al token per esporre i relativi strumenti. Esempio di chiamata per preparare un piano senza eseguirlo.

```json
{"name":"stack_plan","arguments":{"resource":"1","action":"docker.restart","container":"","stack":"studio"}}
```

Per un singolo container usare il valore `container_id` di `docker_status` e lasciare `stack` vuoto. Per `proxy_plan`, `dns_plan` e `deploy_plan` passare solo `resource`. La conferma e la delega della console sono escluse dagli strumenti MCP.

Ogni elenco contiene stringhe. Usare `"*"` solo per delegare tutte le risorse dell’ambito. Con `tools/list` il client vede l’intersezione tra delega e token. Per `tools/call` usare per esempio `{"name":"host_status","arguments":{"resource":"1"}}`. Una stringa vuota elenca le risorse autorizzate, con un massimo di 30 risultati e 16 kB di dati. `logs_search` richiede un ID host, `minutes` da 1 a 1440 e `limit` da 1 a 30. Usa l’archivio VictoriaLogs e restituisce orari, gravità e categorie degli eventi, senza messaggi grezzi.

### Scritture sui provider configurati

La configurazione standard parte in lettura. Per abilitare solo le operazioni manuali sulle risorse statiche imposta `PILOT_STATIC_WRITES=1` in `.env` e riavvia con `make up`. Per NPM usa HTTPS. Su una rete privata fidata, un pannello HTTP richiede anche `PILOT_STATIC_NPM_ORIGIN` uguale all’origine esatta configurata. Il token del provider deve avere i permessi necessari. Questo interruttore non abilita le scritture generali.

Per consentire i piani con conferma impostare `PILOT_PROVIDER_WRITES=1` e usare un token limitato alla zona Cloudflare oppure configurare `PILOT_NPM_URL` con l’origine HTTPS dell’API NPM. Pilot verifica la catena TLS di gestione. I controlli delle rotte usano lo stesso hostname sulle porte 80 e 443 con il nome del dominio nel campo Host e in SNI. Il laboratorio usa i propri endpoint isolati.

Per gli stream su NPM 2.17.1 eseguire il feed sul nodo Linux che ospita Docker e NPM, in una directory privata. Impostare `PILOT_NPM_CONTAINER` sul nome del container, `PILOT_INVENTORY_SOCKET` su un path che termina in `/live` in quella directory e avviare `python3 deploy/lab/listeners.py`. Avviare il server con `PILOT_INVENTORY_DIR` impostata sulla directory e `docker compose -f compose.yaml -f deploy/compose.streams.yaml up -d --build`. Il feed espone esclusivamente l’inventario, senza trasferire il socket Docker. NPM ascolta nel proprio namespace e non gestisce il binding su uno specifico IP dell’host. Le pubblicazioni Docker restano a carico dell’amministratore.

Con l’inventario aggiornato, il pulsante di creazione indica il tipo di risorsa selezionato. Controlla l’anteprima e conferma entro cinque minuti. Per rimuovere una risorsa statica aprila e scegli **Elimina sul provider**. Da **Certificati** puoi richiedere un nome esatto o un wildcard come `*.example.org` nella zona configurata. Per i certificati DNS-01 di Pilot puoi anticipare il rinnovo con **Rinnova certificato**. Emissione e rinnovo sono disponibili anche con la sola pubblicazione dei servizi abilitata. In Riconciliazione, quando ci sono almeno due differenze applicabili, **Anteprima di gruppo** mostra le scritture in ordine. Il primo errore interrompe il gruppo e lascia attive le modifiche già verificate.

### Migrare un certificato esterno

Dopo **Prendi in gestione**, il certificato diventa statico e conserva il rinnovo precedente. Per affidare il rinnovo a Pilot, riapri il certificato e seleziona **Migra a DNS-01**. Il piano elenca i proxy interessati ed esclusi. La conferma richiede un certificato separato per lo stesso nome o riutilizza il certificato DNS-01 verificato di Pilot. Pilot aggiorna solo il riferimento TLS dei proxy elencati e conserva il certificato originale in NPM. I proxy disabilitati, condivisi, personalizzati o fuori copertura, gli stream e i redirect mantengono il certificato originale. La migrazione accetta certificati con un solo nome, anche wildcard. Se si interrompe, verifica NPM e riprendi dal certificato originale.

### Notifiche esterne

Ogni regola invia gli eventi al pannello e, a scelta, a un canale esterno. Per Gotify configura `PILOT_GOTIFY_URL` con la base HTTPS e salva il token applicazione in `secret://monitor/gotify`. Per Webhook configura `PILOT_WEBHOOK_URL` con la destinazione HTTPS e salva il token Bearer in `secret://monitor/webhook`. Il POST JSON contiene id, title, message, severity, kind e resource. Usa URL senza credenziali o query. Pilot non segue redirect e non ripete gli invii con esito incerto.

### Destinazioni di deploy

Per importare un altro ambiente usa **Importa o aggiorna ambiente**. Pilot legge le sottocartelle immediate di `.pilot/` sul ramo scelto. I progetti precedenti mantengono i percorsi originali `.pilot/` o `.pilot/targets/<ambiente>/`. Le configurazioni legacy di `PILOT_PROJECTS` restano leggibili per compatibilità.

**Diagnosi in chat**. Il permesso Lettura limita gli strumenti alla consultazione. Copilot può confrontare i campioni HTTP dell’ultima ora, il 95° percentile della latenza e gli allarmi con la cronologia dei deploy. Con una scansione Docker valida può preparare anche l’aggiornamento di una singola immagine. Usa la scheda nel messaggio per controllare dipendenze, digest e interruzioni previste, confermare o annullare. La scheda segue l’esecuzione e distingue lo stato del job dalla verifica HTTP.

Per analizzare un servizio usa `/diagnose 1` sostituendo 1 con l’ID del servizio. Se il container associato è fermo, **Prepara avvio del servizio** propone il piano da esaminare. Puoi usare anche `/recover 1`. Conferma il piano solo dopo aver verificato host, container e impatto. **Approfondisci** rilegge una verifica HTTP negativa o incompleta.

### Ripristino automatico di un servizio

Il ripristino è disabilitato di default e funziona anche senza modello AI. Per abilitarlo su un servizio applicativo sacrificabile, collega il servizio al container Docker locale tramite il suo ID completo. Configura sul server l’URL esatto di controllo in `PILOT_MONITOR_URLS` e la coppia `ID_HOST/ID_CONTAINER` in `PILOT_AUTONOMOUS_TARGETS`. Entrambi accettano liste separate da virgole. Usa un endpoint che supporta HEAD, senza credenziali o query. Escludi Pilot, i suoi componenti e i servizi di accesso amministrativo. Il server si affida alla selezione dell’operatore per identificare questi servizi.

Dopo aver ricreato il server, apri **Monitoraggio → Ripristino** come amministratore. Verifica host e ID completo, scegli da 3 a 10 errori consecutivi, da 15 a 1440 minuti di attesa minima e il canale di notifica. Il pannello è sempre disponibile. Telegram, Gotify e Webhook richiedono la configurazione delle notifiche e il relativo secret.

I campioni devono essere successivi all’autorizzazione, recenti e distanti al massimo 12 secondi fra loro. Contano le mancate risposte e gli errori HTTP 5xx. La manutenzione, un cambio di destinazione e un inventario scaduto bloccano l’invio. **Sospendi** revoca la regola per gli invii futuri. Un comando già consegnato può terminare. La ricreazione del container richiede un nuovo ID autorizzato e una nuova regola.

Pilot richiede la verifica Docker e due controlli HTTP riusciti dopo il riavvio. Dopo 90 secondi senza conferma segnala la disponibilità come incerta. Attende un riscontro positivo e la scadenza dell’intervallo prima di intervenire ancora. La cronologia in Monitoraggio → Ripristino riporta gli ultimi 20 interventi. Le categorie degli eventi host sono disponibili con VictoriaLogs. La correlazione temporale è un indizio da verificare. Un riavvio non è reversibile. Il rollback delle release resta soggetto alle regole del progetto e richiede una release sana compatibile.
