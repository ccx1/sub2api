import { S, dot, ring, path, halo, spark, curve, type Scene } from './light'
type Energy = Pick<Scene, 'dark' | 't' | 'heat'> & { lit: number }
type Filament = Energy & { outer: boolean; rate: number; i: number }
type Beacon = Energy & { h: number[]; mobile: boolean }
const palette = ['#77fff5', '#c3adff', '#99dfff', '#6affef', '#a7e4ff', '#beb1ff']
const ink = ['#0693b7', '#6042d9', '#294bdd', '#027a99', '#245bdc', '#7144c5']
export const heads = [
  [1395, 203],
  [1540, 328],
  [1345, 425],
  [1506, 564],
  [1285, 664],
  [1470, 760]
]
export const nodesMobile = [
  [316, 145],
  [375, 220],
  [333, 294],
  [377, 365]
].map(([x, y]) => [((x + 319) * 1672) / 805, ((y - 37) * 1672) / 805])
const tail = [
  [1700, 17, 1610, 125, 1491, 64],
  [1710, 212, 1590, 230, 1652, 325],
  [1685, 388, 1588, 440, 1511, 260],
  [1711, 549, 1595, 598, 1601, 512],
  [1709, 659, 1531, 630, 1511, 801],
  [1667, 954, 1585, 863, 1622, 693]
]
const branch = [
  [1256, 168, 1166, 213, 1107, 279],
  [1418, 243, 1323, 299, 1234, 254],
  [1246, 479, 1176, 430, 1112, 388],
  [1404, 461, 1127, 447, 1054, 504],
  [1214, 549, 1254, 479, 1167, 461],
  [1253, 815, 1186, 698, 1168, 587]
]
function coords(p: number[], h: number[], outside: boolean) {
  const [a, b, d, e, f, g] = p
  return outside ? [a, b, d, e, f, g, ...h] : [...h, a, b, d, e, f, g]
}
function project(v: number[], t: number, sec: number, offset: number, turn: number) {
  const { cos, sin, PI } = Math
  const fan = sin(t * PI)
  const angle = turn + t * 6.1 + sec * 0.47
  const z = offset * cos(angle) * fan
  const x = curve(v[0], v[2], v[4], v[6], t)
  const y = curve(v[1], v[3], v[5], v[7], t) + fan * (offset * sin(angle) + 6 * sin(t * 8 + turn + sec))
  const sc = 1280 / (1280 - z)
  return [1120 + sc * (x - 1120), 414 + sc * (y - 414), sc]
}
function filament(c: CanvasRenderingContext2D, v: number[], k: number, opt: Filament) {
  const { i, t, dark, lit, outer, rate, heat } = opt
  const bend = (k % 2 ? -1 : 1) * k * (outer ? 6 : 4.8)
  const turn = i * 1.348 + k * 2.735
  const hue = dark ? palette[i] : ink[i]
  const pts: number[][] = []
  const pos = (q: number) => project(v, q, t, bend, turn)
  for (let n = 0; n <= 28; n++) pts.push(pos(n / 28))
  path(
    c,
    pts,
    k % 3 ? hue : '#ffffff',
    (k ? 0.14 : 0.41) * (outer ? 1 : 0.82) + lit * 0.095,
    k ? 0.76 : 1.26
  )
  const shift = turn + (0.13 + (k % 3) * 0.021) * t + rate * (0.37 + 0.03 * k)
  for (let j = 0; j < 10; j++) {
    const d = (shift + j * 0.1) % 1
    const p = pos(d)
    const size = 0.38 + Math.pow(0.5 + 0.5 * Math.sin(j * 6.84 + t * 2 + i * 11), 4) * 0.9
    dot(c, p[0], p[1], size * p[2], dark ? '#d9faff' : hue, 0.57 * Math.sin(Math.PI * d))
  }
  if (k > 2 && lit < 0.1 && heat < 0.2) return
  const u = (t * (0.3 + 0.042 * (k % 4)) + turn * 0.511 + rate) % 1
  const power = S(0, 0.1, u) * (1 - S(0.83, 1, u))
  for (let j = 1; j <= 11; j++) {
    const q = u - 0.014 * j
    if (q < 0) break
    path(
      c,
      [pos(q), pos(q + 0.016)],
      j < 4 ? '#ffffff' : hue,
      power * (1 - j / 12) * (0.61 + 0.33 * lit),
      (0.7 + 0.5 * lit) * (2.52 - j * 0.18)
    )
  }
  const [x, y] = pos(u)
  spark(c, x, y, (k === 0 ? 2.05 : 1.28) + lit * 0.9 + heat * 0.55, hue, power * 0.95)
}
function beacon(c: CanvasRenderingContext2D, i: number, opt: Beacon) {
  const { h, lit, t, dark, heat, mobile } = opt
  const [x, y] = h,
    r = mobile ? 33 : [29, 25, 27, 25, 27, 24][i]
  const tone = dark ? palette[i] : ink[i]
  const phase = t * 0.79 + 2.235 * i,
    p = phase % 1
  ring(c, x, y, r + 7 + p * (25 + 11 * lit), tone, (1 - p) ** 1.5 * (0.55 + lit * 0.33), 1.5)
  ring(c, x, y, r + 7, tone, 0.54 + 0.3 * lit, 2)
  ring(c, x, y, r + 8, '#ffffff', 0.94, 1.8, phase, phase + 1.44)
  ring(c, x, y, r + 12, tone, 0.79, 1.2, -phase - 0.9, -phase + 0.94)
  spark(c, x + (r + 8) * Math.cos(phase), y + (r + 8) * Math.sin(phase), 1.7 + lit * 0.9, tone, 0.97)
  if (lit > 0.01 || heat > 0.01) halo(c, x, y, 87, tone, 0.24 * lit + 0.2 * heat)
}
export function fibres(c: CanvasRenderingContext2D, s: Scene) {
  const { dark, t, active, heat, rate, login, mobile } = s
  for (let i = 0; i < 6; i++) {
    const h = mobile && i < 4 ? nodesMobile[i] : heads[i]
    const lit = active === i ? 1 : 0
    for (const outer of [true, false]) {
      const v = coords(outer ? tail[i] : branch[i], h, outer)
      for (let k = 0; k < (mobile ? 3 : 5); k++)
        filament(c, v, k, { i, t, dark, lit, outer, rate, heat })
      if (!outer) {
        const a = Math.pow(Math.max(0, Math.sin(t * 2.17 + 1.78 * i)), 5)
        spark(c, v[6], v[7], 1.7 + 1.4 * a, setupHue(dark, i), 0.65 + 0.3 * a)
      }
    }
    if (!login && (!mobile || i < 4)) beacon(c, i, { h, lit, t, dark, heat, mobile })
  }
}
function setupHue(dark: boolean, i: number) {
  return dark ? palette[i] : ink[i]
}
