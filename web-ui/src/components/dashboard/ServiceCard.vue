<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useElementSize } from '@vueuse/core'
import { MoreHorizontal, Pencil, ImageUp, Sparkles, Trash2, ArrowUpRight, Check } from '@lucide/vue'
import type { ChartType, Service, WidgetMode } from '@/types'
import ServiceIcon from './ServiceIcon.vue'
import StatusDot from './StatusDot.vue'
import SparklineChart from './SparklineChart.vue'
import {
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
} from '@/components/ui/dropdown-menu'
import { cn } from '@/lib/utils'
import {
  statusLabel,
  formatLatency,
  formatUptime,
  timeAgo,
  prettyUrl,
  averageLatency,
} from '@/lib/format'

const props = withDefaults(
  defineProps<{ service: Service; readonly?: boolean; linkable?: boolean }>(),
  { readonly: false, linkable: false },
)
const emit = defineEmits<{
  edit: []
  replaceImage: []
  generateIcon: []
  remove: []
  setWidgetMode: [mode: WidgetMode]
  setChartType: [type: ChartType]
  dropImage: [file: File]
  hover: [entering: boolean]
}>()

const s = computed(() => props.service)
const router = useRouter()

const widgetModes: { mode: WidgetMode; label: string }[] = [
  { mode: 'icon', label: 'Icon only' },
  { mode: 'name', label: 'Icon + name' },
  { mode: 'dashboard', label: 'Mini dashboard' },
]

// Applies to this service's detail chart too, not just the card sparkline.
const chartTypes: { type: ChartType; label: string }[] = [
  { type: 'line', label: 'Line' },
  { type: 'bars', label: 'Columns' },
]

// Measure the sparkline container so the SVG's internal coordinate system matches
// its rendered width (fixes the cramped/clipped chart at small widget sizes).
const sparkWrap = ref<HTMLElement>()
const { width: sparkWrapWidth } = useElementSize(sparkWrap)
const sparkWidth = computed(() => sparkWrapWidth.value || 240)
const avgLatency = computed(() => averageLatency(s.value.latencyHistory))

// With no successful check there is no average to show, but "awaiting data" is
// only true when nothing has been checked at all — a service that has been down
// for an hour has plenty of data, all of it failures.
const avgLabel = computed(() => {
  if (avgLatency.value != null) return `Avg response · ${formatLatency(avgLatency.value)}`
  return s.value.latencyHistory.length ? 'No successful checks' : 'Awaiting data'
})

// Distinguish a real click from the tail of a drag-to-rearrange gesture.
let downX = 0
let downY = 0
const dragOver = ref(false)

function onPointerDown(e: PointerEvent) {
  downX = e.clientX
  downY = e.clientY
}
function onCardClick(e: MouseEvent) {
  if (!props.linkable) return
  if (Math.abs(e.clientX - downX) > 4 || Math.abs(e.clientY - downY) > 4) return
  router.push(`/services/${s.value.id}`)
}
function onDrop(e: DragEvent) {
  dragOver.value = false
  if (props.readonly) return
  const file = e.dataTransfer?.files?.[0]
  if (file && file.type.startsWith('image/')) emit('dropImage', file)
}

const borderClass = computed(
  () =>
    ({
      online: 'border-online/30 hover:border-online/50',
      offline: 'border-offline/40 hover:border-offline/60',
      warning: 'border-warning/40 hover:border-warning/60',
      unknown: 'border-border hover:border-muted-foreground/25',
    })[s.value.status],
)
const statusPill = computed(
  () =>
    ({
      online: 'bg-online/10 text-online ring-1 ring-inset ring-online/25',
      offline: 'bg-offline/10 text-offline ring-1 ring-inset ring-offline/25',
      warning: 'bg-warning/10 text-warning ring-1 ring-inset ring-warning/25',
      unknown: 'bg-unknown/15 text-muted-foreground ring-1 ring-inset ring-border',
    })[s.value.status],
)
const sparkColor = computed(
  () =>
    ({
      online: 'var(--color-online)',
      offline: 'var(--color-offline)',
      warning: 'var(--color-warning)',
      unknown: 'var(--color-unknown)',
    })[s.value.status],
)

function openService() {
  window.open(s.value.url, '_blank', 'noopener')
}

// Shared styling for the hover action buttons in the card's top-right corner.
const actionBtn =
  'no-drag flex size-7 cursor-pointer items-center justify-center rounded-md bg-card/80 text-muted-foreground opacity-0 outline-none backdrop-blur-sm transition-all hover:bg-accent hover:text-foreground focus-visible:opacity-100 focus-visible:ring-2 focus-visible:ring-ring/40'

// Horizontal room the header must leave for those buttons so a long name
// truncates before it reaches them (one button when read-only, two otherwise).
const headerPad = computed(() => (props.readonly ? 'pr-8' : 'pr-16'))
</script>

