import { computed, onScopeDispose, ref, watch, type Ref } from 'vue'
import { advance, clampTime, sampleAt, stepTime, type Rate, type Track } from './playback'

/** Reactive playback controller driven by requestAnimationFrame. */
export function usePlayback(track: Ref<Track | null>, raf: (cb: FrameRequestCallback) => number = (cb) => requestAnimationFrame(cb), caf: (h: number) => void = (h) => cancelAnimationFrame(h)) {
  const time = ref(0)
  const playing = ref(false)
  const rate = ref<Rate>(1)
  let handle = 0
  let last: number | null = null

  function frame(ts: number) {
    const tr = track.value
    if (!playing.value || !tr) return
    const dt = last === null ? 0 : ts - last
    last = ts
    const r = advance(tr, time.value, dt, rate.value)
    time.value = r.t
    if (r.ended) pause()
    else handle = raf(frame)
  }

  function play() {
    const tr = track.value
    if (!tr || playing.value) return
    if (time.value >= tr.end) time.value = tr.start
    playing.value = true
    last = null
    handle = raf(frame)
  }
  function pause() {
    playing.value = false
    if (handle) caf(handle)
    handle = 0
  }
  function toggle() {
    if (playing.value) pause()
    else play()
  }
  function seek(t: number) {
    const tr = track.value
    if (!tr) return
    time.value = clampTime(tr, t)
    last = null
  }
  function step(dir: 1 | -1) {
    const tr = track.value
    if (!tr) return
    pause()
    time.value = stepTime(tr, time.value, dir)
  }

  watch(
    track,
    (tr) => {
      pause()
      time.value = tr?.start ?? 0
    },
    { immediate: true },
  )
  onScopeDispose(pause)

  const sample = computed(() => (track.value ? sampleAt(track.value, time.value) : null))
  const progress = computed(() => {
    const tr = track.value
    if (!tr || tr.end === tr.start) return 0
    return (time.value - tr.start) / (tr.end - tr.start)
  })

  return { time, playing, rate, sample, progress, play, pause, toggle, seek, step }
}
