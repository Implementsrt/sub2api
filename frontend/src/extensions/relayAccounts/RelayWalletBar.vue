<template>
  <div v-if="pinned.length || failed" class="flex items-center gap-2 overflow-x-auto border-t border-gray-200/50 px-3 py-1.5 text-xs dark:border-dark-700/50" aria-label="中转站余额">
    <router-link to="/admin/relay-accounts" class="shrink-0 text-gray-500 hover:text-primary-600">中转站</router-link>
    <a v-for="relay in pinned" :key="relay.id" :href="rechargeURL(relay)" target="_blank" rel="noopener noreferrer"
       class="group flex shrink-0 items-center gap-3 rounded-xl border px-3 py-1.5 transition-colors hover:shadow-sm"
       :class="walletLow(relay) ? 'border-red-200 bg-red-50 text-red-600 hover:bg-red-100 dark:border-red-900/50 dark:bg-red-900/20 dark:text-red-400' : relay.wallet_error ? 'border-amber-200 bg-amber-50 text-amber-700 dark:border-amber-900/50 dark:bg-amber-900/20 dark:text-amber-400' : 'border-primary-100 bg-primary-50 text-primary-700 hover:bg-primary-100 dark:border-primary-800/40 dark:bg-primary-900/20 dark:text-primary-300'"
       :title="walletHint(relay)">
      <WalletAmount :balance="relay.wallet_balance" :label="relay.name" :low="walletLow(relay)" :error="!!relay.wallet_error" />
      <span class="flex flex-col items-end gap-0.5 text-[10px] opacity-70"><span>{{ walletLow(relay) ? '余额偏低' : relay.wallet_error ? '同步异常' : 'USD' }}</span><span class="group-hover:opacity-100">充值 ↗</span></span>
    </a>
    <span v-if="failed" class="shrink-0 text-amber-600">{{ pinned.length ? '余额快照读取失败，保留上次结果' : '余额快照暂不可用' }}</span>
  </div>
</template>
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { watch } from 'vue'
import { relayAPI, rechargeURL, walletHint, walletLow, type RelayAccount } from './api'
import WalletAmount from './WalletAmount.vue'
const relays = ref<RelayAccount[]>([])
const failed = ref(false)
const pinned = computed(() => relays.value.filter(r => r.pinned).sort((a, b) => a.sort_order - b.sort_order || a.id - b.id))
const controller = new AbortController()
let alive = true
let loading = false
async function load() {
  if (loading) return
  loading = true
  try { const value = await relayAPI.list(controller.signal); if (alive) { relays.value = value; failed.value = false } }
  catch { if (alive) failed.value = true }
  finally { loading = false }
}
const route = useRoute()
watch(() => route.fullPath, () => { void load() })
onMounted(load)
window.addEventListener('relay-wallet-order-changed', load)
const timer = setInterval(() => { if (!document.hidden) void load() }, 60000)
onBeforeUnmount(() => { alive = false; controller.abort(); clearInterval(timer); window.removeEventListener('relay-wallet-order-changed', load) })
</script>
