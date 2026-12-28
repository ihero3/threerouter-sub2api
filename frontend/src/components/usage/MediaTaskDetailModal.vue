<script setup lang="ts">
/**
 * 用量记录「查看」弹窗（管理端 / 用户端共用）：展示某条图片 / 视频生成记录的三块内容
 *   1. 生成物：产物 URL 列表（点开新窗口 + 复制）
 *   2. 提示词：用户提交的提示词全文（原样换行展示 + 复制）
 *   3. 其它参数：请求里除提示词以外的生成参数（宽高比 / 时长 / 分辨率 / 种子…）
 *
 * 数据按 usage_logs.request_id 拉取（media-image:/video-task:/media-audio:<local_id>）：
 *   - 用户端走 GET /api/v1/usage/media-task-detail（只看自己）
 *   - 管理端走 GET /api/v1/admin/usage/media-task-detail（任意用户 + 排障字段）
 * 非媒体任务行（普通 token 计费）打开时直接提示「无媒体详情」，不发起请求。
 */
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { usageAPI } from '@/api/usage'
import { adminUsageAPI, type MediaTaskDetail } from '@/api/admin/usage'
import type { UserMediaTaskDetail } from '@/api/usage'

type DetailData = MediaTaskDetail | UserMediaTaskDetail

const props = withDefaults(defineProps<{
  show: boolean
  /** usage_logs.request_id 或直接传 media task local_id */
  requestId?: string
  /** 管理端额外显示 用户 / 渠道 / 上游模型等排障字段 */
  admin?: boolean
}>(), {
  requestId: '',
  admin: false,
})

const emit = defineEmits<{ (e: 'update:show', v: boolean): void }>()

const { t } = useI18n()
const appStore = useAppStore()

const loading = ref(false)
const loaded = ref(false)
const detail = ref<DetailData | null>(null)
const loadError = ref('')
const copiedKey = ref<string | null>(null)
let requestSeq = 0

/**
 * 从 request_id 反解媒体任务 local_id；非媒体任务行返回 null（不发起请求）。
 * 口径与后端 service.MediaTaskLocalIDFromRequestID 一致。
 */
const MEDIA_REQUEST_ID_PREFIX = /^(media-image:|video-task:|media-audio:)/

/**
 * 规范化 request_id：只接受带媒体任务前缀的幂等键（与后端
 * service.MediaTaskLocalIDFromRequestID 完全同口径）。普通 token 计费行
 * （req_xxx 等）直接返回 null，弹窗显示「不适用」且不发请求。
 */
const resolveMediaRequestId = (raw: string): string | null => {
  const trimmed = (raw || '').trim()
  if (!trimmed) return null
  if (!MEDIA_REQUEST_ID_PREFIX.test(trimmed)) return null
  return trimmed.endsWith(':') ? null : trimmed
}

const isMediaRequest = computed(() => resolveMediaRequestId(props.requestId) !== null)

const load = async () => {
  const seq = ++requestSeq
  loaded.value = false
  detail.value = null
  loadError.value = ''
  const resolved = resolveMediaRequestId(props.requestId)
  if (!resolved) {
    loaded.value = true
    return
  }
  loading.value = true
  try {
    const data = props.admin
      ? await adminUsageAPI.getMediaTaskDetail(resolved)
      : await usageAPI.getMyMediaTaskDetail(resolved)
    if (seq !== requestSeq) return
    detail.value = data
  } catch (err: any) {
    if (seq !== requestSeq) return
    // 404 = 该条记录没有对应的媒体任务（已被清理 / 整单失败未落任务表），按无详情展示
    if (err?.status === 404 || err?.response?.status === 404) {
      detail.value = null
    } else {
      loadError.value = t('usage.mediaTaskDetail.loadFailed')
    }
  } finally {
    if (seq === requestSeq) {
      loading.value = false
      loaded.value = true
    }
  }
}

watch(
  () => [props.show, props.requestId, props.admin] as const,
  ([show]) => {
    if (show) void load()
  },
  { immediate: true }
)

const close = () => emit('update:show', false)

const copy = async (key: string, value: string) => {
  try {
    await navigator.clipboard.writeText(value)
    copiedKey.value = key
    appStore.showSuccess(t('usage.mediaTaskDetail.copied'))
    window.setTimeout(() => {
      if (copiedKey.value === key) copiedKey.value = null
    }, 2000)
  } catch {
    appStore.showError(t('usage.mediaTaskDetail.copyFailed'))
  }
}

const urls = computed(() => detail.value?.urls ?? [])
const params = computed(() => detail.value?.params ?? [])
const prompt = computed(() => detail.value?.prompt ?? '')
const kindLabel = computed(() => {
  const kind = detail.value?.media_kind
  if (kind === 'video') return t('usage.mediaUrls.kindVideo')
  if (kind === 'image') return t('usage.mediaUrls.kindImage')
  return kind || ''
})

