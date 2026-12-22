<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Copy, LoaderCircle } from '@lucide/vue'
import DiagnosticsAttempt from '@/components/incidents/DiagnosticsAttempt.vue'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { toast } from '@/components/ui/sonner'
import { api } from '@/api'
import { formatLatency } from '@/lib/format'
import type { CheckDiagnostics, IncidentDiagnostics, IncidentLogEntry } from '@/types'

const props = defineProps<{ incidentId: number; ongoing: boolean }>()

// Mirrors logHead in the backend's db/diagnostics.go.
const LOG_HEAD = 200

const data = ref<IncidentDiagnostics | null>(null)
const failed = ref(false)

async function load() {
  try {
    data.value = await api.getIncidentDiagnostics(props.incidentId)
    failed.value = false
  } catch {
    failed.value = true
  }
}

let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  load()
  if (props.ongoing) timer = setInterval(load, 10_000)
})
onUnmounted(() => clearInterval(timer))

const phaseText: Record<CheckDiagnostics['phase'], string> = {
  dns: 'The host name could not be resolved.',
  connect: 'No connection to the server could be established.',
  tls: 'The TLS handshake failed.',
  send: 'The connection broke while the request was being sent.',
  wait: 'The request was sent, but no response arrived.',
  response: 'The server answered, but not with an expected status code.',
}

// The stored cause if there is one; otherwise the first failed check of the
// incident, which is all that older incidents have.
const firstFailure = computed(() =>
  data.value?.log.find((e) => e.position === 'during' && e.status !== 'online'),
)
const causeAttempts = computed(() => data.value?.cause ?? [])
const summary = computed(() => {
  const failedAttempt = [...causeAttempts.value].reverse().find((a) => a.error)
  if (failedAttempt) return phaseText[failedAttempt.phase]
  const row = firstFailure.value
  if (!row) return null
  if (row.status === 'warning') return 'The check failed, then succeeded on a retry.'
  if (row.statusCode != null) return phaseText.response
  return 'The check failed before a response was received.'
})

function fmt(iso: string): string {
  return new Date(iso).toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  })
}

function line(e: IncidentLogEntry): string {
  const bits: string[] = [e.status.toUpperCase()]
  if (e.statusCode != null) bits.push(`HTTP ${e.statusCode}`)
  if (e.latencyMs != null) bits.push(formatLatency(e.latencyMs))
  if (e.attempts > 1) bits.push(`${e.attempts} attempts`)
  if (e.error) bits.push(e.error)
  return bits.join(' · ')
}

// The gap left by omitted checks sits before this entry.
const gapBefore = computed(() => {
  const d = data.value
  if (!d?.omittedChecks) return null
  const during = d.log.filter((e) => e.position === 'during')
  return during[LOG_HEAD]?.id ?? null
})

async function copyLog() {
  const text = (data.value?.log ?? []).map((e) => `${e.ts} ${line(e)}`).join('\n')
  try {
    await navigator.clipboard.writeText(text)
    toast.success('Log copied')
  } catch {
    toast.error('Could not copy the log')
  }
}
</script>

