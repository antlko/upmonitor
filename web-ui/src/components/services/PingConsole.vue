<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { LoaderCircle } from '@lucide/vue'
import PagerControls from '@/components/common/PagerControls.vue'
import { api } from '@/api'
import CheckLineItem from '@/components/services/CheckLineItem.vue'
import { collapseChecks } from '@/lib/checks'
import type { CheckRow } from '@/types'

const props = defineProps<{ serviceId: string }>()

const rows = ref<CheckRow[]>([])
const nextBefore = ref<number | null>(null)
const loading = ref(true)
const loadingMore = ref(false)

// How many raw rows to fetch per request from the server (a run of successes
// squashes to one line, so this needs to be generous for a page of LINES to
// usually be satisfied by a single fetch). 500 is the server's own cap
// (maxCheckPageSize), so this is as few round trips as the API allows.
const FETCH_BATCH = 500
// Lines shown per page. Successful checks are the boring majority and collapse
// to one line each, so a page can span a lot more than 10 raw checks.
const LINES_PER_PAGE = 10
// Safety cap on how many batches a single "next page" click will fetch (up to
// MAX_FETCH_ROUNDS * FETCH_BATCH raw rows), so a service with a very long
// unbroken run of successful checks can't trigger an unbounded fetch loop in
// one click. A long run can still legitimately take more than one click to
// get past — nextPage() tells the user when that happens (see below) rather
// than leaving the page looking unchanged with no explanation.
const MAX_FETCH_ROUNDS = 20

const page = ref(1)
// Set when a Next click fetched more raw history but a long run of identical
// checks meant it still wasn't enough to complete another page (bounded by
// MAX_FETCH_ROUNDS): the run's line just grows in place rather than the page
// advancing. Shown inline next to the pager rather than as a toast, since a
// toast sits over the very button the user needs to click again.
const noProgressHint = ref('')

async function load() {
  loading.value = true
  page.value = 1
  noProgressHint.value = ''
  try {
    const res = await api.serviceChecks(props.serviceId, { limit: FETCH_BATCH })
    rows.value = res.checks
    nextBefore.value = res.nextBefore
  } catch {
    /* non-fatal: the console is supplementary */
  } finally {
    loading.value = false
  }
}

async function fetchMoreRaw(): Promise<boolean> {
  if (nextBefore.value == null) return false
  const res = await api.serviceChecks(props.serviceId, { limit: FETCH_BATCH, before: nextBefore.value })
  rows.value = [...rows.value, ...res.checks]
  nextBefore.value = res.nextBefore
  return true
}

/**
 * Refresh only the newest rows, keeping anything already paged in. Rows are
 * immutable once written, so merging by id is enough — no reconciliation.
 *
 * Skipped while the user has paged into older history: prepending fresh rows
 * shifts every line's index, so a page they're actively looking at would
 * silently show different content out from under them. They'll pick up
 * what they missed on returning to page 1.
 */
async function refresh() {
  if (page.value !== 1) return
  try {
    const res = await api.serviceChecks(props.serviceId, { limit: FETCH_BATCH })
    const known = new Set(rows.value.map((r) => r.id))
    const fresh = res.checks.filter((r) => !known.has(r.id))
    if (fresh.length) rows.value = [...fresh, ...rows.value]
  } catch {
    /* non-fatal */
  }
}
defineExpose({ refresh })

watch(() => props.serviceId, load, { immediate: true })

// Collapsing runs over the accumulated rows rather than per page, so a run split
// by a page boundary merges once the next page arrives.
const lines = computed(() => collapseChecks(rows.value))

const pageLines = computed(() => {
  const start = (page.value - 1) * LINES_PER_PAGE
  return lines.value.slice(start, start + LINES_PER_PAGE)
})

const hasPrev = computed(() => page.value > 1)
// More to show either because it's already buffered, or because the server
// might still have older history to fetch.
const hasNext = computed(() => page.value * LINES_PER_PAGE < lines.value.length || nextBefore.value != null)

async function prevPage() {
  if (hasPrev.value) page.value -= 1
  noProgressHint.value = ''
}

async function nextPage() {
  if (loadingMore.value) return
  noProgressHint.value = ''
  const needed = (page.value + 1) * LINES_PER_PAGE
  if (lines.value.length < needed && nextBefore.value != null) {
    loadingMore.value = true
    const before = rows.value.length
    try {
      for (let i = 0; i < MAX_FETCH_ROUNDS && lines.value.length < needed && nextBefore.value != null; i++) {
        if (!(await fetchMoreRaw())) break
      }
    } catch {
      /* non-fatal: show whatever page is available */
    } finally {
      loadingMore.value = false
    }
    if (lines.value.length <= page.value * LINES_PER_PAGE && rows.value.length > before) {
      noProgressHint.value =
        nextBefore.value != null
          ? 'Loaded more history — still one long run of successful checks. Click Next again to keep looking back.'
          : 'Reached the end of the stored history.'
    }
  }
  if (lines.value.length > page.value * LINES_PER_PAGE) page.value += 1
}
</script>

<template>
  <div class="rounded-lg border border-border bg-muted/30">
    <div v-if="loading" class="flex items-center justify-center py-10 text-muted-foreground">
      <LoaderCircle class="size-4 animate-spin" />
    </div>
    <p v-else-if="lines.length === 0" class="px-4 py-8 text-center text-sm text-muted-foreground">
      No checks recorded yet.
    </p>
    <ul v-else class="divide-y divide-border/60 font-mono text-xs">
      <CheckLineItem v-for="line in pageLines" :key="line.key" :line="line" />
    </ul>

    <PagerControls
      v-if="lines.length > 0"
      :page="page"
      :has-prev="hasPrev"
      :has-next="hasNext"
      :loading="loadingMore"
      @prev="prevPage"
      @next="nextPage"
    />
    <p v-if="noProgressHint" class="border-t border-border/60 px-3 py-2 text-center text-xs text-muted-foreground">
      {{ noProgressHint }}
    </p>
  </div>
</template>
