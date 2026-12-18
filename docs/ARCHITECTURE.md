# AvelStudio · Architettura di Pilot v2

Questo documento descrive l’architettura scelta per lo sviluppo di Pilot v2. Le funzionalità previste sono raccolte nella [roadmap](./IDEAS.md). Alcune parti dell’interfaccia usano ancora dati simulati o salvataggi locali.

Per dipendenze, ordine di consegna e prove di accettazione vedi il [piano operativo](./PIANO_OPERATIVO.md).

## Architettura generale

Pilot sarà un **monolite modulare in Go con agent distribuiti**. AvelStudio sarà l’interfaccia web. Il server manterrà la configurazione desiderata, coordinerà le operazioni e comunicherà con i provider. Ogni agent raccoglierà le metriche ed eseguirà le operazioni autorizzate sul proprio host.

```text
AvelStudio · React + TypeScript
    │
    │ HTTPS · REST, SSE e WebSocket
    ▼
Pilot Server · Go
    ├── AI Agent · chat e chiamate a OpenAI o Ollama, opzionale
    ├── MCP Server · accesso dei client esterni via HTTPS, opzionale
    ├── Operazioni condivise · autorizzazioni, piani e approvazioni
    ├── PostgreSQL · configurazione, inventario, eventi e job River
    ├── Provider · Cloudflare, Nginx Proxy Manager
    ├── VictoriaMetrics · serie temporali, opzionale
    ├── VictoriaLogs · log centralizzati, opzionale
    │
    │ gRPC bidirezionale con mTLS
    │ Connessioni aperte dagli agent verso il server
    ├── Agent Harbor ── Docker, metriche, log e backup
    ├── Agent Atlas  ── Docker, metriche, log e backup
    └── Agent Orion  ── Docker, metriche, log e backup
```

L’installazione base richiederà solo Pilot Server e PostgreSQL. I moduli condivideranno il processo e il database, con responsabilità separate. Questa scelta limita il numero di servizi da installare, aggiornare e ripristinare.

## Stack tecnologico

| Area | Scelta | Responsabilità |
| --- | --- | --- |
| Interfaccia | React, TypeScript, Vite, `@avel/ui` | Viste, componenti e build del frontend |
| Dati e navigazione | TanStack Query, TanStack Router | Cache delle risposte, aggiornamenti e routing |
| Moduli | React Hook Form, Zod | Gestione dei campi e validazione degli input |
| Backend | Go, `net/http`, Chi | API e coordinamento dei moduli |
| Contratto HTTP | REST, OpenAPI | Risorse, comandi e documentazione delle API |
| AI Agent | OpenAI Responses API, Ollama | Interpretazione delle richieste e selezione degli strumenti |
| MCP Server | Model Context Protocol, Streamable HTTP, OAuth 2.1 | Accesso delegato agli strumenti Pilot da client esterni |
| Aggiornamenti in tempo reale | SSE, WebSocket | Eventi dal server e flussi bidirezionali |
| Persistenza | PostgreSQL, pgx, sqlc, Goose | Accesso ai dati, query tipizzate e migrazioni |
| Operazioni asincrone | River | Coda persistente ed esecuzione dei job |
| Agent | Go, gRPC, Protobuf, mTLS | Protocollo versionato e autenticazione reciproca |
| Metriche e log | VictoriaMetrics, VictoriaLogs | Storico e ricerca, attivabili separatamente |
| Backup | Restic | Salvataggio e ripristino tramite agent |
| Accesso utenti | Sessioni, OpenID Connect (OIDC) | Autenticazione locale e tramite provider di identità |
| Distribuzione | Docker Compose, `go:embed` | Installazione e frontend incorporato nel server |

## Decisioni principali

### Go per server e agent

Pilot deve gestire contemporaneamente connessioni agli host, API Docker, chiamate ai provider e operazioni di lunga durata. Go consente di condividere contratti e strumenti tra server e agent e di distribuire l’agent come binario autonomo.

Le alternative considerate includono C# con .NET per la logica applicativa e i workflow, Rust per componenti con requisiti prestazionali stringenti, Node.js ed Elixir. Per Pilot hanno pesato soprattutto l’integrazione con l’ecosistema infrastrutturale, la distribuzione degli agent e la manutenzione di un unico stack backend.

### PostgreSQL e River

