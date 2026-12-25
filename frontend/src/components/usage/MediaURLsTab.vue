<script setup lang="ts">
/**
 * 用量页「URL（12小时有效）」tab（管理端 / 用户端共用）。
 *
 * - 数据来源：media_tasks 里已落库的 media_url / media_urls（不重新签发，过期链接直接打不开）。
 * - 管理端走 GET /admin/media-tasks（可按用户过滤），用户端走 GET /api/v1/usage/media-urls（只看自己）。
 * - 只展示图片 / 视频产物（audio 不在此 tab 展示）。
 */
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Pagination from '@/components/common/Pagination.vue'
import Icon from '@/components/icons/Icon.vue'
import { adminAPI } from '@/api/admin'
import { usageAPI } from '@/api'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import { formatDateTime } from '@/utils/format'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { MediaTask } from '@/api/admin/mediaTasks'
import type { MyMediaURLItem } from '@/api/usage'

interface MediaURLRow {
  id: number
  local_id: string
  media_kind: string
  public_model: string
  user_id?: number
  created_at: string
  urls: string[]
}

const props = withDefaults(defineProps<{
  mode: 'admin' | 'user'
  startDate?: string
  endDate?: string
  /** 管理端按用户过滤（其它端忽略） */
  userId?: number
  /** 嵌入统一卡片内使用：去掉自身卡片外观 */
  flat?: boolean
}>(), {
  startDate: '',
  endDate: '',
  userId: undefined,
  flat: false,
})

const { t } = useI18n()
const appStore = useAppStore()

const rows = ref<MediaURLRow[]>([])
const loading = ref(false)
const page = ref(1)
const pageSize = ref(getPersistedPageSize())
const total = ref(0)
const kindFilter = ref<'' | 'image' | 'video'>('')
let requestSeq = 0

const kindOptions = computed(() => [
  { value: '', label: t('usage.mediaUrls.kindAll') },
  { value: 'image', label: t('usage.mediaUrls.kindImage') },
  { value: 'video', label: t('usage.mediaUrls.kindVideo') },
])

const kindParam = computed(() => kindFilter.value || 'image,video')

const kindLabel = (kind: string) => {
  if (kind === 'image') return t('usage.mediaUrls.kindImage')
  if (kind === 'video') return t('usage.mediaUrls.kindVideo')
  return kind
}

const resolveUrls = (item: { media_url?: string; media_urls?: string[] }): string[] => {
  const list = item.media_urls && item.media_urls.length ? item.media_urls : (item.media_url ? [item.media_url] : [])
  return list.filter((u) => typeof u === 'string' && u.length > 0)
}

const mapAdminTask = (task: MediaTask): MediaURLRow => ({
  id: task.id,
  local_id: task.local_id,
  media_kind: task.media_kind,
  public_model: task.public_model,
  user_id: task.user_id,
  created_at: task.created_at,
  urls: resolveUrls(task),
})

const mapUserItem = (item: MyMediaURLItem): MediaURLRow => ({
  id: item.id,
  local_id: item.local_id,
  media_kind: item.media_kind,
  public_model: item.public_model,
  created_at: item.created_at,
  urls: resolveUrls(item),
})

const load = async () => {
  const seq = ++requestSeq
  loading.value = true
  try {
    if (props.mode === 'admin') {
      const res = await adminAPI.mediaTasks.list({
        page: page.value,
        page_size: pageSize.value,
        media_kind: kindParam.value,
        only_with_url: true,
        start_date: props.startDate || undefined,
        end_date: props.endDate || undefined,
        user_id: props.userId || undefined,
      })
      if (seq !== requestSeq) return
      rows.value = (res.items || []).map(mapAdminTask).filter((r) => r.urls.length > 0)
      total.value = res.total || 0
    } else {
      const res = await usageAPI.listMyMediaURLs({
        page: page.value,
        page_size: pageSize.value,
        media_kind: kindParam.value,
        start_date: props.startDate || undefined,
        end_date: props.endDate || undefined,
      })
      if (seq !== requestSeq) return
      rows.value = (res.items || []).map(mapUserItem).filter((r) => r.urls.length > 0)
      total.value = res.total || 0
    }
  } catch (err: any) {
    if (seq !== requestSeq) return
    rows.value = []
    total.value = 0
    appStore.showError(extractApiErrorMessage(err, t('usage.mediaUrls.loadFailed')))
  } finally {
    if (seq === requestSeq) loading.value = false
  }
}

const reload = () => {
  page.value = 1
  void load()
}

const onKindChange = () => {
  page.value = 1
  void load()
}

const onPageChange = (p: number) => {
  page.value = p
  void load()
}

const onPageSizeChange = (s: number) => {
  pageSize.value = s
  page.value = 1
  void load()
}

const copyURL = async (url: string) => {
  try {
    await navigator.clipboard.writeText(url)
    appStore.showSuccess(t('usage.mediaUrls.copied'))
  } catch {
    appStore.showError(t('usage.mediaUrls.copyFailed'))
  }
}

