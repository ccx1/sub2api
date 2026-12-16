<template>
  <div class="highlight-grid" :class="{ simple }">
    <article v-if="!simple" class="highlight money">
      <header>
        <span>01</span>
        <p>{{ admin ? t('dashboardUI.todayActual') : t('dashboard.balance') }}</p>
        <small>{{ admin ? t('dashboardUI.all') : t('common.available') }}</small>
      </header>
      <DotNumber :value="admin ? credit(stats.today_actual_cost) : balanceText" />
      <div class="highlight-details">
        <span v-if="admin"
          >{{ t('admin.dashboard.accountCost') }} ${{ amount(admin.today_account_cost) }}</span
        >
        <span v-else>{{ t('dashboard.todayCost') }} {{ credit(stats.today_actual_cost) }}</span>
        <span>{{ t('dashboard.standard') }} {{ credit(stats.today_cost) }}</span>
      </div>
      <div class="matrix" aria-hidden="true" />
    </article>
    <article class="highlight tokens">
      <header>
        <span>02</span>
        <p>{{ t('dashboard.todayTokens') }}</p>
        <small>{{ t('common.total') }} {{ compact(stats.total_tokens) }}</small>
      </header>
      <DotNumber :value="compact(stats.today_tokens)" />
      <div class="highlight-details">
        <span>{{ t('dashboard.input') }} {{ compact(stats.today_input_tokens) }}</span>
        <span>{{ t('dashboard.output') }} {{ compact(stats.today_output_tokens) }}</span>
        <span
          >{{ t('dashboard.cache') }}
          {{
            compact((stats.today_cache_read_tokens || 0) + (stats.today_cache_creation_tokens || 0))
          }}</span
        >
      </div>
      <div class="matrix" aria-hidden="true" />
    </article>
    <article class="highlight requests">
      <header>
        <span>03</span>
        <p>{{ t('dashboard.todayRequests') }}</p>
        <small>{{ t('dashboard.avgResponse') }} {{ duration }}</small>
      </header>
      <DotNumber :value="num(stats.today_requests)" />
      <div class="highlight-details">
        <span>{{ t('dashboardUI.requests') }} {{ num(stats.total_requests) }}</span>
      </div>
      <footer>
        <span>{{ compact(stats.rpm) }} RPM</span><span>{{ compact(stats.tpm) }} TPM</span>
      </footer>
    </article>
  </div>
  <div class="metric-grid">
    <article class="metric">
      <header>
        <Icon name="key" /><b>{{ t('dashboard.apiKeys') }}</b
        ><small>{{ num(stats.active_api_keys) }} {{ t('common.active') }}</small>
      </header>
      <strong>{{ num(stats.total_api_keys) }}</strong>
      <footer>
        {{ t('dashboardUI.keyRatio') }}<b>{{ percent(stats.active_api_keys, stats.total_api_keys) }}</b>
      </footer>
      <progress
        v-if="stats.total_api_keys > 0"
        :aria-label="t('dashboardUI.keyRatio')"
        :value="stats.active_api_keys"
        :max="stats.total_api_keys"
      />
    </article>
    <template v-if="admin">
      <article class="metric">
        <header>
          <Icon name="server" /><b>{{ t('dashboardUI.accounts') }}</b
          ><small :class="{ error: admin.error_accounts > 0 }"
            >{{ num(admin.error_accounts) }} {{ t('dashboardUI.bad') }}</small
          >
        </header>
        <strong>{{ num(admin.total_accounts) }}</strong>
        <footer>
          {{ num(admin.normal_accounts) }} {{ t('dashboardUI.normal')
          }}<b
            >{{ t('dashboardUI.health') }} {{ percent(admin.normal_accounts, admin.total_accounts) }}</b
          >
        </footer>
      </article>
      <article class="metric">
        <header>
          <Icon name="users" /><b>{{ t('dashboardUI.users') }}</b
          ><small>{{ t('dashboardUI.new') }} +{{ num(admin.today_new_users) }}</small>
        </header>
        <strong>{{ num(admin.total_users) }}</strong>
        <footer>
          {{ t('dashboardUI.active') }} {{ num(admin.active_users)
          }}<b>{{ t('dashboardUI.hour') }} {{ num(admin.hourly_active_users) }}</b>
        </footer>
      </article>
    </template>
    <template v-else>
      <article class="metric">
        <header>
          <Icon name="credit" /><b>{{ t('dashboard.todayCost') }}</b
          ><small>{{ t('dashboard.actual') }}</small>
        </header>
        <strong>{{ credit(stats.today_actual_cost) }}</strong>
        <footer>
          {{ t('dashboardUI.totalSpend') }}<b>{{ credit(stats.total_actual_cost) }}</b>
        </footer>
        <p>{{ t('dashboard.standard') }} {{ credit(stats.total_cost) }}</p>
        <p v-if="simple">{{ t('dashboard.standard') }} {{ credit(stats.today_cost) }}</p>
      </article>
      <article class="metric">
        <header>
          <Icon name="database" /><b>{{ t('dashboard.totalTokens') }}</b>
        </header>
        <strong>{{ compact(stats.total_tokens) }}</strong>
        <footer>
          {{ t('dashboard.input') }} {{ compact(stats.total_input_tokens) }} ·
          {{ t('dashboard.output') }} {{ compact(stats.total_output_tokens) }}
          <b
            >{{ t('dashboard.cache') }}
            {{
              compact((stats.total_cache_creation_tokens || 0) + (stats.total_cache_read_tokens || 0))
            }}</b
          >
        </footer>
      </article>
    </template>
    <article class="metric">
      <header>
        <Icon name="bolt" /><b>{{ t('dashboard.performance') }}</b
        ><small>{{ t('dashboard.avgResponse') }}</small>
      </header>
      <strong>{{ duration }}</strong>
      <footer>{{ compact(stats.rpm) }} RPM · {{ compact(stats.tpm) }} TPM</footer>
    </article>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import DotNumber from './DotNumber.vue'
import type { DashboardStats } from '@/types'
import type { UserDashboardStats } from '@/api/usage'
import { formatCreditValue } from '@/utils/creditDisplay'
import './highlights.css'

const props = defineProps<{
  stats: DashboardStats | UserDashboardStats
  balance?: number
  simple?: boolean
}>()
const { t } = useI18n()
const admin = computed(() => ('total_accounts' in props.stats ? props.stats : undefined))
const balanceText = computed(() =>
  formatCreditValue(
    (props.balance ?? 0).toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
  )
)
const duration = computed(() => {
  const ms = props.stats.average_duration_ms ?? 0
  return ms >= 1000 ? (ms / 1000).toFixed(2) + 's' : Math.round(ms) + 'ms'
})
const num = (n: number) => (n || 0).toLocaleString('en-US')
const compact = (n: number) =>
  new Intl.NumberFormat('en-US', { notation: 'compact', maximumFractionDigits: 2 }).format(n || 0)
const amount = (n: number) => (n || 0).toFixed(n >= 1 ? 2 : 4)
const credit = (n: number) => formatCreditValue(admin.value ? amount(n) : (n || 0).toFixed(4))
const percent = (n: number, total: number) => (total > 0 ? ((100 * n) / total).toFixed(1) + '%' : '—')
</script>
