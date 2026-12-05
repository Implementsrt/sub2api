interface AccountBillingRow {
  total_cost?: number | null
  account_stats_cost?: number | null
  account_rate_multiplier?: number | null
  upstream_estimate?: { response_charge?: { amount: string; source: string } } | null
}

export function accountBilling(row: AccountBillingRow = {}) {
  const calculated = (row.account_stats_cost ?? row.total_cost ?? 0) * (row.account_rate_multiplier ?? 1)
  const local = Number.isFinite(calculated) ? calculated : 0
  const evidence = row.upstream_estimate?.response_charge?.amount
  const parsed = typeof evidence === 'string' && /^(?:0|[1-9]\d*)(?:\.\d+)?$/.test(evidence) ? Number(evidence) : NaN
  const actual = Number.isFinite(parsed) && parsed >= 0 && parsed <= 1e12 ? parsed : null
  const difference = actual === null ? 0 : actual - local
  return { local, actual, amount: actual ?? local, difference, mismatch: actual !== null && Math.abs(difference) > 1e-10 }
}

export const accountBilled = (row: AccountBillingRow = {}) => accountBilling(row).amount
