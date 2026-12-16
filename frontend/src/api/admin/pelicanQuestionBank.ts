import { apiClient } from '../client'
import type { PelicanTestConfig } from '@/types'

export interface PelicanQuestionEntry {
  id: string
  prompt: string
  criteria: string[]
}

export interface PelicanQuestionBank {
  revision: number
  questions: PelicanQuestionEntry[]
}

export async function getQuestionBank(): Promise<PelicanQuestionBank> {
  const { data } = await apiClient.get<PelicanQuestionBank>('/admin/accounts/pelican-question-bank')
  return data
}

export async function updateQuestionBank(bank: PelicanQuestionBank): Promise<PelicanQuestionBank> {
  const { data } = await apiClient.put<PelicanQuestionBank>('/admin/accounts/pelican-question-bank', bank)
  return data
}

export async function newQuestion(): Promise<PelicanTestConfig> {
  const { data } = await apiClient.get<PelicanTestConfig>('/admin/accounts/pelican-question')
  return data
}
