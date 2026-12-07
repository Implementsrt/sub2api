import type { RelayAccount } from './api'

export const relayWalletChangedEvent = 'relay-wallet-changed'
export const relayDeletedEvent = 'relay-deleted'
export function notifyRelayDeleted(id: number) {
  window.dispatchEvent(new CustomEvent<number>(relayDeletedEvent, { detail: id }))
}
export function notifyRelayWalletChanged(relay: RelayAccount) {
  window.dispatchEvent(new CustomEvent<RelayAccount>(relayWalletChangedEvent, { detail: relay }))
}
