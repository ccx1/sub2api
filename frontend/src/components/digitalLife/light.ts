export interface Scene {
  w: number
  h: number
  dark: boolean
  mobile: boolean
  login: boolean
  active: number
  t: number
  awake: number
  pointer: { x: number; y: number; a: number }
  rate: number
  heat: number
  breathe: number
}
export const tau = 2 * Math.PI,
  clamp = (t: number) => Math.max(0, Math.min(1, t))
export function S(a: number, b: number, v: number) {
  const u = clamp((v - a) / (b - a))
  return u * u * (3 - 2 * u)
}
export function noise(seed: number) {
  let n = seed
  return () => (n = (Math.imul(1664525, n) + 1013904223) >>> 0) / 4294967296
}
export function dot(
  c: CanvasRenderingContext2D,
  x: number,
  y: number,
  r: number,
  color: string | CanvasGradient,
  a = 1
) {
  if (a <= 0.002 || r <= 0) return
  c.globalAlpha = clamp(a)
  c.fillStyle = color
  c.beginPath()
  c.arc(x, y, r, 0, tau)
  c.fill()
}
export function ring(
  c: CanvasRenderingContext2D,
  x: number,
  y: number,
  r: number,
  color: string,
  a = 1,
  w = 1,
  start = 0,
  end = tau
) {
  if (a <= 0.002 || r <= 0) return
  c.globalAlpha = clamp(a)
  c.strokeStyle = color
  c.lineWidth = w
  c.beginPath()
  c.arc(x, y, r, start, end)
  c.stroke()
}
export function halo(
  c: CanvasRenderingContext2D,
  x: number,
  y: number,
  r: number,
  color: string,
  a = 1
) {
  if (a <= 0.002 || r <= 0) return
  const g = c.createRadialGradient(x, y, 0, x, y, r)
  g.addColorStop(0, color)
  g.addColorStop(0.28, color + '8f')
  g.addColorStop(1, color + '00')
  c.globalAlpha = clamp(a)
  c.fillStyle = g
  c.fillRect(x - r, y - r, r * 2, r * 2)
}
export function ray(
  c: CanvasRenderingContext2D,
  x: number,
  y: number,
  l: number,
  color: string,
  a: number,
  w = 1,
  angle = 0
) {
  c.save()
  c.translate(x, y)
  c.rotate(angle)
  const g = c.createLinearGradient(-l, 0, l, 0)
  g.addColorStop(0, color + '00')
  g.addColorStop(0.49, color)
  g.addColorStop(1, color + '00')
  c.globalAlpha = clamp(a)
  c.fillStyle = g
  c.fillRect(-l, -w / 2, l * 2, w)
  c.restore()
}
export function spark(
  c: CanvasRenderingContext2D,
  x: number,
  y: number,
  r: number,
  tint: string,
  a: number
) {
  if (a <= 0.018) return
  halo(c, x, y, 9 * r, tint, a * 0.75)
  dot(c, x, y, r * 1.75, tint, a)
  dot(c, x, y, r * 0.92, '#ffffff', a)
  if (r > 1.7) {
    ray(c, x, y, r * 9, '#d4fcff', a * 0.76, 1.2, -0.13)
    ray(c, x, y, r * 5, '#ecffff', a * 0.68, 1, 1.45)
  }
}
export function path(
  c: CanvasRenderingContext2D,
  points: number[][],
  col: string,
  alpha: number,
  width: number
) {
  if (alpha <= 0.003 || !points.length) return
  c.strokeStyle = col
  c.lineWidth = width
  c.lineCap = 'round'
  c.globalAlpha = clamp(alpha)
  c.beginPath()
  c.moveTo(points[0][0], points[0][1])
  for (let i = 1; i < points.length; i++) c.lineTo(points[i][0], points[i][1])
  c.stroke()
}
export function curve(A: number, B: number, C: number, D: number, t: number) {
  const k = 1 - t
  return A * k * k * k + 3 * B * k * k * t + 3 * C * k * t * t + D * t * t * t
}
