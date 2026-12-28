<script setup lang="ts">
import { version } from '../../package.json'
import UpdateButton from './UpdateButton.vue'
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useArcheryLogin } from '../stores/login'
import {
  ArrowRight,
  Eye,
  EyeOff,
  Server,
  UserRound,
  LockKeyhole,
  ShieldCheck,
  LoaderCircle,
  MonitorPlay,
} from '@lucide/vue'
import { api, message, type Connection, type Session } from '../bridge'
const props = defineProps<{ address: string; username: string; notice: string }>()
const emit = defineEmits<{ connected: [c: Connection] }>()
const form = useArcheryLogin(props.address, props.username)
const { address, name, pass, show, readOnly, remember, matchesSaved, usingSaved } = form
const code = ref('')
const busy = ref(false),
  error = ref(props.notice),
  otp = ref<Session>()
const storageError = ref('')
const clearing = ref(false)
async function restoreLogin() {
  try {
    await form.restore()
    storageError.value = ''
  } catch (e) {
    storageError.value = message(e)
  }
}
onMounted(restoreLogin)
async function forgetLogin() {
  if (busy.value || clearing.value) return
  clearing.value = true
  try {
    await form.forget()
    error.value = ''
    storageError.value = ''
  } catch (e) {
    storageError.value = message(e)
  } finally {
    clearing.value = false
  }
}
const method = ref<'totp' | 'sms'>('totp')
const qr = ref('')
const confirmBinding = ref(false)
const resendSeconds = ref(0)
let countdown: number | undefined
function resetOTP() {
  window.clearInterval(countdown)
  otp.value = undefined
  qr.value = ''
  confirmBinding.value = false
  code.value = ''
  resendSeconds.value = 0
}
onBeforeUnmount(resetOTP)
function loginError(e: unknown) {
  error.value = message(e)
  if (error.value.includes('过期，请重新登录')) resetOTP()
}
async function requestCode() {
  if (busy.value || !otp.value) return
  busy.value = true
  error.value = ''
  try {
    if (otp.value.setupTOTP) {
      qr.value = await api().PrepareTOTP()
    } else if (method.value === 'sms' && !resendSeconds.value) {
      await api().SendLoginSMS()
      code.value = ''
      resendSeconds.value = 60
      countdown = window.setInterval(() => {
        if (--resendSeconds.value <= 0) window.clearInterval(countdown)
      }, 1000)
    }
  } catch (e) {
    loginError(e)
  } finally {
    busy.value = false
  }
}
async function login(demo = false) {
  if (busy.value || clearing.value || (otp.value?.setupTOTP && !qr.value)) return
  busy.value = true
  error.value = ''
  try {
    const server = address.value.trim()
    const info = demo
      ? await api().Demo()
      : otp.value
        ? await api().VerifyOTP(method.value, code.value, confirmBinding.value)
        : await form.submit()
    if (info.needOTP) {
      otp.value = info
      method.value = info.canSMS && !info.canTOTP ? 'sms' : 'totp'
      return
    }
    emit('connected', { ...info, server: demo ? '离线演示' : server, demo })
  } catch (e) {
    loginError(e)
  } finally {
    busy.value = false
    pass.value = ''
    code.value = ''
    show.value = false
  }
}
async function back() {
  busy.value = true
  try {
    await api().Logout()
  } finally {
    resetOTP()
    busy.value = false
    error.value = ''
  }
}
</script>
<template>
  <main class="login">
    <section class="hero">
      <div class="wordmark"><img src="/mark.svg" alt="" />Archery <span>Desktop</span></div>
      <div class="painting">
        <svg viewBox="0 0 560 420" role="img" aria-label="由数据表、代码窗口和数据库组成的示意图">
          <defs>
            <linearGradient id="glass" x1="0" y1="0" x2="1" y2="1">
              <stop stop-color="#274f9e" />
              <stop offset="1" stop-color="#102752" />
            </linearGradient>
            <linearGradient id="cylinder">
              <stop stop-color="#3671e2" />
              <stop offset=".48" stop-color="#2862d0" />
              <stop offset="1" stop-color="#173f97" />
            </linearGradient>
            <linearGradient id="plate">
              <stop stop-color="#7ebaff" />
              <stop offset="1" stop-color="#3974de" />
            </linearGradient>
            <g id="disk">
              <path
                d="M-79 0v37a79 30 0 0 0 158 0V0"
                fill="url(#cylinder)"
                stroke="#528dfa"
                stroke-width="1.4"
              />
              <ellipse rx="79" ry="30" fill="url(#plate)" stroke="#9ec7ff" stroke-width="1.4" />
              <path d="M-56 30l18 6" stroke="#9fcaff" stroke-width="3.5" stroke-linecap="round" />
              <circle cx="54" cy="30" r="3.8" fill="#72fadd" />
            </g>
          </defs>
          <g fill="none" stroke="#639aff" opacity=".48" stroke-width="1.2">
            <path
              d="M45 282L225 382Q235 388 246 382L515 235M52 255L228 351Q238 356 250 350L504 212M404 365l117-65-88-49M149 94l140-73 181 97M104 160L25 202l121 69"
            />
            <path d="M150 349 468 180M94 188l286 159" stroke-dasharray="4 6" />
          </g>
          <g fill="#78e3da">
            <circle cx="45" cy="282" r="4" />
            <circle cx="404" cy="365" r="4" />
            <circle cx="515" cy="235" r="4" />
            <circle cx="289" cy="21" r="4" />
          </g>
          <g transform="translate(96 94) skewY(-12)">
            <rect
              width="296"
              height="197"
              rx="13"
              fill="#12295b"
              stroke="#396ac4"
              transform="translate(-7 7)"
            />
            <rect
              width="296"
              height="197"
              rx="13"
              fill="url(#glass)"
              stroke="#6599fa"
              stroke-width="1.6"
            />
            <path d="M0 33H296M35 33V197" stroke="#4d79c9" opacity=".7" />
            <g fill="#74a4ed">
              <circle cx="17" cy="17" r="3.6" />
              <circle cx="30" cy="17" r="3.6" />
              <circle cx="43" cy="17" r="3.6" />
            </g>
            <g font-family="Consolas,monospace" font-size="14">
              <text x="15" y="62" fill="#749bdd">1</text>
              <text x="15" y="88" fill="#749bdd">2</text>
              <text x="15" y="114" fill="#749bdd">3</text>
              <text x="15" y="140" fill="#749bdd">4</text>
              <text x="54" y="62" fill="#74efd8">
                SELECT
                <tspan fill="#e2efff">id, amount</tspan>
              </text>
              <text x="54" y="88" fill="#74efd8">
                FROM
                <tspan fill="#e2efff">orders</tspan>
              </text>
              <text x="54" y="114" fill="#74efd8">
                WHERE
                <tspan fill="#e2efff">status =</tspan>
                <tspan fill="#ffd296">'paid'</tspan>
              </text>
              <text x="54" y="140" fill="#74efd8">
                LIMIT
                <tspan fill="#ffd296">100;</tspan>
              </text>
            </g>
          </g>
          <g transform="translate(393 183)">
            <use href="#disk" y="86" />
            <use href="#disk" y="43" />
            <use href="#disk" />
            <ellipse rx="53" ry="18" fill="none" stroke="#b7d7ff" opacity=".6" />
          </g>
          <g transform="translate(123 237) skewY(12)">
            <rect width="148" height="89" rx="8" fill="url(#glass)" stroke="#6da7ff" />
            <path d="M0 26H148M0 47H148M0 68H148M42 0V89M100 0V89" stroke="#78a5e9" opacity=".45" />
            <path
              d="M12 13h18m26 0h33m23 0h21"
              stroke="#84eedf"
              stroke-linecap="round"
              stroke-width="4"
            />
            <path
              d="M12 37h12m32 0h22m34 0h17M12 58h12m32 0h29m27 0h12M12 79h12m32 0h16m40 0h19"
              stroke="#86aeef"
              stroke-width="3"
              stroke-linecap="round"
            />
          </g>
        </svg>
        <h1>SQL 工作台</h1>
        <p>查询数据，提交 SQL 变更，处理审批。</p>
      </div>
      <div class="login-version">
        <small>ARCHERY DESKTOP　/　v{{ version }}</small>
        <UpdateButton :disabled="busy" light />
      </div>
    </section>
    <section class="entry">
      <form @submit.prevent="login()">
        <h2>{{ otp?.setupTOTP ? '绑定身份验证器' : otp ? '两步验证' : '登录 Archery' }}</h2>
        <p v-if="!otp">使用 Archery 本地账号登录。</p>
        <p v-else-if="otp.setupTOTP">用身份验证器扫描二维码，输入为 {{ otp.user }} 生成的 6 位验证码。</p>
        <p v-else-if="method === 'sms'" role="status">
          {{ resendSeconds ? '验证码已发送，请在 5 分钟内输入。' : '点击发送验证码，短信将发送到已绑定的手机。' }}
        </p>
        <p v-else>请输入身份验证器中的 6 位动态验证码。</p>
        <fieldset :disabled="busy || clearing">
          <template v-if="!otp">
            <label
              >服务地址
              <div class="control">
                <Server /><input
                  v-model="address"
                  type="url"
                  placeholder="https://archery.example.com"
                  autocomplete="off"
                  required
                /></div
            ></label>
            <label
              >用户名
              <div class="control">
                <UserRound /><input
                  v-model="name"
                  placeholder="请输入用户名"
                  autocomplete="off"
                  required
                /></div
            ></label>
            <label
              >密码
              <div class="control">
                <LockKeyhole /><input
                  v-model="pass"
                  :type="show ? 'text' : 'password'"
                  :placeholder="usingSaved ? '留空使用已保存的密码' : '请输入密码'"
                  autocomplete="off"
                  :required="!usingSaved"
                /><button
                  v-if="!usingSaved"
                  type="button"
                  class="icon"
                  :aria-label="show ? '隐藏密码' : '显示密码'"
                  @click="show = !show"
                >
                  <EyeOff v-if="show" /><Eye v-else />
                </button></div
            ></label>
            <div class="remember">
              <span v-if="matchesSaved && remember">
                <ShieldCheck />{{ pass ? '登录成功后更新本机密码' : '已在本机记住密码' }}
              </span>
              <label v-else class="check">
                <input v-model="remember" type="checkbox" />在本机记住密码
              </label>
              <button v-if="matchesSaved" type="button" class="textbtn" @click="forgetLogin">
                {{ clearing ? '清除中…' : '清除密码' }}
              </button>
            </div>
            <label class="check"
              ><input v-model="readOnly" type="checkbox" required />已确认查询实例使用只读账号，写入走变更工单</label
            >
          </template>
          <template v-else>
            <label v-if="otp.canTOTP && otp.canSMS">
              验证方式
              <select v-model="method" class="field" @change="code = ''; error = ''">
                <option value="totp">身份验证器</option>
                <option value="sms">短信验证码</option>
              </select>
            </label>
            <img v-if="qr" class="otp-qr" :src="qr" alt="身份验证器绑定二维码" draggable="false" />
            <template v-if="!otp.setupTOTP || qr">
              <label>
                {{ method === 'sms' ? '短信验证码' : '动态验证码' }}
                <div class="control">
                  <ShieldCheck /><input
                    v-model="code"
                    autofocus
                    inputmode="numeric"
                    pattern="[0-9]{6}"
                    maxlength="6"
                    autocomplete="one-time-code"
                    required
                  />
                  <button
                    v-if="method === 'sms'"
                    type="button"
                    class="textbtn"
                    :disabled="resendSeconds > 0"
                    @click.prevent="requestCode"
                  >
                    {{ resendSeconds ? resendSeconds + ' 秒后重发' : '发送验证码' }}
                  </button>
                </div>
              </label>
              <label v-if="otp.setupTOTP" class="check">
                <input v-model="confirmBinding" type="checkbox" required />
                确认将此身份验证器绑定到 {{ otp.user }}
              </label>
            </template>
          </template>
          <div v-if="!otp && storageError" class="error" role="alert">{{ storageError }}</div>
          <div v-if="error" class="error" role="alert">{{ error }}</div>
          <button v-if="otp?.setupTOTP && !qr" type="button" class="primary loginbtn" @click="requestCode">
            {{ busy ? '获取中…' : '获取绑定二维码' }}
          </button>
          <button v-else type="submit" class="primary loginbtn">
            <LoaderCircle class="spin" v-if="busy" />{{ busy ? '连接中…' : otp?.setupTOTP ? '绑定并登录' : otp ? '验证并登录' : '登录' }}
            <ArrowRight v-if="!busy" />
          </button>
          <button type="button" class="ghost loginbtn" @click="otp ? back() : login(true)">
            <MonitorPlay v-if="!otp" />{{ otp ? '返回登录' : '进入离线演示' }}
          </button>
        </fieldset>
        <div class="hint">
          <ShieldCheck />
          <template v-if="qr">二维码仅供本人扫码，请勿转发</template>
          <template v-else-if="otp">验证码仅用于本次登录</template>
          <template v-else-if="remember">本机系统凭据库只保留最近一个账号的密码</template>
          <template v-else>本次登录不保存密码</template>
        </div>
      </form>
    </section>
  </main>
