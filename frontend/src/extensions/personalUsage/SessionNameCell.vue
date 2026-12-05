<template>
  <div class="flex w-[15ch] max-w-[15ch] flex-col items-start gap-1" :title="details" data-testid="session-name-cell">
    <button v-if="row.session_name" type="button" class="block w-full truncate text-left text-sm hover:text-primary-600 hover:underline" @click="emit('search', row.session_identity?.thread_id || row.session_id || row.session_name)">{{ row.session_name }}</button>
    <span v-else class="block w-full truncate text-sm">—</span>
    <span v-if="tool" class="rounded bg-blue-50 px-1.5 py-0.5 text-xs text-blue-700 dark:bg-blue-900/30 dark:text-blue-300">{{ labels.toolCall }}</span>
    <span v-if="kindLabel" class="rounded bg-blue-50 px-1.5 py-0.5 text-xs text-blue-700 dark:bg-blue-900/30 dark:text-blue-300">{{ kindLabel }}</span>
    <span v-if="!exact && !tool" class="rounded bg-amber-50 px-1.5 py-0.5 text-xs text-amber-700 dark:bg-amber-900/30 dark:text-amber-300">{{ labels.threadMissing }}</span>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { usePersonalUsageLabels, type PersonalUsageLog } from './index'
const props = defineProps<{ row: PersonalUsageLog }>()
const emit = defineEmits<{ search: [value: string] }>()
const labels = usePersonalUsageLabels()
const exact = computed(() => props.row.session_identity?.match === 'thread')
const tool = computed(() => props.row.session_identity?.kind === 'tool')
const kindLabel = computed(() => {
  const identity = props.row.session_identity
  if (identity?.subagent === 'guardian') return labels.value.guardian
  if (identity?.subagent) return `${labels.value.subagent}${identity.subagent === 'subagent' ? '' : ` · ${identity.subagent}`}`
  if (identity?.kind === 'memory') return labels.value.memory
  if (identity?.kind && !['turn', 'prewarm', 'compaction', 'tool'].includes(identity.kind)) return identity.kind
  return ''
})
const details = computed(() => [
  props.row.session_name || labels.value.noTitle,
  tool.value ? labels.value.relatedSession : exact.value ? labels.value.exactThread : labels.value.identityMissing,
  tool.value && !props.row.session_id && !props.row.session_identity?.thread_id && labels.value.noSession,
  props.row.session_identity?.thread_id && `Thread ID: ${props.row.session_identity.thread_id}`,
  props.row.session_identity?.parent_thread_id && `Parent Thread ID: ${props.row.session_identity.parent_thread_id}`,
  props.row.session_id && `Session ID: ${props.row.session_id}`,
].filter(Boolean).join('\n'))
</script>
