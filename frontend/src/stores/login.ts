import { computed, ref, watch } from 'vue'
import { api, type LoginProfile } from '../bridge'

// WebView 中只保存复选框偏好，登录凭据由系统凭据库管理。
const preference = 'archery-desktop.remember-login'
function rememberByDefault() {
  try {
    return window.localStorage.getItem(preference) !== 'false'
  } catch {
    return true
  }
}

export function useArcheryLogin(server: string, user: string) {
  const address = ref(server)
  const name = ref(user)
  const pass = ref('')
  const show = ref(false)
  const readOnly = ref(false)
  const remember = ref(rememberByDefault())
  const saved = ref<LoginProfile>()
  const matchesSaved = computed(
    () =>
      !!saved.value &&
      saved.value.server === address.value.trim().replace(/\/+$/, '') &&
      saved.value.user === name.value.trim(),
  )
  const usingSaved = computed(() => remember.value && matchesSaved.value && !pass.value)

  watch(
    remember,
    (enabled) => {
      try {
        window.localStorage.setItem(preference, String(enabled))
      } catch {
        // WebView 禁用本地偏好时仍可使用本次选择。
      }
    },
    { flush: 'sync' },
  )

  watch(
    [address, name],
    () => {
      pass.value = ''
      show.value = false
      readOnly.value = false
    },
    { flush: 'sync' },
  )

  async function restore() {
    const profile = await api().SavedLogin()
    saved.value = profile.server && profile.user ? profile : undefined
    if (!saved.value || !remember.value) return
    if (!address.value && !name.value && !pass.value) {
      address.value = profile.server
      name.value = profile.user
    }
  }

  async function forget() {
    await api().ForgetLogin()
    saved.value = undefined
    remember.value = false
  }

  function submit() {
    const site = address.value.trim()
    const user = name.value.trim()
    return remember.value
      ? api().LoginAndRemember(site, user, pass.value, readOnly.value)
      : api().Login(site, user, pass.value, readOnly.value)
  }

  return {
    address,
    name,
    pass,
    show,
    readOnly,
    remember,
    matchesSaved,
    usingSaved,
    restore,
    forget,
    submit,
  }
}
