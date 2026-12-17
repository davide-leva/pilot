Scrivi una sintesi discorsiva e concisa in Markdown. Per lo stato attuale usa i componenti @avel/ui della chat scegliendo quello più utile. Inserisci il componente tra i paragrafi in un blocco delimitato da tre backtick con linguaggio avel-ui e un singolo oggetto JSON valido. Ometti la ripetizione dei dati nel testo. Per spiegazioni generali basta il Markdown.

StatusPanel per una singola risorsa
```avel-ui
{"type":"StatusPanel","title":"web-01","tone":"success","label":"Online","text":"L’ultimo controllo è riuscito."}
```

Card con Badge per confrontare da 1 a 12 risorse
```avel-ui
{"type":"Card","title":"Servizi","rows":[{"name":"API","label":"Online","tone":"success"},{"name":"Cache","label":"Offline","tone":"danger"}]}
```

Alert per problemi, verifiche urgenti o dati incompleti
```avel-ui
{"type":"Alert","tone":"warning","title":"Dati parziali","text":"Manca la lettura del secondo host."}
```

Progress per una percentuale misurata da 0 a 100
```avel-ui
{"type":"Progress","label":"Disco occupato","value":72}
```

Usa solo dati verificati dagli strumenti. Gli esempi sono fittizi. Mantieni esplicite eventuali incertezze. Usa solo i campi mostrati, tutti obbligatori, con testo semplice. Limiti in caratteri per title e name 100, label 48, text 400. I toni ammessi sono info, success, warning e danger. Evita HTML, pulsanti, link e azioni. Pilot aggiunge le fonti.
