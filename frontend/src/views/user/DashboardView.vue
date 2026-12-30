<template>
  <AppLayout>
    <div class="space-y-6">
      <div v-if="loading" class="flex items-center justify-center py-12"><LoadingSpinner /></div>
      <template v-else-if="stats">
        <div
          v-if="dailyCredit?.enabled"
          data-testid="daily-credit-card"
          class="flex flex-col gap-3 rounded-xl border border-primary-200 bg-primary-50 p-4 dark:border-primary-800 dark:bg-primary-900/20 sm:flex-row sm:items-center sm:justify-between"
        >
          <div>
            <p class="font-semibold text-gray-900 dark:text-white">
              {{ t('dashboard.dailyCredit.title') }}
            </p>
            <p class="text-sm text-gray-600 dark:text-gray-300">
              {{
                dailyCredit.claimed
                  ? t('dashboard.dailyCredit.claimed', { amount: formatCredit(dailyCredit.remaining_usd) })
                  : t('dashboard.dailyCredit.available', { amount: formatCredit(dailyCredit.amount_usd) })
              }}
            </p>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400" data-testid="daily-credit-expires">
              {{ dailyCreditExpiresText }}
              · {{ t('dashboard.dailyCredit.note') }}
            </p>
            <p
              v-if="mediaPaidOnlyEnabled"
              class="mt-1 text-xs text-amber-700 dark:text-amber-300"
              data-testid="daily-credit-media-only-note"
            >
              {{ t('dashboard.dailyCredit.mediaPaidOnlyNote') }}
            </p>
            <p class="mt-1 text-xs text-gray-400 dark:text-gray-500" data-testid="daily-credit-pacific-hint">
              {{ t('dashboard.dailyCredit.dailyResetHint', { now: dailyCreditPacificNow }) }}
            </p>
          </div>
          <button
            v-if="!dailyCredit.claimed"
            type="button"
            data-testid="daily-credit-claim"
            :disabled="claimingDailyCredit"
            class="btn btn-primary btn-sm shrink-0"
            @click="claimDailyCredit"
          >
            {{ claimingDailyCredit ? t('dashboard.dailyCredit.claiming') : t('dashboard.dailyCredit.claim') }}
          </button>
        </div>

        <div
          v-if="mediaPaidOnlyEnabled && mediaPaidQuota?.enabled"
          data-testid="media-paid-quota-card"
          class="flex flex-col gap-1 rounded-xl border border-amber-200 bg-amber-50 p-4 dark:border-amber-800 dark:bg-amber-900/20 sm:flex-row sm:items-center sm:justify-between"
        >
          <div>
            <p class="font-semibold text-gray-900 dark:text-white">
              {{ t('dashboard.mediaPaidQuota.title') }}
            </p>
            <p class="text-sm text-gray-600 dark:text-gray-300">
              {{ t('dashboard.mediaPaidQuota.remaining', { amount: formatCredit(mediaPaidQuota.remaining) }) }}
            </p>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('dashboard.mediaPaidQuota.detail', { paid: formatCredit(mediaPaidQuota.paid_total), spent: formatCredit(mediaPaidQuota.spent) }) }}
            </p>
            <p v-if="(mediaPaidQuota.multiplier ?? 1) > 1" class="mt-1 text-xs text-amber-700 dark:text-amber-300">
              {{ t('dashboard.mediaPaidQuota.multiplierNote', { multiplier: mediaPaidQuota.multiplier }) }}
            </p>
            <p class="mt-1 text-xs text-amber-700 dark:text-amber-300">
              {{ t('dashboard.mediaPaidQuota.note') }}
            </p>
          </div>
        </div>

        <div
          v-if="dailyCredit?.free_access_window_active"
          data-testid="free-access-window-banner"
          class="flex items-center gap-2 rounded-xl border border-amber-200 bg-amber-50 p-3 text-sm text-amber-900 dark:border-amber-800 dark:bg-amber-900/20 dark:text-amber-200"
        >
          <span>{{ t('dashboard.dailyCredit.freeWindowActive') }}</span>
        </div>

        <UserDashboardStats :stats="stats" :balance="user?.balance || 0" :is-simple="authStore.isSimpleMode" :platform-quotas="platformQuotas" />
        <UserDashboardCharts v-model:startDate="startDate" v-model:endDate="endDate" v-model:granularity="granularity" :loading="loadingCharts" :trend="trendData" :models="modelStats" @dateRangeChange="loadCharts" @granularityChange="loadCharts" @refresh="refreshAll" />
        <div class="grid grid-cols-1 gap-6 lg:grid-cols-3">
          <div class="lg:col-span-2"><UserDashboardRecentUsage :data="recentUsage" :loading="loadingUsage" /></div>
          <div class="lg:col-span-1"><UserDashboardQuickActions /></div>
        </div>
      </template>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import { usageAPI, type UserDashboardStats as UserStatsType } from '@/api/usage'