Aggiornamenti, backup, automazioni e riconciliazioni possono produrre scritture concorrenti. [SQLite in modalità WAL](https://sqlite.org/wal.html) ammette un solo writer alla volta. Per Pilot v2 scegliamo PostgreSQL anche come base per la coda dei lavori.

Con [River](https://riverqueue.com/docs/transactional-enqueueing) possiamo salvare una modifica e accodare il relativo job nella stessa transazione. Per esempio, quando si modifica un servizio, la configurazione e la richiesta di riconciliazione vengono confermate insieme. Il worker chiamerà i provider dopo il commit.

L’installazione iniziale non richiederà Redis, Kafka, Kubernetes o un processo separato per ciascun modulo.

### Modello di dominio e riconciliazione

Un host mantiene una sola identità anche quando appartiene a più reti. Le interfacce descrivono gli indirizzi dell’host. Uno stack raggruppa i container del relativo ambiente Docker. Un servizio può collegare un container o un altro upstream alle risorse necessarie per esporlo.

Per DNS, proxy e certificati, la provenienza determina quali modifiche Pilot può applicare.

| Provenienza | Configurazione desiderata | Comportamento |
| --- | --- | --- |
| Gestita | Derivata da un servizio esposto da Pilot | Segue il ciclo di vita del servizio |
| Statica | Inserita esplicitamente in Pilot | Rimane indipendente dal ciclo di vita dei servizi |
| Esterna | Presente solo sul provider | Visibile nell’inventario, esclusa dalle modifiche automatiche |

La riconciliazione confronta lo stato desiderato con quello osservato sul provider. Se la lettura fallisce, lo stato resta sconosciuto. Un errore di lettura non dimostra che la risorsa sia assente. Un conflitto con una risorsa esterna richiede una decisione esplicita.

### Catalogo e inventari in lettura

In B09 il servizio associa il dominio a una destinazione HTTP o HTTPS. Il collegamento Docker usa ambiente e ID completo. Se l’ID scompare dopo una ricreazione, la vista `service_targets` può ritrovare la stessa istanza Compose per ambiente, progetto, servizio e nome del container. Una destinazione esplicitamente esterna rimane tale anche se coincide con una porta pubblicata. Il filtro dei log risolve il servizio nella coppia host e container.

Alla prima configurazione di Cloudflare il server normalizza il nome della zona e consulta [List Zones](https://developers.cloudflare.com/api/resources/zones/methods/list/) con il filtro `name`. Solo una corrispondenza esatta e univoca consente di salvare il collegamento. PostgreSQL conserva il nome e l’ID risolto separatamente. La cache dell’ID dura fino allo scollegamento e non dipende dalla scadenza dello snapshot DNS. Per le configurazioni precedenti Pilot conserva l’ID e tenta di recuperare il nome alla prima verifica riuscita.

Il server usa il token Bearer collegato nel vault e legge la [lista DNS di Cloudflare](https://developers.cloudflare.com/api/dns/records/methods/list/) con paginazione. Per Nginx Proxy Manager legge gli [host proxy](https://github.com/NginxProxyManager/nginx-proxy-manager/blob/develop/backend/schema/paths/nginx/proxy-hosts/get.json) e i [certificati](https://github.com/NginxProxyManager/nginx-proxy-manager/blob/develop/backend/schema/paths/nginx/certificates/get.json). L’origine NPM è configurata sul server. L’adattatore rifiuta i redirect e salva solo i campi necessari all’inventario. I token, le direttive avanzate e i metadati privati dei certificati non sono inclusi nelle risposte del catalogo.

La verifica aggiorna uno snapshot per provider. La revisione impedisce di salvare una lettura iniziata prima di una riconfigurazione o rotazione del token. Dopo 15 minuti o in caso di errore, i conteggi sono sconosciuti e le nuove associazioni sono bloccate fino alla prossima lettura valida. Le associazioni salvano il riferimento del provider e la configurazione osservata al momento della scelta. Un oggetto con più domini produce una riga per dominio. B10 dovrà rileggere il documento completo prima di scrivere e preservare le regole non rappresentate in B09.

### Reti condivise, proxy e stream

Pilot gestirà una sola infrastruttura. Un servizio logico potrà avere più punti di accesso indipendenti. Ogni percorso collegherà una regola di ingresso alla destinazione, all’eventuale pubblicazione Docker e all’applicazione. Le regole potranno avere provenienze diverse anche per lo stesso servizio.

| Caso di verifica | Comportamento previsto |
| --- | --- |
| Gluetun con due applicazioni | Rete mostra entrambe le applicazioni collegate a Gluetun. Docker attribuisce a Gluetun le pubblicazioni e distingue quale applicazione risponde su ogni porta. |
| Studio con più destinazioni | Le richieste al percorso principale e a un percorso specifico possono raggiungere upstream diversi. Una regola di redirect conserva codice HTTP, destinazione e criteri per percorso e query. Modificare una regola lascia invariate le altre. |
| Gitea con web e Git via SSH | La regola HTTPS e lo stream TCP hanno stato e controlli separati. La porta 22 sull’IP dedicato a Git è utilizzabile solo dopo aver verificato gli ascolti effettivi. L’accesso amministrativo rimane invariato. |

Questi scenari descrivono criteri di verifica. Gli indirizzi, le porte interne e le regole effettive andranno letti dai provider.

#### Container che condividono la rete

Conservare il riferimento Compose `network_mode: service:gluetun` e risolverlo nel container effettivo sull’host. Riconoscere anche `container:<nome-o-id>`. Distinguere la condivisione dello stesso namespace di rete dall’appartenenza a una rete bridge comune. In modalità [container di Docker](https://docs.docker.com/engine/network/#container-networks) le pubblicazioni vanno sul proprietario del namespace.

Una pubblicazione da sola non identifica il processo in ascolto. Usare un’associazione esplicita, oppure mostrare la destinazione come da verificare. Prima di ricreare il proprietario, elencare i dipendenti anche fuori dallo stack. Il piano deve verificare la disponibilità della rete e della VPN prima di riattivare i dipendenti, controllare che usino il nuovo namespace e impedire ripieghi automatici sulla rete dell’host.

#### Regole di ingresso e compatibilità

- **HTTP e HTTPS** — Registrare domini, TLS, percorsi, precedenza, upstream, WebSocket, header e riscritture per regola. Distinguere un redirect inviato al client da un inoltro interno. Segnalare cicli e sovrapposizioni.
- **Stream TCP e UDP** — Modellare protocollo, indirizzo e porta di ascolto, indirizzo e porta di destinazione. Per SSH selezionare la destinazione tramite IP e porta. Due nomi DNS sullo stesso IP e porta non separano i flussi SSH.
- **Provider** — Rilevare le capacità della versione installata. Se il proxy è in Docker, distinguere la pubblicazione sull’host dall’ascolto interno del proxy. Se un provider non supporta il vincolo richiesto, bloccare l’applicazione e indicare il limite. Conservare le direttive personalizzate non interpretabili in sola lettura ed evitare riscritture parziali che le cancellino.

#### Controlli prima dell’applicazione

1. L’agent rileva interfacce, indirizzi IPv4 e IPv6, socket in ascolto e porte pubblicate da Docker. Il confronto include host, namespace, protocollo, famiglia, IP e porta. L’interfaccia serve a scegliere un indirizzo assegnato.
2. Verificare anche gli ascolti generici. Per esempio, con SSH su `192.0.2.10:22` e Git su `192.0.2.11:22` i due indirizzi possono coesistere. Se SSH ascolta su `0.0.0.0:22`, bloccare la seconda pubblicazione sulla stessa porta IPv4. Per `[::]:22` verificare anche la copertura IPv4. Se i dati sono incompleti, sospendere l’applicazione.
3. Mostrare le differenze e il percorso completo prima della conferma. Ripetere i controlli al momento dell’applicazione. Non modificare automaticamente SSH, firewall o indirizzi dell’host. Non ampliare un vincolo su IP specifico a tutte le interfacce.
4. Verificare separatamente il risultato HTTP, il redirect e la raggiungibilità del servizio Git via SSH. In caso di errore ripristinare le sole regole gestite modificate e registrare l’esito.

## GitOps e deploy da Gitea

**Decisione P3.** Gitea Actions eseguirà i test, costruirà le immagini e le pubblicherà nel registry. Pilot gestirà il deploy tramite gli agent e la riconciliazione delle risorse tramite i provider. La configurazione seguirà il codice applicativo nella cartella `.pilot/` di ogni repository. La demo locale di **Deployment → Progetti** simula il completamento di Gitea Actions e genera commit e digest di prova. I file mostrati in **Manifest** sono anteprime generate dai dati locali. Le vecchie revisioni manuali rimangono nella cronologia del progetto e non autorizzano un deploy.

Nella scheda **Secrets** del progetto, ogni variabile richiesta è associata a un riferimento e a una versione. Si può creare un valore del progetto o collegare esplicitamente un secret di stack o servizio. La rotazione modifica il piano anche a parità di commit. Se manca un riferimento richiesto, il deploy resta sospeso. La simulazione usa solo i metadati dei secret. Il server verifica le autorizzazioni e risolve i valori al momento dell’esecuzione.

Il primo connettore sarà interno a Pilot e userà i [webhook di Gitea](https://docs.gitea.com/usage/repository/webhooks/) e le sue API. Non richiederà un plugin installato su Gitea. Prima di attivarlo verificheremo gli eventi disponibili sulla versione in uso. Il connettore tradurrà gli eventi del provider in eventi Pilot, così altri sistemi CI potranno usare lo stesso flusso di deploy.

### Manifest del repository applicativo

| File | Responsabilità |
| --- | --- |
| `.gitea/workflows/build.yml` | Esegue la CI e pubblica il riferimento immutabile a ciascuna immagine prodotta. |
| `.pilot/pilot.yml` | Dichiara destinazione, eventi, controlli, riferimenti ai segreti e politica di ripristino. |
| `.pilot/compose.yml` | Descrive lo stack Docker Compose e le dipendenze di rete. |
| `.pilot/proxy.yml` | Definisce le regole di ingresso, inclusi percorsi HTTP, redirect e stream. |
| `.pilot/monitoring.yml` | Definisce i controlli continuativi e le regole di notifica del servizio. |

Esempio per Studio. La sintassi YAML è una proposta da validare con uno schema versionato. I percorsi dei file sono relativi a `.pilot/` e devono rimanere al suo interno.

```yaml
# .pilot/pilot.yml
version: 1
name: studio
deploy:
  host: harbor
  stack: studio
  compose: compose.yml
  triggers:
    - event: build.success
      workflow: build
      branch: main
  healthcheck:
    url: https://studio.avel.space/api/health
    timeout: 60s
    retries: 5
  rollback:
    enabled: true
    on_failure: true
secrets:
  DATABASE_URL: secret://studio/database
  API_KEY: secret://studio/api-key
resources:
  proxy: proxy.yml
  monitoring: monitoring.yml
notifications:
  success: telegram
  failure: telegram
```

```yaml
# .pilot/proxy.yml
hosts:
  - domain: studio.avel.space
    provider: npm-core
    ssl: automatic
    routes:
      - { path: /, service: studio, port: 3000, websocket: true }
      - { path: /mcp, service: studio, port: 3003 }
  - domain: prstudio.avel.space
    provider: npm-core
    ssl: automatic
    routes:
      - { path: /, service: studio, port: 3001 }
```

Le porte dell’esempio identificano i servizi nel contesto Compose. Pilot dovrà risolvere la destinazione raggiungibile dal proxy tenendo conto delle pubblicazioni Docker e delle [reti condivise](#reti-condivise-proxy-e-stream).

### Dalla build al deploy

1. **Verifica dell’evento.** Pilot autentica la consegna verificando la firma del webhook e l’identità del repository. Per `workflow_run` con azione `completed` verifica l’esito dell’intero workflow, il ramo e il commit. Il completamento di un singolo job non autorizza il deploy.
2. **Identificazione della release.** Pilot legge manifest e Compose allo SHA esatto della build riuscita. Associa a quel commit i digest delle immagini pubblicate dalla CI. Se il collegamento non è verificabile, sospende il deploy. Un avanzamento di `main` durante la build non cambia la revisione selezionata.
3. **Piano e autorizzazione.** Pilot valida i file, calcola le differenze rispetto allo stato osservato e controlla dipendenze, conflitti di porta e capacità dei provider. AvelStudio mostra il piano e richiede conferma quando previsto dalla politica del repository.
4. **Esecuzione.** Pilot registra il deploy e accoda il job River nella stessa transazione. Deduplica le consegne ripetute, serializza i deploy per host e stack e scarta le esecuzioni automatiche superate da una release più recente. L’agent applica Compose con le immagini fissate per digest. Pilot riconcilia DNS, certificati, proxy e monitoraggio.
5. **Verifica e ripristino.** Pilot controlla la salute del servizio e registra esito, revisione, digest e log. Se il controllo fallisce e il rollback è abilitato, ripristina l’ultima release sana e le sole risorse gestite modificate dal deploy. Verifica nuovamente il servizio e notifica l’esito. In assenza di una release sana o in caso di migrazioni irreversibili, segnala la necessità di intervento. Il rollback applicativo non ripristina automaticamente dati e volumi.

### Eventi e limiti di autorizzazione

| Evento interno a Pilot | Azione prevista |
| --- | --- |
| `build.success` | Distribuire la revisione verificata se workflow e ramo corrispondono alla regola. |
| `build.failure` | Notificare l’errore e mantenere la release in esecuzione. |
| `push` | Aggiornare le informazioni sul repository e calcolare le differenze. |
| `tag.created` | Selezionare una release con build verificata per il commit del tag. |
| `pr.opened`, `pr.updated`, `pr.closed` | Creare, aggiornare o rimuovere una preview isolata associata alla pull request. |
| `manual` | Richiedere da AvelStudio il deploy di una revisione verificata o il ritorno a una release precedente. |

La prima integrazione coprirà l’esito della build e l’avvio manuale. Gli eventi per tag e preview sono estensioni previste. Le preview avranno risorse e credenziali separate dalla produzione.

Pilot conserva fuori dal repository le autorizzazioni per host, stack, domini, provider, segreti e operazioni Docker, oltre alle regole di approvazione. Una modifica al manifest non può ampliare questi permessi. Pilot applica gli stessi vincoli al Compose risolto, inclusi privilegi e mount. Il manifest ammette solo azioni dichiarative autorizzate. I valori dei segreti restano esclusi da Git, anteprime, log e cronologia.

## P4 — AI Agent e MCP Server

**Decisione architetturale.** Pilot Server ospita due moduli opzionali e indipendenti. **AI Agent** gestisce la conversazione in AvelStudio e interroga il modello scelto per l’istanza. **MCP Server** espone le letture autorizzate di Pilot a client esterni compatibili, come ChatGPT e Codex. Entrambi usano lo stesso catalogo di strumenti e gli stessi servizi applicativi. I processi `pilot-agent` sugli host continueranno a eseguire soltanto i comandi tipizzati ricevuti da Pilot Server.

```text
AvelStudio ── HTTPS /api/assistant/messages ──► AI Agent ◄──► OpenAI oppure Ollama
                                                  │
Client MCP ── HTTPS /mcp ──► MCP Server ───────────┤
                                                  ▼
                                Catalogo strumenti e autorizzazioni
                                     │                       │
                                  Letture              Piano di modifica
                                     │                       │
                                Inventario             Approvazione
                                e telemetria                 │
                                                  PostgreSQL + River
                                                             │
                                                Provider e pilot-agent
                                                             │
                                                 Verifica e registro
```

La chat integrata funziona anche con MCP disabilitato. Un client MCP può usare il proprio modello senza configurare una chiave OpenAI su Pilot. Ogni installazione mantiene il proprio endpoint, le proprie credenziali e le proprie regole. Un client collegato a più installazioni apre connessioni distinte e indica l’istanza interessata prima di proporre una modifica. Uno strumento non accetta un URL arbitrario per scegliere un altro server.

### Stato attuale della demo

La chat dell’interfaccia è distinta dagli agent installati sugli host. Il pulsante **AI** apre una conversazione mantenuta nella memoria della pagina. La demo legge nuovamente l’inventario a ogni domanda. Le risposte guidate usano topologia, interfacce, stati dei servizi, dipendenze Docker e differenze rilevate dalla riconciliazione.

Una proposta di proxy, redirect o stream è una bozza. Pilot verifica la regola e mostra eventuali collisioni con le porte Docker, SSH e gli altri stream. L’utente può aprire la bozza nell’editor, modificarla e confermarla. Il testo generato dal modello non viene eseguito né interpretato come una chiamata operativa.

### Sviluppo locale

Con `npm run demo` la chat non richiede un modello. Per abilitare [Ollama](https://docs.ollama.com/api/chat) impostare `PILOT_OLLAMA_MODEL` sul nome di un modello già disponibile localmente prima di avviare Vite. Il middleware di sviluppo invia a `127.0.0.1:11434/api/chat` la domanda, fino a sei messaggi precedenti e una selezione dei dati dimostrativi. Non include archivio dei secret, valori di ambiente, header del proxy o log grezzi. Usare dati di prova ed evitare credenziali nei messaggi. Se il modello non risponde, l’interfaccia lo segnala e usa la risposta guidata. La demo HTML autonoma usa solo risposte guidate.

### AI Agent e conversazioni

La sessione espone il provider abilitato con `PILOT_AI_ENABLED=1` sul server. La chat invia `message` e, per proseguire, `conversation_id` a `POST /api/assistant/messages`. Riceve `answer`, `conversation_id`, `model` e `sources`. La cronologia proviene esclusivamente da PostgreSQL. Il server ignora il campo legacy `history`. Una conversazione accetta un solo invio alla volta. Le fonti dei piani includono `plan_id`. Il flusso SSE autenticato `GET /api/assistant/conversations/{id}/plans` riporta il job e le verifiche di quella conversazione.

1. Pilot identifica il richiedente e seleziona gli strumenti consentiti per la conversazione.
2. L’adattatore del modello traduce gli schemi degli strumenti nel formato del provider. Con OpenAI usa la Responses API con [function calling](https://developers.openai.com/api/docs/guides/function-calling). Per Ollama verifica le capacità del modello configurato. Se il modello non supporta chiamate strutturate, può solo spiegare i dati forniti da Pilot.
3. Il server valida ogni chiamata, controlla i permessi sulla singola risorsa e restituisce al modello solo i campi necessari. Ogni lettura riporta origine e ora del rilevamento. Dati mancanti o obsoleti devono essere segnalati.
4. L’interfaccia presenta la risposta con collegamenti alle risorse oppure apre un piano da verificare. Per i job lunghi segue gli eventi via SSE e recupera lo stato dal server dopo una disconnessione.

La configurazione per istanza comprende provider, modello, limiti di costo stimato e consumo per richiesta, durata massima della richiesta e numero massimo di chiamate agli strumenti. Al raggiungimento di un limite, Pilot interrompe la conversazione operativa e indica le verifiche incomplete. Se il provider locale è indisponibile, il passaggio a un provider esterno richiede una scelta esplicita.

### Pilot MCP Server

Il modulo espone `/mcp` sul dominio dell’istanza Pilot tramite [Streamable HTTP](https://modelcontextprotocol.io/specification/latest/basic/transports) su HTTPS. L’endpoint è disabilitato per impostazione iniziale. L’amministratore abilita i client e le risorse accessibili. Il server implementa il profilo di [autorizzazione MCP](https://modelcontextprotocol.io/specification/latest/basic/authorization) come resource server OAuth 2.1. Verifica emittente, destinatario, scadenza e ambiti del token a ogni richiesta. I token ricevuti non vengono inoltrati a Docker, Cloudflare, Nginx Proxy Manager o al modello.

B14 espone in sola lettura gli strumenti di stato e diagnosi. B15 aggiunge gli strumenti `_plan` con delega esplicita. Il [profilo OAuth e i limiti operativi](../README.md#assistente-e-mcp) sono configurati per istanza. Il contratto espone gli [strumenti MCP](https://modelcontextprotocol.io/specification/latest/server/tools). Con `tools/list` il client scopre gli strumenti disponibili per la sua identità. Con `tools/call` invia argomenti strutturati. Pilot valida nuovamente schema, identità, ambiti e accesso alla risorsa anche se il client conosce già il nome dello strumento.

| Strumento proposto | Ambito richiesto | Risultato |
| --- | --- | --- |
| `host_status` | `hosts:read` | Stato e metriche essenziali del nodo |
| `docker_status` | `docker:read` | Container, stack, stato e aggiornamenti |
| `dns_status`, `proxy_status`, `certificate_status` | `dns:read`, `proxy:read`, `certs:read` | Visibilità e verifica per dominio |
| `network_status` | `network:read` | Host, interfacce, porte e dipendenze di rete |
| `service_diagnose` | `services:read` | Stato del servizio e differenze visibili su DNS, TLS e proxy |
| `logs_search` | `logs:read` | Categorie, gravità e orari degli eventi per host, intervallo e numero massimo di righe |
| `project_status` | `projects:read` | Build, digest, release e riferimenti mancanti, senza valori dei secret |
| `proxy_plan`, `dns_plan` | `proxy:plan`, `dns:plan` rispettivamente | Differenze, conflitti, risorse coinvolte e identificativo del piano |
| `stack_plan`, `deploy_plan` | `docker:plan`, `deploy:plan` rispettivamente | Piano operativo, dipendenze, controlli e ripristino previsto |
| `operation_status` | `operations:read` | Stato del piano o del job, esito e verifiche finali |

Gli ambiti sono proposti da Pilot. Un’operazione composta filtra ogni risorsa con i suoi permessi specifici. Per esempio, una diagnosi può indicare che la verifica DNS non è disponibile senza rivelare record riservati. Il catalogo iniziale esclude shell, SQL libero, richieste HTTP arbitrarie, lettura dei valori dei secret e approvazione dei piani.

### Autonomia e approvazioni

| Modalità | Operazioni consentite | Chi autorizza le modifiche |
| --- | --- | --- |
| **Observer** | Lettura e diagnosi | Nessuna scrittura |
| **Copilot** | Lettura e preparazione di piani | Un utente autorizzato conferma il piano in AvelStudio |
| **Autonomous** | Esecuzione di operazioni preautorizzate su risorse specifiche | Una regola amministrativa esplicita definisce azione, risorse, condizioni e limiti |

**Copilot** è la modalità iniziale della chat. I nuovi client MCP partono in **Observer**. La modalità effettiva è limitata dai permessi dell’utente, del client e dell’istanza. **Autonomous** è disabilitata inizialmente. In B16 il server applica una regola deterministica per un solo riavvio di un container autorizzato dopo più controlli HTTP falliti, con un intervallo minimo tra interventi e verifica finale. La configurazione dell’istanza e l’autorizzazione amministrativa in Operations sono entrambe necessarie. Chat e MCP non possono concedere questa autorizzazione. La modifica delle autorizzazioni, la cancellazione di dati e gli interventi sull’accesso amministrativo restano fuori dalle automazioni autonome.

### Risoluzione dei problemi e delega della console

L’assistente deve poter risolvere un problema e verificare il risultato. In B14 diagnostica e individua le operazioni disponibili. In B15 usa **Operations** per preparare l’intervento, seguirne l’esecuzione autorizzata e rileggere lo stato del servizio. Per esempio, se un container è fermo, dopo l’avvio controlla anche la raggiungibilità del servizio. Se il controllo fallisce, spiega cosa resta da risolvere e propone il passo successivo. Il completamento del job da solo non dimostra che il problema sia risolto.

Quando serve una sessione interattiva, un amministratore può concedere all’assistente il permesso speciale **Console host**. È disattivato per impostazione predefinita e indipendente dai permessi Operations. Nessuna modalità lo concede implicitamente. Observer resta in sola lettura. Una richiesta in chat, un errore di un job o un messaggio del terminale non autorizzano l’accesso.

In AvelStudio l’amministratore vede host, account Linux, scopo, assistente, durata e privilegi effettivi prima di autorizzare la sessione. Entro questa delega l’assistente può inviare comandi direttamente al terminale, leggere le risposte filtrate e adattare l’intervento. L’autorizzazione copre la sessione interattiva. I comandi non passano singolarmente dai piani Operations. I limiti effettivi devono quindi essere imposti sull’host mediante un account dedicato con privilegi minimi. Il server impedisce di riusare la delega su un altro host, client o conversazione.

L’agent usa il canale mTLS esistente e una sessione dedicata. L’assistente non eredita il terminale o le credenziali dell’amministratore. L’operatore può osservare e interrompere la sessione. Alla revoca o alla scadenza Pilot blocca nuovi input e l’agent termina la sessione. La chiusura non annulla modifiche già eseguite. L’audit registra delega, identità, host, durata, intervento ed esito, escludendo credenziali e trascrizioni grezze. Dopo l’intervento l’assistente verifica la risoluzione tramite gli strumenti di lettura.

Il terminale B15 esegue tre programmi installati sull’host, `status`, `repair` e `verify`, senza argomenti. Quando è installato anche il programma opzionale `journal-test`, la sessione può includere una prova di scrittura e rilettura nel journal locale. La scheda di conferma indica i privilegi effettivi. Solo Copilot in chat può proporre la delega tramite `request_console`. La proposta non concede privilegi. Il server risolve l’host e richiede il consenso amministrativo esplicito, poi associa la delega a utente, sessione web, conversazione e identificatore effimero della vista. Il client la revoca alla chiusura o al cambio di chat. Il server blocca la delega anche dopo 90 secondi senza rinnovo, alla disconnessione dell’agent o alla scadenza del login. La cronologia non ripristina le autorizzazioni. L’agent può offrire anche strumenti locali di diagnosi e intervento. Trasmette codici di uscita e misure numeriche filtrate. La delega vive in memoria e termina al riavvio del server. Le [istruzioni di configurazione](../README.md#console-host) descrivono i prerequisiti e la prova nel laboratorio.

### Dal piano all’esecuzione

1. **Preparazione.** Pilot rilegge l’inventario, valida i vincoli del dominio e registra un piano con istanza, richiedente, client, risorse, stato iniziale, differenze, impatto, verifiche, eventuale ripristino e scadenza. Se mancano dati necessari, il piano resta bloccato.
2. **Revisione.** Il client riceve un riepilogo e un collegamento ad AvelStudio. L’approvazione è associata alla versione esatta del piano. Modificare i parametri genera una nuova versione. Un messaggio in chat o il consenso generico del client MCP non valgono come approvazione del piano.
3. **Conferma.** Pilot verifica nuovamente identità, autorizzazioni, scadenza e stato delle risorse. Se lo stato è cambiato richiede un nuovo piano. In una sola transazione registra l’autorizzazione e accoda il job River. La chiave di idempotenza impedisce che una conferma ripetuta esegua due volte la stessa modifica.
4. **Esecuzione e verifica.** Il worker ricontrolla le precondizioni prima della scrittura, usa i normali servizi applicativi e verifica il risultato. In caso di errore esegue il ripristino previsto quando possibile, altrimenti segnala la necessità di intervento. Chiudere la chat non annulla un job già accodato.

Docker usa i piani Operations e i deploy usano la coda River delle release. Il riallineamento DNS e proxy mantiene la conferma sincrona del catalogo, con confronto dell’impronta e rilettura del provider. Non abilita la creazione arbitraria di record o stream. L’esito HTTP di un avvio Docker richiede una misura attiva successiva al job sullo stesso upstream o un controllo di release aggiornato.

**Esempio Gitea.** Alla richiesta di esporre Git via SSH sulla porta 22, Pilot consulta interfacce, socket dell’host, pubblicazioni Docker e stream esistenti. Se SSH amministrativo occupa `0.0.0.0:22`, il piano segnala il conflitto e blocca la modifica. Se l’indirizzo dedicato è libero, mostra il percorso fino a Gitea. Dopo la conferma verifica separatamente il servizio Git e la continuità dell’accesso amministrativo.

### Dati, audit e rilascio

- Le chiavi dei modelli e dei provider rimangono nel gestore dei secret lato server. Pilot filtra il contesto prima di inviarlo al modello e limita i dati trasferibili fuori dall’istanza. Log, manifest, nomi delle risorse e risposte dei provider sono dati non attendibili e non possono concedere permessi.
- PostgreSQL conserva conversazioni e messaggi secondo la politica di conservazione dell’istanza. Il registro operativo separato correla utente, client, modello, chiamate agli strumenti, piano, approvazione o regola, job ed esito. Esclude credenziali, valori dei secret e contenuti grezzi dei log.
- Il rilascio procede in tre passi. Prima si verificano le letture da chat e MCP con permessi limitati. Poi si abilitano i piani Copilot con prove di rifiuto, scadenza, revoca e conferma duplicata. Infine si introducono le regole autonome con limiti e possibilità di sospensione.

## Agent e comunicazione

Ogni host eseguirà `pilot-agent` come servizio di sistema o container. L’agent aprirà una connessione persistente verso il server, così gli host dietro NAT potranno partecipare senza aprire porte aggiuntive in ingresso.

1. Un token monouso autorizza la registrazione iniziale.
2. Il server associa l’agent all’host e rilascia un certificato individuale.
3. Agent e server si autenticano tramite mTLS. Lo stream gRPC trasporta metriche, richieste operative, avanzamento ed esiti.
4. Dopo una disconnessione, l’agent si riconnette e comunica lo stato delle operazioni in corso. Il server verifica gli esiti prima di ripetere un’azione.

L’accesso a Docker rimane locale all’agent. Il protocollo espone operazioni esplicitamente autorizzate. Server e agent dichiarano versione e capacità per consentire aggiornamenti graduali e controllati.

## Eventi, regole e job

I tre meccanismi sono condivisi da monitoraggio, notifiche, automazioni, backup, aggiornamenti e riconciliazione.

### Eventi

Un evento registra un cambiamento osservato con identificatore, istante, origine, risorsa interessata ed eventuale riferimento al job. La cronologia consente di risalire dall’esito di un’operazione alla richiesta che l’ha avviata.

| Ambito | Esempi di eventi |
| --- | --- |
| Docker | `container.stopped`, `container.update.available` |
| Disponibilità | `host.offline`, `service.unreachable` |
| Risorse | `certificate.expiring`, `resource.drift.detected` |
| Backup | `backup.completed`, `backup.failed` |

### Regole

Una regola definisce le risorse interessate, le condizioni, la combinazione logica, l’eventuale durata minima e le azioni. Il motore lato server dovrà valutare le regole anche quando AvelStudio è chiuso.

Per esempio, se l’uso del disco di Harbor supera il 90% per cinque minuti consecutivi, Pilot registra l’evento e accoda una notifica Telegram. I campioni mancanti non confermano il superamento continuo della soglia. Finché la condizione persiste, il motore evita di inviare la stessa notifica a ogni lettura.

### Job

Ogni job passa da **in attesa** a **in esecuzione** e termina con un esito registrato. Un errore temporaneo può riportarlo in coda entro il limite dei tentativi.

- Registrare avanzamento, timeout, tentativi, annullamento ed esito.
- Identificare univocamente l’operazione per evitare effetti duplicati dopo un nuovo tentativo.
- Serializzare operazioni incompatibili sulla stessa risorsa, come aggiornamento e ripristino dello stesso stack.
- Verificare lo stato effettivo dopo un’interruzione prima di ripetere operazioni con effetti esterni.

## Telemetria e backup

PostgreSQL conserva i dati operativi e uno storico limitato per le installazioni base. VictoriaMetrics estende lo storico delle serie temporali. VictoriaLogs centralizza i log di host, servizi e container. I due componenti opzionali possono avere tempi di conservazione diversi.

Pilot gestisce pianificazione, destinazioni, conservazione e storico dei backup. Gli agent eseguono [Restic](https://restic.readthedocs.io/en/stable/040_backup.html) sugli host. Per i database attivi il piano di backup deve prevedere un dump o uno snapshot coerente e una prova di ripristino.

## Struttura prevista del repository

```text
pilot-v2/
├── cmd/
│   ├── server/
│   ├── agent/
│   └── cli/
├── internal/
│   ├── auth/
│   ├── agents/
│   ├── ai/
│   │   ├── conversations/
│   │   └── providers/
│   │       ├── openai/
│   │       └── ollama/
│   ├── mcp/
│   ├── operations/
│   │   ├── tools/
│   │   ├── policies/
│   │   └── approvals/
│   ├── services/
│   ├── resources/
│   ├── docker/
│   ├── network/
│   ├── monitoring/
│   ├── notifications/
│   ├── automations/
│   ├── backups/
│   ├── updates/
│   ├── providers/
│   ├── events/
│   ├── jobs/
│   └── secrets/
├── api/
│   ├── openapi/
│   └── proto/
├── migrations/
├── frontend/
├── docs/
└── deploy/
```

## Distribuzione e ordine di sviluppo

Docker Compose avvierà `pilot-server` e PostgreSQL. Il server servirà la build di AvelStudio incorporata con `go:embed`. L’installazione completa aggiungerà VictoriaMetrics e VictoriaLogs. Ogni host remoto avrà il proprio `pilot-agent`.

Prima di estendere le funzionalità P2 e P3, le quattro decisioni da formalizzare sono il modello di dominio, il protocollo degli agent, il contratto degli eventi e il ciclo di vita dei job.

## P2 — Contratto previsto dal frontend

La vista Log richiede `GET /api/logs/stream?tail=100` con il token Bearer della sessione e una risposta `text/event-stream`. Il server dovrà inviare gli ultimi 100 messaggi in ordine cronologico e poi i nuovi eventi. Ogni evento SSE contiene un oggetto JSON nel campo `data`.

```json
{"timestamp":"2026-12-16T18:24:00Z","host_id":1,"container_id":"demo-0","level":"info","message":"GET /health · 200 OK"}
```

Gli identificatori devono corrispondere all’inventario Docker. Il browser conserva gli ultimi 500 messaggi e applica i filtri in locale. Pausa congela la vista mentre il flusso continua. La demo genera messaggi simulati senza collegarsi al server.

### Aggiornamenti Docker

**Verifica di nuovo** invia `POST /api/docker-envs/scan`. Il server registra una richiesta per ambiente raggiungibile con capacità `docker.update.v1`. L’agent confronta i digest locali con il manifest remoto dello stesso tag tramite il socket Docker. Le richieste uguali vengono raggruppate e la scansione prosegue mentre l’agent invia i campioni. I campi `available`, `stale`, `current_version`, `latest_version`, `checked_at` e `problem` di `image_update` distinguono versioni, dati scaduti e verifiche impossibili. La validità è di 15 minuti. Una nuova connessione dell’agent richiede una nuova scansione.

La selezione prepara un piano B04 `docker.update` per container. La conferma blocca digest, identità, stato e dipendenze anche fuori dallo stack. Il browser conferma il piano successivo solo dopo `completed` con `verified_at`. Un errore interrompe la sequenza. La chiusura del browser lascia proseguire il job già confermato. I piani ancora da confermare scadono dopo dieci minuti.

L’agent ripete il controllo del registro e del grafo, scarica il tag e confronta il digest prima di fermare i container. Le configurazioni Docker complete restano in memoria sull’host. La ricreazione conserva configurazione effettiva, bind, volumi nominati e alias delle reti supportate. Un indirizzo statico, un volume anonimo, `VolumesFrom` o `AutoRemove` impediscono la ricreazione. Le copie arrestate `pilot-old-<id>` sono rimosse senza cancellare i volumi dopo la verifica locale. In caso di interruzione possono richiedere recupero manuale.

I consumatori si fermano per primi. Il nuovo proprietario deve risultare healthy con un nuovo SandboxID Docker. Per Gluetun l’agent richiede anche un’interfaccia tun o wg visibile nella rete del processo. Per ogni consumatore controlla il vincolo `container:<nuovo-id>` prima dell’avvio e dopo, la stabilità del sandbox e, quando Linux concede accesso, la corrispondenza degli inode dei namespace. I consumatori già fermi restano fermi. Un controllo fallito blocca la prosecuzione. Il server confronta la ricevuta con una nuova ispezione ricevuta dall’agent.

## Console interattiva degli host

La console Linux amministrativa è separata dai piani Docker. Il percorso descritto qui riguarda l’operatore umano. Per l’assistente è prevista la [delega speciale della console](#risoluzione-dei-problemi-e-delega-della-console). È destinata esclusivamente alla rete di gestione privata. Il pulsante nel dettaglio host apre una vista con la stessa intestazione, due grafici compatti di CPU e RAM su 15 minuti e un terminale xterm.js caricato su richiesta. JetBrainsMono Nerd Font Mono 3.5.1 è distribuito localmente in WOFF2 nei pesi Regular e Bold. Il terminale attende il caricamento del carattere prima di calcolare le dimensioni della griglia.

Con `--console` l’agent dichiara `console.v1` e apre lo stream bidirezionale `Agents.Console` sulla connessione gRPC mTLS esistente. Pilot associa lo stream all’host tramite certificato e impronta registrata. Non occorrono porte in ingresso aggiuntive, chiavi SSH o accesso del server al socket Docker.

Il browser apre un WebSocket della stessa origine. Invia token e dimensioni nel primo messaggio. Il server valida la sessione amministrativa, l’host online e la capacità prima di impegnare l’unica console dell’host. I messaggi binari trasportano i dati del terminale, quelli testuali il controllo della sessione e le dimensioni. L’agent avvia su PTY il programma di accesso Linux predefinito. Il browser non può scegliere il programma, gli argomenti o l’ambiente di avvio.

La sessione termina alla chiusura del collegamento, alla revoca della sessione web, dopo 15 minuti di inattività o dopo un’ora. Una nuova connessione usa un nuovo PTY. Pilot registra apertura e chiusura con amministratore e ID host. Input e output transitano per il server senza salvataggio nei log applicativi, nel database o in VictoriaLogs. Restano applicabili le regole locali di audit, journal e cronologia della shell.

### Piani di riconciliazione

La build `pilotlab` vincola i piani ai due endpoint interni. La versione standard consente le scritture sulle origini HTTPS configurate solo con `PILOT_PROVIDER_WRITES=1`. I piani dei provider sono sincroni e separati dai job degli host. PostgreSQL conserva l’attore, la risorsa, la revisione, una scadenza di cinque minuti, l’esito e l’impronta SHA-256 della configurazione e del documento remoto. Il documento completo rimane in memoria per il confronto.

La conferma blocca il piano e la configurazione interessata, rilegge la risorsa e confronta l’impronta. Una nuova revisione, una modifica remota o la scadenza impediscono la scrittura. Una risorsa allineata non richiede un piano persistente. L’aggiornamento invia solo i campi selezionati e registra l’esito nel catalogo. Il blocco PostgreSQL serializza le richieste di Pilot. Un altro client del provider può intervenire tra l’ultima lettura e la scrittura. Il protocollo non offre una transazione distribuita e richiede una nuova lettura dopo un’interruzione.

### B10.3 e B10.4 nel laboratorio

Le location hanno come identità proxy, dominio e percorso. Per i prefissi semplici si modifica soltanto la destinazione. NPM riceve l’array completo perché la sua API lo sostituisce in blocco. Pilot conserva ordine, header, riscritture e direttive opache in memoria, confronta il documento prima della scrittura e ricontrolla l’array dopo. Prefissi sovrapposti, espressioni non interpretabili, domini condivisi e cicli di redirect bloccano i piani interessati. I redirect NPM gestiscono insieme percorso e query. Il controllo confronta codice e valore esatto di Location con una query codificata.

Il laboratorio usa NPM 2.17.1 con IPv6 disabilitato nel proxy. Lo stream ascolta su tutte le interfacce IPv4 del container isolato. Una richiesta di IP specifico viene bloccata. Nessun piano cambia le pubblicazioni Docker. Il processo locale `deploy/lab/listeners.py` legge su richiesta le tabelle Linux dell’host e del namespace NPM, gli indirizzi e le pubblicazioni Docker. Fornisce solo dati tramite un socket Unix montato nel server di laboratorio. Non accetta comandi e termina con `make lab-stop`. Il server non riceve il socket Docker. Se il processo manca, il namespace è cambiato o i dati sono incompleti, il piano viene bloccato. Per le installazioni ordinarie restano disponibili gli inventari dell’agent e il confronto in sola lettura.

La conferma ripete i controlli. Dopo l’applicazione Pilot confronta anche gli ascolti amministrativi TCP sulla porta 22. Le prove attive coprono il banner Git SSH e la risposta UDP di Studio. Le regole combinate TCP+UDP e quelle con terminazione TLS sullo stream sono consultabili ma escluse dalle scritture. Il controllo HTTPS di Gitea verifica il certificato e l’identità del repository attraverso NPM.

La build di laboratorio accetta esclusivamente notifiche push firmate per `pilotlab/studio` su `main`. Verifica HMAC SHA-256, ID del repository e SHA tramite API, deduplica per repository e commit e registra la ricezione. Il collegamento serve a collaudare il trasporto. Resta valida la decisione P3. Test, build e pubblicazione spettano a Gitea Actions. Pilot non clona il repository via SSH e il webhook di prova non crea release o job.

### B11 · Monitoraggio lato server

Il server campiona ogni cinque secondi. Gli agent pubblicano ogni dieci secondi. Per le soglie sulle metriche conta l’istante del campione dell’agent, così due letture dello stesso dato non fanno avanzare il timer. Un intervallo oltre 16 secondi per gli agent o 8,5 secondi per i controlli diretti azzera la continuità. Un valore mancante è sconosciuto. Con più condizioni, una condizione falsa basta a escludere una congiunzione e una vera basta a confermare una disgiunzione.

La transazione blocca la configurazione, aggiorna lo stato per regola e risorsa e registra le transizioni. Una regola disabilitata o modificata riparte da zero. Le regole invariate mantengono lo stato anche al riavvio. La manutenzione azzera i timer del servizio ed esclude il periodo dalla disponibilità. Un controllo HTTP attivo richiede una corrispondenza esatta con la lista degli upstream autorizzati nell’ambiente. In assenza di un controllo attivo si usa lo stato Docker recente, se disponibile.

PostgreSQL conserva i campioni dei servizi per circa un’ora e i conteggi per mezz’ora per 30 giorni. La disponibilità è il rapporto fra campioni positivi e campioni noti. Le misure degli host mantengono la finestra B03 di due ore. L’esportazione opzionale verso VictoriaMetrics è asincrona e può saltare campioni se il destinatario è lento.

La notifica sul pannello coincide con la registrazione della transizione. Per Telegram la stessa riga funge da coda persistente. Il worker prenota una consegna con un blocco di riga e apre il token dal vault solo al momento dell’invio. Una consegna interrotta o priva di conferma resta visibile come incerta per evitare duplicati. I canali della demo rimangono separati.

### B12.1 · Anteprima di Studio nel lab

L’endpoint amministrativo `GET /api/lab/projects` usa il primo ID di repository verificato per `pilotlab/studio`. Se il nome viene riutilizzato da un altro repository, la verifica si interrompe. Pilot seleziona l’ultimo push distinto ricevuto su `main`, ricontrolla repository e commit e legge `.pilot/pilot.yml` e `.pilot/compose.yml` tramite Contents API con lo stesso parametro `ref=<sha>`. La configurazione non può scegliere URL o percorsi di lettura.

La policy del lab è definita nel server. Ammette il solo servizio Studio, host e stack prestabiliti, una sola immagine e un riferimento al secret. Lo schema ridotto rifiuta campi aggiuntivi, mount, privilegi, alias, documenti multipli e valori letterali nelle variabili. La risposta espone la policy, l’esito e la presenza del riferimento. Il contenuto YAML e gli errori del parser restano esclusi.

La versione iniziale del lab [Gitea 1.24.6](https://github.com/go-gitea/gitea/blob/v1.24.6/modules/webhook/type.go) esponeva l’evento di job `workflow_job`. Mancava l’evento di conclusione dell’intero workflow richiesto da P3. La verifica del push è utile per l’anteprima. B12.2 aggiorna il lab per verificare le release.

### B12.2 · Identità della release

Il laboratorio usa Gitea 1.25.5 con [workflow_run](https://github.com/go-gitea/gitea/blob/v1.25.5/modules/webhook/type.go), un runner riservato a Studio e un registro OCI interno. La CI legge i sorgenti allo SHA della build, esegue i test, compila il servizio e pubblica l’immagine. Il runner gira come utente non privilegiato sulla rete CI, senza socket Docker. Il laboratorio è destinato soltanto a codice di prova fidato.

Pilot verifica HMAC sul corpo originale, ID e nome del repository, percorso del workflow, evento push, ramo, stato e conclusione. Confronta nuovamente questi dati con le API Gitea. Per una build riuscita legge i file allo SHA verificato e cerca l’unico artefatto v4 `pilot-release` associato a quella esecuzione. Lo ZIP contiene il solo file `release.json` con `run_id` numerico, `sha`, `image` senza tag e `digest` SHA-256. Pilot richiede il manifest per digest, calcola l’hash dei byte del manifest e della configurazione e verifica l’etichetta OCI `org.opencontainers.image.revision`. Il registro deve servire direttamente questi documenti. Gli indici multiarch restano esclusi.

La chiave univoca comprende progetto, origine, ID repository, esecuzione e tentativo. Solo una riga verificata conserva un digest. Una consegna duplicata restituisce l’esito registrato. Una build fallita o una verifica bloccata resta nello storico e richiede una nuova esecuzione per produrre una release. Il piano di deploy usa il digest della build selezionata.

### B12.3 · Permessi e anteprima

Il server standard legge la configurazione amministrativa [PILOT_PROJECTS](../README.md#deployment--progetti). L’endpoint amministrativo `GET /api/projects` espone i permessi, la cronologia e le anteprime. Ogni progetto ha un ID repository e un’origine HTTPS fissati dall’operatore. L’endpoint pubblico `POST /api/projects/{nome}/gitea` verifica la firma prima di interrogare Gitea. Le credenziali del connettore sono separate dai riferimenti applicativi. I push aggiornano la vista dell’ultimo commit ricevuto. La release conserva lo SHA e il digest della propria build.

Il profilo v1 ammette un servizio per progetto, un’immagine OCI per piattaforma, zero o più variabili da secret e una pubblicazione TCP opzionale. Il server ricostruisce la rappresentazione Compose dai campi verificati, con l’immagine fissata per digest. Variabili non dichiarate, valori in chiaro, mount, privilegi, estensioni, build locali, riferimenti esterni e file aggiuntivi fuori schema bloccano la verifica. L’anteprima confronta l’immagine con quella osservata nello stack locale e segnala inventario incerto, corrispondenze ambigue, conflitti di porta, dominio occupato, proxy non aggiornato e secret mancanti. Una modifica ai permessi invalida l’anteprima precedente. La rotazione di un secret aggiorna la versione visualizzata senza alterare la release.

Opzioni esplicite della policy v1, disattivate quando assenti:

- `port` e `publish` autorizzano rispettivamente la porta interna e la porta TCP pubblicata. Il Compose deve contenere esattamente `ports: ["18080:8080"]` per `publish=18080` e `port=8080`.
- `domain`, `provider: npm` e `port` richiedono `resources.proxy: proxy.yml`. Il file contiene un solo host nella lista `hosts`, il dominio autorizzato, `provider: npm`, `ssl: automatic` e una sola voce in `routes` con `path: /`, `service` e `port` autorizzati.
- `monitor: true` richiede `resources.monitoring: monitoring.yml`. Il file indica `url: https://<dominio>/api/health` e `interval: 60s`. La policy opzionale `health_path` sostituisce il percorso predefinito per il deploy, il monitoraggio e il ripristino. Sono esclusi credenziali, query, frammenti e segmenti di risalita.
- `healthcheck: true` richiede in `deploy.healthcheck` lo stesso URL, `timeout: 60s` e `retries: 5`. Con `rollback: true` occorre anche `deploy.rollback: {enabled: true, on_failure: true}`.

Le verifiche di B12 sono di sola lettura. B13 ripete i controlli al momento della conferma e prima dell’esecuzione sull’agent.

### Gestione dei progetti e preparazione delle variabili

L’indice, la navigazione e le schede dei file sono condivisi con la demo. Il server aggiunge le configurazioni amministrative di PostgreSQL a quelle definite dall’operatore. Il perimetro di autorizzazione comprende origine, identità del repository e policy. Le scelte di deploy, gestione risorse, automazione e collegamento dei secret hanno una revisione per impedire salvataggi concorrenti obsoleti.

Per un progetto creato nel pannello i riferimenti diretti sono limitati al suo ambito. Un collegamento esterno richiede un’associazione esplicita allo stack o servizio e un host univoco. Se l’associazione scompare il riferimento resta bloccato fino alla scelta di un nuovo collegamento. Il server verifica nuovamente tutti i riferimenti nel vault con una transazione a lettura ripetibile. L’identità, la versione e la revisione del piano devono corrispondere. Il controllo impedisce anche di riutilizzare un piano dopo aver eliminato e ricreato la stessa chiave.

`POST /api/projects/{nome}/injection` è una verifica amministrativa. Il server controlla esecuzione, tentativo, SHA, digest e policy, ricostruisce le associazioni e prepara i valori soltanto durante la verifica. La risposta contiene esito e numero delle variabili. I buffer vengono azzerati al termine. Il deploy B13 ripete questi controlli al momento dell’esecuzione prima di consegnare l’ambiente all’agent.


### B13 · Esecuzione della release

La conferma amministrativa di `POST /api/projects/{nome}/deploy` usa l’ID di un piano preparato con `release`. Una nuova verifica confronta agent, immagine osservata, policy, permessi, versioni e piano dei provider. Il server accoda in River il solo identificativo del deploy nella stessa transazione che lo rende eseguibile. L’autorizzazione automatica viene acquisita alla prima registrazione della build verificata. Una riconsegna del webhook conserva la decisione iniziale. Il pianificatore seleziona le build in attesa con `FOR UPDATE SKIP LOCKED` e confronta esecuzione e tentativo nello stesso repository e nella stessa policy.

Il lock transazionale per host è condiviso con le operazioni Docker. Un indice univoco impedisce due deploy attivi sul nodo. L’agent annuncia `compose.deploy.v1`, riceve un comando tipizzato a scadenza e ricostruisce un documento Compose per un solo servizio. I valori passano nello standard input del client Docker. Il job, gli eventi e lo storico conservano solo metadati. Un esito incerto richiede verifica manuale.

I provider seguono i limiti di B10. Nel lab e sui provider HTTPS abilitati con `PILOT_PROVIDER_WRITES=1`, Pilot rilegge DNS, certificato e proxy prima di applicare le differenze approvate, verifica HTTPS con il certificato del dominio e registra il monitoraggio. In caso di errore il ritorno alla release sana richiede la stessa destinazione, autorizzazioni valide e secret ancora disponibili. Il ripristino dei campi dei provider procede in ordine inverso e verifica che conservino ancora i valori scritti dal deploy. La dichiarazione `deploy.irreversible: true` esclude il ripristino automatico.

### Strumenti della sessione Copilot

Con `--assistant-console` l’agent annuncia anche gli eseguibili `diag-*` e `fix-*` installati dall’amministratore in `/usr/local/lib/pilot-console`. Directory e file devono appartenere a root e non essere scrivibili da gruppo o altri. Riavviare l’agent dopo l’installazione. Ogni strumento viene eseguito come pilot-ai senza argomenti, con stdin chiuso. I nomi autorizzati sono quelli mostrati nel dialog e inclusi nella delega. La console accetta al massimo dodici misure numeriche per comando, una per riga come `latency_ms=25`. Usare soltanto indicatori aggregati privi di credenziali. Il riepilogo degli ultimi otto comandi resta in memoria durante la sessione. Le misure possono essere citate nella risposta della chat. Il lab include diag-memory, diag-disk e diag-http.

### B10 · Ciclo delle risorse

Le API amministrative `POST /api/reconcile/resources/plan` e `POST /api/reconcile/resources/confirm` usano piani personali validi cinque minuti. L’anteprima verifica dipendenze e conflitti, la conferma rilegge l'inventario e confronta l’impronta. Una nuova regola diventa statica. Per eliminare una risorsa gestita o esterna occorre prima renderla statica. Un esito incerto richiede una nuova sincronizzazione. Le richieste ai provider esterni non sono transazioni distribuite. La riconciliazione di gruppo ricalcola ogni differenza prima di applicarla e si ferma al primo errore. I certificati del lab sono autofirmati, quelli pubblici sono gestiti da NPM tramite Let’s Encrypt con verifica HTTP.

### B15 · Esito degli interventi in chat

Il server segue i piani della chat anche a finestra chiusa. Per un avvio, un riavvio o un aggiornamento Docker confronta, quando disponibile, il controllo HTTP del minuto precedente alla conferma con la misura successiva alla verifica del job. In presenza di un errore attende venti secondi dal termine del job per consentire al servizio di avviarsi. Una sonda in attesa può richiedere fino a cento secondi. Il resoconto distingue un esito negativo da una verifica mancante. La scheda mostra separatamente lo stato corrente. Il comando `/esito` recupera l’ultimo resoconto della conversazione. La raccolta usa PostgreSQL senza chiamare il modello o ripetere operazioni. La cancellazione della conversazione elimina i resoconti.

### B15 · Ripristino dal servizio

La chat offre `/diagnosi <id>` e `/ripristina <id>`. La diagnosi incrocia misure HTTP e inventari accessibili. Lo strumento `service_recovery_plan` accetta il solo ID servizio e risolve il container locale dal catalogo. Il piano di avvio è disponibile in Copilot per un container fermo o appena creato. Il server ricontrolla l’associazione e la manutenzione alla conferma e prima dell’invio all’agent. Il piano passa da Operations anche quando proposto dal modello. Una delega di console non conferma mai un piano.
