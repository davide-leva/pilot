import test from 'node:test'
import assert from 'node:assert/strict'
import { activityMessage, timelineEntry, pveResource } from './activity.js'
import { languages } from './i18n.js'

test('historic and new activity rows render identically in every language', () => {
  for (const code of Object.keys(languages)) {
    for (const [kind, legacy, current] of [
      [
        'catalog',
        'Intervento AI completato · 2 chiamate · 0 recuperi · 6789 token',
        'AI task completed · Calls 2 · Retries 0 · Tokens 6789',
      ],
      ['catalog', 'Inventario aggiornato · npm', 'Inventory updated · npm'],
      [
        'catalog',
        'Files · Spostamento · host 3 → host 5 · Completato',
        'Files · Move · host 3 → host 5 · Completed',
      ],
      [
        'catalog',
        'Files · Download ZIP richiesto · 2 file',
        'Files · ZIP download requested · Files 2',
      ],
      [
        'catalog',
        'Aggiornamento agent host 12 · build',
        'Agent update on host 12 · build',
      ],
      [
        'docker',
        'web · Arresto e rimozione verificati',
        'web · Stop and removal verified',
      ],
      ['inventory', 'Piano pronto per la revisione', 'Plan ready for review'],
      ['console', 'Comando inviato', 'Command sent'],
      [
        'deploy',
        'Compose ha confermato l’avvio del servizio.',
        'Compose confirmed service startup.',
      ],
      [
        'pve',
        'Snapshot blue · Agent online · Servizi Docker verificati · HTTP verificato su 1 di 2 servizi',
        'Snapshot blue · Agent online · Docker services verified · HTTP verified for 1 of 2 services',
      ],
    ]) {
      const rendered = activityMessage(current, kind, code)
      assert.equal(
        activityMessage(legacy, kind, code),
        rendered,
        legacy + ' ' + code,
      )
      if (code !== 'en')
        assert.notEqual(rendered, current, current + ' ' + code)
    }
  }
})

test('localized activity fields preserve names, refs and unknown messages', () => {
  assert.equal(
    activityMessage('Service created · Settings · Completed', 'catalog', 'it'),
    'Servizio creato · Settings · Completed',
  )
  assert.equal(
    activityMessage('Servizio salvato · Impostazioni', 'catalog', 'en'),
    'Service saved · Impostazioni',
  )
  assert.equal(
    activityMessage('Secret · create · Create · foo', 'secret', 'it'),
    'Segreto · Crea · Create · foo',
  )
  assert.equal(
    activityMessage('docker.stop · Files · Invio all’agent', 'operation', 'en'),
    'Shutdown · Files · Sending to the agent',
  )
  assert.equal(activityMessage('exit:56', 'console', 'fr'), 'Code de sortie 56')
  assert.equal(
    activityMessage('manual note · Settings', 'catalog', 'de'),
    'manual note · Settings',
  )
  assert.equal(activityMessage(null, 'inventory', 'en'), null)
})

test('PVE timeline distinguishes resource labels from user data', () => {
  const resource = 'PVE · Riavvio · Riavvio · node · VM 42 Settings'
  assert.equal(
    pveResource(resource, 'en'),
    'PVE · Restart · Riavvio · node · VM 42 Settings',
  )
  const event = {
    source: 'operation',
    pve_resource: resource,
    message: resource + ' · Operazione completata da Proxmox',
  }
  assert.equal(
    timelineEntry(event).message,
    'PVE · Restart · Riavvio · node · VM 42 Settings · Operation completed by Proxmox',
  )
  assert.ok(event.message.endsWith('da Proxmox'))
})