/** 任务状态：后端 media_tasks.status 取值（succeeded/failed/processing/cancelled） */
const statusKey = computed<'succeeded' | 'failed' | 'cancelled' | 'processing' | ''>(() => {
  switch (detail.value?.status) {
    case 'succeeded':
      return 'succeeded'
    case 'failed':
      return 'failed'
    case 'cancelled':
      return 'cancelled'
    case 'processing':
      return 'processing'
    default:
      return ''
  }
})
const statusLabel = computed(() => (statusKey.value ? t(`usage.mediaTaskDetail.status.${statusKey.value}`) : ''))
const statusBadgeClass = computed(() => {
  switch (statusKey.value) {
    case 'succeeded':
      return 'bg-emerald-50 text-emerald-700 ring-emerald-200 dark:bg-emerald-500/10 dark:text-emerald-300 dark:ring-emerald-500/30'
    case 'failed':
      return 'bg-rose-50 text-rose-700 ring-rose-200 dark:bg-rose-500/10 dark:text-rose-300 dark:ring-rose-500/30'
    case 'processing':
      return 'bg-sky-50 text-sky-700 ring-sky-200 dark:bg-sky-500/10 dark:text-sky-300 dark:ring-sky-500/30'
    case 'cancelled':
      return 'bg-gray-100 text-gray-600 ring-gray-200 dark:bg-dark-700 dark:text-gray-300 dark:ring-dark-600'
    default:
      return ''
  }
})

/** 失败原因：仅管理端展示（接口只对管理端返回脱敏后的 error_message） */
const errorMessage = computed(() => {
  if (!props.admin) return ''
  return (detail.value as MediaTaskDetail | null)?.error_message?.trim() ?? ''
})

const metaItems = computed<Array<{ label: string; value: string }>>(() => {
  const d = detail.value
  if (!d) return []
  const items: Array<{ label: string; value: string }> = []
  if (d.public_model) items.push({ label: t('usage.mediaUrls.model'), value: d.public_model })
  if (kindLabel.value) items.push({ label: t('usage.mediaUrls.kind'), value: kindLabel.value })
  if (d.resolution) items.push({ label: t('usage.mediaTaskDetail.resolution'), value: d.resolution })
  if (d.duration_sec > 0) items.push({ label: t('usage.mediaTaskDetail.duration'), value: `${d.duration_sec}s` })
  if (props.admin) {
    const admin = d as MediaTaskDetail
    if (admin.user_id) items.push({ label: t('usage.mediaTaskDetail.userId'), value: `#${admin.user_id}` })
    if (admin.account_id) items.push({ label: t('usage.mediaTaskDetail.channelId'), value: `#${admin.account_id}` })
    if (admin.upstream_model) items.push({ label: t('usage.mediaTaskDetail.upstreamModel'), value: admin.upstream_model })
  }
  return items
})
</script>

