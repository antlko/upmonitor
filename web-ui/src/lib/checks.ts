import { formatLatency } from '@/lib/format'
import type { CheckRow } from '@/types'

/** A run of successful checks, or one check that was not a success. */
export type CheckLine =
  | { kind: 'ok'; key: string; count: number; from: string; to: string; avg: number | null }
  | { kind: 'event'; key: string; row: CheckRow }

/**
 * Successful checks are the boring majority, so consecutive ones collapse into
 * a single summary line and anything that failed stays expanded. Rows may be in
 * either chronological order; lines keep the order of the input.
 */
export function collapseChecks(rows: CheckRow[]): CheckLine[] {
  const out: CheckLine[] = []
  let run: CheckRow[] = []

  const flush = () => {
    if (run.length === 0) return
    const latencies = run.map((r) => r.latencyMs).filter((v): v is number => v != null)
    const avg = latencies.length
      ? latencies.reduce((sum, v) => sum + v, 0) / latencies.length
      : null
    // Timestamps share one ISO format, so they order as strings.
    const [from, to] = [run[0]!.ts, run[run.length - 1]!.ts].sort()
    out.push({ kind: 'ok', key: `ok-${run[0]!.id}`, count: run.length, from: from!, to: to!, avg })
    run = []
  }

  for (const row of rows) {
    if (row.status === 'online') {
      run.push(row)
      continue
    }
    flush()
    out.push({ kind: 'event', key: `ev-${row.id}`, row })
  }
  flush()
  return out
}

/** The compact facts of one check: code, latency and attempt count. */
export function checkSummary(row: {
  statusCode: number | null
  latencyMs: number | null
  attempts: number
}): string {
  const bits: string[] = []
  if (row.statusCode != null) bits.push(`HTTP ${row.statusCode}`)
  if (row.latencyMs != null) bits.push(formatLatency(row.latencyMs))
  if (row.attempts > 1) bits.push(`attempt ${row.attempts}`)
  return bits.join(' · ')
}
