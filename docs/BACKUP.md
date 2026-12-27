# Backup e ripristino di Pilot

## Dalla webapp

Apri **Impostazioni → Backup e ripristino** con l’account amministratore. Usa il collegamento locale oppure HTTPS. Con l’immagine Docker di Pilot puoi eseguire tutte le operazioni dal browser.

- **Crea backup**. Inserisci una passphrase di almeno 12 caratteri, ripetila e conferma con la password attuale di amministratore. Pilot salva un file cifrato nel volume persistente del server, in `/state/backups`.
- **Scarica**. Conserva una copia fuori host e la passphrase in un luogo separato. Per file grandi occorre spazio sufficiente anche sul dispositivo del browser.
- **Verifica**. Inserisci la passphrase per controllare integrità, chiavi e compatibilità dello schema.
- **Importa backup**. Seleziona un file `.pilot` scaricato da questa installazione, anche se hai eliminato la copia sul server. Pilot conserva nel volume l’impronta delle copie generate e rifiuta i file modificati o sconosciuti. Per migrare su una nuova installazione o recuperare un volume perduto usa la procedura da terminale più avanti.
- **Ripristina**. Attendi che siano terminate le operazioni sugli host. Inserisci passphrase, password di amministratore attuale e `RIPRISTINA`. Mantieni aperta la pagina durante il riavvio. Dopo il nuovo accesso trovi la copia dei dati precedenti contrassegnata come automatica. È cifrata con la passphrase del backup che hai appena ripristinato. Puoi scaricarla o ripristinarla nello stesso modo.
- **Elimina**. Conferma la rimozione con la password di amministratore. Gestisci lo spazio eliminando solo copie che non servono più.

Il server usa un processo locale di supervisione per fermare e riavviare Pilot durante lo scambio dei database. Non richiede accesso al socket Docker. Non aggiornare o riavviare il container durante il ripristino. Le copie web rimangono nel volume anche dopo la sostituzione del database.

## Dal terminale

Servono il progetto Docker Compose standard di Pilot, Python 3 e il modulo `cryptography` (su Debian e Ubuntu, `sudo apt install python3-cryptography`). La passphrase si inserisce nel terminale.

### Creare e verificare

```sh
python3 deploy/backup.py create backups/pilot-01.pilot
python3 deploy/backup.py verify backups/pilot-01.pilot
```

Scegli una passphrase lunga e unica di almeno 12 caratteri. Salvala separatamente. La perdita della passphrase rende inutilizzabile la copia. Usa un nome nuovo per ogni backup e trasferisci il file anche fuori host. La creazione può avvenire a server acceso. Evita aggiornamenti e operazioni sugli host durante la copia.

Il file contiene un dump PostgreSQL in formato custom, la chiave del vault e la CA privata degli agent. La cifratura usa AES-256-GCM con chiave derivata tramite scrypt. La creazione controlla l’integrità e legge l’indice del dump prima di pubblicare il file. Il comando `verify` controlla autenticità, chiavi e intestazione senza Docker. Per verificare l’intero recupero prova periodicamente un ripristino in una rete isolata.

Conserva a parte la configurazione Compose, il file `.env`, la versione di Pilot, le identità locali degli agent e i dati dei servizi gestiti. I volumi degli host, i log esterni e i provider restano indipendenti. Il ripristino può riattivare credenziali, agent e automazioni presenti alla data della copia.

### Sovrascrivere l’istanza attuale

Usa solo archivi prodotti da installazioni fidate. Un dump può contenere istruzioni SQL. Usa la stessa versione di Pilot e attendi la fine di deploy e operazioni. Prevedi spazio per un secondo database, la copia automatica e due dump temporanei. Il limite del singolo archivio è 60 GiB. La verifica usa file temporanei in chiaro senza nome. Imposta `TMPDIR` su un volume cifrato se necessario.

```sh
python3 deploy/backup.py restore backups/pilot-01.pilot
```

1. Controlla data e schema. Digita `RIPRISTINA` per autorizzare la sostituzione.
2. Pilot importa il dump in un database temporaneo e confronta versione dello schema e impronta della chiave del vault. Revoca sessioni, codici di setup e inviti pendenti. Annulla i lavori in coda e interrompe gli invii pendenti.
3. Il server si ferma. La procedura salva e verifica `backups/prima-del-ripristino-AAAAMMGG-HHMMSS.pilot` con **la stessa passphrase dell’archivio selezionato**. Se questa copia fallisce i dati correnti rimangono in uso.
4. La procedura sostituisce le chiavi e scambia i database, riavvia Pilot e controlla `/api/health`. Se il controllo fallisce tenta di riattivare database e chiavi precedenti. Dopo il successo elimina il vecchio database e conserva il file di sicurezza.
5. Accedi con le credenziali e il secondo fattore della copia ripristinata. Verifica gli agent, le automazioni e i provider. Eventuali azioni già eseguite sui sistemi esterni rimangono effettive.

Per tornare indietro usa di nuovo `restore` indicando la copia automatica. Anche questa operazione salva prima lo stato corrente. Su un host nuovo inizializza prima un’istanza della stessa versione con il Compose standard, poi sovrascrivila. Tieni scollegata la vecchia istanza.

Il recupero automatico richiede Docker e PostgreSQL funzionanti. Non interrompere il comando. In caso di perdita di alimentazione durante la sostituzione conserva entrambi i volumi e la copia automatica. Se le chiavi e il database non corrispondono, ripristina la copia automatica su un’istanza appena inizializzata.

## Collaudo

`python3 -B deploy/test_backup.py` usa un progetto temporaneo con rete interna, senza porte pubblicate. Richiede le immagini locali di PostgreSQL e del server (default `pilot-v2-server:latest`, configurabile con `PILOT_TEST_IMAGE`).

Imposta `PILOT_WEB_TEST=1` per il test HTTP con ripristino completo. Con `PILOT_BROWSER_TEST=1` il test usa Playwright e pubblica il server temporaneo su una porta libera di loopback. Servono Node e Playwright con Chromium.
