<template>
  <section class="border-b border-gray-100 px-4 py-2 text-sm dark:border-dark-700/50">
    <div class="flex flex-wrap items-center gap-2">
      <span v-if="showAccountCost || !summary">{{ labels.cacheToday }}</span>
      <button
        v-if="summary"
        type="button"
        :aria-expanded="expanded"
        :title="showAccountCost ? labels.cacheCost : undefined"
        class="inline-flex items-center gap-1 font-medium tabular-nums hover:underline"
        :class="costColor(summary)"
        @click="expanded = !expanded"
      >
        {{ showAccountCost ? cost(summary) : labels.cacheToday }}
        <Icon :name="expanded ? 'chevronUp' : 'chevronDown'" size="xs" />
      </button>
      <span v-else class="text-xs text-gray-500">{{ failed ? labels.unavailable : labels.cacheLoading }}</span>
      <slot name="page-counts" />
      <span v-if="showAccountCost && summary?.unpriced" class="text-xs text-gray-500">{{ unpriced(summary) }}</span>
    </div>
    <div v-if="expanded && summary" class="mt-2 space-y-2">
      <p v-if="!summary.groups.length" class="text-xs text-gray-500">{{ labels.cacheNoDetails }}</p>
      <component
        :is="admin ? 'details' : 'div'"
        v-for="account in accounts"
        :key="account.id"
        :class="admin && 'rounded border border-gray-100 p-2 dark:border-dark-700'"
      >
        <summary v-if="admin" class="cursor-pointer">
          {{ account.name }} <span class="ml-1 tabular-nums" :class="costColor(account)">{{ cost(account) }}</span>
        </summary>
        <button
          v-for="group in account.groups"
          :key="group.model"
          type="button"
          class="flex w-full flex-wrap items-center justify-between gap-2 rounded px-2 py-1 text-left text-xs hover:bg-gray-100 dark:hover:bg-dark-700"
          :aria-pressed="isSelected(group)"
          @click="select(group)"
        >
          <span>{{ group.model }}</span>
          <span class="flex flex-wrap gap-2 text-gray-500">
            {{ labels.cacheAnomaly }} {{ group.anomalies }} · {{ labels.cacheDrop }} {{ group.drops }}
            <span v-if="showAccountCost" class="tabular-nums" :class="costColor(group)">{{ cost(group) }}</span>
          </span>
        </button>
      </component>
      <div v-if="selected" class="mt-2 rounded border border-gray-100 p-2 dark:border-dark-700">
        <div class="flex items-center justify-between gap-2 px-2 text-xs font-medium">
          <span>{{ selected.model }}</span>
          <button type="button" :aria-label="t('common.close')" @click="closeDetails"><Icon name="x" size="xs" /></button>
        </div>
        <p v-if="!detailPage" class="px-2 py-1 text-xs text-gray-500">{{ detailFailed ? labels.unavailable : labels.cacheLoading }}</p>
        <p v-else-if="!detailPage.items.length" class="px-2 py-1 text-xs text-gray-500">{{ labels.cacheNoDetails }}</p>
        <ul v-else class="divide-y divide-gray-100 dark:divide-dark-700">
          <li v-for="row in detailPage.items" :key="row.id" class="flex flex-wrap items-center gap-2 px-2 py-1 text-xs">
            <time :datetime="row.created_at" class="tabular-nums text-gray-500">{{ clock.format(new Date(row.created_at)) }}</time>
            <CacheMonitoringCell :row="row" />
            <template v-if="showAccountCost">
              <CacheExtraCost class="ml-auto" :amount="row.cache_extra_cost" />
              <span v-if="row.cache_extra_cost == null" class="ml-auto text-gray-500">—</span>
            </template>
          </li>
        </ul>
        <Pagination
          v-if="detailPage && detailPage.total > detailPage.page_size"
          :page="detailPage.page"
          :page-size="detailPage.page_size"
          :total="detailPage.total"
          :show-page-size-selector="false"
          @update:page="loadDetails"
        />
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiClient } from '@/api/client'
import Pagination from '@/components/common/Pagination.vue'
import Icon from '@/components/icons/Icon.vue'
import type { PaginatedResponse } from '@/types'
import CacheExtraCost from './CacheExtraCost.vue'
import CacheMonitoringCell from './CacheMonitoringCell.vue'
import { formatCacheExtraCost, usePersonalUsageLabels, type CacheAlertFields } from './index'

