# Lingue di Pilot

L’inglese è la lingua sorgente, predefinita e di riserva. Il selettore in **Impostazioni → Lingua** e nel primo passaggio della configurazione iniziale offre inglese, italiano, tedesco, francese e spagnolo. La preferenza viene salvata in `localStorage` con la chiave `pilot.language`. Cambiare lingua ricarica la pagina per inizializzare le etichette dei moduli e i formattatori. Il percorso e la sessione restano invariati. Salvare prima le modifiche nei moduli aperti.

## Aggiungere una lingua

1. Copiare `en.json` in un nuovo catalogo, per esempio `pt.json`. Conservare le chiavi inglesi. Tradurre i valori. Il sistema usa l’inglese come riserva durante lo sviluppo. I test richiedono un catalogo completo.
2. Importare il file in `../i18n.js` e aggiungere al registro `languages` una voce come `pt: { name: 'Português', locale: 'pt-PT', messages: pt }`. Il selettore legge il registro.
3. Per la chat, aggiungere il codice e il nome inglese della lingua a `chatLanguages` in `internal/server/assistant_language.go`. Creare `internal/server/locales/pt.json` usando le chiavi di `internal/server/locales/it.json`. Conservare i segnaposto Go come `%s` e `%v`, gli spazi e i delimitatori Markdown. Il server incorpora i cataloghi durante la compilazione. Le descrizioni inglesi degli strumenti sono in `chatToolHelp` e vanno incluse nel catalogo.
4. Eseguire `npm test` e `npm run build` da `frontend`, poi `sh deploy/test.sh` dalla radice con Docker disponibile. Controllare i testi lunghi, le date, il separatore decimale e il menu mobile. I test Playwright `e2e/login.cjs` ed `e2e/activity.cjs` usano API simulate.

## Scrivere testi per l’interfaccia

Usare `tr('Save')` anche per le etichette accessibili e gli errori. Aggiungere la chiave a `en.json` e la traduzione a ciascun catalogo. Il provider dei componenti Avel riceve lo stesso catalogo, comprese le etichette OTP. I test controllano le chiavi statiche, la corrispondenza dei due cataloghi e i parametri. Preferire frasi intere con parametri nominati per consentire di riordinare le parole.

```js
tr('Step {step} of {total}', { step, total: steps.length })
tr('{count} operations', { count: usage.calls })
```

Per i plurali usare un oggetto con le categorie di `Intl.PluralRules` della lingua e sempre la forma `other`. Quando due usi della stessa parola richiedono traduzioni diverse, distinguere le chiavi con un contesto. Per esempio `Active` e `Active [feminine]` hanno entrambe valore inglese `Active`. Per date e numeri usare `locale` esportato da `../i18n.js`.

Mantenere invariati gli identificatori di protocollo, i valori dei moduli, i nomi delle risorse e i contenuti inseriti dagli utenti. Usare `serverText` solo per messaggi e valori noti che le API restituiscono ancora in italiano. La corrispondenza è esatta. I testi dinamici non riconosciuti conservano la lingua di origine.

## Lingua della chat

Il client invia `X-Pilot-Language` a ogni nuova richiesta della chat. Il server accetta solo lingue registrate. Se il valore manca o non è supportato, usa l’inglese. La lingua resta associata al turno anche durante l’esecuzione asincrona. OpenAI e Ollama ricevono istruzioni per la risposta e il titolo. Le risposte guidate usano il catalogo locale. Le conversazioni esistenti adottano la nuova lingua dal turno successivo. Lo storico, i comandi e l’output della console restano invariati.
