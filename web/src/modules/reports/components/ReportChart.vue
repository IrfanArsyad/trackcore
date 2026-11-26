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

echarts.use([LineChart, GridComponent, TooltipComponent, LegendComponent, DataZoomComponent, CanvasRenderer])

/** Time-series line chart for the `chart` report (theme-aware, with a text summary). */
const props = defineProps<{ data: ChartData }>()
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

const summary = computed(() =>
  props.data.series
    .map((s) => {
      const vals = s.data.map((d) => d[1]).filter((v): v is number => v !== null)
      if (!vals.length) return `${s.key}: ${t('reports.noValues')}`
      return t('reports.seriesSummary', {
        key: s.key,
        min: fmt.number(Math.min(...vals), 3),
        max: fmt.number(Math.max(...vals), 3),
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
  chart.setOption(
    {
      animation: !reduced.value,
      color: palette,
      textStyle: { fontFamily: css('--tc-font', 'Inter, sans-serif'), color: text },
      grid: { left: 48, right: 16, top: 36, bottom: 64 },
      legend: { top: 0, textStyle: { color: text } },
      tooltip: { trigger: 'axis', valueFormatter: (v: unknown) => (typeof v === 'number' ? fmt.number(v, 3) : '–') },
      xAxis: {
        type: 'time',
        axisLine: { lineStyle: { color: border } },
        axisLabel: { color: muted, formatter: (v: number) => fmt.time(v) },
      },
      yAxis: { type: 'value', scale: true, axisLabel: { color: muted }, splitLine: { lineStyle: { color: border } } },
      dataZoom: [{ type: 'inside' }, { type: 'slider', height: 20, bottom: 12, textStyle: { color: muted } }],
      series: props.data.series.map((s) => ({ name: s.key, type: 'line', showSymbol: false, connectNulls: false, data: s.data })),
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
watch(() => [props.data, prefs.theme, prefs.locale], render, { deep: true })
</script>

<template>
  <figure class="rounded-lg border border-border p-3">
    <div ref="el" class="h-80 w-full" role="img" :aria-label="`${t('reports.chartLabel')}. ${summary}`" data-testid="report-chart" />
    <figcaption class="mt-2 text-xs text-muted">{{ summary }}</figcaption>
  </figure>
</template>