watch(
  () => [props.startDate, props.endDate, props.userId],
  () => {
    page.value = 1
    void load()
  }
)

onMounted(() => {
  void load()
})

defineExpose({ reload, load })
</script>

<template>
  <div :class="flat ? 'p-4 sm:p-6' : 'card p-4 sm:p-6'" data-testid="media-urls-tab">
    <div class="mb-4 flex flex-wrap items-end justify-between gap-3">
      <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('usage.mediaUrls.hint') }}</p>
      <div class="flex items-center gap-2">
        <label class="text-sm text-gray-600 dark:text-gray-300">{{ t('usage.mediaUrls.kindFilter') }}</label>
        <select
          v-model="kindFilter"
          class="input w-40"
          data-testid="media-urls-kind-filter"
          @change="onKindChange"
        >
          <option v-for="opt in kindOptions" :key="opt.value" :value="opt.value">{{ opt.label }}</option>
        </select>
        <button
          type="button"
          class="btn btn-secondary"
          :disabled="loading"
          :title="t('common.refresh')"
          data-testid="media-urls-refresh"
          @click="reload"
        >
          <Icon name="refresh" size="sm" :class="loading ? 'animate-spin' : ''" />
        </button>
      </div>
    </div>

    <div class="overflow-x-auto rounded-lg border border-gray-200 dark:border-dark-700">
      <table class="min-w-full divide-y divide-gray-200 dark:divide-dark-700">
        <thead class="bg-gray-50 dark:bg-dark-800">
          <tr>
            <th class="px-3 py-2 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">{{ t('usage.mediaUrls.time') }}</th>
            <th v-if="mode === 'admin'" class="px-3 py-2 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">{{ t('usage.mediaUrls.user') }}</th>
            <th class="px-3 py-2 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">{{ t('usage.mediaUrls.kind') }}</th>
            <th class="px-3 py-2 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">{{ t('usage.mediaUrls.model') }}</th>
            <th class="px-3 py-2 text-left text-xs font-medium uppercase tracking-wider text-gray-500 dark:text-gray-400">{{ t('usage.mediaUrls.url') }}</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-gray-100 bg-white dark:divide-dark-700 dark:bg-dark-900">
          <tr v-if="loading && rows.length === 0">
            <td :colspan="mode === 'admin' ? 5 : 4" class="px-3 py-8 text-center text-sm text-gray-500 dark:text-gray-400">
              {{ t('common.loading') }}
            </td>
          </tr>
          <tr v-else-if="rows.length === 0">
            <td :colspan="mode === 'admin' ? 5 : 4" class="px-3 py-8 text-center text-sm text-gray-500 dark:text-gray-400" data-testid="media-urls-empty">
              {{ t('usage.mediaUrls.empty') }}
            </td>
          </tr>
          <template v-else>
          <tr v-for="row in rows" :key="row.id" data-testid="media-url-row">
            <td class="whitespace-nowrap px-3 py-2 text-sm text-gray-700 dark:text-gray-300">{{ formatDateTime(row.created_at) }}</td>
            <td v-if="mode === 'admin'" class="whitespace-nowrap px-3 py-2 text-sm text-gray-700 dark:text-gray-300">
              <span :title="row.local_id">#{{ row.user_id }}</span>
            </td>
            <td class="whitespace-nowrap px-3 py-2 text-sm">
              <span class="badge badge-gray">{{ kindLabel(row.media_kind) }}</span>
            </td>
            <td class="whitespace-nowrap px-3 py-2 text-sm text-gray-700 dark:text-gray-300">{{ row.public_model }}</td>
            <td class="px-3 py-2">
              <div class="space-y-1">
                <div
                  v-for="(url, idx) in row.urls"
                  :key="`${row.id}-${idx}`"
                  class="flex items-center gap-1.5 text-xs"
                >
                  <a
                    :href="url"
                    target="_blank"
                    rel="noopener noreferrer"
                    class="max-w-[360px] truncate text-primary-600 hover:text-primary-700 dark:text-primary-400"
                    :title="url"
                    data-testid="media-url-link"
                  >
                    {{ url }}
                  </a>
                  <button
                    type="button"
                    class="inline-flex items-center rounded p-1 text-gray-400 transition-colors hover:bg-gray-100 hover:text-gray-600 dark:hover:bg-dark-700 dark:hover:text-gray-200"
                    :title="t('usage.mediaUrls.copy')"
                    data-testid="media-url-copy"
                    @click="copyURL(url)"
                  >
                    <Icon name="copy" size="sm" />
                  </button>
                </div>
              </div>
            </td>
          </tr>
          </template>
        </tbody>
      </table>
    </div>

    <Pagination
      v-if="total > 0"
      class="mt-4"
      :page="page"
      :total="total"
      :page-size="pageSize"
      @update:page="onPageChange"
      @update:pageSize="onPageSizeChange"
    />
  </div>
</template>