<template>
  <BaseDialog
    :show="show"
    :title="t('usage.mediaTaskDetail.title')"
    width="wide"
    @close="close"
  >
    <div data-testid="media-task-detail-modal" class="space-y-5 text-sm">
      <!-- Loading -->
      <div v-if="loading" class="flex justify-center py-10">
        <svg class="h-7 w-7 animate-spin text-primary-500" fill="none" viewBox="0 0 24 24">
          <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4" />
          <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z" />
        </svg>
      </div>

      <!-- Error -->
      <div v-else-if="loadError" class="py-8 text-center text-sm text-red-500" data-testid="media-task-detail-error">
        {{ loadError }}
      </div>

      <!-- 非媒体任务 / 未找到任务 -->
      <div
        v-else-if="loaded && !detail"
        class="py-8 text-center text-sm text-gray-500 dark:text-gray-400"
        data-testid="media-task-detail-empty"
      >
        {{ isMediaRequest ? t('usage.mediaTaskDetail.notFound') : t('usage.mediaTaskDetail.notApplicable') }}
      </div>

      <!-- Detail -->
      <template v-else-if="detail">
        <!-- 基础信息 -->
        <div class="flex flex-wrap gap-x-6 gap-y-1 text-xs text-gray-500 dark:text-gray-400">
          <span v-for="item in metaItems" :key="item.label">
            <span class="text-gray-400 dark:text-gray-500">{{ item.label }}:</span>
            <span class="ml-1 font-medium text-gray-700 dark:text-gray-200">{{ item.value }}</span>
          </span>
          <!-- 任务状态徽标（成功 / 失败 / 处理中 / 已取消） -->
          <span
            v-if="statusLabel"
            class="inline-flex items-center rounded px-1.5 py-px text-[11px] font-medium ring-1 ring-inset"
            :class="statusBadgeClass"
            data-testid="media-task-detail-status"
          >
            {{ statusLabel }}
          </span>
        </div>

        <!-- 管理员可见：失败原因（接口仅管理端返回，已脱敏） -->
        <div
          v-if="errorMessage"
          class="rounded-lg border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-700 dark:border-rose-500/30 dark:bg-rose-500/10 dark:text-rose-300"
          data-testid="media-task-detail-error-message"
        >
          <span class="font-medium">{{ t('usage.mediaTaskDetail.failureReason') }}:</span>
          <span class="ml-1 break-all">{{ errorMessage }}</span>
        </div>

        <!-- 1. 生成物 -->
        <section class="space-y-2" data-testid="media-task-detail-artifacts">
          <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
            {{ t('usage.mediaTaskDetail.artifacts') }}
          </h4>
          <p
            v-if="urls.length > 0"
            class="text-[11px] text-gray-400 dark:text-gray-500"
            data-testid="media-task-detail-url-hint"
          >
            {{ t('usage.mediaTaskDetail.urlExpiryHint') }}
          </p>
          <div v-if="urls.length === 0" class="text-xs text-gray-400 dark:text-gray-500">
            {{ t('usage.mediaTaskDetail.noArtifacts') }}
          </div>
          <div v-else class="space-y-2">
            <div
              v-for="(url, idx) in urls"
              :key="`${detail.local_id}-${idx}`"
              class="rounded-lg border border-gray-200 bg-gray-50 px-3 py-2 dark:border-dark-700 dark:bg-dark-800"
            >
              <div class="flex items-start justify-between gap-2">
                <a
                  :href="url"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="min-w-0 break-all font-mono text-xs text-primary-600 hover:text-primary-700 dark:text-primary-400"
                  data-testid="media-task-detail-url"
                >
                  {{ url }}
                </a>
                <button
                  type="button"
                  class="shrink-0 rounded p-1 text-gray-400 transition-colors hover:bg-gray-200 hover:text-gray-600 dark:hover:bg-dark-700 dark:hover:text-gray-200"
                  :title="t('usage.mediaUrls.copy')"
                  data-testid="media-task-detail-copy-url"
                  @click="copy(`url-${idx}`, url)"
                >
                  <Icon :name="copiedKey === `url-${idx}` ? 'check' : 'copy'" size="sm" />
                </button>
              </div>
              <p v-if="urls.length > 1" class="mt-1 text-[11px] text-gray-400 dark:text-gray-500">
                #{{ idx + 1 }}
              </p>
            </div>
          </div>
        </section>

        <!-- 2. 提示词 -->
        <section class="space-y-2" data-testid="media-task-detail-prompt">
          <div class="flex items-center justify-between">
            <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
              {{ t('usage.mediaTaskDetail.prompt') }}
            </h4>
            <button
              v-if="prompt"
              type="button"
              class="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-xs text-gray-500 transition-colors hover:bg-gray-100 hover:text-gray-700 dark:text-gray-400 dark:hover:bg-dark-700 dark:hover:text-gray-200"
              :title="t('usage.mediaUrls.copy')"
              data-testid="media-task-detail-copy-prompt"
              @click="copy('prompt', prompt)"
            >
              <Icon :name="copiedKey === 'prompt' ? 'check' : 'copy'" size="sm" />
              {{ copiedKey === 'prompt' ? t('usage.mediaTaskDetail.copied') : t('usage.mediaUrls.copy') }}
            </button>
          </div>
          <pre
            v-if="prompt"
            class="max-h-72 overflow-y-auto whitespace-pre-wrap break-words rounded-lg border border-gray-200 bg-gray-50 px-3 py-2 font-sans text-xs leading-relaxed text-gray-700 dark:border-dark-700 dark:bg-dark-800 dark:text-gray-300"
            data-testid="media-task-detail-prompt-text"
          >{{ prompt }}</pre>
          <div v-else class="text-xs text-gray-400 dark:text-gray-500">
            {{ t('usage.mediaTaskDetail.noPrompt') }}
          </div>
        </section>

        <!-- 3. 其它参数 -->
        <section class="space-y-2" data-testid="media-task-detail-params">
          <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
            {{ t('usage.mediaTaskDetail.params') }}
          </h4>
          <div v-if="params.length === 0" class="text-xs text-gray-400 dark:text-gray-500">
            {{ t('usage.mediaTaskDetail.noParams') }}
          </div>
          <div
            v-else
            class="grid grid-cols-[minmax(96px,max-content)_1fr] gap-x-4 gap-y-1.5 rounded-lg border border-gray-200 bg-gray-50 px-3 py-2 text-xs dark:border-dark-700 dark:bg-dark-800"
          >
            <template v-for="item in params" :key="item.key">
              <span class="font-medium text-gray-500 dark:text-gray-400">{{ item.key }}</span>
              <span class="min-w-0 break-all font-mono text-gray-700 dark:text-gray-300" data-testid="media-task-detail-param-value">{{ item.value || '-' }}</span>
            </template>
          </div>
        </section>
      </template>
    </div>

    <template #footer>
      <div class="flex justify-end">
        <button type="button" class="btn btn-secondary" data-testid="media-task-detail-close" @click="close">
          {{ t('usage.mediaTaskDetail.close') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>
