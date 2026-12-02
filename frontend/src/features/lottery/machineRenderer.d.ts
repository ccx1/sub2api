export interface MachineRenderer {
  snapshot(time: number, theme: string): void
  reset(): void
  dispose(): void
}
export function createMachineRenderer(host: HTMLElement, status: (mode: 'loading' | 'ready' | 'fallback') => void,
  loader?: () => Promise<unknown>): MachineRenderer
