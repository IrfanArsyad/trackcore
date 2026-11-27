import { deflateSync, inflateSync } from 'node:zlib'

/**
 * Minimal PNG size optimizer for the manual screenshots (no extra
 * dependencies): decodes Playwright's 8-bit RGB/RGBA PNGs and re-encodes them
 * as an indexed (palette) PNG. Images with ≤ 256 colours are converted
 * losslessly; heavy ones (> 350 kB: map tiles, satellite imagery) are reduced
 * with a median-cut palette of 256 colours; other screens stay as they are. Falls back to the original bytes for anything
 * unexpected (interlaced, 16-bit, translucent) or when the result is not smaller.
 */

const SIG = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])

const CRC_TABLE = (() => {
  const t = new Uint32Array(256)
  for (let n = 0; n < 256; n++) {
    let c = n
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1
    t[n] = c >>> 0
  }
  return t
})()

function crc32(buf: Buffer): number {
  let c = 0xffffffff
  for (let i = 0; i < buf.length; i++) c = CRC_TABLE[(c ^ buf[i]) & 0xff] ^ (c >>> 8)
  return (c ^ 0xffffffff) >>> 0
}

function chunk(type: string, data: Buffer): Buffer {
  const len = Buffer.alloc(4)
  len.writeUInt32BE(data.length)
  const td = Buffer.concat([Buffer.from(type, 'ascii'), data])
  const crc = Buffer.alloc(4)
  crc.writeUInt32BE(crc32(td))
  return Buffer.concat([len, td, crc])
}

interface Raw { width: number; height: number; rgb: Uint8Array }

function decode(png: Buffer): Raw | null {
  if (!png.subarray(0, 8).equals(SIG)) return null
  let off = 8
  let width = 0, height = 0, colorType = 0
  const idat: Buffer[] = []
  while (off < png.length) {
    const len = png.readUInt32BE(off)
    const type = png.toString('ascii', off + 4, off + 8)
    const data = png.subarray(off + 8, off + 8 + len)
    if (type === 'IHDR') {
      width = data.readUInt32BE(0)
      height = data.readUInt32BE(4)
      const depth = data[8]
      colorType = data[9]
      if (depth !== 8 || (colorType !== 2 && colorType !== 6) || data[12] !== 0) return null
    } else if (type === 'IDAT') idat.push(data)
    else if (type === 'IEND') break
    off += 12 + len
  }
  const bpp = colorType === 6 ? 4 : 3
  const inf = inflateSync(Buffer.concat(idat))
  const stride = width * bpp
  const cur = new Uint8Array(stride)
  const prev = new Uint8Array(stride)
  const rgb = new Uint8Array(width * height * 3)
  let p = 0
  for (let y = 0; y < height; y++) {
    const ft = inf[p++]
    for (let x = 0; x < stride; x++) {
      const a = x >= bpp ? cur[x - bpp] : 0
      const b = prev[x]
      const c = x >= bpp ? prev[x - bpp] : 0
      let v = inf[p++]
      if (ft === 1) v += a
      else if (ft === 2) v += b
      else if (ft === 3) v += (a + b) >> 1
      else if (ft === 4) {
        const pa = Math.abs(b - c), pb = Math.abs(a - c), pc = Math.abs(a + b - 2 * c)
        v += pa <= pb && pa <= pc ? a : pb <= pc ? b : c
      }
      cur[x] = v & 0xff
    }
    for (let x = 0; x < width; x++) {
      if (bpp === 4 && cur[x * 4 + 3] !== 255) return null
      const o = (y * width + x) * 3
      rgb[o] = cur[x * bpp]
      rgb[o + 1] = cur[x * bpp + 1]
      rgb[o + 2] = cur[x * bpp + 2]
    }
    prev.set(cur)
  }
  return { width, height, rgb }
}

/** Exact palette when the image has ≤ 256 colours, else null. */
function exactPalette(raw: Raw): { palette: number[]; index: Uint8Array } | null {
  const map = new Map<number, number>()
  const palette: number[] = []
  const n = raw.width * raw.height
  const index = new Uint8Array(n)
  for (let i = 0; i < n; i++) {
    const c = (raw.rgb[i * 3] << 16) | (raw.rgb[i * 3 + 1] << 8) | raw.rgb[i * 3 + 2]
    let k = map.get(c)
    if (k === undefined) {
      if (palette.length === 256) return null
      k = palette.length
      map.set(c, k)
      palette.push(c)
    }
    index[i] = k
  }
  return { palette, index }
}

