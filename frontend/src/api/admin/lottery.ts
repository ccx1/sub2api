import apiClient from '../client'
import type { Config, DrawRecord, ExchangeRecord, GrantRecord, GrantRequest, ListParams, Page, PurchaseListParams, PurchaseRecord } from '@/features/lottery/types'

const headers = (key: string) => ({ 'Idempotency-Key': key })

const adminLotteryAPI = {
  async getConfig(): Promise<Config> {
    return (await apiClient.get<Config>('/admin/lottery/config')).data
  },
  async saveConfig(config: Config, key: string): Promise<Config> {
    return (await apiClient.put<Config>('/admin/lottery/config', config, { headers: headers(key) })).data
  },
  async getRecords(params: ListParams = {}): Promise<Page<DrawRecord>> {
    return (await apiClient.get<Page<DrawRecord>>('/admin/lottery/records', { params })).data
  },
  async fulfill(id: number, key: string): Promise<DrawRecord> {
    return (await apiClient.post<DrawRecord>(`/admin/lottery/records/${id}/fulfill`, {}, { headers: headers(key) })).data
  },
  async getGrants(params: ListParams = {}): Promise<Page<GrantRecord>> {
    return (await apiClient.get<Page<GrantRecord>>('/admin/lottery/grants', { params })).data
  },
  async grant(request: GrantRequest, key: string): Promise<GrantRecord> {
    return (await apiClient.post<GrantRecord>('/admin/lottery/grants', request, { headers: headers(key) })).data
  },
  async getExchanges(params: ListParams = {}): Promise<Page<ExchangeRecord>> {
    return (await apiClient.get<Page<ExchangeRecord>>('/admin/lottery/exchanges', { params })).data
  },
  async getPurchases(params: PurchaseListParams = {}): Promise<Page<PurchaseRecord>> {
    return (await apiClient.get<Page<PurchaseRecord>>('/admin/lottery/purchases', { params })).data
  }
}

export default adminLotteryAPI
