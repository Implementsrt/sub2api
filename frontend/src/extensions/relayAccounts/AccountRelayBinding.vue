<template>
  <section class="space-y-4">
    <p v-if="relays.find(r => r.id === selected)?.provider === 'aicoming'" class="text-sm text-gray-500">绑定 AIComing 后会同步钱包和公开定价。模型官方折扣可在上游定价查看。</p>
    <p v-else class="text-sm text-gray-500">选择此 Key 所属的中转站登录账号，用于读取面板数据和共享钱包。关联后默认开启此 Key 的倍率定时同步，可在“账号设置”中调整；分组与定价独立保存。</p>
    <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
    <label class="block text-sm">中转站账号
      <select v-model.number="selected" class="input mt-1" :disabled="busy"><option :value="0">未绑定</option><option v-for="r in relays" :key="r.id" :value="r.id">{{ r.name }} · {{ r.base_url }}</option></select>
    </label>
    <div class="flex flex-wrap gap-3">
      <button type="button" class="btn btn-primary" :disabled="busy || selected === bound" @click="save">保存绑定</button>
      <router-link class="btn btn-secondary" :to="{ path: '/admin/relay-accounts', query: { relay: bound || undefined } }">管理中转站登录账号</router-link>
    </div>
    <p v-if="notice" role="status" class="text-sm text-green-600">{{ notice }}</p>
  </section>
</template>
<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { relayAPI, type RelayAccount } from './api'
const props = defineProps<{ accountId: number }>()
const emit = defineEmits<{ loaded: [relayId: number]; changed: [relayId: number] }>()
const relays = ref<RelayAccount[]>([])
const selected = ref(0)
const bound = ref(0)
const busy = ref(true)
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
    emit('loaded', bound.value)
  } catch (e) { if (alive) error.value = (e as Error).message || '读取绑定失败' }
  finally { busy.value = false }
})
async function save() {
  busy.value = true; error.value = ''; notice.value = ''
  try {
    if (selected.value) await relayAPI.bind(selected.value, props.accountId)
    else if (bound.value) await relayAPI.unbind(bound.value, props.accountId)
    if (!alive) return
    bound.value = selected.value
    notice.value = relays.value.find(r => r.id === bound.value)?.provider === 'aicoming'
      ? '绑定已保存，后台会同步余额和公开定价'
      : '绑定已保存，请在下方配置此 Key 的上游分组与定价'
    emit('changed', bound.value)
  } catch (e) { if (alive) error.value = (e as Error).message || '保存失败' }
  finally { busy.value = false }
}
onBeforeUnmount(() => { alive = false; controller.abort() })
</script>
