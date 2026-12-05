import { describe, expect, it } from 'vitest'
import { accountBilling } from './accountBilling'

describe('response account charge', () => {
  const local = { total_cost: 2, account_stats_cost: 1, account_rate_multiplier: 0.25 }
  const row = (amount: string) => ({ ...local, upstream_estimate: { response_charge: { amount, source: 'usage.actual_cost' } } })
  it('prefers explicit response money, including zero, and compares the local account rate', () => {
    expect(accountBilling(local)).toMatchObject({ amount: 0.25, actual: null, mismatch: false })
    expect(accountBilling(row('0.3'))).toMatchObject({ amount: 0.3, local: 0.25, mismatch: true })
    expect(accountBilling(row('0'))).toMatchObject({ amount: 0, difference: -0.25, mismatch: true })
    expect(accountBilling(row('0.25'))).toMatchObject({ amount: 0.25, mismatch: false })
    expect(accountBilling(row('0.25000000000001')).mismatch).toBe(false)
  })
  it.each(['', '-1', 'NaN', 'Infinity', '1e100', '1000000000001'])('ignores invalid money %s', amount => {
    expect(accountBilling(row(amount))).toMatchObject({ amount: 0.25, actual: null, mismatch: false })
  })
})
