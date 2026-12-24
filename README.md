# Pilot v2

[Architettura](docs/ARCHITECTURE.md) · [Piano operativo](docs/PIANO_OPERATIVO.md) · [OpenAPI](api/openapi/pilot.yaml)

Il setup guidato è disponibile per le nuove installazioni locali. Il [piano per la produzione](docs/PRODUCTION.md) descrive anche le fasi successive.

## Avvio locale

Servono Docker Compose, Go compatibile con `go.mod`, Node.js con npm, Make e OpenSSL. Installare le dipendenze del frontend con accesso al registro di `@avel/ui`. La build web precede la compilazione Go perché il server incorpora `frontend/dist`.

```sh
npm ci --prefix frontend
make up
curl -fsS http://127.0.0.1:8090/api/health
```

Aprire [Pilot](http://127.0.0.1:8090). Per modificare il frontend con aggiornamento automatico eseguire anche `npm run dev --prefix frontend` e aprire [Vite](http://127.0.0.1:5173). Vite inoltra le richieste API alla porta 8090. È possibile cambiare destinazione con `PILOT_API`.

Se manca `.env`, `make up` crea un file privato con una password PostgreSQL casuale. Su un database vuoto senza `PILOT_ADMIN_PASSWORD`, apri il server reale e segui la procedura.

1. Dalla cartella del progetto esegui `make setup-code`. Incolla il codice entro dieci minuti. Rieseguire il comando invalida il codice precedente. Scegli la password di `admin`, scansiona il QR con un’app TOTP e conserva separatamente gli otto codici di recupero monouso. Ogni codice di recupero sostituisce il secondo fattore per un accesso.
2. Apri i provider che vuoi collegare oppure rimanda.
   - **Cloudflare** richiede il nome della zona DNS (es. `example.com`) e il token API con Zone Read e DNS Read sulla zona indicata.
   - **Nginx Proxy Manager** richiede l’URL del pannello se non è già configurato, email e password. Pilot salva nel vault solo il token ricevuto. Alla scadenza ripeti l’accesso.
   - **Gitea** richiede URL e token di lettura. Configura i singoli progetti separatamente.
3. In **Agent** inserisci l’indirizzo gRPC raggiungibile dagli host, scegli le opzioni e premi **Genera comando**. Copia il comando in Bash sull’host con `pilot-agent` installato. Lo stesso flusso vale per la macchina che ospita Pilot. Attendi **Connesso** per continuare oppure scegli **Aggiungi host**.
4. Conferma nome, URL e fuso orario. Aggiungi eventuali servizi e canali. Solo **Invia prova** invia una notifica di test. Le sonde HTTP richiedono ancora l’elenco autorizzato `PILOT_MONITOR_URLS`.
5. Imposta l’assistente facoltativo in lettura o rimanda. La verifica del modello interroga solo i metadati.
6. Rivedi il riepilogo e scegli **Apri dashboard**. Le integrazioni restano disponibili in **Operazioni → Impostazioni**.

Dopo la creazione di `admin` puoi uscire e riprendere dal passo salvato. Le installazioni già inizializzate conservano il login precedente. Per l’avvio non interattivo su un database nuovo, impostare esplicitamente `PILOT_ADMIN_PASSWORD` crea l’account legacy e salta il wizard. Cambiare la variabile in seguito lascia invariata la password salvata.

- **Server reale** passa alla demo, **Demo locale** torna al server. La scelta vale per la scheda corrente. Il file HTML offline resta in modalità demo.
- La sessione dura 12 ore. Esci e il ritorno alla demo richiedono la revoca al server e rimuovono il token locale. Se il server è irraggiungibile il token può restare valido sul server fino alla scadenza.
- La versione reale mostra agent, rete, host e Docker e permette di confermare operazioni sui container. I dati demo rimangono separati.

`make up` ricompila frontend e server e aggiorna i container. `docker compose down` ferma il progetto mantenendo il volume PostgreSQL. Il server è pubblicato solo su loopback. Questa configurazione HTTP è destinata allo sviluppo locale.

## Collaudo

`make test` compila il progetto, esegue i test Go su un PostgreSQL temporaneo isolato e avvia i test del frontend. Il test di integrazione verifica anche doppia inizializzazione, credenziali errate, scadenza e revoca delle sessioni.

## Pubblicazione dei servizi esterni

In **Infrastruttura → Servizi** scegli **Nuovo servizio → Destinazione esterna**. Dopo il salvataggio Pilot prepara il proxy NPM e il record Cloudflare. **Solo catalogo** lascia il servizio salvato senza pubblicarlo. **Conferma DNS e proxy** applica il piano entro cinque minuti. Per un servizio già salvato usa **Configura DNS e proxy** nel dettaglio.

- Per abilitare solo questa operazione imposta `PILOT_SERVICE_PUBLISH_ORIGIN` sull’origine esatta del pannello NPM configurato, ad esempio `https://proxy.example.com`, e ricrea il server. Per HTTP usa esclusivamente una rete fidata. Le scritture generali restano soggette a `PILOT_PROVIDER_WRITES`. Servono permessi di creazione dei proxy in NPM e di modifica dei record DNS nella zona Cloudflare.
- Verifica la destinazione proposta. Il record A, AAAA o CNAME punta all’host del pannello NPM senza la porta, in modalità Solo DNS. Usa questo flusso quando il proxy riceve il traffico web su quello stesso host. Un IP privato richiede connettività alla rete privata. TLS richiede un certificato NPM valido per il dominio, anche wildcard di un livello.
- Pilot verifica prima i conflitti, crea il proxy, poi crea il DNS e associa le risorse. Una risorsa esterna identica viene verificata e resta esterna. Una risorsa statica in conflitto blocca la pubblicazione. Se il secondo passaggio fallisce, il proxy può essere già raggiungibile. Controlla l’esito e ricalcola il piano. La rimozione dal catalogo non cancella le risorse remote.
- Da terminale locale, `docker compose exec -T server /pilot-server publish-service ID_SERVIZIO` prepara l’anteprima. Ripetere il comando aggiungendo l’identificativo del piano conferma l’operazione come amministratore.

## Collegare un agent

1. Installa il binario aggiornato nel PATH di ciascun host Linux. Ad esempio, dopo aver copiato il binario prodotto da `make build`, usa `install -Dm755 deploy/pilot-agent ~/.local/bin/pilot-agent` se `~/.local/bin` è nel PATH.
2. In Compose la porta gRPC 8091 resta su loopback per impostazione predefinita. Per raggiungerla dalla rete di gestione, imposta `PILOT_AGENT_BIND_IP` in `.env` sull’IP privato del server e riesegui `make up`, oppure usa un tunnel. Non esporre la porta su Internet.
3. Dal setup, dalle impostazioni o dalla dashboard scegli l’indirizzo gRPC con porta e le opzioni. Copia il comando generato in Bash sull’host. Il token monouso scade dopo dieci minuti. La sintassi `<<<` lo passa su stdin, ma la cronologia della shell può conservare il comando. Proteggila. Chiudere il pannello non revoca un invito.
4. L’agent resta in primo piano e invia il nome host automaticamente. L’IP è quello visto dal server e può riflettere NAT o tunnel. Senza accesso al socket Docker l’agent continua a raccogliere le metriche dell’host.
5. Per interromperlo usa Ctrl+C. Per riconnetterti esegui `pilot-agent --server pilot.example.com:8091` dalla stessa directory, con il tuo indirizzo e le opzioni già selezionate, omettendo la registrazione e il token. Proteggi `.pilot-agent/identity.json` o il file selezionato con `--identity`. Ogni host deve avere un’identità distinta.

Il codice contiene l’impronta SHA-256 della CA e il token. Prima di inviare il token, l’agent verifica l’impronta e il certificato TLS del server. La connessione operativa usa anche il certificato individuale dell’agent. Il volume Docker `agentca` conserva la CA privata e va preservato insieme a `pgdata`. I certificati degli agent durano un anno. Rinnovo automatico, revoca da interfaccia e installazione come servizio non sono inclusi in B02.

Il [protocollo v1](api/proto/agent.proto) trasporta anche gli snapshot B03. Gli agent B02 possono continuare a inviare il solo heartbeat. I file Go generati sono inclusi nel progetto. Per rigenerarli con `protoc`, `protoc-gen-go` e `protoc-gen-go-grpc` nel PATH usare il comando seguente.

```sh
protoc --go_out=paths=source_relative:. --go-grpc_out=paths=source_relative:. api/proto/agent.proto
```

## Inventario

Dalla panoramica reale selezionare il nome dell’host oppure aprire **Infrastruttura → Rete** e **Infrastruttura → Docker**. Le viste si aggiornano ogni 15 secondi quando la scheda è visibile. L’agent invia un campione ogni 10 secondi. Il grafico del traffico e la CPU dei container richiedono due letture. Lo storico dell’host copre due ore.

L’agent Linux legge le interfacce locali, i contatori di rete, le informazioni di sistema e l’uso della partizione radice. Per Docker interroga con GET il socket Unix `/var/run/docker.sock`. L’accesso al socket è privilegiato anche quando il client esegue solo letture. Il server non monta il socket. Sono esclusi variabili d’ambiente, comandi, log degli healthcheck e label diverse da progetto e servizio Compose. Le ispezioni comprendono percorsi dei mount e indirizzi di rete.

Se la lista Docker non è leggibile, Pilot segnala l’indisponibilità e conserva l’ultimo elenco valido con la sua data. Una risposta valida vuota invece svuota l’elenco. Le statistiche e le ispezioni individuali sono facoltative. Il limite corrente è di 3 MiB per l’inventario Docker filtrato.

## Piani e job

Sul server reale aprire **Operazioni → Piani e job**, scegliere un host online e premere **Prepara piano**. La prima operazione disponibile, `host.inventory.check`, confronta l’identità dell’agent, l’indirizzo e le interfacce con un campione ricevuto dopo la conferma. La verifica registra l’esito in Pilot senza impartire comandi all’host.

- Il piano è immutabile e scade dopo dieci minuti. Prepararne uno nuovo se cambia lo stato di partenza. La conferma richiede la versione completa del piano e una sessione amministrativa valida.
- Pilot accoda un solo job River per piano e consente una sola verifica attiva per host. Il job continua anche chiudendo il browser. Un piano in attesa può essere annullato, così come un job fino alla registrazione della verifica.
- Il worker attende fino a 25 secondi per tentativo, con tre tentativi al massimo. Dopo un’interruzione controlla prima se l’esito è già registrato. La cronologia mostra l’autore e l’avanzamento delle ultime 50 operazioni dell’utente.
- Il server applica le migrazioni River all’avvio dopo le migrazioni applicative. River usa lo stesso PostgreSQL e gira nel processo di Pilot. I test di integrazione creano e rimuovono schemi isolati nel database temporaneo.

## Rilevamento automatico delle reti

Nella modalità reale, **Infrastruttura → Rete** mostra automaticamente le reti IPv4 attive su Ethernet, Wi-Fi, VPN, tunnel, VLAN e bond. **Filtri** consente di abilitare IPv6, adattatori inattivi e virtuali, correggere la classificazione di un’interfaccia o nasconderla. Le preferenze valgono per il browser corrente. Le interfacce senza indirizzo rimangono consultabili nella classificazione. Gli indirizzi link-local, multicast e non specificati sono esclusi dalla mappa.

L’agent Linux dalla versione 0.3.1 legge il tipo di collegamento e le rotte tramite Netlink. Le destinazioni unicast dei tunnel sono mostrate nel dettaglio della rete, separate dagli indirizzi locali. Lo stato attivo indica lo stato dell’interfaccia. La raggiungibilità del peer VPN non viene verificata. I bridge Docker sono riconosciuti tramite tipo e convenzioni di nome. Per un bridge con nome personalizzato si può scegliere la categoria manualmente.

Pilot separa le reti rilevate per host, interfaccia e prefisso. Per le VPN raggruppa gli indirizzi del tunnel per famiglia IP. Gli host che condividono un CIDR rimangono distinti finché non vengono associati esplicitamente con **Personalizza rete**. Le preferenze di visibilità non modificano l’inventario raccolto dall’agent.

## Deployment → Secrets

Sul server reale, accedere come amministratore e scegliere **Nuovo secret**. Ambito e nome formano il riferimento pubblico, ad esempio `secret://studio/database`. Usare soltanto il campo **Valore** per i dati sensibili. Il valore viene trasmesso al server e non è rileggibile dal browser. Mantenere l’accesso HTTP su loopback e usare HTTPS prima di esporre Pilot in rete.

Con **Associa** scegliere un ambiente Docker, uno stack Compose o un suo servizio e la variabile richiesta. Sono selezionabili le destinazioni dell’inventario recente. **Ruota** sostituisce il valore e incrementa la versione lasciando intatte le associazioni. La modifica di un’associazione incrementa la revisione usata per prevenire scritture concorrenti. Per eliminare un secret scollegarlo prima da ogni destinazione.

B05 registra le associazioni in Pilot. I container in esecuzione restano invariati. Pilot applica le variabili alla release confermata durante il deploy. L’archivio della demo resta locale e separato.

### Chiave dell’archivio

Al primo avvio il server genera una chiave di 32 byte in `/state/secrets.key` nel volume Docker `agentca`, con permessi 0600. PostgreSQL conserva l’impronta della chiave, i metadati e i valori cifrati con AES-256-GCM. **Conservare una copia protetta della chiave separatamente dal backup di PostgreSQL.** Se la chiave viene persa i valori diventano irrecuperabili. Il server rifiuta l’avvio se un archivio già inizializzato non trova la propria chiave. Non usare `docker compose down -v` per un normale riavvio.

## Comandi Docker e reti condivise

Aggiornare l’agent alla versione 0.6.0 mantenendo il file di identità. L’agent dichiara `docker.control.v1` e riceve i comandi tramite lo stream mTLS. Le operazioni richiedono l’accesso in scrittura al socket Docker locale. Il server non riceve accesso diretto al socket.

Da **Docker** aprire un container o uno stack Compose e scegliere **Avvia**, **Arresta** o **Riavvia**. Controllare i nomi e gli ID in **Operazioni → Piani e job**. La conferma riguarda solo i container elencati. L’avvio include i container creati o arrestati, l’arresto e il riavvio quelli in esecuzione. Il piano agisce sui container esistenti senza ricrearli o applicare secret.

L’annullamento è disponibile fino al primo invio. Pilot controlla nuovamente lo stato prima di ciascun comando e interrompe la sequenza al primo errore. I passi già completati restano applicati. Se manca la risposta entro 45 secondi, controllare lo stato prima di preparare un altro piano. Il comando inviato non viene ripetuto automaticamente.

**Rete → Reti condivise** mostra il proprietario del namespace, gli utilizzatori anche di altri stack, le pubblicazioni e i socket dell’host. Un bridge comune non crea questa dipendenza. Il riavvio del proprietario richiede prima l’arresto degli utilizzatori. Per un arresto di stack, gli utilizzatori inclusi vengono fermati prima del proprietario. Quelli attivi esterni bloccano l’operazione. Per riattivare il gruppo avviare prima il proprietario e attendere un healthcheck Docker `healthy`. L’healthcheck non costituisce una verifica indipendente del tunnel VPN.

## Log in diretta

Con l’agent 0.7.0 aprire **Operazioni → Log** oppure seguire il collegamento dal dettaglio di un host o container. Il journal richiede Linux, `journalctl` e i permessi di lettura dell’utente dell’agent. Per Docker occorrono il socket locale e un driver che consenta di leggere i log. Le sorgenti disponibili dipendono dall’inventario. **Riconnetti** aggiorna anche l’elenco dei container.

La vista unisce gli ultimi 100 messaggi delle sorgenti selezionate, poi segue quelli nuovi. I filtri per host, sorgente e servizio Compose agiscono sul flusso. Testo e livello filtrano le 500 righe più recenti nel browser. **Pausa** congela la vista e la ricezione continua. Dopo un’interruzione il browser si riconnette e scarta le ripetizioni. Messaggi usciti dalla finestra di recupero possono andare persi.

L’agent usa un canale gRPC mTLS indipendente dai comandi. Il browser riceve SSE con token di sessione nell’header Authorization. Pilot ricontrolla la sessione ogni due secondi. I proxy devono consentire risposte senza buffering. Senza archivio, l’ultima disconnessione libera i buffer e ferma le letture delle sorgenti. Nessuna riga di log viene salvata in PostgreSQL.

### Storico opzionale con VictoriaLogs

Per attivarlo impostare `PILOT_VICTORIALOGS_URL` con l’URL base di un’istanza dedicata e raggiungibile dal server, poi eseguire `make up`. Lasciare la variabile vuota per disabilitarlo. Con lo storico abilitato Pilot raccoglie i nuovi messaggi anche a browser chiuso. Non importa retroattivamente il contenuto dei file. Il pulsante **Storico 24 ore** richiede fino a 500 righe dalle sorgenti attuali. La conservazione dipende da VictoriaLogs. L’invio è asincrono e può perdere messaggi se la coda si riempie o l’archivio non risponde.

Le righe sono limitate a circa 4 KiB. L’agent oscura alcuni formati comuni di password, token, cookie e credenziali negli URL. Il filtro non può riconoscere ogni dato sensibile. Evitare di scrivere segreti nei log applicativi e proteggere l’accesso all’archivio.

## Console Linux dell’host

Pilot è uno strumento di amministrazione per una rete privata. Non esporlo su Internet. Aprire il frontend da localhost oppure tramite HTTPS nella rete di gestione. Il proxy deve supportare WebSocket su `/api/console/` e preservare l’header Host.

L’agent 0.7.1 offre la console solo se avviato con `--console`. Per un host già registrato riavviare l’agent conservando la stessa identità e gli eventuali parametri `--server` e `--identity`.

```sh
pilot-agent --server pilot.example.com:8091 --console
```

Da **Rete** o **Docker** aprire il dettaglio dell’host e premere **Console**. CPU e RAM mostrano gli ultimi 15 minuti. L’aggiornamento delle metriche mantiene la sessione interattiva. Con un agent non privilegiato il terminale indica l’account locale dell’agent e usa `su --login`. Al prompt Password inserire la password Linux di quell’account. Se l’agent gira come root, il programma di sistema `login` richiede il nome utente e applica l’autenticazione locale. Sono necessari un PTY e il programma di accesso del sistema. Non serve un demone SSH.

Una sola sessione per host. **Disconnetti**, l’uscita dalla vista e la revoca della sessione amministrativa chiudono il collegamento. Il limite è di 15 minuti senza input e un’ora complessiva. La riconnessione è manuale e apre una nuova sessione. Per disabilitare la funzione riavviare l’agent senza il flag. In demo la console simula solo i comandi elencati da `help`.

## Aggiornamenti Docker

Con l’agent 0.8.0 aprire **Operazioni → Aggiornamenti** e premere **Verifica di nuovo**. La scansione contatta i registri attraverso Docker e confronta i digest dello stesso tag. I risultati durano 15 minuti. Le immagini fissate a digest e i registri che richiedono credenziali non sono aggiornabili da questa vista.

Selezionare i container attivi, controllare il piano e confermare. Pilot attende la nuova ispezione di ciascun container prima di passare al successivo. Tenere aperta la pagina durante la sequenza. I job confermati sono consultabili in **Piani e job**. Aggiornare in due passaggi distinti l’immagine di un proprietario di rete e quelle dei suoi dipendenti.

La ricreazione riprende la configurazione corrente di Docker. Non rilegge i file Compose e non applica nuovi secret. I dati nello strato scrivibile del container vengono persi alla sostituzione. Usare volumi nominati o bind mount per i dati persistenti. Configurazioni con volumi anonimi, IP statici, rimozione automatica o volumi ereditati vengono bloccate. Se il job si interrompe controllare i container e le eventuali copie arrestate `pilot-old-…` prima di intervenire. Per Gluetun mantenere attivo il controllo di salute della VPN. L’agent verifica anche la presenza del tunnel e il collegamento al nuovo namespace.

## Servizi e provider

Da **Infrastruttura → Servizi** registrare un dominio, un upstream HTTP o HTTPS e, se necessario, un container Docker. Una porta TCP pubblicata in Docker permette di precompilare il servizio. Il dettaglio mostra il container, il collegamento ai log e il numero di risorse associate. «Container attivo» descrive lo stato Docker. La disponibilità applicativa si consulta in Monitoraggio.

1. In **Risorse → Provider** scegliere **Collega** per aprire il modulo del provider. Per Cloudflare inserire il nome della zona, per esempio `example.com`, e il token API con permessi **Zone Read** e **DNS Read**. Pilot cerca il nome esatto e conserva l’ID per le letture successive.
2. Per Nginx Proxy Manager inserire l’URL del pannello senza `/api`, email e password. Sono accettati HTTP e HTTPS. Su HTTP le credenziali viaggiano in chiaro. Pilot conserva nel vault solo il token ricevuto dal pannello. Alla scadenza ripetere l’accesso. Le scritture generali sui proxy richiedono HTTPS. La pubblicazione dei servizi esterni può usare il pannello HTTP autorizzato esplicitamente.
3. Premere **Verifica** sul provider. La lettura è manuale. Un inventario scaduto dopo 15 minuti, un token ruotato o una lettura fallita lasciano lo stato sconosciuto. La dashboard continua a mostrare le altre fonti.
4. Da **Risorse** scegli record DNS, proxy, percorsi, redirect, stream TCP/UDP o certificati. Gli elementi creati a mano in Pilot sono **Statici**, quelli creati dal servizio sono **Gestiti** e gli elementi preesistenti sul provider sono **Esterni**. La provenienza è automatica. Solo le risorse statiche consentono interventi manuali. Un percorso richiede un proxy statico. Per le gestite apri il servizio associato. Per le esterne usa il pannello del provider.

Pilot supporta una zona Cloudflare e un’istanza Nginx Proxy Manager. Per cambiare zona o destinazione scollegare il provider e configurarlo nuovamente. Lo scollegamento elimina anche le associazioni locali di quel provider. La rotazione del secret le conserva.

### Laboratorio locale dei provider

Su Linux, con Docker locale, Compose, OpenSSL, Python 3, iproute2 e le dipendenze di sviluppo installate, eseguire `make lab`. Il progetto Compose `pilot-lab` usa un database, un vault e volumi separati. Le password vengono generate in `deploy/lab/.env` al primo avvio. Conservare il file insieme ai volumi e usare solo dati di prova.

| Interfaccia | Accesso |
| --- | --- |
| [Pilot · Provider](http://127.0.0.1:8190/#/providers) | `admin` e password `LAB_ADMIN` |
| [Nginx Proxy Manager](http://127.0.0.1:8181) | `admin@pilot.test` e password `LAB_NPM` |
| [Gitea · pilotlab/studio](http://127.0.0.1:8191/pilotlab/studio) | `pilotlab` e password `LAB_GITEA` |
| [Lookalyke](http://127.0.0.1:4100) | Al primo accesso creare un account locale. Usare il sandbox `main`. |

Il server compilato con il tag `pilotlab` usa l’API Cloudflare simulata da [Lookalyke](https://lookalyke.dev/docs/services/cloudflare/). Nginx Proxy Manager gira nel container ufficiale. I servizi sono su una rete Docker interna. Solo il gateway pubblica le quattro interfacce su loopback. Non vengono pubblicate le porte proxy 80 e 443. Il laboratorio non modifica il DNS pubblico e non può emettere certificati Let's Encrypt.

`make lab` rende accessibile Pilot solo dopo aver verificato entrambi i provider e sincronizzato gli inventari. Lo script di avvio configura i secret, la zona `pilot.test`, quattro record DNS, i proxy Studio, Studio Release e Gitea, due percorsi, un redirect e due stream. Dopo una modifica nei pannelli locali, premere **Verifica** in Pilot per aggiornare l’inventario. Ripetere `make lab` per rinnovare il token NPM scaduto e ripristinare gli esempi mancanti. `make lab-stop` arresta il laboratorio conservando i volumi.

### Confrontare gli inventari

In **Risorse → Riconciliazione** premere **Verifica inventari** per rileggere i provider. Il confronto include solo risorse statiche o associate a un servizio. Per una prova crea un record statico in laboratorio, apri **Modifica** e salva un nuovo valore atteso. In **Riconciliazione** verifica la differenza e conferma l’eventuale applicazione sul provider.

I proxy gestiti ereditano dal servizio destinazione, TLS e WebSocket. Per i certificati viene verificata la presenza dell’associazione nell’inventario. I record DNS gestiti conservano come riferimento i dati della prima associazione. Il salvataggio aggiorna solo il valore atteso in Pilot. Per applicare le differenze nella versione standard abilitare le [scritture sui provider](#scritture-sui-provider-configurati).

### Applicare una modifica nel laboratorio

Con `make lab` il setup genera un certificato autofirmato per `studio.pilot.test` e lo carica in NPM se manca o è scaduto. Il certificato resta nel laboratorio. Per provare HTTPS, impostare il proxy di Studio come **Statico**, aprire **Risorse → Riconciliazione**, premere **Modifica**, selezionare **TLS con certificato locale** e salvare. Per DNS si può usare l’esempio precedente.

Premere **Anteprima** per rileggere il provider. Controllare le differenze e premere **Conferma e applica** entro cinque minuti. Ogni piano riguarda una sola risorsa esistente e può essere confermato una sola volta. Un’altra verifica dell’inventario invalida il piano. Le modifiche alla radice dei proxy con più domini o direttive avanzate e i cambiamenti DNS diversi dal valore A, AAAA o CNAME sono esclusi da questo flusso.

Pilot rilegge l’inventario dopo la scrittura. Per i proxy verifica anche Nginx e invia una richiesta HEAD interna alla radice del dominio, senza seguire redirect. Per HTTPS controlla il nome e il certificato. Una risposta 4xx indica che il proxy risponde, senza attestare la salute dell’applicazione. In caso di errore del controllo proxy Pilot tenta di ripristinare i campi modificati se conservano i valori appena scritti. Se l’esito rimane incerto, controllare il pannello del provider prima di riprovare.

### Studio e Git nel laboratorio

In **Risorse → Percorsi**, **Redirect** e **Stream TCP/UDP** si consultano le regole NPM. In **Riconciliazione** si modificano i valori statici e si confermano le differenze. Il laboratorio prepara questi casi.

- **Studio** ha due percorsi con header personalizzati. Cambiare `/api/` da `http://studio:9000` a `http://studio:9001` lascia invariati la radice e `/assets/`. Pilot rilegge l’intero elenco e controlla la porta che ha risposto.
- **www.pilot.test** risponde con un redirect 302 verso Studio. Si possono cambiare destinazione, codice e conservazione di percorso e query. NPM gestisce questi ultimi con un’unica opzione. Pilot verifica la risposta senza seguire la destinazione.
- **UDP** inoltra da `npm:19000` a `studio:9000`. La porta 9001 offre una seconda destinazione di prova. Il controllo invia un datagramma e identifica la porta dalla risposta.
- **Gitea** è nel catalogo con DNS, proxy HTTPS, certificato e stream Git SSH interno `npm:2222 → gitea:2222`. La pagina **Provider** mostra separatamente l’esito HTTPS, il banner SSH e il commit verificato. L’accesso dal browser usa il gateway HTTP locale sulla porta 8191. Le porte 22 e 2222 non sono pubblicate sull’host.

Il comando `node --env-file=deploy/lab/.env deploy/lab/check.mjs` collauda le regole iniziali dopo `make lab`. Usa un laboratorio senza modifiche concorrenti. Il test modifica temporaneamente le fixture, le riporta ai valori iniziali e provoca un errore controllato per verificare il ripristino.

In [Deployment → Progetti](http://127.0.0.1:8190/#/deployment/projects) il lab mostra l’ultimo push distinto di Studio, lo SHA verificato, i permessi e l’esito del controllo sui file. Su un progetto nuovo il setup aggiunge i quattro file in `.pilot/` su `main`. Il riferimento `secret://studio/api-key` può risultare mancante. Il setup lascia a chi gestisce il lab la scelta del valore.

Gitea conserva il repository di prova nei volumi del lab. Il primo avvio crea un commit su `main`. Il webhook firmato usa la chiave `LAB_HOOK`. Le API interne viaggiano in HTTP sulla rete Docker isolata. Usare esclusivamente dati di prova. Il runner dedicato a Studio pubblica un’immagine nel registro interno e un artefatto Gitea Actions. Un push da solo non autorizza un deployment.

## Deployment → Progetti

In **Deployment → Progetti → Nuovo progetto** indicare repository HTTPS, ID Gitea, ramo, workflow, destinazione e immagine. Inserire solo i nomi delle variabili richieste. Pilot genera riferimenti nell’ambito del progetto e conserva la configurazione in PostgreSQL. Il progetto parte con il deploy disabilitato. La scheda **Manifest** mostra i file attesi e, per la release selezionata, il Compose con il digest verificato.

Il server standard accetta anche `PILOT_PROJECTS`, un array JSON di repository autorizzati che ha precedenza sui progetti omonimi definiti nel pannello. Per esempio, nel file `.env` di Compose si può aggiungere questa riga e ricreare il servizio server.

```dotenv
PILOT_PROJECTS='[{"name":"studio","origin":"https://git.example.org","repo":"team/studio","repo_id":13,"branch":"main","workflow":"build","host":"harbor","stack":"studio","service":"studio","image":"registry.example.org/team/studio","secrets":{"API_KEY":"secret://studio/api-key"}}]'
```

1. In **Deployment → Secrets** creare `secret://git-studio/hook` con una chiave casuale di almeno 32 byte e `secret://git-studio/reader` con un token Gitea di sola lettura per il repository e Actions. Usare il nome del progetto al posto di `studio`. Per un registro con autenticazione Bearer impostare `"private_registry":true` e creare `secret://git-studio/registry`. Mantenere separati i secret applicativi.
2. In Gitea configurare il webhook JSON verso `https://<pilot>/api/projects/studio/gitea` per `push` e `workflow_run`, con la stessa chiave del riferimento `hook`. Usare un ramo protetto e limitare le modifiche al workflow e al runner a utenti fidati. Il connettore è collaudato con Gitea 1.25.5.
3. Nel repository aggiungere i due file seguenti. Il workflow `.gitea/workflows/build.yml` deve pubblicare l’immagine con l’etichetta OCI `org.opencontainers.image.revision` uguale allo SHA completo. Pubblicare l’artefatto v4 `pilot-release` con il solo file `release.json` secondo il [contratto B12.2](docs/ARCHITECTURE.md#b122--identità-della-release). Un esempio funzionante per il lab si trova in [publish.mjs](deploy/lab/runner/publish.mjs).
4. In **Riepilogo** scegliere la release da esaminare oppure aprire **Cronologia** per consultare le ultime 30 esecuzioni. Una modifica della policy del repository richiede una nuova build.
5. In **Secrets** creare o ruotare il valore del progetto. Per riusare un secret già associato allo stack o al servizio di destinazione, selezionarlo accanto alla variabile. In **Autorizzazioni** abilitare la destinazione e, se necessario, le risorse del progetto. Le autorizzazioni sono persistenti. Salvarle non avvia il deploy.
6. **Verifica iniezione** ricontrolla la release, le autorizzazioni e le versioni nel vault. Il server prepara in memoria le variabili `NOME=valore`, senza interpolare né restituire i valori. La verifica non modifica container o file. Durante il deploy Pilot ricontrolla le autorizzazioni e invia le variabili all’agent su mTLS.

Per collaudare anche il passaggio a un container temporaneo senza rete, eseguire `PILOT_TEST_INJECTION_DOCKER=1 make test` con l’immagine locale `node:24-bookworm-slim`. Il test usa un vault temporaneo, un valore sintetico e il client Docker della macchina di sviluppo.

```yaml
# .pilot/pilot.yml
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
# .pilot/compose.yml
services:
  studio:
    image: registry.example.org/team/studio
    environment:
      API_KEY: ${API_KEY}
```

## Monitoraggio

Aprire **Operazioni → Monitoraggio** sul server reale. Il campionamento continua a browser chiuso. L’editor salva le regole in PostgreSQL. Il pannello **Notifiche** riporta gli ultimi 100 eventi. La demo conserva le proprie regole locali.

- **Servizi** mostra la disponibilità degli ultimi 1, 7 o 30 giorni. I servizi associati a Docker usano lo stato del container. Per configurare un controllo HTTP attivo aggiungere l’indirizzo esatto dell’upstream a `PILOT_MONITOR_URLS` in `.env` e rilanciare `make up`. Separare gli indirizzi con una virgola. Il server invia HEAD senza credenziali, considera valide le risposte 2xx e 3xx e non segue redirect. Un servizio senza sorgente affidabile resta da verificare.
- **Manutenzione** apre una finestra di Pilot per scegliere una durata rapida o inserire da 1 a 10080 minuti. È possibile terminarla in anticipo. Alla ripresa, il conteggio della durata riparte dal primo campione valido.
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

Le due funzioni sono indipendenti e disabilitate per impostazione iniziale nell’installazione ordinaria. Configurare il servizio server e ricrearlo dopo le modifiche. La chat è riservata all’amministratore Pilot. Con `PILOT_AI_MODE=copilot` (predefinito) può preparare piani. Per limitare la chat alla diagnosi impostare `PILOT_AI_MODE=observer` e ricreare il server. Le regole automatiche in Operations sono indipendenti dalla chat.

### Operazioni dalla chat

Chiedere «Prepara un piano per riavviare lo stack studio» a un modello con strumenti. In alternativa `/stack 1 restart studio` prepara direttamente il piano senza inviare la richiesta al modello. Sostituire 1 con l’ID dell’host. Le azioni disponibili sono `start`, `stop` e `restart`.

1. Seguire il link generato da Pilot verso **Operations**. Controllare host, stato, ordine dei container, possibili interruzioni e scadenza. Rifiutare con **Annulla piano** oppure premere **Conferma piano**. Una risposta in chat non conferma mai il piano.
2. Tornare alla conversazione per seguire il job. Il server aggiorna la chat tramite SSE e recupera lo stato alla riapertura. Il job prosegue anche chiudendo la chat.
3. Per avvio e riavvio controllare il risultato HTTP separato. Occorre un servizio associato al container e un controllo della release oppure l’upstream esatto in `PILOT_MONITOR_URLS`. Senza una prova successiva al job Pilot segnala che la raggiungibilità resta da verificare.

Il Copilot può anche proporre il riallineamento di un singolo record DNS o di una rotta già gestiti dai provider di laboratorio. Per i deploy seleziona l’ultima build verificata, applica i controlli del progetto e vincola le versioni dei secret. I valori dei secret restano nel vault. Le proposte compaiono in Operations, con scadenza di cinque minuti. Per Docker il piano scade dopo dieci minuti.

### Console host

Sotto il messaggio trovi il modello configurato e il permesso corrente. Ogni chat parte in **Lettura**. L’assistente può consultare gli strumenti di lettura e chiedere un permesso quando serve. **Operazioni** permette di preparare piani che richiedono la conferma in Operations. La console è disponibile esclusivamente in **Full Access**.

**Attenzione.** Autorizzare Full Access consente al modello di eseguire comandi shell senza ulteriori conferme su **tutti** gli host abilitati, compresi quelli che si collegano durante la conversazione. I comandi possono cancellare dati. Il modello riceve l’output che può contenere informazioni riservate. Il filtro automatico non riconosce tutte le credenziali.

Per abilitare un host installa l’agent aggiornato e avvialo con `--assistant-shell pilot-ai`, indicando un account Linux esistente con i privilegi necessari. Il nome dell’account si configura localmente. Il vecchio flag `--assistant-console` da solo non abilita la shell. L’accesso interattivo umano resta separato. Per verificare la configurazione nel lab usa `/console 2 id -un` se 2 è l’ID di pilot-console-lab. L’ID indica dove eseguire quel comando. La conferma vale per tutti gli host abilitati. Nel lab l’account è `pilot-ai`.

**Registro console** mostra i comandi e i risultati recenti. Con **Revoca**, cambiando permesso o chiudendo la chat, Pilot interrompe l’accesso. Altre schede e conversazioni riaperte non lo ereditano. La delega scade anche alla fine del login o dopo 90 secondi senza contatto. Le modifiche già applicate restano. Con `/esito` puoi recuperare l’ultimo resoconto dei piani Operations della conversazione.

### Chat

Le risposte nuove e quelle salvate supportano Markdown, tabelle e blocchi di codice. OpenAI e Ollama ricevono [istruzioni ed esempi](internal/server/assistant_format.md) per inserire blocchi JSON `avel-ui` nel testo. Pilot mostra lo stato di una risorsa con `StatusPanel`, confronta più risorse con `Card` e `Badge`, segnala problemi con `Alert` e visualizza percentuali con `Progress`. Per provare il confronto chiedere «Confronta gli host in una scheda con un badge per ciascuno».

Il client verifica tipo, campi, toni e dimensioni. I blocchi sconosciuti o non validi rimangono codice leggibile. Le schede rappresentano la risposta del modello e possono contenere errori. Per verificare i dati usare i collegamenti alle fonti aggiunti dal server. Il modello non può creare azioni, caricare immagini o inserire collegamenti attivi.

Per provare OpenAI nel laboratorio impostare `PILOT_AI_ENABLED=1`, `PILOT_AI_PROVIDER=openai` e `PILOT_AI_MODEL` in `deploy/lab/.env`, quindi eseguire `make lab`. Solo con questo provider il server usa una rete privata aggiuntiva e un relay CONNECT limitato a `api.openai.com:443`. La verifica TLS rimane sul server. Creare la chiave di prova nel vault del lab sotto **Deployment → Secrets**, ambito `assistant`, nome `openai`. Non occorre riavviare il server dopo aver salvato la chiave. Per tornare alle risposte locali impostare `PILOT_AI_PROVIDER=guided` e rieseguire `make lab`. Usare un progetto OpenAI di test e dati di laboratorio privi di informazioni riservate.

Impostare `PILOT_AI_ENABLED=1` e scegliere `PILOT_AI_PROVIDER`.

- `guided` usa le risposte locali predefinite, senza modello.
- `ollama` richiede `PILOT_AI_MODEL` e un indirizzo `PILOT_OLLAMA_URL` raggiungibile **dal server**, per esempio `http://ollama:11434` su una rete Docker privata. Pilot verifica le capacità del modello. Senza supporto per gli strumenti, il modello può spiegare la lettura scelta da Pilot.
- `openai` richiede `PILOT_AI_MODEL` compatibile con Responses e function calling. Creare la chiave nel vault con il riferimento riservato `secret://assistant/openai`. Pilot usa l’endpoint ufficiale con `store=false`. Scegliendo questo provider si autorizza l’invio della domanda, di un massimo di tre scambi precedenti e dei risultati filtrati al servizio esterno. Non avviene alcun passaggio automatico da Ollama a OpenAI.

Il limite predefinito per domanda è di 40 secondi e quattro letture, configurabili con `PILOT_AI_TIMEOUT_SECONDS` e `PILOT_AI_MAX_CALLS`. Per contenere i consumi, `PILOT_AI_INPUT_BYTES` limita a 100000 byte il totale dei corpi inviati al provider e `PILOT_AI_OUTPUT_TOKENS` limita a 1000 i token generati per chiamata. Per limitare il costo stimato di ogni domanda OpenAI impostare `PILOT_AI_MAX_CENTS` e i prezzi del modello in centesimi per milione di token `PILOT_AI_INPUT_CENTS_PER_MILLION` e `PILOT_AI_OUTPUT_CENTS_PER_MILLION`. Usare interi positivi, arrotondando i prezzi per eccesso. Prima di ogni chiamata Pilot stima un token per byte più 1024 token di margine e riserva tutta l’uscita massima. Il conteggio effettivo dipende dal provider. Impostare anche i limiti di spesa presso il provider.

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

Con l’inventario aggiornato, il pulsante di creazione indica il tipo di risorsa selezionato. Controlla l’anteprima e conferma entro cinque minuti. Per rimuovere una risorsa statica aprila e scegli **Elimina sul provider**. Per rinnovare un certificato statico scegli **Rinnova certificato**. Un certificato pubblico richiede che NPM possa completare la validazione HTTP del dominio. In Riconciliazione, quando ci sono almeno due differenze applicabili, **Anteprima di gruppo** mostra le scritture in ordine. Il primo errore interrompe il gruppo e lascia attive le modifiche già verificate.

### Notifiche esterne

Ogni regola invia gli eventi al pannello e, a scelta, a un canale esterno. Per Gotify configura `PILOT_GOTIFY_URL` con la base HTTPS e salva il token applicazione in `secret://monitor/gotify`. Per Webhook configura `PILOT_WEBHOOK_URL` con la destinazione HTTPS e salva il token Bearer in `secret://monitor/webhook`. Il POST JSON contiene id, title, message, severity, kind e resource. Usa URL senza credenziali o query. Pilot non segue redirect e non ripete gli invii con esito incerto.

### Destinazioni di deploy

Da un progetto Gitea HTTPS usa **Aggiungi destinazione** per collegare lo stesso repository a un altro ambiente. Ogni destinazione ha un nome univoco e un proprio host, stack, dominio, ramo, workflow e storico. Con ambiente `staging` il connettore legge i file da `.pilot/targets/staging/` allo SHA della build. Senza ambiente resta valida `.pilot/`. Per ciascuna destinazione configura il relativo webhook Gitea e i token e autorizza separatamente i riferimenti ai secret. Una nuova destinazione parte con il deploy disabilitato. La promozione tra ambienti non è implicita.

**Diagnosi in chat**. Il permesso Lettura limita gli strumenti alla consultazione. Copilot può confrontare i campioni HTTP dell’ultima ora, il 95° percentile della latenza e gli allarmi con la cronologia dei deploy. Con una scansione Docker valida può preparare anche l’aggiornamento di una singola immagine. Usa **Esamina piano** per controllare dipendenze, digest e interruzioni previste, confermare o annullare. La scheda segue l’esecuzione e distingue lo stato del job dalla verifica HTTP.

Per analizzare un servizio usa `/diagnosi 1` sostituendo 1 con l’ID del servizio. Se il container associato è fermo, **Prepara avvio del servizio** propone il piano da esaminare. Puoi usare anche `/ripristina 1`. Conferma il piano solo dopo aver verificato host, container e impatto. **Approfondisci** rilegge una verifica HTTP negativa o incompleta.

### Ripristino automatico di un servizio

Il ripristino è disabilitato di default e funziona anche senza modello AI. Per abilitarlo su un servizio applicativo sacrificabile, collega il servizio al container Docker locale tramite il suo ID completo. Configura sul server l’URL esatto di controllo in `PILOT_MONITOR_URLS` e la coppia `ID_HOST/ID_CONTAINER` in `PILOT_AUTONOMOUS_TARGETS`. Entrambi accettano liste separate da virgole. Usa un endpoint che supporta HEAD, senza credenziali o query. Escludi Pilot, i suoi componenti e i servizi di accesso amministrativo. Il server si affida alla selezione dell’operatore per identificare questi servizi.

Dopo aver ricreato il server, apri **Operations → Configura ripristino** come amministratore. Verifica host e ID completo, scegli da 3 a 10 errori consecutivi, da 15 a 1440 minuti di attesa minima e il canale di notifica. Il pannello è sempre disponibile. Telegram, Gotify e Webhook richiedono la configurazione delle notifiche e il relativo secret.

I campioni devono essere successivi all’autorizzazione, recenti e distanti al massimo 12 secondi fra loro. Contano le mancate risposte e gli errori HTTP 5xx. La manutenzione, un cambio di destinazione e un inventario scaduto bloccano l’invio. **Sospendi** revoca la regola per gli invii futuri. Un comando già consegnato può terminare. La ricreazione del container richiede un nuovo ID autorizzato e una nuova regola.

Pilot richiede la verifica Docker e due controlli HTTP riusciti dopo il riavvio. Dopo 90 secondi senza conferma segnala la disponibilità come incerta. Attende un riscontro positivo e la scadenza dell’intervallo prima di intervenire ancora. La cronologia in Operations riporta gli ultimi 20 interventi. Le categorie degli eventi host sono disponibili con VictoriaLogs. La correlazione temporale è un indizio da verificare. Un riavvio non è reversibile. Il rollback delle release resta soggetto alle regole del progetto e richiede una release sana compatibile.
