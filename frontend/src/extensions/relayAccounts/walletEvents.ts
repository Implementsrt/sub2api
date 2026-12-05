import type { RelayAccount } from './api'

export const relayWalletChangedEvent = 'relay-wallet-changed'
export function notifyRelayWalletChanged(relay: RelayAccount) {
  window.dispatchEvent(new CustomEvent<RelayAccount>(relayWalletChangedEvent, { detail: relay }))
}
