<template>
  <BaseDialog :show="show" :title="t('admin.users.sendEmailTitle')" width="normal" @close="$emit('close')">
    <form v-if="user" id="send-email-form" @submit.prevent="handleSubmit" class="space-y-5">
      <div class="flex items-center gap-3 rounded-xl bg-gray-50 p-4 dark:bg-dark-700">
        <div class="flex h-10 w-10 items-center justify-center rounded-full bg-primary-100">
          <span class="text-lg font-medium text-primary-700">{{ user.email.charAt(0).toUpperCase() }}</span>
        </div>
        <div class="flex-1">
          <p class="font-medium text-gray-900 dark:text-gray-100">{{ user.email }}</p>
          <p class="text-sm text-gray-500 dark:text-gray-400">#{{ user.id }}<template v-if="user.username"> · {{ user.username }}</template></p>
        </div>
      </div>

      <div>
        <label class="input-label">{{ t('admin.users.sendEmailTo') }}</label>
        <input v-model="form.to" type="email" required class="input" :placeholder="t('admin.users.sendEmailToPlaceholder')" />
      </div>

      <div>
        <label class="input-label">{{ t('admin.users.sendEmailSubject') }}</label>
        <input v-model="form.subject" type="text" required maxlength="200" class="input" />
      </div>

      <div>
        <label class="input-label">{{ t('admin.users.sendEmailBody') }}</label>
        <textarea v-model="form.body" rows="10" required maxlength="10000" class="input resize-y" />
      </div>
    </form>
    <template #footer>
      <div class="flex justify-end gap-3">
        <button type="button" @click="$emit('close')" class="btn btn-secondary">{{ t('common.cancel') }}</button>
        <button
          type="submit"
          form="send-email-form"
          :disabled="submitting || !form.to || !form.subject || !form.body"
          class="btn btn-primary"
        >
          {{ submitting ? t('admin.users.sendEmailSending') : t('admin.users.sendEmailSend') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { sendEmail } from '@/api/admin/users'
import { extractApiErrorMessage } from '@/utils/apiError'
import BaseDialog from '@/components/common/BaseDialog.vue'

// 最小用户契约：用户管理页传完整 AdminUser，用量排行页只有 id/email 也能复用。
interface EmailRecipient {
  id: number
  email: string
  username?: string
}

const props = defineProps<{
  show: boolean
  user: EmailRecipient | null
  // 可选自定义默认主题/正文；不传则回退到 i18n 的默认文案（用户管理页行为不变）。
  defaultSubject?: string
  defaultBody?: string
}>()
const emit = defineEmits(['close', 'success'])
const { t } = useI18n()

const submitting = ref(false)
const form = reactive({ to: '', subject: '', body: '' })

watch(
  () => props.show,
  (v) => {
    if (!v) return
    // 每次打开都重置为默认内容，管理员可在此基础上修改
    form.to = props.user?.email ?? ''
    form.subject = props.defaultSubject ?? t('admin.users.sendEmailDefaultSubject')
    form.body = props.defaultBody ?? t('admin.users.sendEmailDefaultBody')
  }
)

const handleSubmit = async () => {
  if (!props.user) return
  // 延迟到提交时再取 store，避免组件仅挂载（如列表页初始渲染）时强依赖 Pinia。
  const appStore = useAppStore()
  if (!form.to || !form.subject || !form.body) {
    appStore.showError(t('admin.users.sendEmailFailed'))
    return
  }
  submitting.value = true
  try {
    await sendEmail(props.user.id, {
      to: form.to,
      subject: form.subject,
      body: form.body
    })
    appStore.showSuccess(t('admin.users.sendEmailSuccess'))
    emit('success')
    emit('close')
  } catch (e: any) {
    console.error('Failed to send email:', e)
    appStore.showError(extractApiErrorMessage(e, t('admin.users.sendEmailFailed')))
  } finally {
    submitting.value = false
  }
}
</script>
