<script setup lang="ts">
import { computed } from 'vue'
import { formatLatency } from '@/lib/format'
import type { CheckDiagnostics } from '@/types'

const props = defineProps<{ attempt: CheckDiagnostics }>()

const facts = computed(() => {
  const a = props.attempt
  const timing = (label: string, ms: number | undefined) =>
    ms == null ? null : [label, formatLatency(ms)]
  return [
    ['Request', `${a.method} ${a.url}`],
    a.statusCode != null ? ['Response', `HTTP ${a.statusCode} ${a.proto ?? ''}`] : null,
    a.error ? ['Error', a.error] : null,
    a.remoteAddr
      ? ['Remote address', a.remoteAddr + (a.reused ? ' (reused connection)' : '')]
      : null,
    a.resolvedIps?.length ? ['DNS answer', a.resolvedIps.join(', ')] : null,
    timing('DNS lookup', a.dnsMs),
    timing('TCP connect', a.connectMs),
    timing('TLS handshake', a.tlsMs),
    timing('First byte after', a.ttfbMs),
    timing('Total', a.totalMs),
  ].filter((f): f is string[] => f != null)
})

const headers = computed(() => Object.entries(props.attempt.headers ?? {}).sort())
</script>

<template>
  <div class="space-y-2 text-xs">
    <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-0.5">
      <template v-for="[label, value] in facts" :key="label">
        <dt class="text-muted-foreground">{{ label }}</dt>
        <dd class="min-w-0 break-all font-mono">{{ value }}</dd>
      </template>
    </dl>
    <details v-if="headers.length">
      <summary class="cursor-pointer text-muted-foreground">Response headers</summary>
      <pre
        class="mt-1 overflow-x-auto rounded-md bg-muted/50 p-2 font-mono"
      ><template v-for="[name, value] in headers" :key="name">{{ `${name}: ${value}\n` }}</template></pre>
    </details>
    <details v-if="attempt.body">
      <summary class="cursor-pointer text-muted-foreground">
        Response body{{ attempt.bodyTruncated ? ' (truncated)' : '' }}
      </summary>
      <pre
        class="mt-1 max-h-64 overflow-auto whitespace-pre-wrap break-all rounded-md bg-muted/50 p-2 font-mono"
        >{{ attempt.body }}</pre
      >
    </details>
  </div>
</template>
