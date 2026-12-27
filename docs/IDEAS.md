# AvelStudio · Idee per Pilot

## Proxmox VE

Inventario, topologia e metriche richiedono solo lettura. La gestione di VM e LXC è facoltativa. Pilot verifica i permessi del token per ciascuna operazione.

- [x] **[Provider PVE e inventario](../README.md#proxmox-ve)** — Inventario in sola lettura di nodi, VM, LXC e storage per origine. Token cifrati nel vault, sincronizzazione manuale e periodica, identificazione tramite origine e VMID e indicazione dei dati obsoleti.
- [x] **[Topologia](../README.md#apparati-e-collegamenti-nella-topologia)** — Pilot collega VM e LXC al nodo PVE, riconosce gli host con agent e lascia all’amministratore le associazioni ambigue. Dopo una migrazione aggiorna la mappa mantenendo i collegamenti manuali.
- [x] **[Panoramica e metriche](../README.md#metriche-pve-in-panoramica)** — Tre pannelli ridimensionabili con filtri indipendenti per nodo e origine. Stato, CPU e RAM dei nodi, risorse assegnate e utilizzo degli ospiti, capacità e utilizzo degli storage.
- [x] **[Gestione minima delle VM](../README.md#gestione-delle-vm-pve)** — Avvio, spegnimento ordinato e riavvio dal dettaglio VM con lo stesso token dell’inventario, conferma di nome, nodo e VMID ed esito in Attività.

### Estensioni PVE

1. [x] **Gestione LXC** — Avvio, arresto ordinato e riavvio.
2. [x] **Snapshot** — Cronologia, creazione, rimozione e ripristino con conferma.
3. [x] **Impatto** — Host, stack, container, servizi e domini coinvolti.
4. [x] **Backup** — Avvio, ultima copia visibile e stato di protezione.
5. [x] **Storico e ottimizzazione** — CPU e RAM con indicazioni basate sui campioni raccolti.
6. [x] **Risorse e avvio** — CPU, RAM e avvio automatico.
7. [x] **Manutenzione orchestrata** — Finestra sui servizi, snapshot, riavvio e controlli di rientro.
8. [x] **Reti interne** — Collegamenti tra porte, bond, bridge, VLAN, reti SDN e interfacce di VM e LXC nella topologia.

## Funzionalità già disponibili

### Panoramica e navigazione

- **Panoramica personalizzata** — Ogni utente può scegliere indicatori e pannelli, filtrare le singole card, trascinarle tra colonne e inserire separatori orizzontali. I bordi consentono di ridimensionare le card fino a quattro colonne. Stato degli host e Monitoraggio hanno un minimo di due colonne quando lo spazio lo consente.
- **Header e ricerca** — La chip prima di Cerca mostra il tag Git della release oppure DEV in giallo. La ricerca globale con Ctrl+K trova pagine e risorse.
- **Attività e notifiche** — Pilot raccoglie operazioni recenti, avvisi e ripristini. Ogni utente gestisce lo stato di lettura delle notifiche.

### Infrastruttura e servizi

- **Topologia di rete** — Pilot rileva reti e host. La topologia integra l’inventario PVE e supporta anche apparati e collegamenti manuali.
- **Docker** — Pilot mostra aggiornamenti, reti condivise, dipendenze tra container, porte pubblicate, volumi e bind mount. Le dipendenze sono consultabili prima di intervenire sui container.
- **Log e monitoraggio** — Log in diretta di host, container e servizi Compose, storico opzionale con VictoriaLogs, controlli di disponibilità e finestre di manutenzione.
- **Provider e pubblicazione** — Inventario e riconciliazione per Cloudflare e Nginx Proxy Manager, gestione di DNS, proxy e certificati. Il laboratorio include i [casi di verifica per percorsi, redirect e stream](./ARCHITECTURE.md#reti-condivise-proxy-e-stream).

### Deployment e assistente

- **Progetti GitOps** — Importazione da Gitea, pipeline, manifest in `.pilot/`, verifica delle immagini e delle dipendenze, cronologia dei deploy e rollback delle release compatibili.
- **Secrets** — Archivio cifrato, riferimenti per stack e servizi, rotazione dei valori e applicazione delle variabili al deploy confermato.
- **Assistente e MCP** — Chat integrata nel server, consultazione dei dati autorizzati e preparazione di piani con conferma e tracciamento delle operazioni.

Per le procedure operative vedi il [README](../README.md). Il [piano B17](PRODUCTION.md) resta separato dalle idee per PVE.
