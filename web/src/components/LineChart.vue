<script setup>
import { computed, ref } from 'vue'

const props = defineProps({
  title: String,
  points: { type: Array, default: () => [] }, // [{ t: unixSeconds, ...values }]
  series: { type: Array, required: true }, // [{ key, name, color }]
  format: { type: Function, default: (v) => v.toFixed(1) },
  max: Number, // fixed y max, e.g. 100 for percentages
})

const W = 1000
const H = 160
const hover = ref(null)

const yMax = computed(() => {
  if (props.max) return props.max
  const m = Math.max(0, ...props.points.flatMap((p) => props.series.map((s) => p[s.key] || 0)))
  return m > 0 ? m * 1.1 : 1
})
const t0 = computed(() => props.points[0]?.t ?? 0)
const span = computed(() => (props.points.at(-1)?.t ?? 1) - t0.value || 1)
const x = (p) => ((p.t - t0.value) / span.value) * W
const lines = computed(() =>
  props.series.map((s) => ({
    ...s,
    d: props.points.map((p) => `${x(p).toFixed(1)},${(H - ((p[s.key] || 0) / yMax.value) * H).toFixed(1)}`).join(' '),
  })),
)
const shown = computed(() => (hover.value != null ? props.points[hover.value] : props.points.at(-1)))
const timeLabel = (t) =>
  new Date(t * 1000).toLocaleString(undefined, { hour12: false, month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })

function onMove(e) {
  const n = props.points.length
  if (!n) return
  const rect = e.currentTarget.getBoundingClientRect()
  const frac = (e.clientX - rect.left) / rect.width
  const t = t0.value + frac * span.value
  let best = 0
  for (let i = 1; i < n; i++) if (Math.abs(props.points[i].t - t) < Math.abs(props.points[best].t - t)) best = i
  hover.value = best
}
</script>

<template>
  <div class="chart">
    <div class="head">
      <span class="title">{{ title }}</span>
      <span v-for="s in series" :key="s.key" class="legend">
        <i :style="{ background: s.color }" />{{ s.name }}
        <b>{{ shown ? format(shown[s.key] || 0) : '-' }}</b>
      </span>
      <span v-if="hover != null && shown" class="muted">{{ timeLabel(shown.t) }}</span>
    </div>
    <div class="plot">
      <span class="ymax muted">{{ format(yMax) }}</span>
      <svg :viewBox="`0 0 ${W} ${H}`" preserveAspectRatio="none" @mousemove="onMove" @mouseleave="hover = null">
        <line v-for="i in 3" :key="i" x1="0" :x2="W" :y1="(H / 4) * i" :y2="(H / 4) * i" class="grid" />
        <polyline v-for="l in lines" :key="l.key" :points="l.d" :stroke="l.color" />
        <line v-if="hover != null" :x1="x(points[hover])" :x2="x(points[hover])" y1="0" :y2="H" class="cursor" />
      </svg>
      <div v-if="!points.length" class="empty muted">{{ t('No data yet') }}</div>
    </div>
    <div v-if="points.length" class="xaxis muted">
      <span>{{ timeLabel(points[0].t) }}</span><span>{{ timeLabel(points.at(-1).t) }}</span>
    </div>
  </div>
</template>

<style scoped>
.chart { margin-bottom: 16px; }
.head { display: flex; flex-wrap: wrap; gap: 16px; align-items: center; margin-bottom: 6px; font-size: 13px; }
.title { font-weight: 600; }
.legend i { display: inline-block; width: 10px; height: 3px; margin-right: 4px; vertical-align: middle; }
.legend b { margin-left: 4px; font-weight: 500; }
.plot { position: relative; height: 160px; border-left: 1px solid var(--color-border); border-bottom: 1px solid var(--color-border); }
.ymax { position: absolute; top: -2px; left: 4px; font-size: 12px; pointer-events: none; }
.empty { position: absolute; inset: 0; display: flex; align-items: center; justify-content: center; }
svg { width: 100%; height: 100%; display: block; }
polyline { fill: none; stroke-width: 1.5; vector-effect: non-scaling-stroke; }
.grid { stroke: var(--color-border); stroke-dasharray: 4 4; vector-effect: non-scaling-stroke; }
.cursor { stroke: var(--color-text-3); vector-effect: non-scaling-stroke; }
.xaxis { display: flex; justify-content: space-between; font-size: 12px; margin-top: 4px; }
</style>
