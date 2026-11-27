<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import * as echarts from 'echarts/core'
import { LineChart } from 'echarts/charts'
import { DataZoomComponent, GridComponent, LegendComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { usePreferences } from '@/shared/session/preferences'
import { usePrefersReducedMotion } from '@/shared/composables/dom'
import { useFormat } from '@/shared/composables/useFormat'
import type { ChartData } from '../reportDefs'
import { chartAxes, type ChartScale } from '../chartScale'

echarts.use([LineChart, GridComponent, TooltipComponent, LegendComponent, DataZoomComponent, CanvasRenderer])

/**
 * Time-series line chart for the `chart` report (theme-aware, with a text
 * summary). Values arrive in SI units and are shown in the user's units;
 * one y axis per unit (at most two, else a shared unnamed axis).
 */
const props = defineProps<{ data: ChartData; scaleFor: (key: string) => ChartScale; keyLabel: (key: string) => string }>()
const { t } = useI18n()
const prefs = usePreferences()
const fmt = useFormat()
const reduced = usePrefersReducedMotion()
const el = ref<HTMLDivElement | null>(null)
let chart: echarts.ECharts | null = null
let ro: ResizeObserver | null = null

function css(name: string, fb: string): string {
  if (typeof document === 'undefined') return fb
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim() || fb
}

const quantityLabel = (q: ChartScale['quantity'], key: string): string => {
  switch (q) {
    case 'speed':
      return t('common.speed')
    case 'distance':
      return t('common.distance')
    case 'altitude':
      return t('common.altitude')
    case 'course':
      return t('common.course')
    case 'volume':
      return t('reports.chartAxis.volume')
    case 'duration':
      return t('reports.engineHours')
    default:
      return props.keyLabel(key)
  }
}

/** Series in display units with names "label (unit)" or "device · label (unit)". */
const series = computed(() =>
  props.data.series.map((s) => {
    const sc = props.scaleFor(s.rawKey)
    const label = props.keyLabel(s.rawKey)
    const name = `${s.device ? `${s.device} · ` : ''}${label}${sc.unit ? ` (${sc.unit})` : ''}`
    return { name, scale: sc, rawKey: s.rawKey, data: s.data.map(([x, v]) => [x, v === null ? null : sc.convert(v)] as [number, number | null]) }
  }),
)
const axes = computed(() => chartAxes(series.value.map((s) => ({ key: s.rawKey, scale: s.scale })), quantityLabel))

const summary = computed(() =>
  series.value
    .map((s) => {
      const vals = s.data.map((d) => d[1]).filter((v): v is number => v !== null)
      if (!vals.length) return `${s.name}: ${t('reports.noValues')}`
      const unit = s.scale.unit ? ` ${s.scale.unit}` : ''
      return t('reports.seriesSummary', {
        key: s.name,
        min: `${fmt.number(Math.min(...vals), s.scale.digits)}${unit}`,
        max: `${fmt.number(Math.max(...vals), s.scale.digits)}${unit}`,
        count: vals.length,
      })
    })
    .join('. '),
)

function render() {
  if (!chart) return
  const text = css('--tc-text', '#202124')
  const muted = css('--tc-text-muted', '#707070')
  const border = css('--tc-border', '#e5e5e5')
  const palette = ['--tc-speed-1', '--tc-info', '--tc-speed-4', '--tc-speed-3', '--tc-alarm'].map((v, i) => css(v, ['#008567', '#1d5fd1', '#e86a17', '#e0a400', '#dc2626'][i]))
  const ax = axes.value
  chart.setOption(
    {
      animation: !reduced.value,
      color: palette,
      textStyle: { fontFamily: css('--tc-font', 'Inter, sans-serif'), color: text },
      grid: { left: 56, right: ax.axes.length > 1 ? 56 : 16, top: 56, bottom: 64 },
      legend: { top: 0, textStyle: { color: text } },
      tooltip: { trigger: 'axis' },
      xAxis: {
        type: 'time',
        axisLine: { lineStyle: { color: border } },
        axisLabel: { color: muted, formatter: (v: number) => fmt.time(v) },
      },
      yAxis: ax.axes.map((a, i) => ({
        type: 'value',
        scale: true,
        name: a.name,
        nameLocation: 'end',
        nameTextStyle: { color: muted, align: i === 0 ? 'left' : 'right' },
        position: i === 0 ? 'left' : 'right',
        axisLabel: { color: muted, formatter: (v: number) => fmt.number(v, 2) },
        splitLine: { show: i === 0, lineStyle: { color: border } },
      })),
      dataZoom: [{ type: 'inside' }, { type: 'slider', height: 20, bottom: 12, textStyle: { color: muted } }],
      series: series.value.map((s, i) => ({
        name: s.name,
        type: 'line',
        showSymbol: false,
        connectNulls: false,
        yAxisIndex: ax.index[i],
        tooltip: { valueFormatter: (v: unknown) => (typeof v === 'number' ? `${fmt.number(v, s.scale.digits)}${s.scale.unit ? ` ${s.scale.unit}` : ''}` : '–') },
        data: s.data,
      })),
    },
    true,
  )
}

onMounted(() => {
  if (!el.value) return
  chart = echarts.init(el.value, undefined, { renderer: 'canvas' })
  render()
  ro = new ResizeObserver(() => chart?.resize())
  ro.observe(el.value)
})
onBeforeUnmount(() => {
  ro?.disconnect()
  chart?.dispose()
  chart = null
})
watch(() => [props.data, prefs.theme, prefs.locale, prefs.speedUnit, prefs.distanceUnit, prefs.volumeUnit], render, { deep: true })
</script>

<template>
  <figure class="rounded-lg border border-border p-3">
    <div ref="el" class="h-80 w-full" role="img" :aria-label="`${t('reports.chartLabel')}. ${summary}`" data-testid="report-chart" />
    <figcaption class="mt-2 text-xs text-muted">{{ summary }}</figcaption>
  </figure>
</template>
