import { describe, expect, it } from 'vitest'
import { effectScope, nextTick, ref } from 'vue'
import { buildTrack, BASE_SPEED, type Track } from './playback'
import { usePlayback } from './usePlayback'

const T0 = Date.parse('2026-01-01T00:00:00Z')
const track = buildTrack(
  Array.from({ length: 5 }, (_, i) => ({ id: i, t: new Date(T0 + i * 60000).toISOString(), lat: 0, lon: i * 0.01, speed: 5, course: 90 })),
)!

function setup() {
  const frames: FrameRequestCallback[] = []
  const raf = (cb: FrameRequestCallback) => frames.push(cb)
  const caf = () => {}
  const tr = ref<Track | null>(track)
  const scope = effectScope()
  const pb = scope.run(() => usePlayback(tr, raf, caf))!
  const tick = (ts: number) => {
    const cb = frames.shift()
    cb?.(ts)
  }
  return { pb, tr, tick, frames, scope }
}

describe('usePlayback', () => {
  it('starts at the beginning and plays forward at the selected rate', () => {
    const { pb, tick } = setup()
    expect(pb.time.value).toBe(track.start)
    pb.rate.value = 4
    pb.play()
    expect(pb.playing.value).toBe(true)
    tick(1000) // first frame establishes the clock
    tick(1100)
    expect(pb.time.value).toBe(track.start + 100 * 4 * BASE_SPEED)
  })

  it('pauses automatically at the end and restarts from the beginning', () => {
    const { pb, tick } = setup()
    pb.seek(track.end - 1)
    pb.play()
    tick(0)
    tick(1000)
    expect(pb.time.value).toBe(track.end)
    expect(pb.playing.value).toBe(false)
    pb.play()
    expect(pb.time.value).toBe(track.start)
  })

  it('seeks with clamping and steps between points', () => {
    const { pb } = setup()
    pb.seek(0)
    expect(pb.time.value).toBe(track.start)
    pb.seek(T0 + 90000)
    pb.step(1)
    expect(pb.time.value).toBe(T0 + 120000)
    pb.step(-1)
    expect(pb.time.value).toBe(T0 + 60000)
    expect(pb.sample.value?.lon).toBeCloseTo(0.01)
    expect(pb.progress.value).toBeCloseTo(0.25)
  })

  it('toggles and resets when the track changes', async () => {
    const { pb, tr } = setup()
    pb.toggle()
    expect(pb.playing.value).toBe(true)
    pb.toggle()
    expect(pb.playing.value).toBe(false)
    pb.seek(track.end)
    tr.value = null
    await nextTick()
    expect(pb.time.value).toBe(0)
    expect(pb.sample.value).toBeNull()
    pb.play()
    expect(pb.playing.value).toBe(false)
  })
})
