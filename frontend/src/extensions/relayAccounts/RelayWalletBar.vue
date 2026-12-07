<template>
  <div v-if="pinned.length || failed" class="scrollbar-hide flex min-w-0 max-w-full items-center gap-2 overflow-x-auto text-xs" aria-label="中转站余额">
    <router-link to="/admin/relay-accounts" class="shrink-0 text-gray-500 hover:text-primary-600">中转站</router-link>
    <div v-for="relay in pinned" :key="relay.id" class="flex shrink-0 items-center gap-1">
      <a :href="rechargeURL(relay)" target="_blank" rel="noopener noreferrer"
         class="group flex shrink-0 cursor-grab items-center gap-3 rounded-xl border px-3 py-1.5 transition-colors hover:shadow-sm active:cursor-grabbing"
         :class="[walletLow(relay) ? 'border-red-200 bg-red-50 text-red-600 hover:bg-red-100 dark:border-red-900/50 dark:bg-red-900/20 dark:text-red-400' : relay.wallet_error ? 'border-amber-200 bg-amber-50 text-amber-700 dark:border-amber-900/50 dark:bg-amber-900/20 dark:text-amber-400' : 'border-primary-100 bg-primary-50 text-primary-700 hover:bg-primary-100 dark:border-primary-800/40 dark:bg-primary-900/20 dark:text-primary-300', { 'opacity-50': draggedId === relay.id }]"
         :draggable="!sorting" :title="walletHint(relay)"
         @dragstart="startDrag($event, relay.id)" @dragover.prevent @drop.prevent="dropRelay(relay.id)" @dragend="endDrag" @click="handleClick">
        <WalletAmount :balance="relay.wallet_balance" :label="relay.name" :currency="walletCurrency(relay.provider)" :low="walletLow(relay)" :error="!!relay.wallet_error" />
        <span class="flex flex-col items-end gap-0.5 text-[10px] opacity-70"><span>{{ walletLow(relay) ? '余额偏低' : walletCurrency(relay.provider) }}</span><span class="group-hover:opacity-100">充值 ↗</span></span>
      </a>
      <router-link v-if="relay.wallet_error" :to="{ path: '/admin/relay-accounts', query: { relay: relay.id, tab: 'sync' } }" :aria-label="`${relay.name} · 查看余额同步异常`" class="rounded px-1 py-1.5 text-[11px] text-amber-700 hover:underline dark:text-amber-400">同步异常</router-link>
    </div>
    <span v-if="failed" class="shrink-0 text-amber-600">{{ pinned.length ? '余额快照读取失败，保留上次结果' : '余额快照暂不可用' }}</span>
    <span v-if="orderError" role="alert" class="shrink-0 text-amber-600">{{ orderError }}</span>
  </div>
</template>
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { watch } from 'vue'
import { relayAPI, rechargeURL, walletCurrency, walletHint, walletLow, type RelayAccount } from './api'
import WalletAmount from './WalletAmount.vue'
import { relayDeletedEvent, relayWalletChangedEvent } from './walletEvents'
const relays = ref<RelayAccount[]>([])
const failed = ref(false)
const sorting = ref(false)
const draggedId = ref<number | null>(null)
const orderError = ref('')
const pinned = computed(() => relays.value.filter(r => r.pinned).sort((a, b) => a.sort_order - b.sort_order || a.id - b.id))
const controller = new AbortController()
let alive = true
let loading = false
let loadGeneration = 0
let suppressClickUntil = 0
let walletChangeSequence = 0
const changedWallets = new Map<number, { relay: RelayAccount; sequence: number }>()
const deletedWallets = new Set<number>()
async function load() {
  if (loading || sorting.value || draggedId.value !== null) return
  const generation = ++loadGeneration
  const changesBeforeLoad = walletChangeSequence
  loading = true
  try {
    const value = await relayAPI.list(controller.signal)
    if (alive && generation === loadGeneration) {
      relays.value = value.filter(relay => !deletedWallets.has(relay.id)).map(relay => {
        const changed = changedWallets.get(relay.id)
        if (!changed) return relay
        if (changed.sequence <= changesBeforeLoad && relay.revision >= changed.relay.revision) { changedWallets.delete(relay.id); return relay }
        return { ...relay, ...changed.relay }
      })
      failed.value = false
    }
  }
  catch { if (alive && generation === loadGeneration) failed.value = true }
  finally { loading = false }
}
function walletChanged(event: Event) {
  const relay = (event as CustomEvent<RelayAccount>).detail
  if (!relay?.id || deletedWallets.has(relay.id)) return
  changedWallets.set(relay.id, { relay, sequence: ++walletChangeSequence })
  const index = relays.value.findIndex(item => item.id === relay.id)
  if (index < 0) relays.value.push(relay)
  else relays.value[index] = { ...relays.value[index]!, ...relay }
  failed.value = false
}
function walletDeleted(event: Event) {
  const id = (event as CustomEvent<number>).detail
  if (!Number.isSafeInteger(id) || id <= 0) return
  deletedWallets.add(id)
  changedWallets.delete(id)
  relays.value = relays.value.filter(relay => relay.id !== id)
  failed.value = false
}
function startDrag(event: DragEvent, id: number) {
  if (sorting.value) { event.preventDefault(); return }
  loadGeneration++; draggedId.value = id; orderError.value = ''
  if (event.dataTransfer) { event.dataTransfer.effectAllowed = 'move'; event.dataTransfer.setData('text/plain', String(id)) }
}
function endDrag() { draggedId.value = null; suppressClickUntil = Date.now() + 300 }
function handleClick(event: MouseEvent) {
  if (draggedId.value !== null || Date.now() < suppressClickUntil) { event.preventDefault(); event.stopPropagation() }
}
async function dropRelay(target: number) {
  const from = draggedId.value
  if (from === null || sorting.value) return
  endDrag()
  if (from === target) return
  const visible = [...pinned.value]
  const source = visible.findIndex(r => r.id === from); const destination = visible.findIndex(r => r.id === target)
  if (source < 0 || destination < 0) return
  visible.splice(destination, 0, visible.splice(source, 1)[0]!)
  // The API expects every active relay; keep hidden wallets in their existing slots.
  const previous = relays.value; let index = 0
  const reordered = [...previous].sort((a, b) => a.sort_order - b.sort_order || a.id - b.id).map(r => r.pinned ? visible[index++]! : r)
  relays.value = reordered.map((r, sort_order) => ({ ...r, sort_order }))
  sorting.value = true
  try {
    await relayAPI.reorder(reordered.map(r => r.id))
    if (alive) window.dispatchEvent(new Event('relay-wallet-order-changed'))
  } catch {
    if (alive) { relays.value = previous; orderError.value = '顺序保存失败，请重试' }
  } finally { sorting.value = false }
}
const route = useRoute()
watch(() => route.fullPath, () => { void load() })
onMounted(load)
window.addEventListener('relay-wallet-order-changed', load)
window.addEventListener(relayWalletChangedEvent, walletChanged)
window.addEventListener(relayDeletedEvent, walletDeleted)
const timer = setInterval(() => { if (!document.hidden) void load() }, 60000)
onBeforeUnmount(() => { alive = false; controller.abort(); clearInterval(timer); window.removeEventListener('relay-wallet-order-changed', load); window.removeEventListener(relayWalletChangedEvent, walletChanged); window.removeEventListener(relayDeletedEvent, walletDeleted) })
</script>
