<template>
  <AppLayout>
    <div class="workspace-dashboard">
      <header class="dashboard-lead">
        <div class="min-w-0 space-y-2">
          <div class="dashboard-context">
            <h1>
              {{
                t('dashboardUI.hello', {
                  name: user?.username || user?.email?.split('@')[0] || t('nav.dashboard')
                })
              }}
            </h1>
            <span v-if="stats" class="rpm">{{ stats.rpm }} RPM</span>
          </div>
          <p>{{ t('dashboardUI.overview') }}</p>
          <div v-if="stats" class="dashboard-context">
            <span
              >{{ t('dashboard.todayCost') }}
              <b>{{ formatCreditAmount(stats.today_actual_cost, 4) }}</b></span
            >
            <span
              >{{ t('dashboardUI.totalSpend') }}
              <b>{{ formatCreditAmount(stats.total_actual_cost, 4) }}</b></span
            >
            <span
              >{{ t('dashboardUI.throughput') }} <b>{{ stats.tpm?.toLocaleString() }} TPM</b></span
            >
          </div>
        </div>
        <div class="lead-actions">
          <time v-if="summary.data">{{ t('dashboardUI.update', { time: summary.data.updated }) }}</time>
          <button
            type="button"
            :disabled="refreshing"
            class="btn btn-secondary"
            @click="refreshAll"
          >
            <Icon name="refresh" size="sm" />{{ t('common.refresh') }}
          </button>
        </div>
      </header>
      <p v-if="profile.failed" role="alert">{{ t('dashboardUI.profileFailed') }}</p>
      <UsageOverview
        :start="startDate"
        :end="endDate"
        :granularity="granularity"
        :error="trend.failed"
        :loading="trend.loading"
        :data="trend.data ?? []"
        @range="changeRange"
        @resolution="changeResolution"
      />
      <p v-if="summary.failed" role="alert">
        {{ t('dashboardUI.failed') }}
        <button type="button" class="btn btn-secondary" @click="summary.load">{{ t('common.retry') }}</button>
      </p>
      <UserDashboardStats
        v-if="stats"
        :stats="stats"
        :balance="user?.balance || 0"
        :is-simple="authStore.isSimpleMode"
        :platform-quotas="quotas.data"
      />
      <div
        v-else-if="summary.loading"
        class="highlight-grid"
        :class="{ simple: authStore.isSimpleMode }"
        aria-busy="true"
        role="status"
      >
        <span class="sr-only">{{ t('common.loading') }}</span>
        <div
          v-for="n in authStore.isSimpleMode ? 2 : 3"
          :key="n"
          class="card flex min-h-48 flex-col justify-between motion-safe:animate-pulse"
          aria-hidden="true"
        >
          <div class="h-4 w-1/3 rounded bg-gray-200 dark:bg-dark-700"></div>
          <div class="h-9 w-2/3 rounded bg-gray-200 dark:bg-dark-700"></div>
          <div class="h-3 w-1/2 rounded bg-gray-200 dark:bg-dark-700"></div>
        </div>
      </div>
      <p v-if="models.failed" class="card" role="alert">
        {{ t('dashboard.modelDistribution') }} · {{ t('dashboardUI.failed') }}
      </p>
      <UserDashboardCharts v-else :loading="models.loading" :models="models.data ?? []" />
      <div class="grid grid-cols-1 gap-5 lg:grid-cols-3">
        <div class="min-w-0 lg:col-span-2">
          <p v-if="recent.failed" class="card" role="alert">{{ t('dashboardUI.failed') }}</p>
          <UserDashboardRecentUsage v-else :data="recent.data ?? []" :loading="recent.loading" />
        </div>
        <UserDashboardQuickActions />
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, shallowReactive } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { usageAPI } from '@/api/usage'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import UsageOverview from '@/components/dashboard/UsageOverview.vue'
import UserDashboardStats from '@/components/user/dashboard/UserDashboardStats.vue'
import UserDashboardCharts from '@/components/user/dashboard/UserDashboardCharts.vue'
import UserDashboardRecentUsage from '@/components/user/dashboard/UserDashboardRecentUsage.vue'
import UserDashboardQuickActions from '@/components/user/dashboard/UserDashboardQuickActions.vue'
import { getMyPlatformQuotas } from '@/api/user'
import { formatDateLocalInput } from '@/utils/format'
import { formatCreditAmount } from '@/utils/creditDisplay'

const { t } = useI18n()
const authStore = useAuthStore()
const user = computed(() => authStore.user)
const weekStart = new Date()
weekStart.setDate(weekStart.getDate() - 6)
const startDate = ref(formatDateLocalInput(weekStart))
const endDate = ref(formatDateLocalInput(new Date()))
const granularity = ref<'day' | 'hour'>('day')
const range = computed(() => ({ start_date: startDate.value, end_date: endDate.value }))
const summary = createSection(async () => ({
  stats: await usageAPI.getDashboardStats(),
  updated: new Date().toLocaleTimeString()
}), true)
const stats = computed(() => summary.data?.stats)
const trend = createSection(async () => {
  const result = await usageAPI.getDashboardTrend({ ...range.value, granularity: granularity.value })
  return result.trend
})
const models = createSection(async () => (await usageAPI.getDashboardModels(range.value)).models)
const recent = createSection(async () => {
  const result = await usageAPI.query({ ...range.value, page: 1, page_size: 5 })
  return result.items.slice(0, 5)
})
const quotas = createSection(async () => (await getMyPlatformQuotas()).platform_quotas ?? [])
const profile = createSection(async () => {
  await authStore.refreshUser()
})
const panels = [summary, trend, models, recent, quotas]
const refreshing = computed(() => panels.some((panel) => panel.loading))

function createSection<T>(request: () => Promise<T>, keepPrevious = false) {
  let sequence = 0
  const section = shallowReactive({ data: null as T | null, loading: false, failed: false, load })
  async function load() {
    const current = ++sequence
    section.loading = true
    section.failed = false
    try {
      const data = await request()
      if (current === sequence) section.data = data
    } catch {
      if (current !== sequence) return
      section.failed = true
      if (!keepPrevious) section.data = null
    } finally {
      if (current === sequence) section.loading = false
    }
  }
  return section
}

function changeResolution(unit: 'day' | 'hour') {
  granularity.value = unit
  void trend.load()
}

function changeRange(dates: { startDate: string; endDate: string }) {
  startDate.value = dates.startDate
  endDate.value = dates.endDate
  changeResolution(dates.startDate === dates.endDate ? 'hour' : 'day')
  void models.load()
  void recent.load()
}

function loadDashboard() {
  for (const panel of panels) void panel.load()
}

function refreshAll() {
  if (!profile.loading) void profile.load()
  loadDashboard()
}

// 首次导航已通过 checkAuth 刷新用户，统计请求无需等待用户信息。
onMounted(loadDashboard)
</script>
