<script setup lang="ts">
import { useCountdown } from '@vueuse/core'
import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  useId,
  watch,
} from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'

import { parseAuthBundle, parseTwoFactorChallenge } from '@/api/authSession'
import { completeOAuth, oauthProviders } from '@/api/oauth'
import { errorMessage } from '@/api/clientError'
import AffiliateAttributionField from '@/components/auth/AffiliateAttributionField.vue'
import LegalConsent from '@/components/auth/LegalConsent.vue'
import PasswordInput from '@/components/auth/PasswordInput.vue'
import PasswordStrengthMeter from '@/components/auth/PasswordStrengthMeter.vue'
import TurnstileWidget from '@/components/auth/TurnstileWidget.vue'
import ConsoleButton from '@/components/common/ConsoleButton.vue'
import FormField from '@/components/common/FormField.vue'
import TextInput from '@/components/common/TextInput.vue'
import AuthLayout from '@/components/layout/AuthLayout.vue'
import { authApi } from '@/api/auth'
import { ApiError } from '@/api/types'
import { sanitizeRedirect } from '@/router'
import { useLegalConsent } from '@/composables/useLegalConsent'
import { useToast } from '@/composables/useToast'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import { isAccountPasswordLengthValid } from '@/utils/password-policy'
import {
  clearAffiliateAttribution,
  storeAffiliateAttribution,
} from '@/utils/affiliate'

const pageAbort = new AbortController()
onBeforeUnmount(() => pageAbort.abort())
const { t } = useI18n()
const router = useRouter()
const route = useRoute()
const toast = useToast()
const app = useAppStore()
const auth = useAuthStore()
const {
  agreed: legalAgreed,
  blocked: legalBlocked,
  ensureAgreed: ensureLegalAgreed,
  consentId: legalConsentId,
  describedBy: legalDescribedBy,
} = useLegalConsent()

// Switching between sign-up and sign-in keeps the protected destination.
const redirectQuery = computed(() => {
  const redirect = sanitizeRedirect(route.query.redirect)
  return redirect ? { redirect } : {}
})
const username = ref('')
const email = ref('')
const password = ref('')
const confirm = ref('')
const affiliateCode = ref('')
const affiliateConfirmed = ref(false)
const verificationCode = ref('')
const verificationCodeId = useId()
const verificationSending = ref(false)
const { remaining: resendSeconds, start: startCountdown } = useCountdown(0)
const loading = ref(false)
const turnstileToken = ref('')
const turnstileUnavailable = ref(false)
const turnstileWidget = ref<InstanceType<typeof TurnstileWidget> | null>(null)
const affiliateError = ref('')
const submitted = ref(false)
const emailChecked = ref(false)
const usernameMax = 20
const busy = computed(() => loading.value || verificationSending.value)
const providers = computed(() => oauthProviders(app.status))
const canRegister = computed(
  () =>
    app.registerEnabled &&
    (app.passwordRegisterEnabled || providers.value.length > 0)
)
// Native Register reads email and code only when email verification is on.
const emailRequired = computed(() => app.status.email_verification === true)
watch(email, () => {
  verificationCode.value = ''
})

const errors = computed(() => {
  const messages = {
    username: '',
    password: '',
    confirm: '',
    email: '',
    code: '',
  }
  if (
    emailRequired.value &&
    (emailChecked.value || submitted.value) &&
    !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email.value.trim())
  ) {
    messages.email = t('auth.emailInvalid')
  }
  if (!submitted.value) return messages

  const name = username.value.trim()
  if (!name) messages.username = t('auth.usernameRequired')
  else if ([...name].length > usernameMax)
    messages.username = t('auth.usernameLimit', { max: usernameMax })
  if (!isAccountPasswordLengthValid(password.value))
    messages.password = t('passwordFeedback.passwordLength')
  if (password.value !== confirm.value) messages.confirm = t('auth.mismatch')
  if (emailRequired.value && !verificationCode.value.trim())
    messages.code = t('auth.verificationCodeRequired')
  return messages
})

const turnstileSatisfied = computed(
  () =>
    !app.turnstileEnabled ||
    (Boolean(turnstileToken.value) && !turnstileUnavailable.value)
)

function turnstileReady(): boolean {
  if (!app.turnstileEnabled) return true
  if (!app.turnstileSiteKey || turnstileUnavailable.value) {
    toast.error(t('common.turnstileUnavailable'))
    return false
  }
  if (!turnstileToken.value) {
    toast.error(t('common.turnstileRequired'))
    return false
  }
  return true
}

// A Turnstile token is single-use: each request takes the current one and the
// widget is reset when the request ends, whatever its outcome.
function takeTurnstileToken(): string | undefined {
  const token = turnstileToken.value
  turnstileToken.value = ''
  return token || undefined
}

function resetTurnstile() {
  if (app.turnstileEnabled) turnstileWidget.value?.reset()
}

