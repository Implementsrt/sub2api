<template>
  <div v-if="pinned.length || failed" class="flex items-center gap-2 overflow-x-auto border-t border-gray-200/50 px-3 py-1.5 text-xs dark:border-dark-700/50" aria-label="中转站余额">
    <router-link to="/admin/relay-accounts" class="shrink-0 text-gray-500 hover:text-primary-600">中转站</router-link>
    <a v-for="relay in pinned" :key="relay.id" :href="rechargeURL(relay)" target="_blank" rel="noopener noreferrer"
       class="shrink-0 rounded-md border px-2 py-1 font-medium transition-colors hover:bg-gray-100 dark:hover:bg-dark-700"
       :class="walletLow(relay) ? 'border-red-300 text-red-600 dark:border-red-800 dark:text-red-400' : relay.wallet_error ? 'border-amber-300 text-amber-700 dark:border-amber-800 dark:text-amber-400' : 'border-gray-200 text-gray-700 dark:border-dark-600 dark:text-gray-200'"
       :title="walletHint(relay)">
      {{ relay.name }} <span class="ml-1 tabular-nums">{{ walletLabel(relay) }}</span><span v-if="relay.wallet_error" class="ml-1">!</span>
    </a>
    <span v-if="failed" class="shrink-0 text-amber-600">{{ pinned.length ? '余额快照读取失败，保留上次结果' : '余额快照暂不可用' }}</span>
  </div>
</template>
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { watch } from 'vue'
import { relayAPI, rechargeURL, walletHint, walletLabel, walletLow, type RelayAccount } from './api'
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
const timer = setInterval(() => { if (!document.hidden) void load() }, 60000)
onBeforeUnmount(() => { alive = false; controller.abort(); clearInterval(timer) })
</script>
