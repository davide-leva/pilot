# Release di Pilot su GitHub

Il [workflow](../.github/workflows/release.yml) compila per Linux amd64. Durante `npm ci` usa l’archivio di `@avel/ui` incluso in `frontend/vendor` e verificato tramite il lockfile, senza contattare il registro di Gitea. Usa il token automatico di GitHub Actions per scrivere su Packages e Releases. Il job di compilazione ha solo accesso in lettura al repository.

1. Porta il progetto su GitHub includendo il workflow, `frontend/vendor`, `frontend/scripts`, `frontend/.npmrc` e i file in `deploy/debian`. Per rendere pubblici gli allegati della release usa un repository pubblico.
2. Da **Actions → Pilot release → Run workflow** puoi provare la build senza pubblicare. Scarica l’artefatto `pilot-linux-amd64` con versione di prova `0.0.0`.
3. Per pubblicare, invia al remote GitHub un nuovo tag stabile come `v1.2.3`. Ogni tag aggiorna anche `latest`, quindi pubblica le versioni in ordine crescente.
4. Dopo la prima pubblicazione imposta [la visibilità del pacchetto GHCR](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility) su **Public** per consentire il pull anonimo. Il nome è `ghcr.io/<owner>/pilot:1.2.3`, con owner in minuscolo.

## Pubblicazione parziale

Dopo la build, i job `release` e `publish` verificano gli stessi checksum e pubblicano separatamente gli allegati GitHub e le immagini GHCR. Se uno dei due fallisce, controlla il suo log e riesegui solo i job falliti. Il tag e gli artefatti rimangono invariati.

Se GHCR restituisce `permission_denied: write_package` per un pacchetto esistente, verifica che sia il pacchetto corretto. In **Package settings → Manage Actions access** assegna al repository di Pilot il ruolo **Write**. La visibilità pubblica consente il download e non concede la scrittura. Prima di riprovare, verifica che un tag più recente non abbia già aggiornato `latest`.

## Installazione

Scarica nella stessa cartella l’immagine Docker, il pacchetto pilot-agent e `SHA256SUMS`. Sostituisci la versione negli esempi.

```sh
sha256sum -c SHA256SUMS
docker load -i pilot_1.2.3_amd64.tar.gz
```

Per eseguire il server con PostgreSQL, usa [compose.yaml](../compose.yaml) sostituendo `build: ./deploy` con `image: ghcr.io/<owner>/pilot:1.2.3`. Imposta `POSTGRES_PASSWORD` e avvia con `docker compose up -d --wait`.

Sugli host di deploy installa l’agent e usa il comando generato da Pilot per la [registrazione](../README.md). Il pacchetto installa il binario e l’unità systemd. Il primo avvio avviene dopo la registrazione.

```sh
sudo apt install ./pilot-agent_1.2.3_amd64.deb
```

Lascia selezionato **Avvio automatico (systemd)** e incolla il comando in Bash. Il comando usa `sudo /usr/bin/pilot-agent --systemd` e richiede systemd attivo. Il servizio gira come root, riparte al boot e si riavvia dopo 10 secondi in caso di errore. La registrazione salva l’identità, l’indirizzo del server, la cartella di deploy e le opzioni console in `/var/lib/pilot-agent/identity.json`, accessibile solo a root. Il codice monouso passa tramite stdin e può restare nella cronologia di Bash.

Gli aggiornamenti del pacchetto conservano il file e riavviano il servizio se era attivo. Un agent già avviato manualmente continua nella modalità precedente. Per passare a systemd, arresta il processo manuale ed esegui una nuova registrazione. La rimozione del pacchetto conserva l’identità locale. Revoca l’agent da Pilot quando dismetti l’host.

## Aggiornamenti manuali degli agent

In **Impostazioni → Agent → Aggiornamenti agent** il repository predefinito è `https://github.com/davide-leva/pilot`. Puoi usare un altro repository pubblico su github.com con lo stesso formato di release. Chi può pubblicare release su quel repository può eseguire codice come root sugli host. Proteggi i tag e le credenziali di pubblicazione.

- Installa un pacchetto con supporto systemd e aggiornamento manuale. Un agent in primo piano richiede l’installazione locale del pacchetto.
- Solo dopo la conferma dell’amministratore, Pilot trasmette all’agent selezionato la richiesta e il repository tramite il canale mTLS. Sono necessari accesso HTTPS in uscita e disponibilità delle API pubbliche di GitHub.
- L’agent controlla [l’ultima release stabile](https://docs.github.com/en/rest/releases/releases#get-the-latest-release) con tag `vX.Y.Z`. Scarica soltanto una versione superiore con nome `pilot-agent_X.Y.Z_amd64.deb` per amd64. Verifica dimensione, digest SHA-256 fornito dall’API GitHub, nome, versione e architettura del pacchetto. Il digest verifica l’integrità del file e dipende dallo stesso repository che lo pubblica.
- L’installazione attende il termine di deploy, comandi Docker e scansioni immagini dell’agent. Una unità systemd separata esegue dpkg. Il riavvio può interrompere le console aperte. Se la verifica fallisce, ripeti la richiesta dopo aver controllato i log. Non è previsto rollback automatico.
- Un’installazione già iniziata prosegue. Per la diagnostica usa `sudo journalctl -u pilot-agent -u pilot-agent-update`.

### Aggiornare un singolo agent

Nella scheda **Agent** della panoramica o nel dettaglio dell’host seleziona **Aggiorna agent**, controlla il repository e conferma con **Verifica e aggiorna**. La richiesta riguarda solo l’host selezionato e scade dopo dieci minuti. Pilot conferma il cambio di versione al successivo contatto dell’agent. Se il pulsante è disabilitato verifica che l’host sia online e che il pacchetto installato supporti il comando manuale.
