<script setup lang="ts">
import { formatLatency } from '@/lib/format'
import { checkSummary, type CheckLine } from '@/lib/checks'

defineProps<{ line: CheckLine }>()

function fmtTime(iso: string): string {
  return new Date(iso).toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  })
}
function fmtShort(iso: string): string {
  return new Date(iso).toLocaleString(undefined, { hour: '2-digit', minute: '2-digit' })
}
</script>

<template>
  <li
    class="flex items-start gap-2.5 px-3 py-1.5"
    :class="
      line.kind === 'event' && line.row.status === 'offline'
        ? 'bg-offline/5'
        : line.kind === 'event'
          ? 'bg-warning/5'
          : ''
    "
  >
    <template v-if="line.kind === 'ok'">
      <span class="shrink-0 text-online">✓</span>
      <span class="min-w-0 flex-1 text-muted-foreground">
        {{ line.count }} successful {{ line.count === 1 ? 'check' : 'checks' }}
        <span class="tabular-nums">· {{ fmtShort(line.from) }} – {{ fmtShort(line.to) }}</span>
        <span v-if="line.avg != null" class="tabular-nums"> · avg {{ formatLatency(line.avg) }}</span>
      </span>
    </template>
    <template v-else>
      <span class="shrink-0" :class="line.row.status === 'offline' ? 'text-offline' : 'text-warning'">
        {{ line.row.status === 'offline' ? '✕' : '!' }}
      </span>
      <span class="min-w-0 flex-1">
        <span class="tabular-nums text-muted-foreground">{{ fmtTime(line.row.ts) }}</span>
        <span
          class="ml-2 font-semibold uppercase"
          :class="line.row.status === 'offline' ? 'text-offline' : 'text-warning'"
        >
          {{ line.row.status === 'offline' ? 'down' : 'warn' }}
        </span>
        <span v-if="checkSummary(line.row)" class="ml-2 tabular-nums text-muted-foreground">
          {{ checkSummary(line.row) }}
        </span>
        <span v-if="line.row.error" class="ml-2 break-all text-muted-foreground">
          — {{ line.row.error }}
        </span>
      </span>
    </template>
  </li>
</template>
