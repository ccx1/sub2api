interface CapsuleBody { x: number; y: number; r: number; vx: number; vy: number }
interface CanvasScene { balls: CapsuleBody[]; t: number }
export function createCanvasScene(): {
  makeScene(): CanvasScene
  step(scene: CanvasScene, dt: number, mixing: boolean, time: number): void
  setTheme(theme: string): void
  render(context: CanvasRenderingContext2D, scene: CanvasScene, time: number, prize: string, won: boolean): void
}
