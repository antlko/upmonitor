<script setup lang="ts">
import { computed } from 'vue'
import CheckLineItem from '@/components/services/CheckLineItem.vue'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { checkSummary, collapseChecks } from '@/lib/checks'
import { formatLatency, statusLabel } from '@/lib/format'
import type { IncidentDetail, ProbeAttempt } from '@/types'

const props = defineProps<{ incident: IncidentDetail }>()

/**
 * The failure that opened the incident. Only the log entry recorded at its start
 * qualifies: later entries describe the outage mid-way. Without one, the stored
 * checks are used, as long as the opening one cannot have expired.
 */
const firstFailure = computed(() => {
  const { log, checks, startedAt } = props.incident
  const start = Date.parse(startedAt)
  const entry = log.find((e) => e.status !== 'online' && Date.parse(e.ts) === start)
  // A cycle's own code and error can come from different attempts.
  const attempt = entry?.detail?.find((a) => a.status !== 'online')
  if (attempt) return attempt

  const row =
    entry ??
    checks.start.find((c) => {
      const ts = Date.parse(c.ts)
      return c.status !== 'online' && (ts === start || (!checks.expired && ts > start))
    })
  // A warning pairs the first error with the winning attempt's status code.
  return row?.status === 'warning' ? { ...row, statusCode: null } : row
})

/** One group, or two when cycles in between were left out. */
const checkGroups = computed(() => {
  const { start, end, omitted } = props.incident.checks
  const groups = omitted > 0 ? [start, end] : [[...start, ...end]]
  return groups.map(collapseChecks)
})
const hasChecks = computed(() => checkGroups.value.some((g) => g.length > 0))

const eventLabels: Record<string, string> = {
  incident_start: 'Outage started',
  incident_resolve: 'Recovered',
}

function fmtTime(iso: string): string {
  return new Date(iso).toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  })
}

function timings(a: ProbeAttempt): [string, string][] {
  const rows: [string, number | null][] = [
    ['DNS', a.dnsMs],
    ['Connect', a.connectMs],
    ['TLS', a.tlsMs],
    ['First byte', a.ttfbMs],
    ['Total', a.totalMs],
  ]
  return rows
    .filter((r): r is [string, number] => r[1] != null)
    .map(([label, ms]) => [label, formatLatency(ms)])
}

function statusClass(status: string): string {
  if (status === 'offline') return 'text-offline'
  return status === 'warning' ? 'text-warning' : 'text-online'
}
</script>

<template>
  <Card class="mt-6">
    <CardHeader>
      <CardTitle class="text-sm">What happened</CardTitle>
    </CardHeader>
    <CardContent class="space-y-5">
      <div v-if="firstFailure" class="rounded-lg border border-border bg-muted/30 px-3 py-2">
        <p class="text-xs text-muted-foreground">First error</p>
        <p class="mt-0.5 break-all font-mono text-xs">
          <span v-if="firstFailure.statusCode != null" class="font-semibold">
            HTTP {{ firstFailure.statusCode }} ·
          </span>
          {{ firstFailure.error || 'No error text' }}
        </p>
      </div>

      <section>
        <h3 class="mb-2 text-xs font-medium text-muted-foreground">Probe log</h3>
        <p v-if="incident.log.length === 0" class="text-sm text-muted-foreground">
          No detailed log recorded.
        </p>
        <div v-else class="divide-y divide-border/60 rounded-lg border border-border">
          <details v-for="entry in incident.log" :key="entry.id" class="px-3 py-2">
            <summary class="cursor-pointer font-mono text-xs">
              <span class="tabular-nums text-muted-foreground">{{ fmtTime(entry.ts) }}</span>
              <span class="ml-2 font-semibold uppercase" :class="statusClass(entry.status)">
                {{ statusLabel(entry.status) }}
              </span>
              <span class="ml-2 tabular-nums text-muted-foreground">{{ checkSummary(entry) }}</span>
              <span v-if="entry.error" class="ml-2 break-all text-muted-foreground">
                — {{ entry.error }}
              </span>
            </summary>

            <ol class="mt-2 space-y-3">
              <li
                v-for="(a, i) in entry.detail"
                :key="i"
                class="space-y-1 border-l-2 border-border pl-3 font-mono text-xs"
              >
                <p>
                  <span class="font-semibold">Attempt {{ i + 1 }}</span>
                  <span class="ml-2 tabular-nums text-muted-foreground">{{ fmtTime(a.at) }}</span>
                  <span v-if="a.statusCode != null" class="ml-2">HTTP {{ a.statusCode }}</span>
                </p>
                <p v-if="a.error" class="break-all">{{ a.error }}</p>
                <p class="flex flex-wrap gap-x-3 tabular-nums text-muted-foreground">
                  <span v-for="[label, value] in timings(a)" :key="label">
                    {{ label }} {{ value }}
                  </span>
                </p>
                <p v-if="a.remoteIp" class="text-muted-foreground">
                  IP {{ a.remoteIp }}<span v-if="a.reused"> · reused connection</span>
                </p>
                <p v-if="a.finalUrl" class="break-all text-muted-foreground">
                  Final URL {{ a.finalUrl }}
                </p>
                <dl v-if="a.headers && Object.keys(a.headers).length">
                  <div v-for="(value, name) in a.headers" :key="name" class="break-all">
                    <dt class="inline text-muted-foreground">{{ name }}:</dt>
                    <dd class="ml-1 inline">{{ value }}</dd>
                  </div>
                </dl>
                <template v-if="a.body">
                  <pre
                    class="max-h-64 overflow-auto whitespace-pre-wrap break-all rounded bg-muted/50 p-2"
                    >{{ a.body }}</pre
                  >
                  <p v-if="a.bodyTruncated" class="text-muted-foreground">Body truncated.</p>
                </template>
              </li>
            </ol>
          </details>
        </div>
      </section>

      <section>
        <h3 class="mb-2 text-xs font-medium text-muted-foreground">Checks around the incident</h3>
        <p v-if="incident.checks.expired" class="mb-2 text-sm text-muted-foreground">
          Some or all checks from this period have expired under the retention setting.
        </p>
        <p v-if="!hasChecks" class="text-sm text-muted-foreground">No stored checks.</p>
        <div v-else class="rounded-lg border border-border bg-muted/30">
          <template v-for="(group, i) in checkGroups" :key="i">
            <p
              v-if="i > 0"
              class="border-y border-border/60 px-3 py-1.5 text-center text-xs text-muted-foreground"
            >
              {{ incident.checks.omitted }} checks not shown
            </p>
            <ul class="divide-y divide-border/60 font-mono text-xs">
              <CheckLineItem v-for="line in group" :key="line.key" :line="line" />
            </ul>
          </template>
        </div>
      </section>

      <section>
        <h3 class="mb-2 text-xs font-medium text-muted-foreground">Notifications</h3>
        <p v-if="incident.notifications.length === 0" class="text-sm text-muted-foreground">
          No notification deliveries recorded.
        </p>
        <ul v-else class="space-y-1 text-xs">
          <li v-for="(n, i) in incident.notifications" :key="i" class="flex flex-wrap gap-x-2">
            <span class="tabular-nums text-muted-foreground">{{ fmtTime(n.sentAt) }}</span>
            <span class="font-medium">{{ n.channelName }}</span>
            <span class="text-muted-foreground">{{ n.channelType }}</span>
            <span>{{ eventLabels[n.event] ?? n.event }}</span>
            <span :class="n.status === 'sent' ? 'text-online' : 'text-offline'">{{ n.status }}</span>
          </li>
        </ul>
      </section>
    </CardContent>
  </Card>
</template>
