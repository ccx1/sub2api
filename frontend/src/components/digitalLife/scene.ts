import { S, noise, tau, clamp, dot, halo, ring, spark, ray, curve, path, type Scene } from './light'
import { fibres } from './fibres'
import { eye } from './eye'
const rand = noise(86)
const motes = Array.from({ length: 338 }, () => [rand(), rand(), rand(), rand(), rand()])
function air(c: CanvasRenderingContext2D, s: Scene) {
  const { t, dark, pointer, w, h, mobile, login } = s
  let index = 0
  for (const [a, b, z, v, d] of motes) {
    if (mobile && d > 0.43) continue
    const px = (a * w + Math.sin(t * 0.24 + v * 11) * 28 + (t * 0.6 + 200) * z * 1.88) % w
    const py = (((b * h + 11 * Math.sin(t * 0.6 + d * 10) - t * (3 + z * 7)) % h) + h) % h
    const zone = mobile ? py < 850 : login ? px < 870 && py < 760 : px > 730 && py < 870
    const op = zone ? 0.9 : 0.17
    const r = 0.37 + z ** 4 * 1.35,
      scale = 1 + Math.cos(t * (0.57 + v * 0.81) + a * 79) * 0.56
    const dx = pointer.x - px,
      dy = pointer.y - py
    const attract = pointer.a * Math.exp(-(dx * dx + dy * dy) / (mobile ? 12500 : 47000))
    const x = px + dx * attract * 0.64,
      y = py + dy * attract * 0.64
    const col = dark ? (v > 0.35 ? '#c2ffff' : '#bda6fc') : '#2f70cc'
    dot(c, x, y, r + attract, col, scale * (0.62 * op + 0.38 * attract))
    if (z > 0.87 && zone) halo(c, x, y, 7 * r, col, scale * 0.19)
    if (attract > 0.38 && index % 4 === 0)
      path(
        c,
        [
          [x, y],
          [pointer.x, pointer.y]
        ],
        col,
        0.18 * attract,
        1
      )
    index++
  }
}
function magnet(c: CanvasRenderingContext2D, s: Scene) {
  const { pointer: p, t, dark } = s
  if (p.a < 0.02) return
  if (s.login && p.x > 940) return
  const col = dark ? '#88eaff' : '#1256d2'
  halo(c, p.x, p.y, 82, col, p.a * 0.16)
  for (let i = 0; i < 41; i++) {
    const [a, b, z, v] = motes[i]
    const k = (v + t * (0.24 + z * 0.21)) % 1
    const r = 12 + Math.pow(1 - k, 2) * 111
    const a1 = a * tau + t * 0.25 + k * 2.3
    const x = p.x + r * Math.cos(a1),
      y = p.y + r * Math.sin(a1)
    const q = p.a * Math.sin(k * Math.PI)
    dot(c, x, y, b * 1.25 + 0.74, col, q)
    if (i % 6 === 0) halo(c, x, y, 8, col, q * 0.64)
  }
}
function pulse(c: CanvasRenderingContext2D, s: Scene) {
  const { t, dark, heat, awake, breathe } = s
  const tint = dark ? '#50eaff' : '#008aff'
  halo(c, 1225, 332, 297, '#7bdeff', breathe * 0.13 + heat * 0.13)
  halo(c, 1085, 481, 155, '#8faeff', breathe * 0.19)
  halo(c, 1162, 620, 172, '#40e2ff', breathe * 0.13)
  halo(c, 1299, 232, 162, '#8d8bff', breathe * 0.16)
  const X = 896,
    Y = 378
  const p = 0.5 + 0.5 * Math.sin(t * 1.88)
  const r = 15 + 3 * p + 8 * heat
  halo(c, X, Y, 72 + 18 * p, tint, 0.15 + 0.13 * p + heat * 0.42)
  halo(c, X, Y, r * 1.8, '#faffff', 0.22 + 0.27 * p)
  ring(c, X, Y, r + 3, tint, 0.42 + p * 0.2, 1.15)
  for (let i = 0; i < 3; i++) {
    const z = (t * 0.38 + i / 3) % 1
    ring(c, X, Y, 16 + z * (51 + 20 * heat), tint, 0.55 * (1 - z) ** 1.5, 1.3)
  }
  for (let i = 0; i < 12; i++) {
    const a = i * 2.72 + t * (i % 2 ? 0.7 : -0.42),
      u = 21 + 3 * i
    const x = X + u * Math.cos(a),
      y = Y + u * Math.sin(a) * 0.79
    dot(c, x, y, i % 3 ? 0.82 : 1.4, tint, 0.72)
    if (i % 5 === 0) spark(c, x, y, 1.33, tint, 0.83)
  }
  const flare = Math.pow(p, 6) + heat
  ray(c, X, Y, 66 + flare * 36, '#dbfcff', 0.34 + flare * 0.4, 1.2, -0.04)
  const a = S(0.3, 1.24, awake)
  if (a <= 0 || awake > 1.63) return
  const energy = (1 - S(1.24, 1.6, awake)) * S(0, 0.23, a)
  const position = (z: number) => [curve(X, 957, 1071, 1139, z), curve(Y, 277, 248, 309, z)]
  for (let j = 0; j < 28; j++) {
    const q = a - j * 0.011
    if (q <= 0.011) break
    path(
      c,
      [position(q - 0.0113), position(q)],
      j < 9 ? '#f5feff' : tint,
      energy * (1 - j / 28),
      3.4 - j * 0.094
    )
  }
  const [x, y] = position(a)
  spark(c, x, y, 4.75, tint, energy)
}
function awaken(c: CanvasRenderingContext2D, s: Scene) {
  const { awake: a, t, dark } = s
  if (a < 0.72) return
  const warm = S(0.75, 1.25, a) * (1 - S(1.3, 2.12, a))
  const op = S(1.13, 2.25, a) * (1 - 0.65 * (S(3.84, 3.97, a) - S(3.97, 4.16, a)))
  const hue = dark ? '#81fbff' : '#53cffe'
  halo(c, 1142, 312, 138, hue, warm * 0.73)
  eye(c, op, t, S(2.03, 2.97, a))
  halo(c, 1142, 311, 67, '#e8ffff', warm * 0.81)
  ray(c, 1142, 311, 196, '#ffffff', warm * 0.99, 2.14, -0.17)
  ray(c, 1142, 311, 250, hue, warm * 0.89, 4.5, -0.17)
  for (let k = 0; k < 2; k++) {
    const q = clamp((a - 1.14 - 0.22 * k) / 1.62),
      r = 23 + 410 * (1 - (1 - q) ** 2)
    if (q === 0 || q === 1) continue
    ring(c, 1141, 310, r, hue, 0.69 * (1 - q) ** 2, 1.55)
    for (let j = 0; j < 73; j++) {
      const [v, w, z] = motes[j]
      const theta = v * tau + q * 0.16
      const d = r * (0.5 + 0.5 * z)
      spark(
        c,
        1141 + d * Math.cos(theta),
        310 + d * Math.sin(theta),
        0.66 + w * 1.2,
        hue,
        (1 - q) * 0.78
      )
    }
  }
}

export type Frame = Omit<Scene, 'heat' | 'rate' | 'breathe' | 'w' | 'h'>
export function paintLife(c: CanvasRenderingContext2D, options: Frame) {
  const { t, awake, login } = options
  const w = 1672,
    h = 941
  const frame: Scene = {
    ...options,
    w,
    h,
    heat: S(0, 1.1, awake) * (1 - S(1.2, 2.85, awake)),
    rate: awake < 0 ? 0 : S(0, 1.27, awake) * 0.94 + S(1, 2.45, awake) * 0.68,
    breathe: (0.5 - 0.5 * Math.cos(t * 1.52)) ** 1.35
  }
  c.save()
  c.setTransform(c.canvas.width / w, 0, 0, c.canvas.height / h, 0, 0)
  c.clearRect(0, 0, w, h)
  air(c, frame)
  c.save()
  if (login) {
    c.translate(w, 0)
    c.scale(-1, 1)
  }
  fibres(c, frame)
  pulse(c, frame)
  awaken(c, frame)
  c.restore()
  magnet(c, frame)
  c.restore()
}
