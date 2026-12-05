<template>
  <section class="space-y-4">
    <p class="text-sm text-gray-500">绑定后共用该中转站账号的面板凭证和钱包；模型调用 Key 保持当前账号配置。</p>
    <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
    <label class="block text-sm">中转站账号
      <select v-model.number="selected" class="input mt-1" :disabled="busy"><option :value="0">未绑定</option><option v-for="r in relays" :key="r.id" :value="r.id">{{ r.name }} · {{ r.base_url }}</option></select>
    </label>
    <div class="flex flex-wrap gap-3">
      <button type="button" class="btn btn-primary" :disabled="busy || selected === bound" @click="save">保存绑定</button>
      <router-link class="btn btn-secondary" :to="{ path: '/admin/relay-accounts', query: { relay: selected || undefined, account: accountId, tab: 'pricing' } }">前往中转站账号管理 / 上游定价</router-link>
    </div>
    <p v-if="notice" role="status" class="text-sm text-green-600">{{ notice }}</p>
  </section>
</template>
<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { relayAPI, type RelayAccount } from './api'
const props = defineProps<{ accountId: number }>()
const emit = defineEmits<{ changed: [] }>()
const relays = ref<RelayAccount[]>([])
const selected = ref(0)
const bound = ref(0)
const busy = ref(false)
const error = ref('')
const notice = ref('')
let alive = true
const controller = new AbortController()
onMounted(async () => {
  try {
    const value = await relayAPI.list(controller.signal)
    if (!alive) return
    relays.value = value
    bound.value = value.find(r => r.bindings.some(b => b.account_id === props.accountId))?.id || 0
    selected.value = bound.value
  } catch (e) { if (alive) error.value = (e as Error).message || '读取绑定失败' }
})
async function save() {
  busy.value = true; error.value = ''; notice.value = ''
  try {
    if (selected.value) await relayAPI.bind(selected.value, props.accountId)
    else if (bound.value) await relayAPI.unbind(bound.value, props.accountId)
    if (!alive) return
    bound.value = selected.value; notice.value = '绑定已保存；可前往中转站账号管理配置分组定价'; emit('changed')
  } catch (e) { if (alive) error.value = (e as Error).message || '保存失败' }
  finally { busy.value = false }
}
onBeforeUnmount(() => { alive = false; controller.abort() })
</script>
