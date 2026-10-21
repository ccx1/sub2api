import apiClient from '../client'
import type { ExcelBPSCredentialState } from '@/types'

export interface ExcelOAuthState extends ExcelBPSCredentialState { revision: string }

export interface ExcelOAuthTask { id: number; account_id: number; status: string; stage: string; error_code?: string }
export async function getExcelOAuthLoginState(accountId: number, signal?: AbortSignal): Promise<{ enabled: boolean; email: string; configured: boolean }> {
  return (await apiClient.get(`/admin/accounts/${accountId}/excel-oauth/config`, { signal })).data
}
export async function configureExcelOAuthLogin(accountId: number, input: { enabled: boolean; email: string; password: string; totp_secret: string }) {
  return (await apiClient.put(`/admin/accounts/${accountId}/excel-oauth/config`, input)).data
}
export async function getExcelOAuthTask(accountId: number, signal?: AbortSignal): Promise<ExcelOAuthTask | null> {
  return (await apiClient.get<ExcelOAuthTask | null>(`/admin/accounts/${accountId}/excel-oauth/task`, { signal })).data
}

export async function getExcelOAuthState(accountId: number, signal?: AbortSignal): Promise<ExcelOAuthState> {
  const { data } = await apiClient.get<ExcelOAuthState>(`/admin/accounts/${accountId}/excel-oauth`, { signal })
  return data
}

export async function saveExcelOAuthGrant(accountId: number, revision: string, credentials: Record<string, unknown>): Promise<ExcelOAuthState> {
  const { data } = await apiClient.put<ExcelOAuthState>(`/admin/accounts/${accountId}/excel-oauth`, { expected_revision: revision, credentials })
  return data
}

export async function exchangeExcelOAuthGrant(accountId: number, input: { expected_revision: string; session_id: string; code: string; state: string; proxy_id?: number; redirect_uri?: string }): Promise<ExcelOAuthState> {
  const { data } = await apiClient.post<ExcelOAuthState>(`/admin/accounts/${accountId}/excel-oauth/exchange`, input)
  return data
}