<template>
  <div
    :class="
      cn(
        'group/card @container relative flex h-full flex-col overflow-hidden rounded-xl border bg-card transition-all duration-200 hover:shadow-elevation-medium',
        borderClass,
        linkable && 'cursor-pointer',
        dragOver && 'ring-2 ring-primary ring-offset-2 ring-offset-background',
      )
    "
    @pointerdown="onPointerDown"
    @click="onCardClick"
    @mouseenter="emit('hover', true)"
    @mouseleave="emit('hover', false)"
    @dragover.prevent="!readonly && (dragOver = true)"
    @dragenter.prevent="!readonly && (dragOver = true)"
    @dragleave.prevent="dragOver = false"
    @drop.prevent="onDrop"
  >
    <!-- Hover actions (shared across modes): open the site, then the full menu.
         The open shortcut stays available read-only; the menu does not. -->
    <div class="absolute right-1.5 top-1.5 z-10 flex items-center gap-0.5" @click.stop>
      <button
        :class="cn(actionBtn, 'group-hover/card:opacity-100')"
        aria-label="Open website"
        title="Open website"
        @pointerdown.stop
        @click="openService"
      >
        <ArrowUpRight class="size-4" />
      </button>
      <DropdownMenu v-if="!readonly">
        <DropdownMenuTrigger
          :class="cn(actionBtn, 'group-hover/card:opacity-100 data-[state=open]:bg-accent data-[state=open]:opacity-100')"
          aria-label="Service actions"
          @pointerdown.stop
        >
          <MoreHorizontal class="size-4" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" class="w-52">
          <DropdownMenuItem @select="openService">
            <ArrowUpRight />
            Open service
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuLabel class="text-[11px] uppercase tracking-wide text-muted-foreground/70">
            Widget
          </DropdownMenuLabel>
          <DropdownMenuItem
            v-for="m in widgetModes"
            :key="m.mode"
            @select="emit('setWidgetMode', m.mode)"
          >
            <Check :class="s.widget.mode === m.mode ? 'opacity-100' : 'opacity-0'" />
            {{ m.label }}
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuLabel class="text-[11px] uppercase tracking-wide text-muted-foreground/70">
            Chart
          </DropdownMenuLabel>
          <DropdownMenuItem
            v-for="t in chartTypes"
            :key="t.type"
            @select="emit('setChartType', t.type)"
          >
            <Check :class="s.chart.type === t.type ? 'opacity-100' : 'opacity-0'" />
            {{ t.label }}
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem @select="emit('edit')">
            <Pencil />
            Edit
          </DropdownMenuItem>
          <DropdownMenuItem @select="emit('replaceImage')">
            <ImageUp />
            Replace image
          </DropdownMenuItem>
          <DropdownMenuItem @select="emit('generateIcon')">
            <Sparkles />
            Generate icon
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem variant="destructive" @select="emit('remove')">
            <Trash2 />
            Delete
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>

    <!-- Mode: icon only -->
    <div
      v-if="s.widget.mode === 'icon'"
      class="flex h-full flex-col items-center justify-center gap-2 p-3"
    >
      <div class="relative">
        <ServiceIcon :service="s" class="size-14 shadow-elevation-low" />
        <span
          class="absolute -bottom-1 -right-1 flex items-center justify-center rounded-full border-2 border-card bg-card p-0.5"
        >
          <StatusDot :status="s.status" size="md" :pulse="s.status === 'online'" />
        </span>
      </div>
    </div>

    <!-- Mode: icon + name. The status dot rides on the icon (as in icon mode)
         rather than sitting inline before the name, which both unifies the two
         modes and gives a long name the card's full width. -->
    <div v-else-if="s.widget.mode === 'name'" class="flex h-full items-center gap-3 p-3.5">
      <div class="relative shrink-0">
        <ServiceIcon :service="s" class="size-10" />
        <span
          class="absolute -bottom-0.5 -right-0.5 flex items-center justify-center rounded-full border-2 border-card bg-card p-px"
        >
          <StatusDot :status="s.status" :pulse="s.status === 'online'" />
        </span>
      </div>
      <div class="min-w-0 flex-1">
        <span class="line-clamp-2 text-sm font-semibold leading-snug" :title="s.name">
          {{ s.name }}
        </span>
        <p class="mt-0.5 truncate text-xs text-muted-foreground" :title="prettyUrl(s.url)">
          {{ prettyUrl(s.url) }}
        </p>
      </div>
    </div>

    <!-- Mode: icon + name + mini dashboard -->
    <div v-else class="flex h-full flex-col p-3.5 @[200px]:p-4">
      <header class="flex min-w-0 items-center gap-2.5 @[200px]:gap-3">
        <ServiceIcon :service="s" class="size-9 shrink-0 @[200px]:size-10" />
        <div :class="cn('min-w-0 flex-1', headerPad)">
          <span class="block truncate text-sm font-semibold leading-tight" :title="s.name">
            {{ s.name }}
          </span>
          <p class="mt-0.5 truncate text-xs text-muted-foreground" :title="prettyUrl(s.url)">
            {{ prettyUrl(s.url) }}
          </p>
        </div>
      </header>

      <div class="mt-3">
        <span
          :class="
            cn('inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium', statusPill)
          "
        >
          <StatusDot :status="s.status" :pulse="s.status === 'online'" />
          {{ statusLabel(s.status) }}
        </span>
      </div>

      <div class="mt-3.5 grid grid-cols-2 gap-x-4 gap-y-3">
        <div>
          <p class="text-[11px] uppercase tracking-wide text-muted-foreground/70">Response</p>
          <p class="mt-0.5 text-sm font-semibold tabular-nums">{{ formatLatency(s.latencyMs) }}</p>
        </div>
        <div>
          <p class="text-[11px] uppercase tracking-wide text-muted-foreground/70">Uptime</p>
          <p class="mt-0.5 text-sm font-semibold tabular-nums">
            {{ s.status === 'unknown' ? '—' : formatUptime(s.uptime) }}
          </p>
        </div>
      </div>

      <div class="mt-auto pt-4">
        <div v-if="s.latencyHistory.length" ref="sparkWrap" class="-mx-1">
          <SparklineChart
            :values="s.latencyHistory"
            :statuses="s.statusHistory"
            :color="sparkColor"
            :type="s.chart.type"
            :width="sparkWidth"
            :height="36"
            class="w-full"
          />
        </div>
        <div class="mt-1.5 flex items-center justify-between text-[11px] text-muted-foreground">
          <span>{{ avgLabel }}</span>
          <span>{{ timeAgo(s.lastCheck) }}</span>
        </div>
      </div>
    </div>
  </div>
</template>
