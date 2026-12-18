import { EventSourceParserStream } from 'eventsource-parser/stream'
export interface Session {
  key: string
  subjectId: string
  role: 'admin' | 'user'
  name: string
}
const storageKey = 'chatgpt2api_session'
export function session(): Session | null {
  return JSON.parse(localStorage.getItem(storageKey) || 'null')
}
export const broadcastLogout = () => {
  localStorage.removeItem(storageKey)
  location.replace('/login')
}
export async function login(key: string) {
  const res = await fetch('/auth/login', { method: 'POST', headers: { Authorization: 'Bearer ' + key } })
  if (!res.ok) throw new Error(res.status === 401 ? '密钥无效或已停用' : '登录失败，请重试')
  const { role, name, subject_id } = await res.json()
  const user: Session = { key, role, name, subjectId: subject_id }
  localStorage.setItem(storageKey, JSON.stringify(user))
  return user
}
addEventListener('storage', (event) => {
  if (event.key === storageKey && event.oldValue !== event.newValue) location.reload()
})
let refreshing: Promise<Session> | undefined
export function renew(key: string) {
  return (refreshing ??= login(key).finally(() => (refreshing = undefined)))
}
export async function request(
  path: string,
  body?: unknown,
  method = body === undefined ? 'GET' : 'POST',
  retry = true,
): Promise<Response> {
  const key = session()?.key
  const form = body instanceof FormData
  const res = await fetch(path, {
    method,
    headers: {
      ...(key ? { Authorization: 'Bearer ' + key } : {}),
      ...(!form && body !== undefined ? { 'Content-Type': 'application/json' } : {}),
    },
    body: form ? body : JSON.stringify(body),
  })
  if (res.status === 401 && key && session()?.key === key) {
    if (retry && res.headers.get('X-Studio-Login') === 'required') {
      await renew(key)
      return request(path, body, method, false)
    }
    broadcastLogout()
  }
  if (!res.ok) {
    const p = await res.json().catch(() => null)
    throw new Error(p?.detail?.error || p?.error?.message || p?.message || '请求失败 · ' + res.status)
  }
  return res
}
export async function api<T = Record<string, any>>(
  path: string,
  body?: unknown,
  method?: string,
): Promise<T> {
  return (await request(path, body, method)).json()
}
export async function respond(body: unknown, delta: (v: string) => void, stage: (value: string) => void) {
  const res = await request('/api/studio/responses', body)
  if (!res.body) throw new Error('没有收到模型回复')
  const reader = res.body
    .pipeThrough(new TextDecoderStream())
    .pipeThrough(new EventSourceParserStream())
    .getReader()
  try {
    while (true) {
      const { done, value } = await reader.read()
      if (done || value.data === '[DONE]') throw new Error('回复中断，未收到完成信号。')
      const e = JSON.parse(value.data)
      if (e.error) throw new Error(e.error.message || '对话中断')
      if (e.type === 'response.created') stage('正在思考')
      if (e.type === 'response.web_search_call.in_progress') stage('正在联网搜索')
      if (e.type === 'response.output_text.delta') delta(e.delta)
      if (e.type === 'response.completed') return
    }
  } finally {
    await reader.cancel().catch(() => {})
  }
}
export const formatDate = (time: string) => (time ? new Date(time).toLocaleString('sv-SE') : '—')
export const size = (bytes: number) => {
  const i = Math.min(4, Math.max(0, Math.floor(Math.log(bytes || 1) / Math.log(1024))))
  return +((bytes || 0) / 1024 ** i).toFixed(1) + ' ' + ['B', 'KB', 'MB', 'GB', 'TB'][i]
}
export const duration = (ms: number) => (ms > 999 ? (ms / 1000).toFixed(1) + ' s' : Math.round(ms) + ' ms')
export const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))
export const asData = (blob: Blob) =>
  new Promise<string>((resolve, reject) => {
    const fr = new FileReader()
    fr.onload = () => resolve(String(fr.result))
    fr.onerror = () => reject(Error('无法读取文件'))
    fr.readAsDataURL(blob)
  })
export function download(blob: Blob, name: string) {
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob)
  a.download = name
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 10000)
}
export function notice(text: string) {
  window.dispatchEvent(new CustomEvent('notice', { detail: text }))
}
export const report = (e: unknown) => notice(e instanceof Error ? e.message : String(e))
export async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    notice('已复制')
  } catch {
    const area = document.createElement('textarea')
    area.value = text
    area.style.position = 'fixed'
    area.style.opacity = '0'
    ;(document.querySelector('dialog[open]') || document.body).append(area)
    area.select()
    const ok = document.execCommand('copy')
    area.remove()
    notice(ok ? '已复制' : '请手动复制')
  }
}