interface Totals {
  extra_cost: number
  anomalies: number
  drops: number
  unpriced: number
}
interface Group extends Totals {
  model: string
  account_id?: number
  account_name?: string
}
interface Summary extends Totals {
  groups: Group[]
}
interface Detail extends CacheAlertFields {
  id: number
  created_at: string
}

const props = withDefaults(defineProps<{ admin?: boolean; refresh: number; showAccountCost?: boolean }>(), {
  showAccountCost: true,
})
const { t } = useI18n()
const labels = usePersonalUsageLabels()
const clock = new Intl.DateTimeFormat('en-GB', { timeStyle: 'medium', timeZone: 'Asia/Shanghai' })
const endpoint = computed(() => props.admin ? '/admin/usage/cache-today' : '/usage/cache-today')
const summary = ref<Summary | null>(null)
const expanded = ref(false)
const failed = ref(false)
const selected = ref<Group | null>(null)
const detailPage = ref<PaginatedResponse<Detail> | null>(null)
const detailFailed = ref(false)
let summaryRequest: AbortController | undefined
let detailRequest: AbortController | undefined

const accounts = computed(() => {
  const result = new Map<number, Totals & { id: number; name: string; groups: Group[] }>()
  for (const group of summary.value?.groups ?? []) {
    const id = group.account_id ?? 0
    let account = result.get(id)
    if (!account) {
      account = { id, name: group.account_name || `#${id}`, groups: [], extra_cost: 0, unpriced: 0, anomalies: 0, drops: 0 }
      result.set(id, account)
    }
    account.groups.push(group)
    account.extra_cost += group.extra_cost
    account.unpriced += group.unpriced
    account.anomalies += group.anomalies
    account.drops += group.drops
  }
  return [...result.values()].sort((a, b) => b.extra_cost - a.extra_cost)
})

function cost(total: Totals): string {
  if (total.unpriced > 0 && total.unpriced === total.anomalies + total.drops) return '—'
  const precision = total.extra_cost > 0 && total.extra_cost < 0.01 ? 4 : 2
  return formatCacheExtraCost(total.extra_cost, precision)
}

function costColor(total: Totals): string {
  return total.extra_cost > 0 ? 'text-red-600 dark:text-red-400' : 'text-gray-500 dark:text-gray-400'
}

function unpriced(total: Totals): string {
  return labels.value.cacheUnpriced.replace('{count}', String(total.unpriced))
}

function isSelected(group: Group): boolean {
  return selected.value?.model === group.model && selected.value?.account_id === group.account_id
}

function closeDetails() {
  detailRequest?.abort()
  selected.value = null
  detailPage.value = null
}

function select(group: Group) {
  if (isSelected(group)) {
    closeDetails()
    return
  }
  selected.value = group
  void loadDetails(1)
}

async function loadDetails(page: number) {
  const group = selected.value
  if (!group) return
  detailRequest?.abort()
  const request = new AbortController()
  detailRequest = request
  detailPage.value = null
  detailFailed.value = false
  try {
    const { data } = await apiClient.get<PaginatedResponse<Detail>>(endpoint.value, {
      params: { model: group.model, account_id: group.account_id, page, page_size: 20 },
      signal: request.signal
    })
    if (!request.signal.aborted) detailPage.value = data
  } catch {
    if (!request.signal.aborted) detailFailed.value = true
  }
}

watch([endpoint, () => props.refresh], async () => {
  summaryRequest?.abort()
  closeDetails()
  const request = new AbortController()
  summaryRequest = request
  failed.value = false
  try {
    const { data } = await apiClient.get<Summary>(endpoint.value, { signal: request.signal })
    if (!request.signal.aborted) summary.value = data
  } catch {
    if (!request.signal.aborted) {
      summary.value = null
      failed.value = true
    }
  }
}, { immediate: true })

onUnmounted(() => {
  summaryRequest?.abort()
  detailRequest?.abort()
})
</script>
