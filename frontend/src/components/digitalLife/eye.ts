import { tau, ring, dot, halo, ray, path, curve, noise } from './light'
const strands = (() => {
  const r = noise(702)
  return Array.from({ length: 144 }, () => [r(), r(), r()])
})()
function cornea(c: CanvasRenderingContext2D, op: number, t: number, aim: number) {
  const theta = -0.81 + 0.1 * aim + 0.04 * Math.sin(t * 1.75),
    pitch = -0.13 + 0.16 * aim
  const x = 1157 + 27 * Math.sin(theta) * Math.cos(pitch),
    y = 311 + 24 * Math.sin(pitch)
  const s = c.createRadialGradient(1147, 300, 2, 1151, 301, 44)
  s.addColorStop(0, '#bbe5ff')
  s.addColorStop(0.38, '#7299c7')
  s.addColorStop(0.7, '#285495')
  s.addColorStop(1, '#10235c')
  c.fillStyle = s
  c.globalAlpha = 1
  c.fillRect(1100, 267, 110, 83)
  c.save()
  c.translate(x, y)
  c.rotate(0.13 + pitch * 0.28)
  c.scale(Math.cos(theta) * 1.17, 1.13)
  const g = c.createRadialGradient(-2, -4, 2, 0, 0, 18)
  g.addColorStop(0, '#001128')
  g.addColorStop(0.4, '#107ecd')
  g.addColorStop(0.61, '#7afaff')
  g.addColorStop(0.87, '#0085c7')
  g.addColorStop(1, '#0b234d')
  dot(c, 0, 0, 19, '#012442')
  dot(c, 0, 0, 17.5, g)
  for (const [a, b, d] of strands) {
    const v = a * tau + t * 0.025,
      dx = Math.cos(v),
      dy = Math.sin(v)
    const r = 5 + b * 3
    path(
      c,
      [
        [r * dx, r * dy],
        [(12 + d * 5) * dx, (12 + d * 5) * dy]
      ],
      d > 0.5 ? '#001e63' : '#c1ffff',
      0.31 + d * 0.4,
      0.36 + 0.37 * b
    )
  }
  ring(c, 0, 0, 13.6, '#aaffff', 0.96, 1.2)
  ring(c, 0, 0, 15.2, '#ffffff', 0.83, 0.55, t * 0.8, t * 0.8 + 2.3)
  const pupil = 6.1 + 2 * (1 - op) + 0.75 * Math.sin(t * 2.6)
  dot(c, 0, 0, pupil, '#021334')
  ring(c, 0, 0, pupil + 0.5, '#66eeff', 0.88, 0.65)
  halo(c, -6, -4, 10, '#7ffaff', 0.57)
  dot(c, -6, -6, 3.8, '#f7fdff', 0.97)
  dot(c, 3, -10, 1.45, '#efffff', 0.94)
  dot(c, 8, 7, 1.05, '#a0fcff', 0.93)
  c.restore()
  const shadow = c.createLinearGradient(0, 291, 2, 316)
  shadow.addColorStop(0, '#091c54f5')
  shadow.addColorStop(0.52, '#164b8d61')
  shadow.addColorStop(1, '#1256cc00')
  c.fillStyle = shadow
  c.globalAlpha = 0.95
  c.fillRect(1110, 270, 100, 54)
}
function edge(u: number, op: number, upper: boolean) {
  const wave = Math.sin(Math.PI * u)
  const x = curve(1120, 1128, 1165, 1191, u)
  const closed = curve(321, 317, 315, 307, u)
  const curvature = (upper ? -19.3 : 5.2) * Math.pow(Math.max(0, wave), 0.88) * (1.25 - 0.6 * u)
  return [x, closed + curvature * op]
}
export function eye(c: CanvasRenderingContext2D, op: number, t: number, aim: number) {
  if (op < 0.002) return
  c.save()
  const high: number[][] = [],
    low: number[][] = []
  for (let j = 0; j <= 62; j++) {
    high.push(edge(j / 62, op, true))
    low.push(edge(j / 62, op, false))
  }
  c.save()
  c.translate(1153, 313)
  c.rotate(-0.15)
  c.scale(1, 0.38)
  halo(c, 0, 0, 62, '#92bdec', op * 0.79)
  c.restore()
  c.save()
  c.beginPath()
  c.moveTo(high[0][0], high[0][1])
  for (const [x, y] of high) c.lineTo(x, y)
  for (let j = low.length - 1; j >= 0; j--) c.lineTo(low[j][0], low[j][1])
  c.closePath()
  c.clip()
  cornea(c, op, t, aim)
  c.restore()
  path(
    c,
    low.map(([x, y], i) => [x, y + 3 * Math.sin((Math.PI * i) / 62)]),
    '#d6f9ff',
    0.65 * op,
    1.3
  )
  path(c, low, '#3f6497', op * 0.61, 1.1)
  path(
    c,
    high.map(([x, y], i) => [x, y - 6.8 * op * Math.sin((i * Math.PI) / 62)]),
    '#4b679b',
    0.53 * op,
    1.45
  )
  path(
    c,
    high.map(([x, y]) => [x, y - 2.4]),
    '#cfedff',
    0.85 * op,
    1.7
  )
  path(c, high, '#132e59', 0.89 * op, 2.4)
  for (let k = 0; k < 34; k++) {
    const u = (k + 1) / 36,
      [x, y] = edge(u, op, true)
    const l = (2.5 + 3.5 * strands[k][1]) * Math.sin(u * Math.PI) ** 0.45
    const ex = x - l * (1.14 - u),
      ey = y - l * (0.32 + op * 0.55)
    c.globalAlpha = op * 0.72
    c.lineWidth = 0.41 + strands[k][0] * 0.56
    c.strokeStyle = k % 3 ? '#255288' : '#cffdff'
    c.beginPath()
    c.moveTo(x, y)
    c.quadraticCurveTo(ex, y + 1.4, ex - 2, ey)
    c.stroke()
  }
  halo(c, 1138, 309, 38, '#14d9ff', 0.38 * op)
  halo(c, 1136, 307, 16, '#b8fcff', 0.27 * op)
  ray(c, 1139, 308, 60, '#d9ffff', op * 0.57, 0.95, -0.12)
  c.restore()
}