async function sendVerification() {
  if (busy.value || resendSeconds.value || !emailRequired.value) return
  emailChecked.value = true
  if (errors.value.email || !turnstileReady()) return
  verificationSending.value = true
  try {
    await authApi.sendVerification(email.value.trim(), takeTurnstileToken())
    if (pageAbort.signal.aborted) return
    startCountdown(30)
    toast.success(t('auth.verificationRequested'))
    document.getElementById(verificationCodeId)?.focus()
  } catch (error) {
    if (!pageAbort.signal.aborted) toast.error(errorMessage(error, t))
  } finally {
    verificationSending.value = false
    resetTurnstile()
  }
}

function registrationError(error: unknown) {
  if (
    error instanceof ApiError &&
    ['AFFILIATE_DISABLED', 'AFFILIATE_CODE_INVALID'].includes(error.code ?? '')
  ) {
    affiliateError.value = error.message
    return
  }
  toast.error(errorMessage(error, t))
}

function saveInviteChoice() {
  const code = affiliateConfirmed.value ? affiliateCode.value.trim() : ''
  if (code) storeAffiliateAttribution(code)
  else clearAffiliateAttribution()
  return code || undefined
}

async function submit(event: SubmitEvent) {
  if (busy.value || !canRegister.value || !app.passwordRegisterEnabled) return
  submitted.value = true
  if (Object.values(errors.value).some(Boolean)) {
    const form = event.currentTarget as HTMLFormElement
    await nextTick()
    form.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
    return
  }
  if (!ensureLegalAgreed()) return
  loading.value = true
  try {
    await app.initialize()
    if (!turnstileReady()) return
    await authApi.register(
      {
        username: username.value.trim(),
        password: password.value,
        aff_code: saveInviteChoice(),
        ...(emailRequired.value
          ? {
              email: email.value.trim(),
              verification_code: verificationCode.value.trim(),
            }
          : {}),
      },
      takeTurnstileToken()
    )
    clearAffiliateAttribution()
    toast.success(t('auth.registerSuccess'))
    await router.replace({ name: 'sign-in', query: redirectQuery.value })
  } catch (error) {
    registrationError(error)
  } finally {
    loading.value = false
    resetTurnstile()
  }
}

async function signUpWithOAuth(provider: string) {
  if (busy.value || !ensureLegalAgreed()) return
  loading.value = true
  saveInviteChoice()
  try {
    await app.initialize()
    const value = await completeOAuth(
      app.status,
      provider,
      'login',
      undefined,
      undefined,
      pageAbort.signal
    )
    if (parseTwoFactorChallenge(value)) {
      toast.error(t('auth.oauthRequiresSignIn'))
      return
    }
    const bundle = parseAuthBundle(value)
    if (!bundle) throw new Error(t('security.invalidProof'))
    auth.acceptLogin(bundle)
    clearAffiliateAttribution()
    toast.success(t('auth.loginSuccess'))
    // Replace the guest-only entry so Back does not bounce into the console.
    await router.replace(
      sanitizeRedirect(route.query.redirect) || { name: 'dashboard' }
    )
  } catch (error) {
    registrationError(error)
  } finally {
    loading.value = false
  }
}
onMounted(() => app.initialize())
</script>