import AppLayout from '@/components/layout/AppLayout.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import UserDashboardStats from '@/components/user/dashboard/UserDashboardStats.vue'
import UserDashboardCharts from '@/components/user/dashboard/UserDashboardCharts.vue'
import UserDashboardRecentUsage from '@/components/user/dashboard/UserDashboardRecentUsage.vue'
import UserDashboardQuickActions from '@/components/user/dashboard/UserDashboardQuickActions.vue'
import type { UsageLog, TrendDataPoint, ModelStat, PlatformQuotaItem } from '@/types'
import {
  getMyPlatformQuotas,
  getPromotionDailyCredit,
  claimPromotionDailyCredit,
  type PromotionDailyCreditStatus,
  getMediaPaidQuota,
  type MediaPaidQuotaStatus,
} from '@/api/user'
import { formatDateLocalInput, formatUsPacificDateTime } from '@/utils/format'
import { formatMoney } from '@/utils/money'

const { t } = useI18n()
const appStore = useAppStore()
const authStore = useAuthStore()
const user = computed(() => authStore.user)
const stats = ref<UserStatsType | null>(null)
const loading = ref(false)
const loadingUsage = ref(false)
const loadingCharts = ref(false)
const trendData = ref<TrendDataPoint[]>([])
const modelStats = ref<ModelStat[]>([])
const recentUsage = ref<UsageLog[]>([])
const platformQuotas = ref<PlatformQuotaItem[] | null>(null)
const dailyCredit = ref<PromotionDailyCreditStatus | null>(null)
const claimingDailyCredit = ref(false)
const mediaPaidOnlyEnabled = computed(() => appStore.cachedPublicSettings?.media_paid_only_enabled ?? false)
const mediaPaidQuota = ref<MediaPaidQuotaStatus | null>(null)
// 仅本卡片使用美西时间（America/Los_Angeles）：后端 grant_date 是配置时区下的运营日
// （默认美西），"结束" 即美西当日 23:59。其它页面的时间展示保持用户本地时区不变。
const dailyCreditTimezone = computed(() => dailyCredit.value?.timezone || 'America/Los_Angeles')
const dailyCreditPacificNow = computed(() => formatUsPacificDateTime(new Date(), dailyCreditTimezone.value))
const dailyCreditExpiresText = computed(() => {
  const grantDate = dailyCredit.value?.grant_date
  if (!grantDate) return ''
  // 后端按配置时区（默认美西）以 "YYYY-MM-DD" 计算运营日，直接展示该日期的
  // "YYYY-MM-DD 23:59" 并标注美西时间；不做时区换算，避免本地时区把日期算错。
  const date = /^\d{4}-\d{2}-\d{2}$/.test(grantDate) ? grantDate : ''
  const datetime = date
    ? `${date} 23:59`
    : formatUsPacificDateTime(grantDate, dailyCreditTimezone.value)
  return t('dashboard.dailyCredit.expiresUs', { datetime })
})

const startDate = ref(formatDateLocalInput(new Date(Date.now() - 6 * 86400000)))
const endDate = ref(formatDateLocalInput(new Date()))
const granularity = ref('day')

const formatCredit = (amount: number) => formatMoney(amount, 2, dailyCredit.value?.currency || 'USD', 'en')

const loadStats = async () => { loading.value = true; try { await authStore.refreshUser(); stats.value = await usageAPI.getDashboardStats() } catch (error) { console.error('Failed to load dashboard stats:', error) } finally { loading.value = false } }
const loadCharts = async () => { loadingCharts.value = true; try { const res = await Promise.all([usageAPI.getDashboardTrend({ start_date: startDate.value, end_date: endDate.value, granularity: granularity.value as any }), usageAPI.getDashboardModels({ start_date: startDate.value, end_date: endDate.value })]); trendData.value = res[0].trend || []; modelStats.value = res[1].models || [] } catch (error) { console.error('Failed to load charts:', error) } finally { loadingCharts.value = false } }
const loadRecent = async () => { loadingUsage.value = true; try { const res = await usageAPI.getByDateRange(startDate.value, endDate.value); recentUsage.value = res.items.slice(0, 5) } catch (error) { console.error('Failed to load recent usage:', error) } finally { loadingUsage.value = false } }
const loadPlatformQuotas = async () => { try { const data = await getMyPlatformQuotas(); platformQuotas.value = data.platform_quotas ?? [] } catch (error) { console.warn('Failed to load platform quotas:', error); platformQuotas.value = [] } }
const loadDailyCredit = async () => { try { dailyCredit.value = await getPromotionDailyCredit() } catch (error) { console.warn('Failed to load promotion daily credit:', error); dailyCredit.value = null } }
const loadMediaPaidQuota = async () => { if (!mediaPaidOnlyEnabled.value) { mediaPaidQuota.value = null; return } try { mediaPaidQuota.value = await getMediaPaidQuota() } catch (error) { console.warn('Failed to load media paid quota:', error); mediaPaidQuota.value = null } }

const claimDailyCredit = async () => {
  if (claimingDailyCredit.value) return
  claimingDailyCredit.value = true
  try {
    dailyCredit.value = await claimPromotionDailyCredit()
    appStore.showSuccess(t('dashboard.dailyCredit.claimSuccess'))
  } catch (error) {
    appStore.showError(t('dashboard.dailyCredit.claimFailed'))
    console.warn('Failed to claim promotion daily credit:', error)
  } finally {
    claimingDailyCredit.value = false
  }
}

const refreshAll = () => { loadStats(); loadCharts(); loadRecent(); loadPlatformQuotas(); loadDailyCredit(); loadMediaPaidQuota() }

onMounted(() => { refreshAll() })
</script>