</template>
<style scoped>
.login {
  height: 100%;
  display: grid;
  grid-template-columns: 46% 1fr;
  background: white;
}
.hero {
  position: relative;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  align-items: flex-start;
  padding: clamp(32px, 4vw, 74px);
  background:
    radial-gradient(circle at 46% 42%, #1b4797 0, transparent 59%),
    linear-gradient(150deg, #0c1f47, #112d63 57%, #0b2047);
  color: white;
  overflow: hidden;
}
.hero:before {
  content: '';
  inset: 0;
  position: absolute;
  background-image: radial-gradient(#7dadff 0.8px, transparent 1px);
  background-size: 23px 23px;
  opacity: 0.17;
  mask-image: linear-gradient(transparent, black 40%, transparent 93%);
}
.hero > * {
  position: relative;
}
.wordmark {
  display: flex;
  align-items: center;
  font-size: 23px;
  font-weight: 670;
  letter-spacing: -0.6px;
  gap: 6px;
}
.wordmark img {
  width: 38px;
  margin-right: 6px;
}
.wordmark span {
  font-weight: 400;
  color: #ccddff;
}
.painting {
  width: 100%;
  margin: auto;
  text-align: center;
  transform: translateY(-12px);
}
.painting svg {
  width: 100%;
  max-height: 46vh;
  max-width: 590px;
}
h1 {
  font-size: clamp(24px, 2.1vw, 34px);
  font-weight: 600;
  margin: 2px 0 13px;
}
.painting p {
  font-size: 15px;
  color: #b6cdef;
  margin: 0;
  letter-spacing: 0.6px;
}
.login-version {
  display: flex;
  align-items: center;
  gap: 18px;
}
.hero small {
  letter-spacing: 1.6px;
  color: #96b1df;
  font:
    11px Consolas,
    monospace;
}
.entry {
  display: grid;
  place-items: center;
  padding: 24px;
  overflow: auto;
}
form {
  width: min(385px, 95%);
}
h2 {
  font-weight: 680;
  font-size: 27px;
  letter-spacing: -0.7px;
  margin: 0;
}
form p {
  font-size: 14px;
  color: #69788e;
  margin: 10px 0 30px;
}
label {
  display: block;
  font-weight: 540;
  margin-bottom: 19px;
}
.control {
  margin-top: 8px;
  height: 43px;
  display: flex;
  align-items: center;
  gap: 11px;
  border: 1px solid #d6deea;
  border-radius: 8px;
  padding: 0 11px;
  color: #7c8da8;
}
.control:focus-within {
  border-color: #5281d9;
  box-shadow: 0 0 0 3px #eef4ff;
}
.control input {
  flex: 1;
  border: 0;
  outline: 0;
  font-size: 14px;
  font-weight: 400;
  min-width: 0;
}
.control svg {
  width: 17px;
}
.otp-qr {
  display: block;
  width: min(200px, 30vh);
  margin: -12px auto 12px;
  image-rendering: pixelated;
}
.field {
  margin-top: 8px;
}
.check {
  display: flex;
  align-items: center;
  gap: 8px;
  color: #53627b;
  font-weight: 400;
}
.remember,
.remember span {
  display: flex;
  align-items: center;
  gap: 8px;
  color: #53627b;
}
.remember {
  justify-content: space-between;
  min-height: 26px;
  margin: -7px 0 10px;
}
.remember .check {
  margin: 0;
  cursor: pointer;
}
.remember span svg {
  color: var(--blue);
}
.remember .textbtn {
  min-height: 26px;
}
input[type='checkbox'] {
  accent-color: #235cce;
  width: 15px;
  height: 15px;
  margin: 0;
}
.loginbtn {
  width: 100%;
  height: 43px;
  font-size: 14px;
  border-radius: 8px;
}
.loginbtn + .loginbtn {
  margin-top: 13px;
}
.hint {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  font-size: 12px;
  color: #8290a7;
  margin-top: 26px;
}
.error {
  margin-bottom: 14px;
}
@media (max-height: 745px) {
  .entry { padding: 14px 24px; }
  form p { margin: 5px 0 16px; }
  label { margin-bottom: 13px; }
  .hint { margin-top: 14px; }
}
</style>
