import { apiClient } from './client'
import type { BasePaginationResponse } from '@/types'

export interface InvoiceConfig {
  enabled: boolean
  instructions: string
  threshold: number
  fixed_fee: number
  percent: number
}

export interface InvoiceQuote {
  order_id: number
  out_trade_no: string
  pay_amount: string
  base_amount: string
  fee: string
  threshold: number
  percent: number
}

export interface InvoiceOrder extends InvoiceQuote {
  order_type: 'balance' | 'subscription'
  completed_at: string
  previous_id: number
}

export interface InvoiceBuyer {
  kind: 'personal' | 'company'
  title: string
  tax_id: string
  email: string
}

export interface InvoiceRecord extends InvoiceQuote, InvoiceBuyer {
  id: number
  user_id: number
  status: 'pending' | 'issued' | 'rejected'
  created_at: string
  processed_at: string | null
  eligible: boolean
  reason: string
  invoice_no: string
  download_url: string
}

export type InvoiceDecision =
  | { status: 'issued', invoice_no: string, download_url: string }
  | { status: 'rejected', reason: string }

interface Filter {
  page: number
  page_size: number
  keyword?: string
  status?: string
  order_id?: number
}

const userPath = '/payment/invoices'
const adminPath = '/admin/payment/invoices'

export function safeInvoiceURL(raw: string): boolean {
  try {
    const url = new URL(raw)
    return url.protocol === 'https:' && !url.username && !url.password && !/[\s\\]/.test(raw)
  } catch {
    return false
  }
}

export const invoiceAPI = {
  config: (admin = false) => apiClient.get<InvoiceConfig>((admin ? adminPath : userPath) + '/settings'),
  save: (config: InvoiceConfig) => apiClient.put<InvoiceConfig>(adminPath + '/settings', config),
  orders: (params: Filter) => apiClient.get<BasePaginationResponse<InvoiceOrder>>(userPath + '/orders', { params }),
  history: (admin: boolean, params: Filter) =>
    apiClient.get<BasePaginationResponse<InvoiceRecord>>(admin ? adminPath : userPath, { params }),
  apply: (order: InvoiceOrder, buyer: InvoiceBuyer) =>
    apiClient.post<{ id: number }>(userPath, {
      order_id: order.order_id, previous_id: order.previous_id, expected_fee: order.fee,
      kind: buyer.kind, title: buyer.title.trim(), tax_id: buyer.kind === 'company' ? buyer.tax_id.trim().toUpperCase() : '',
      email: buyer.email.trim(),
    }),
  decide: (id: number, decision: InvoiceDecision) =>
    apiClient.post<{ id: number }>(adminPath + '/' + id + '/decision', decision),
}
