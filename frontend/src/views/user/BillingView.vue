<template>
  <AppLayout>
    <section class="mx-auto max-w-5xl space-y-5">
      <header class="flex flex-wrap items-center justify-between gap-3">
        <h1 class="text-xl font-semibold">{{ t('billing.title') }}</h1>
        <div class="flex flex-wrap items-center gap-4 text-sm">
          <RouterLink v-if="canRecharge" to="/purchase?tab=recharge">{{ t('billing.recharge') }}</RouterLink>
          <RouterLink v-if="subscriptionsEnabled" to="/subscriptions">{{ t('billing.subscriptions') }}</RouterLink>
          <RouterLink to="/usage">{{ t('billing.usage') }}</RouterLink>
        </div>
      </header>
      <nav class="flex gap-4 border-b border-[var(--border)]" :aria-label="t('billing.records')">
        <RouterLink v-for="tab in tabs" :key="tab" :to="{ path: '/billing', query: { ...route.query, tab }, hash: route.hash }"
          class="border-b-2 px-1 pb-2 text-sm" :class="activeTab === tab ? 'border-primary-500 font-medium' : 'border-transparent'"
          :aria-current="activeTab === tab ? 'page' : undefined">{{ t('billing.' + tab) }}</RouterLink>
      </nav>
      <UserOrdersView v-if="activeTab === 'orders'" :key="auth.user?.id" embedded />
      <RedeemView v-else :key="auth.user?.id" embedded />
    </section>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { FeatureFlags, resolveFeatureFlag } from '@/utils/featureFlags'
import AppLayout from '@/components/layout/AppLayout.vue'

const UserOrdersView = defineAsyncComponent(async () => (await import('./UserOrdersView.vue')).default)
const RedeemView = defineAsyncComponent(async () => (await import('./RedeemView.vue')).default)
const { t } = useI18n()
const route = useRoute()
const auth = useAuthStore()
const app = useAppStore()
const paymentEnabled = computed(() => app.cachedPublicSettings?.payment_enabled === true)
const canRecharge = computed(() => paymentEnabled.value && !app.cachedPublicSettings?.payment_balance_disabled)
const subscriptionsEnabled = computed(() => resolveFeatureFlag(app.cachedPublicSettings, FeatureFlags.subscription))
const tabs = computed(() => paymentEnabled.value ? ['orders', 'redeem'] : ['redeem'])
const activeTab = computed(() => paymentEnabled.value && route.query.tab !== 'redeem' ? 'orders' : 'redeem')
</script>
