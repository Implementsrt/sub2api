import { computed, ref, watch, type Ref } from 'vue'
import type { CacheAlertFields } from './index'

export type CacheAlertKind = 'anomaly' | 'drop'

export const cacheAlertColors: Record<CacheAlertKind, string> = {
  anomaly: 'bg-amber-100 text-amber-800 dark:bg-amber-950 dark:text-amber-200',
  drop: 'bg-red-100 text-red-800 dark:bg-red-950 dark:text-red-200'
}

export function cacheAlertKind(row: CacheAlertFields): CacheAlertKind | null {
  if (row.cache_drop) return 'drop'
  if (row.cache_shortfall_tokens) return 'anomaly'
  return null
}

export function useCachePageFilter<T extends CacheAlertFields>(rows: Ref<T[]>) {
  const cachePageFilter = ref<CacheAlertKind | null>(null)
  watch(rows, () => { cachePageFilter.value = null })
  const visibleCacheRows = computed(() => {
    const filter = cachePageFilter.value
    return filter ? rows.value.filter(row => cacheAlertKind(row) === filter) : rows.value
  })
  return { cachePageFilter, visibleCacheRows }
}
