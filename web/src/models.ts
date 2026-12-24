export type Model = {
  id: string
  type?: string
  route?: string
  plan?: string
  default?: boolean
  recent?: boolean
  public_id?: string
  preset?: boolean
}
export const imageLabel = (m: Model) =>
  m.id.replace(/^codex-/, '') + ' · ' + (m.route === 'codex' ? 'Codex' : '网页')
export function preferred(models: Model[], previous: string | null) {
  return (
    models.find((m) => m.recent)?.id ||
    models.find((m) => m.id === previous)?.id ||
    models.find((m) => m.default)?.id ||
    models[0]?.id ||
    ''
  )
}
export function studioAsset(url: string) {
  if (!url) return ''
  try {
    const path = new URL(url, 'http://localhost').pathname
    if (/^\/assets\/[\w-]+$/.test(path)) return path
  } catch {}
  return url
}
export const settingsKey = (subject: string, kind: string) => 'studio:' + subject + ':' + kind

// Never send private preview parameters to an external URL or data URI.
export function previewUrl(url: string, size: 'mini' | 'card' = 'card') {
  if (!/^\/(assets|images)\//.test(url) || url.includes('?')) return url
  return url + '?preview=' + size
}