<template>
  <AuthLayout>
    <header class="text-center">
      <h1 class="display-title text-3xl font-bold text-[var(--text-primary)]">
        {{ t('auth.signUpTitle') }}
      </h1>
      <p class="mt-2 text-sm text-[var(--text-secondary)]">
        {{ t('auth.hasAccount') }}
        <RouterLink
          :to="{ name: 'sign-in', query: redirectQuery }"
          replace
          class="focus-ring -my-2 inline-flex min-h-11 items-center rounded-md px-1 font-semibold text-[var(--accent-text)] hover:underline"
          >{{ t('auth.signIn') }}</RouterLink
        >
      </p>
    </header>

    <p
      v-if="!canRegister"
      class="mt-6 text-center text-sm text-[var(--text-secondary)]"
    >
      {{ t('auth.noRegistrationMethods') }}
    </p>
    <component
      :is="app.passwordRegisterEnabled ? 'form' : 'div'"
      v-else
      class="mt-6 sibling-space-y-4"
      novalidate
      @submit.prevent="submit"
    >
      <template v-if="app.passwordRegisterEnabled">
        <FormField :label="t('auth.username')">
          <TextInput
            v-model="username"
            :placeholder="t('auth.usernameLimit', { max: usernameMax })"
            autocomplete="username"
            autocapitalize="none"
            :spellcheck="false"
            :aria-invalid="!!errors.username"
            :aria-describedby="
              errors.username ? 'signup-username-error' : undefined
            "
          />
          <span
            v-if="errors.username"
            id="signup-username-error"
            class="field-error"
            >{{ errors.username }}</span
          >
        </FormField>

        <div>
          <label for="signup-password" class="field-label">{{
            t('auth.password')
          }}</label>
          <PasswordInput
            id="signup-password"
            v-model="password"
            :placeholder="t('auth.signUpPasswordPlaceholder')"
            autocomplete="new-password"
            :aria-invalid="!!errors.password"
            aria-describedby="signup-password-feedback"
          />
          <div id="signup-password-feedback">
            <span v-if="errors.password" class="field-error">{{
              errors.password
            }}</span>
            <PasswordStrengthMeter
              v-else-if="password"
              class="mt-1.5"
              strength-only
              :password="password"
            />
          </div>
        </div>
        <div>
          <label for="signup-confirm" class="field-label">{{
            t('auth.confirmPassword')
          }}</label>
          <PasswordInput
            id="signup-confirm"
            v-model="confirm"
            :placeholder="t('auth.confirmPasswordPlaceholder')"
            autocomplete="new-password"
            :aria-invalid="!!errors.confirm"
            :aria-describedby="
              errors.confirm ? 'signup-confirm-error' : undefined
            "
          />
          <span
            v-if="errors.confirm"
            id="signup-confirm-error"
            class="field-error"
            >{{ errors.confirm }}</span
          >
        </div>

        <template v-if="emailRequired">
          <FormField :label="t('auth.email')">
            <TextInput
              v-model="email"
              type="email"
              :placeholder="t('auth.emailExample')"
              autocomplete="email"
              :readonly="verificationSending"
              :aria-invalid="!!errors.email"
              :aria-describedby="
                errors.email ? 'signup-email-error' : undefined
              "
            />
            <span
              v-if="errors.email"
              id="signup-email-error"
              class="field-error"
              >{{ errors.email }}</span
            >
          </FormField>
          <div>
            <label :for="verificationCodeId" class="field-label">{{
              t('auth.verificationCode')
            }}</label>
            <div class="flex items-center gap-2">
              <TextInput
                :id="verificationCodeId"
                v-model="verificationCode"
                class="min-w-0 flex-1"
                inputmode="numeric"
                autocomplete="one-time-code"
                :aria-invalid="!!errors.code"
                :aria-describedby="
                  errors.code ? 'signup-code-error' : undefined
                "
              />
              <ConsoleButton
                data-send-code
                type="button"
                variant="secondary"
                class="shrink-0"
                :disabled="
                  busy ||
                  !email.trim() ||
                  !!resendSeconds ||
                  !turnstileSatisfied
                "
                :loading="verificationSending"
                @click="sendVerification"
                >{{
                  resendSeconds
                    ? t('auth.resendCode', { seconds: resendSeconds })
                    : t('auth.sendCode')
                }}</ConsoleButton
              >
            </div>
            <span
              v-if="errors.code"
              id="signup-code-error"
              class="field-error"
              >{{ errors.code }}</span
            >
          </div>
        </template>
      </template>

      <AffiliateAttributionField
        v-model="affiliateCode"
        v-model:confirmed="affiliateConfirmed"
        optional
        :error="affiliateError"
        :disabled="busy"
        @changed="affiliateError = ''"
      />
      <TurnstileWidget
        v-if="app.passwordRegisterEnabled && app.turnstileEnabled"
        ref="turnstileWidget"
        :site-key="app.turnstileSiteKey"
        @verified="turnstileToken = $event"
        @unavailable="turnstileUnavailable = true"
      />
      <LegalConsent
        :id="legalConsentId"
        v-model="legalAgreed"
        :disabled="busy"
      />
      <ConsoleButton
        v-if="app.passwordRegisterEnabled"
        type="submit"
        size="lg"
        block
        :loading="loading"
        :disabled="verificationSending || !turnstileSatisfied || legalBlocked"
        :aria-describedby="legalDescribedBy"
      >
        {{ t('auth.signUp') }}
      </ConsoleButton>
      <div v-if="providers.length" class="sibling-space-y-2">
        <div
          v-if="app.passwordRegisterEnabled"
          class="flex items-center gap-3 pb-2 text-xs text-[var(--text-tertiary)]"
        >
          <span class="h-px flex-1 bg-[var(--border-subtle)]" />
          {{ t('auth.otherWaysToRegister') }}
          <span class="h-px flex-1 bg-[var(--border-subtle)]" />
        </div>
        <ConsoleButton
          v-for="provider in providers"
          :key="provider.slug"
          block
          variant="secondary"
          :disabled="busy || legalBlocked"
          :aria-describedby="legalDescribedBy"
          :loading="loading"
          @click="signUpWithOAuth(provider.slug)"
          >{{
            t('auth.continueWithProvider', { provider: provider.name })
          }}</ConsoleButton
        >
      </div>
    </component>
  </AuthLayout>
</template>

<style scoped>
.field-label {
  display: block;
  margin-bottom: 0.375rem;
  font-size: 0.875rem;
  font-weight: 500;
  color: var(--text-secondary);
}
.field-error {
  display: block;
  margin-top: 0.375rem;
  font-size: 0.75rem;
  color: var(--status-danger-text);
}
</style>
