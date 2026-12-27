import { tr } from './i18n.js'
export const archerModel = 'tplink-archer-nx200'
export const fritzModel = 'avm-fritzbox'
export const isFritz = (router) => router?.model === fritzModel
export const routerName = (router) =>
  isFritz(router) ? router.hardware || 'FRITZ!Box' : 'TP-Link Archer NX200'
export const routerChoices = tr('TP-Link Archer NX200 and FRITZ!Box')