/** Median cut over a 5-bit-per-channel histogram. */
function medianCut(raw: Raw): { palette: number[]; index: Uint8Array } {
  const n = raw.width * raw.height
  const hist = new Uint32Array(32768)
  const key = new Uint16Array(n)
  for (let i = 0; i < n; i++) {
    const k = ((raw.rgb[i * 3] >> 3) << 10) | ((raw.rgb[i * 3 + 1] >> 3) << 5) | (raw.rgb[i * 3 + 2] >> 3)
    key[i] = k
    hist[k]++
  }
  const colors: number[] = []
  for (let k = 0; k < 32768; k++) if (hist[k]) colors.push(k)
  const ch = (k: number, c: number) => (c === 0 ? k >> 10 : c === 1 ? (k >> 5) & 31 : k & 31)
  let boxes: number[][] = [colors]
  while (boxes.length < 256) {
    let bi = -1, best = 0, bc = 0
    boxes.forEach((b, i) => {
      if (b.length < 2) return
      for (let c = 0; c < 3; c++) {
        let lo = 31, hi = 0
        for (const k of b) { const v = ch(k, c); if (v < lo) lo = v; if (v > hi) hi = v }
        let w = 0
        for (const k of b) w += hist[k]
        const score = (hi - lo) * Math.sqrt(w)
        if (score > best) { best = score; bi = i; bc = c }
      }
    })
    if (bi < 0) break
    const b = boxes[bi].sort((x, y) => ch(x, bc) - ch(y, bc))
    let total = 0
    for (const k of b) total += hist[k]
    // weighted median, clamped so both halves are non-empty: a dominant
    // colour (page background) ends up alone in its own box instead of
    // swallowing every other colour of the box
    let acc = 0, cut = b.length - 1
    for (let i = 0; i < b.length; i++) {
      acc += hist[b[i]]
      if (acc >= total / 2) { cut = Math.min(Math.max(i, 1), b.length - 1); break }
    }
    boxes = [...boxes.slice(0, bi), b.slice(0, cut), b.slice(cut), ...boxes.slice(bi + 1)]
  }
  // palette = weighted mean of the real colours in each box
  const lut = new Uint8Array(32768)
  boxes.forEach((b, i) => { for (const k of b) lut[k] = i })
  const sum = boxes.map(() => [0, 0, 0, 0])
  for (let i = 0; i < n; i++) {
    const s = sum[lut[key[i]]]
    s[0] += raw.rgb[i * 3]; s[1] += raw.rgb[i * 3 + 1]; s[2] += raw.rgb[i * 3 + 2]; s[3]++
  }
  const palette = sum.map((s) => (s[3] ? (Math.round(s[0] / s[3]) << 16) | (Math.round(s[1] / s[3]) << 8) | Math.round(s[2] / s[3]) : 0))
  const index = new Uint8Array(n)
  for (let i = 0; i < n; i++) index[i] = lut[key[i]]
  return { palette, index }
}

function encodeIndexed(raw: Raw, palette: number[], index: Uint8Array): Buffer {
  const { width, height } = raw
  const ihdr = Buffer.alloc(13)
  ihdr.writeUInt32BE(width, 0)
  ihdr.writeUInt32BE(height, 4)
  ihdr[8] = 8
  ihdr[9] = 3
  const plte = Buffer.alloc(palette.length * 3)
  palette.forEach((c, i) => { plte[i * 3] = c >> 16; plte[i * 3 + 1] = (c >> 8) & 0xff; plte[i * 3 + 2] = c & 0xff })
  const rows = Buffer.alloc((width + 1) * height)
  for (let y = 0; y < height; y++) {
    rows[y * (width + 1)] = 0
    rows.set(index.subarray(y * width, (y + 1) * width), y * (width + 1) + 1)
  }
  return Buffer.concat([SIG, chunk('IHDR', ihdr), chunk('PLTE', plte), chunk('IDAT', deflateSync(rows, { level: 9 })), chunk('IEND', Buffer.alloc(0))])
}

const LOSSY_ABOVE = 350_000

export function optimizePng(png: Buffer): Buffer {
  try {
    const raw = decode(png)
    if (!raw) return png
    // UI screens stay lossless (small text and thin borders); only heavy
    // images (map tiles, satellite imagery) get a reduced palette
    const q = exactPalette(raw) ?? (png.length > LOSSY_ABOVE ? medianCut(raw) : null)
    if (!q) return png
    const out = encodeIndexed(raw, q.palette, q.index)
    return out.length < png.length ? out : png
  } catch {
    return png
  }
}
