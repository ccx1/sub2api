<template>
  <div class="space-y-5">
    <section class="card space-y-5 p-5">
      <div class="flex flex-wrap items-center justify-between gap-3"><div><h2 class="text-base font-medium">{{ t('lottery.admin.fragmentTypesTitle') }}</h2><p class="mt-1 text-sm text-[var(--text-soft)]">{{ t('lottery.admin.fragmentTypesHint') }}</p></div><button type="button" class="btn btn-secondary" data-testid="fragment-type-add" :disabled="types.length >= 100" @click="addType">{{ t('lottery.admin.addFragmentType') }}</button></div>
      <div v-for="type in types" :key="type.id" :data-testid="`fragment-type-${type.id}`" class="space-y-3 rounded-md border border-[var(--border)] p-4">
        <div class="flex flex-wrap items-center gap-3"><label class="min-w-40 flex-1 space-y-2 text-sm">{{ t('lottery.admin.fragmentTypeName') }}<input v-model="type.name" :data-testid="`fragment-name-${type.id}`" maxlength="100" class="input"></label><label class="flex items-center gap-2 text-sm"><input v-model="type.enabled" :data-testid="`fragment-enabled-${type.id}`" type="checkbox">{{ t('lottery.admin.prizeEnabled') }}</label><button v-if="type.id !== defaultFragmentId" type="button" class="btn btn-ghost btn-sm" :data-testid="`fragment-remove-${type.id}`" @click="removeType(type.id)">{{ t('lottery.common.remove') }}</button></div>
        <label class="block space-y-2 text-sm">{{ t('lottery.admin.fragmentTypeDescription') }}<input v-model="type.description" :data-testid="`fragment-description-${type.id}`" maxlength="500" class="input"></label>
        <p class="break-all font-mono text-xs text-[var(--text-soft)]">ID: {{ type.id }}</p>
      </div>
      <p v-if="!types.length" class="text-sm text-[var(--text-soft)]">{{ t('lottery.admin.noFragmentTypes') }}</p>
      <p class="text-sm text-[var(--text-soft)]">{{ t('lottery.admin.fragmentRetainedHint') }}</p>
    </section>
    <section class="card space-y-5 p-5">
      <div class="flex flex-wrap items-center justify-between gap-3"><div><h2 class="text-base font-medium">{{ t('lottery.admin.fragmentTitle') }}</h2><p class="mt-1 text-sm text-[var(--text-soft)]">{{ t('lottery.admin.fragmentHint') }}</p></div><button type="button" class="btn btn-secondary" data-testid="fragment-rule-add" :disabled="rules.length >= 200 || !types.some(type => type.enabled)" @click="addRule">{{ t('lottery.admin.addExchangeRule') }}</button></div>
      <ExchangeRuleEditor v-for="(rule, index) in rules" :key="rule.id" v-model="rules[index]" :types="types" :index="index" @remove="removeRule(rule.id)" />
      <p v-if="!rules.length" class="text-sm text-[var(--text-soft)]">{{ t('lottery.admin.noExchangeRules') }}</p>
      <p class="text-sm text-[var(--text-soft)]">{{ t('lottery.admin.fragmentGraphHint') }}</p>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Config } from '@/features/lottery/types'
import ExchangeRuleEditor from './ExchangeRuleEditor.vue'
import { defaultFragmentId, hydrateFragments, newExchangeRule, newFragmentType } from './fragmentForm'
const config = defineModel<Config>({ required: true })
const { t } = useI18n()
hydrateFragments(config.value)
const types = computed(() => config.value.fragment_types ?? [])
const rules = computed(() => config.value.fragment_rules ?? [])
function addType() { config.value.fragment_types!.push(newFragmentType()) }
function removeType(id: string) { config.value.fragment_types = types.value.filter(type => type.id !== id) }
function addRule() { config.value.fragment_rules!.push(newExchangeRule(types.value)) }
function removeRule(id: string) { config.value.fragment_rules = rules.value.filter(rule => rule.id !== id) }
</script>
