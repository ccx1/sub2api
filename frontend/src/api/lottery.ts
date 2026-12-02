import apiClient from './client'
import type { ChancePurchase, DrawBatch, DrawRecord, ExchangeRecord, ListParams, Page, PurchaseCount, UserState, Winner } from '@/features/lottery/types'

export function createLotteryRequestKey(): string {
  return crypto.randomUUID()
}

const lotteryAPI = {
  async getCurrent(): Promise<UserState> {
    return (await apiClient.get<UserState>('/lottery')).data
  },
  async draw(count: 1 | 10, key: string): Promise<DrawBatch> {
    return (await apiClient.post<DrawBatch>('/lottery/draw', { count }, {
      headers: { 'Idempotency-Key': key }
    })).data
  },
  async purchaseChances(count: PurchaseCount, configVersion: number, key: string, optionID?: string): Promise<ChancePurchase> {
    return (await apiClient.post<ChancePurchase>('/lottery/chances/purchase', { count, config_version: configVersion, ...(optionID ? { option_id: optionID } : {}) }, {
      headers: { 'Idempotency-Key': key }
    })).data
  },
  async getRecords(params: Pick<ListParams, 'page' | 'page_size' | 'wins_only'> = {}): Promise<Page<DrawRecord>> {
    return (await apiClient.get<Page<DrawRecord>>('/lottery/records', { params })).data
  },
  async getWinners(limit = 30): Promise<{ items: Winner[] }> {
    return (await apiClient.get<{ items: Winner[] }>('/lottery/winners', { params: { limit } })).data
  },
  async exchange(ruleVersion: number, key: string, ruleID?: string): Promise<ExchangeRecord> {
    return (await apiClient.post<ExchangeRecord>('/lottery/fragments/exchange', { rule_version: ruleVersion, ...(ruleID ? { rule_id: ruleID } : {}) }, {
      headers: { 'Idempotency-Key': key }
    })).data
  },
  async getExchanges(params: Pick<ListParams, 'page' | 'page_size'> = {}): Promise<Page<ExchangeRecord>> {
    return (await apiClient.get<Page<ExchangeRecord>>('/lottery/fragments/exchanges', { params })).data
  }
}

export default lotteryAPI
