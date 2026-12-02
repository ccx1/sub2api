export type CreditDisplayMode = 'usd' | 'diamond' | 'points' | 'custom'
export type CreditDisplayScope = 'users' | 'all'

export interface CreditDisplaySettings {
  mode: CreditDisplayMode
  scope?: CreditDisplayScope
  name: string
  symbol: string
  position: 'prefix' | 'suffix'
}
