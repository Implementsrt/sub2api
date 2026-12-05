import { inject, onBeforeUnmount, watch } from 'vue'
import { routeLocationKey, routerKey } from 'vue-router'
import { getById } from '@/api/admin/accounts'
import type { Account } from '@/types'

export const accountSettingsLink = (id: number) => ({ path: '/admin/accounts', query: { edit_account: String(id) } })

// Station Key imports and associations open the standard per-Key account editor.
export function useLinkedAccountEditor(open: (account: Account) => void, failed: () => void) {
  const route = inject(routeLocationKey, null)
  const router = inject(routerKey, null)
  if (!route || !router) return
  let generation = 0
  onBeforeUnmount(() => { generation++ })
  watch(() => route.query.edit_account, async value => {
    const current = ++generation
    if (typeof value !== 'string' || !/^[1-9]\d*$/.test(value) || !Number.isSafeInteger(Number(value))) return
    try {
      const account = await getById(Number(value))
      if (current !== generation) return
      open(account)
      const query = { ...route.query }
      delete query.edit_account
      await router.replace({ path: route.path, query, hash: route.hash })
    } catch { if (current === generation) failed() }
  }, { immediate: true })
}
