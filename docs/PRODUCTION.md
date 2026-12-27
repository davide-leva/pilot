# B17 · Prima installazione in produzione

**Setup locale disponibile. Preparazione alla produzione in corso.** Obiettivo della prima beta è osservare uno o due host reali e poter rimuovere Pilot senza interrompere i servizi gestiti. Le procedure disponibili oggi sono nel [README](../README.md#avvio-locale). Il [piano operativo](PIANO_OPERATIVO.md#b17--preparazione-alla-produzione) elenca le consegne da verificare.

## Punto di partenza

Sul commit `b1e255f` sono stati verificati build standard, test Go con PostgreSQL isolato, 75 test frontend e `go vet`. Su un’istanza temporanea sono riusciti il login, la registrazione di un agent e il ripristino di un dump PostgreSQL con il contenuto originale di `/state`. Dopo il ripristino il server ha aperto il vault, il riferimento al secret di prova era presente e l’agent si è ricollegato con la stessa identità. Restano da provare il recupero su una macchina diversa, la risoluzione di un secret ripristinato e il funzionamento prolungato su infrastruttura reale.

La procedura per una nuova installazione locale è nel [README](../README.md#avvio-locale). HTTP e gRPC restano su loopback. Il wizard salva stato e impostazioni in PostgreSQL, protegge il secondo fattore con la chiave del vault e riutilizza le API di inventario. La configurazione amministrativa avanzata, il profilo HTTPS, l’installazione systemd e il ripristino completo sono attività successive. Le sezioni seguenti descrivono il traguardo di produzione.

## Bootstrap iniziale

**Obiettivo di installazione.** Con PostgreSQL incluso si deve poter arrivare alla prima dashboard senza scrivere a mano alcuna variabile nel file `.env`. L’amministratore può completare le integrazioni in seguito, da **Impostazioni**.

### Prima di aprire AvelStudio

L’installatore prepara i volumi persistenti, genera una credenziale casuale per PostgreSQL e la fornisce ai soli servizi che la usano tramite un file protetto. Se si usa un database esterno, indica come fornire la connessione e il riferimento alla credenziale. Mantiene la CA e la chiave del vault in `/state`, separate dal database.

A database nuovo, Pilot espone la configurazione iniziale su un canale locale o privato protetto. L’operatore ottiene dal comando locale un codice monouso a scadenza breve. Il codice non compare negli URL o nei log. Un codice scaduto si rigenera localmente invalidando il precedente. La sola raggiungibilità della pagina non dà diritto a creare l’amministratore.

### Procedura guidata al primo accesso

AvelStudio apre direttamente il primo passo. La barra di avanzamento mostra il passo corrente, quelli completati e quelli rimandati. Ogni schermata spiega cosa serve, offre **Indietro** e **Continua** e conserva le scelte già confermate. **Configura più tardi** è disponibile per le integrazioni facoltative. Gli errori si correggono nel passo interessato senza ricominciare. I moduli e i dialog usano `@avel/ui`.

| Passo | Cosa fa l’utente | Cosa verifica Pilot |
| --- | --- | --- |
| 1 · Amministratore | Inserisce il codice, crea il primo amministratore, sceglie la password e decide se attivare il secondo fattore. Se lo attiva, salva i codici di recupero. | Creazione dell’account e consumo del codice sono atomici. Una seconda richiesta concorrente non crea un altro amministratore. I passi successivi richiedono una sessione autenticata. |
| 2 · Provider | Sceglie fra Nginx Proxy Manager, Cloudflare e Gitea. Per ciascuno inserisce solo i dati pertinenti, seleziona **Verifica connessione** e può aggiungere un altro provider. | Distingue connessione riuscita, credenziali respinte, permessi insufficienti e destinazione irraggiungibile. Mostra quali risorse si possono leggere. Nessuna scrittura sul provider durante la prova. |
| 3 · Agent | Inserisce l’indirizzo gRPC, sceglie le opzioni ed esegue il comando con pilot-agent. Può ripetere **Aggiungi host** per ogni altro host senza uscire dalla schermata. | Aggiorna lo stato di ciascun host in diretta. Abilita **Continua** al primo collegamento verificato. È possibile uscire e riprendere da qui. |
| 4 · Monitoraggio e notifiche | Conferma nome dell’istanza, URL pubblico e fuso orario. Sceglie i servizi da osservare e, se desiderato, Telegram, Gotify o Webhook. | Mostra l’esito di ogni controllo. **Invia prova** richiede un’azione esplicita e indica il destinatario. Il pannello resta disponibile senza canali esterni. |
| 5 · Assistente e integrazioni facoltative | Può scegliere OpenAI o Ollama, modello e limiti di costo, oppure proseguire senza AI. Può rimandare MCP e telemetria esterna. | Verifica la configurazione e anticipa eventuali costi prima di una prova. La chat parte in Lettura e il bootstrap non concede Full Access. |
| 6 · Riepilogo | Rivede provider, host connessi, servizi, canali e passaggi rimandati. Con **Modifica** torna al passo scelto. Con **Apri dashboard** conclude la procedura. | Rilegge lo stato corrente e distingue i controlli riusciti, falliti e saltati. Le attività rimandate restano raggiungibili da Impostazioni senza riaprire il bootstrap. |

### Indicatore di connessione degli agent

Ogni host segue lo stesso flusso, anche se ospita Pilot. Il comando Bash include il token monouso e le opzioni selezionate. Il pannello si chiude alla registrazione dell’invito corrispondente. Rimangono hostname, IP visto da Pilot, disponibilità Docker e stato.

- **In attesa** indica che l’invito è valido e non è stato usato.
- **Registrato** indica che l’agent ha ricevuto l’identità e Pilot attende il primo heartbeat autenticato.
- **Connesso** appare solo dopo il primo heartbeat sul canale mTLS. Generare o copiare il comando non completa il passo.
- **Disconnesso** indica che l’agent ha superato la soglia di 30 secondi senza heartbeat. Alla riconnessione si aggiorna la stessa riga. L’assenza di Docker va indicata separatamente e non rende offline l’host.
- **Invito scaduto** o **Errore di registrazione** spiegano cosa correggere. Si può rigenerare il solo invito interessato, invalidando il precedente e conservando gli altri collegamenti.

**Prova di accettazione.** Registrare un host, verificare la scomparsa del comando e attendere il badge verde. Selezionare **Aggiungi host** e registrare il secondo. Scollegare e ricollegare un agent e controllare che le due righe restino distinte.

### Ripresa e chiusura

Il server salva i progressi dopo ogni passaggio e ogni collegamento confermato. Un riavvio riprende dal primo passaggio incompleto. Dopo la creazione dell’amministratore si accede sempre con login. Un’istanza già configurata o ripristinata non riapre il bootstrap. Se mancano chiavi attese, il server segnala un errore di ripristino e non genera sostituti.

I moduli sono gli stessi usati nelle Impostazioni. Nessun token di servizi esterni è necessario per terminare. AI, MCP, scritture sui provider, deploy automatici e ripristini autonomi partono disattivati.

## Dove configurare ciascun valore

| Ambito | Configurazione prevista | Applicazione |
| --- | --- | --- |
| Installazione | Volumi, porte di ascolto, database esterno, percorsi dei file protetti, eventuali limiti imposti dal gestore | Valori predefiniti per Compose. Variabili opzionali solo per deroghe necessarie prima dell’avvio. |
| Impostazioni di Pilot | Identità dell’istanza, URL, fuso orario, NPM, Cloudflare, Gitea, progetti, servizi, controlli HTTP, VictoriaLogs e VictoriaMetrics | Persistenza in PostgreSQL. Verifica delle destinazioni e degli accessi prima dell’attivazione. |
| Notifiche e assistente | Telegram, Gotify, Webhook, OpenAI o Ollama, modello, limiti di costo, conservazione, client MCP e relativi permessi | Modifiche amministrative a runtime. Le prove che inviano dati o comportano costi richiedono un’azione esplicita. |
| Credenziali | Token, password dei provider, chiavi API e segreti dei webhook | Valori cifrati nel vault. Le impostazioni conservano solo riferimenti. Nessun valore in chiaro nelle letture, nei log o nell’audit. |
| Autorizzazioni | Destinazioni consentite, scritture, deploy e regole autonome | Un amministratore abilita ogni funzione separatamente entro i limiti dell’installazione. Una regola B16 richiede comunque l’autorizzazione specifica in Operations. |
| Singolo host | Identità mTLS, socket Docker, account Linux e abilitazione della shell | Controllo locale dell’operatore dell’host. Full Access vale per tutti gli host abilitati solo durante la chat autorizzata. |

### Modifiche a runtime e aggiornamento di installazioni esistenti

- Mostrare valore effettivo, origine, stato del collegamento e necessità di riavvio. Salvare e applicare le impostazioni ordinarie senza ricreare i container. Se un cambiamento richiede il riavvio, indicare il componente interessato prima della conferma.
- Validare lato server, confrontare la revisione e mantenere l’ultima configurazione valida in caso di errore. Registrare autore, data, campi modificati ed esito. Riapplicare una revisione precedente rispettando le revoche già effettuate.
- Migrare una sola volta le impostazioni applicative esistenti con anteprima e indicazione delle variabili eliminabili. Al riavvio un vecchio valore nel `.env` non deve sovrascrivere una modifica salvata. I vincoli espliciti del gestore hanno precedenza e sono visibili come campi bloccati. Gli attuali divieti di scrittura non devono diventare autorizzazioni durante la migrazione.
- Provare installazione pulita, interruzione a metà procedura, codice scaduto e riutilizzato, doppio invio, aggiornamento da B16 e ripristino. Cambiare un parametro dal pannello, verificarne l’effetto immediato e controllare che rimanga dopo il riavvio.

## Primo giro in produzione

| Fase | Prova | Condizione per procedere |
| --- | --- | --- |
| Preparazione | VM dedicata, accesso privato, HTTPS sul reverse proxy, gRPC mTLS raggiungibile solo dagli agent, credenziali nuove, accesso di emergenza indipendente da Pilot | Login con MFA, permessi verificati, backup cifrato fuori host e ripristino riuscito in ambiente isolato. |
| Osservazione | Collegare un host non critico con agent systemd e privilegi minimi. Verificare inventario, dati obsoleti, disconnessione e riconnessione. Aggiungere il secondo host solo dopo il primo controllo. | Identità stabile, metriche attendibili, nessuna modifica inattesa. Nessuna shell AI. Solo credenziali in lettura per le integrazioni iniziali. |
| Operazione controllata | Su un servizio sacrificabile, esaminare e annullare un piano, poi confermare una nuova prova reversibile. Verificare servizio, audit e avviso sul canale di test autorizzato. | Un’unica esecuzione, esito verificabile dall’esterno e ritorno allo stato iniziale. B16 resta disattivato. |
| Osservazione prolungata | Registrare durata della prova, carico, errori, riavvii, crescita di storage e code, freschezza dei backup e tempi di recupero. Verificare anche la perdita del server Pilot con un controllo esterno. | Documentare risultati, anomalie e decisione esplicita prima di estendere l’installazione o abilitare Full Access e automazioni. |

**Quando fermarsi.** In caso di scritture inattese, perdita di accesso, identità duplicate o ripristino non verificabile, sospendere le nuove operazioni, revocare le deleghe e controllare i job già avviati. Usare l’accesso indipendente per scollegare gli agent interessati. Per tornare alla versione precedente di Pilot verificare la compatibilità dello schema oppure ripristinare insieme versione, database e stato corrispondenti. Prima di riaprire le scritture riconciliare gli effetti esterni. Ripristinare Pilot non annulla le modifiche già effettuate sugli host.
