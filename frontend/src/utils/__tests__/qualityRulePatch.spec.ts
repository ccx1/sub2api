import { describe, expect, it } from 'vitest'
import { buildQualityRulePatch, type QualityRuleDraft } from '../qualityRulePatch'
import type { ScheduledTestPlan } from '@/types'

const draft = (): QualityRuleDraft => ({
  model_id: 'new-model', cron_expression: '0 * * * *', enabled: false,
  pelican_config: { question_kind: 'candy', prompt: 'New question', reasoning_effort: 'high', parallel_count: 3,
    quality: { expected_answer: '42', action: 'remove_groups', remove_group_ids: [21], auto_restore: true,
      judge: { group_id: 21, model_id: 'new-judge', prompt: 'Grade the answer' } } },
})
const plan = (): ScheduledTestPlan => ({
  id: 1, account_id: 10, model_id: 'old-model', cron_expression: '*/30 * * * *', enabled: true,
  max_results: 150, auto_recover: false, last_run_at: null, next_run_at: null, created_at: '', updated_at: '',
  pelican_config: { question_kind: 'candy', prompt: 'Own question', reasoning_effort: 'low', parallel_count: 2,
    quality: { expected_answer: '7', action: 'remove_groups', remove_group_ids: [99], auto_restore: false,
      judge: { group_id: 99, model_id: 'own-judge', prompt: 'Own grading instructions' } } },
})

describe('quality rule partial updates', () => {
  it('keeps the random question generator and judge without saving generated references', () => {
    const input = draft()
    input.pelican_config.question_kind = 'random_reasoning'
    input.pelican_config.prompt = 'stale generated question'
    input.pelican_config.random_question = { id: 'old', family: 'paths', version: '1' }
    const patch = buildQualityRulePatch(plan(), input, ['test'])
    expect(patch.pelican_config).toMatchObject({ question_kind: 'random_reasoning', prompt: '', quality: { expected_answer: '', judge: input.pelican_config.quality.judge } })
    expect(patch.pelican_config?.random_question).toBeUndefined()
  })
  it('keeps multi-model selection and cooldown controls together without changing other rules', () => {
    const input = draft(), rule = plan()
    input.pelican_config.model_ids = ['new-model', 'another-model']
    input.pelican_config.quality.action = 'remove_models'
    input.pelican_config.quality.remove_models = ['another-model']
    input.pelican_config.quality.trigger_on_upstream_5xx = true
    input.pelican_config.quality.recovery_concurrency = 4
    const patch = buildQualityRulePatch(rule, input, ['model', 'action'])
    expect(patch.pelican_config?.model_ids).toEqual(['new-model', 'another-model'])
    expect(patch.pelican_config?.quality).toMatchObject({ action: 'remove_models', remove_models: ['another-model'], trigger_on_upstream_5xx: true, recovery_concurrency: 4, remove_group_ids: [] })
    expect(rule.pelican_config?.quality?.action).toBe('remove_groups')
  })
  it('sends only selected top-level fields, including an explicit false value', () => {
    expect(buildQualityRulePatch(plan(), draft(), ['model', 'schedule', 'enabled'])).toEqual({
      model_id: 'new-model', cron_expression: '0 * * * *', enabled: false,
    })
  })

  it('preserves different questions, judges and target groups when changing restoration', () => {
    const first = plan(), second = plan()
    second.pelican_config!.quality!.remove_group_ids = [100]
    second.pelican_config!.quality!.judge!.model_id = 'another-judge'
    const before = JSON.stringify([first, second])
    for (const rule of [first, second]) {
      expect(buildQualityRulePatch(rule, draft(), ['restore'])).toEqual({
        pelican_config: { ...rule.pelican_config, quality: { ...rule.pelican_config!.quality, auto_restore: true } },
      })
    }
    expect(JSON.stringify([first, second])).toBe(before)
  })

  it('updates the question and judge while preserving each rule’s own action and restoration policy', () => {
    const input = draft()
    const updated = buildQualityRulePatch(plan(), input, ['test'])
    expect(updated.pelican_config).toMatchObject({ question_kind: 'candy', prompt: 'New question', parallel_count: 3,
      quality: { expected_answer: '42', action: 'remove_groups', remove_group_ids: [99], auto_restore: false,
        judge: input.pelican_config.quality.judge } })
  })

  it('preserves the original question and judge when editing only failure actions', () => {
    const rule = plan()
    expect(buildQualityRulePatch(rule, draft(), ['action']).pelican_config).toEqual({
      ...rule.pelican_config, quality: { ...rule.pelican_config!.quality, remove_group_ids: [21] },
    })
  })

  it('validates selected fields without requiring untouched grading configuration', () => {
    const input = draft(); delete input.pelican_config.quality.judge
    input.pelican_config.quality.remove_group_ids = []
    expect(buildQualityRulePatch(plan(), input, ['enabled'])).toEqual({ enabled: false })
    expect(() => buildQualityRulePatch(plan(), input, ['test'])).toThrow('qualityOps.configureJudge')
    expect(() => buildQualityRulePatch(plan(), input, ['action'])).toThrow('qualityOps.selectGroups')
    expect(() => buildQualityRulePatch(plan(), input, [])).toThrow('qualityOps.selectBulkFields')
  })
})
