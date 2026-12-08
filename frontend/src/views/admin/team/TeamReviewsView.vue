<template>
  <AppLayout>
    <div class="space-y-6">
      <div class="flex items-center justify-between gap-4">
        <div>
          <h1 class="text-2xl font-bold text-gray-900 dark:text-white">
            {{ t('admin.team.reviews.title') }}
          </h1>
          <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">
            {{ t('admin.team.reviews.subtitle') }}
          </p>
        </div>
        <button class="btn btn-secondary" :disabled="loading" @click="loadReviews">
          {{ t('admin.team.reviews.refresh') }}
        </button>
      </div>

      <div
        v-if="error"
        role="alert"
        class="rounded-xl border border-red-200 bg-red-50 p-3 text-sm text-red-700 dark:border-red-900/40 dark:bg-red-950/40 dark:text-red-200"
      >
        {{ error }}
      </div>

      <div class="overflow-hidden rounded-xl border border-gray-200 bg-white dark:border-dark-600 dark:bg-dark-800">
        <table class="w-full text-left text-sm">
          <thead class="border-b border-gray-200 text-xs uppercase text-gray-500 dark:border-dark-600 dark:text-dark-400">
            <tr>
              <th class="px-4 py-3">{{ t('admin.team.reviews.columns.name') }}</th>
              <th class="px-4 py-3">{{ t('admin.team.reviews.columns.team') }}</th>
              <th class="px-4 py-3">{{ t('admin.team.reviews.columns.status') }}</th>
              <th class="px-4 py-3">{{ t('admin.team.reviews.columns.notes') }}</th>
              <th class="px-4 py-3">{{ t('admin.team.reviews.columns.createdAt') }}</th>
              <th class="px-4 py-3">{{ t('admin.team.reviews.columns.expiresAt') }}</th>
              <th class="px-4 py-3">{{ t('admin.team.reviews.columns.actions') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
            <tr v-if="loading">
              <td colspan="7" class="px-4 py-8 text-center text-gray-500">{{ t('common.loading') }}</td>
            </tr>
            <tr v-else-if="reviews.length === 0">
              <td colspan="7" class="px-4 py-8 text-center text-gray-500">
                {{ t('admin.team.reviews.empty') }}
              </td>
            </tr>
            <tr v-for="review in reviews" :key="review.reviewId" class="hover:bg-gray-50 dark:hover:bg-dark-700/40">
              <td class="px-4 py-3">
                <p class="font-medium text-gray-900 dark:text-white">{{ review.projectName }}</p>
                <p class="text-xs text-gray-500 dark:text-dark-400">{{ review.timelineName }}</p>
              </td>
              <td class="px-4 py-3 text-gray-600 dark:text-dark-200">{{ review.teamName }}</td>
              <td class="px-4 py-3">
                <span
                  class="rounded-full px-2 py-0.5 text-xs"
                  :class="review.status === 'ready'
                    ? 'bg-green-100 text-green-700 dark:bg-green-900/30 dark:text-green-300'
                    : 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'"
                >
                  {{ review.status === 'ready'
                    ? t('admin.team.reviews.status.ready')
                    : t('admin.team.reviews.status.pending') }}
                </span>
              </td>
              <td class="px-4 py-3 tabular-nums text-gray-600 dark:text-dark-200">{{ review.noteCount }}</td>
              <td class="px-4 py-3 text-gray-600 dark:text-dark-200">{{ formatDateTime(review.createdAt) }}</td>
              <td class="px-4 py-3 text-gray-600 dark:text-dark-200">{{ formatDateTime(review.expiresAt) }}</td>
              <td class="px-4 py-3">
                <div class="flex flex-wrap gap-2">
                  <a :href="`/review/${review.reviewId}`" target="_blank" rel="noopener" class="text-primary-600 hover:underline dark:text-primary-400">
                    {{ t('admin.team.reviews.actions.open') }}
                  </a>
                  <button class="text-primary-600 hover:underline dark:text-primary-400" @click="copyLink(review.reviewUrl)">
                    {{ t('admin.team.reviews.actions.copy') }}
                  </button>
                  <button class="text-red-600 hover:underline dark:text-red-400" @click="removeReview(review)">
                    {{ t('admin.team.reviews.actions.delete') }}
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import { deleteTeamReview, listTeamReviews, reviewErrorMessage } from '@/api/review'
import type { TeamReviewItem } from '@/api/review'
import { formatDateTime } from '@/utils/format'

const { t } = useI18n()

const reviews = ref<TeamReviewItem[]>([])
const loading = ref(false)
const error = ref('')

async function loadReviews(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    reviews.value = await listTeamReviews()
  } catch (err) {
    error.value = reviewErrorMessage(err, t('admin.team.reviews.loadFailed'))
  } finally {
    loading.value = false
  }
}

async function copyLink(url: string): Promise<void> {
  error.value = ''
  try {
    await navigator.clipboard.writeText(url)
  } catch {
    error.value = t('admin.team.reviews.copyFailed')
  }
}

async function removeReview(review: TeamReviewItem): Promise<void> {
  if (!window.confirm(t('admin.team.reviews.confirmDelete', { name: review.projectName }))) return
  error.value = ''
  try {
    await deleteTeamReview(review.reviewId, review.teamId)
    reviews.value = reviews.value.filter((item) => item.reviewId !== review.reviewId)
  } catch (err) {
    error.value = reviewErrorMessage(err, t('admin.team.reviews.deleteFailed'))
  }
}

onMounted(() => {
  void loadReviews()
})
</script>