<template>
  <div v-if="!data" class="mt-6 flex justify-center py-6 text-sm text-muted-foreground">
    <p v-if="failed">Could not load diagnostics.</p>
    <LoaderCircle v-else class="size-4 animate-spin" />
  </div>

  <template v-else>
    <Card class="mt-6">
      <CardHeader>
        <CardTitle class="text-sm">What happened</CardTitle>
      </CardHeader>
      <CardContent class="space-y-4">
        <p v-if="summary" class="text-sm">{{ summary }}</p>
        <p v-else class="text-sm text-muted-foreground">
          No failed check is stored for this incident. Checks are kept for
          {{ data.retentionDays }} days.
        </p>

        <div v-for="a in causeAttempts" :key="a.attempt">
          <p v-if="causeAttempts.length > 1" class="mb-1 text-xs font-semibold">
            Attempt {{ a.attempt }} · {{ fmt(a.at) }}
          </p>
          <DiagnosticsAttempt :attempt="a" />
        </div>
        <p v-if="!causeAttempts.length && firstFailure" class="font-mono text-xs break-all">
          {{ fmt(firstFailure.ts) }} · {{ line(firstFailure) }}
        </p>

        <div v-if="data.errors.length">
          <p class="text-xs text-muted-foreground">
            {{ data.failedChecks }} of {{ data.totalChecks }} checks failed during the incident
          </p>
          <ul class="mt-1 space-y-1 text-xs">
            <li v-for="(g, i) in data.errors" :key="i" class="break-all">
              <span class="font-semibold tabular-nums">{{ g.count }}×</span>
              <span v-if="g.statusCode != null"> HTTP {{ g.statusCode }}</span>
              {{ g.error }}
              <span class="text-muted-foreground">
                ({{ fmt(g.firstAt) }} – {{ fmt(g.lastAt) }})
              </span>
            </li>
          </ul>
        </div>

        <p v-if="data.service" class="text-xs text-muted-foreground break-all">
          Current check settings: {{ data.service.method }} {{ data.service.url }} · every
          {{ data.service.interval }}s · timeout {{ data.service.timeout }}s ·
          {{ data.service.retryAttempts }} attempts · expects
          {{ data.service.expectedStatus.join(', ') || 'any 2xx' }}
        </p>
      </CardContent>
    </Card>

    <Card class="mt-6">
      <CardHeader class="flex flex-row items-center justify-between">
        <CardTitle class="text-sm">Check log</CardTitle>
        <Button v-if="data.log.length" variant="outline" size="sm" @click="copyLog">
          <Copy />
          Copy
        </Button>
      </CardHeader>
      <CardContent>
        <p v-if="!data.log.length" class="text-sm text-muted-foreground">
          No checks stored around this time. Checks are kept for {{ data.retentionDays }} days.
        </p>
        <ul v-else class="max-h-[480px] divide-y divide-border/60 overflow-y-auto font-mono text-xs">
          <template v-for="e in data.log" :key="e.id">
            <li v-if="e.id === gapBefore" class="py-1.5 text-center text-muted-foreground">
              … {{ data.omittedChecks }} checks not shown …
            </li>
            <li class="py-1.5" :class="e.position === 'during' ? '' : 'opacity-60'">
              <div class="flex gap-3">
                <span class="shrink-0 tabular-nums text-muted-foreground">{{ fmt(e.ts) }}</span>
                <span
                  class="min-w-0 break-all"
                  :class="
                    e.status === 'online'
                      ? 'text-online'
                      : e.status === 'offline'
                        ? 'text-offline'
                        : 'text-warning'
                  "
                >
                  {{ line(e) }}
                </span>
              </div>
              <details v-if="e.details.length" class="mt-1 font-sans">
                <summary class="cursor-pointer text-xs text-muted-foreground">Details</summary>
                <DiagnosticsAttempt
                  v-for="a in e.details"
                  :key="a.attempt"
                  :attempt="a"
                  class="mt-2 border-l-2 border-border pl-3"
                />
              </details>
            </li>
          </template>
        </ul>
      </CardContent>
    </Card>

    <Card v-if="data.notifications.length" class="mt-6">
      <CardHeader>
        <CardTitle class="text-sm">Notifications</CardTitle>
      </CardHeader>
      <CardContent>
        <ul class="space-y-1 text-xs">
          <li v-for="(n, i) in data.notifications" :key="i" class="break-all">
            <span class="tabular-nums text-muted-foreground">{{ fmt(n.sentAt) }}</span>
            · {{ n.name }} ({{ n.type }}) ·
            {{ n.event === 'incident_resolve' ? 'recovery' : 'outage' }} ·
            <span :class="n.status === 'sent' ? 'text-online' : 'text-offline'">{{ n.status }}</span>
            <span v-if="n.error" class="text-muted-foreground"> — {{ n.error }}</span>
          </li>
        </ul>
      </CardContent>
    </Card>
  </template>
</template>
