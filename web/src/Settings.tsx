import { useEffect, useState } from 'react'
import { ChevronDown, Undo2 } from 'lucide-react'
import { api, report, notice } from './api'
import { Page, Select, Tabs, Icon, Refresh } from './ui'
import { imageLabel, type Model } from './models'
const groups: Record<string, Record<string, string>> = {
  全局设置: {
    image_model_name: '全站默认生图模型',
    default_upstream_model_name: '网页默认聊天模型',
    default_thinking_effort: '默认思考强度',
    image_codex_model: 'Codex 主模型',
    image_codex_image_model: 'Codex 线路默认画图模型',
    global_system_prompt: '全局附加指令',
    landing_page: '公开首页',
  },
  账号维护: {
    refresh_account_interval_minute: '账号刷新间隔（分钟）',
    auto_remove_invalid_accounts: '自动移除失效账号',
  },
  图片生成: {
    base_url: '图片访问地址',
    image_retention_days: '图片保留时间（天）',
    image_poll_timeout_secs: '图片轮询超时（秒）',
    image_poll_initial_wait_secs: '首次轮询等待（秒）',
    image_poll_interval_secs: '轮询间隔（秒）',
    image_account_concurrency: '单账号图片并发',
    image_account_retries: '失败换号重试（次）',
    remove_conversation_after_result: '任务结束后移除上游对话',
  },
  图片存储: {
    image_min_free_mb: '最小剩余空间（MB）',
    'image_storage.mode': '存储方式',
    'image_storage.s3_endpoint': '服务地址（Endpoint）',
    'image_storage.s3_bucket': '存储桶（Bucket）',
    'image_storage.s3_region': '区域（Region）',
    'image_storage.s3_prefix': '路径前缀',
    'image_storage.s3_access_key': 'Access Key',
    'image_storage.s3_secret_key': 'Secret Key',
    'image_storage.s3_path_style': '强制路径式访问',
    'image_storage.webdav_url': 'WebDAV 地址',
    'image_storage.webdav_username': '用户名',
    'image_storage.webdav_password': 'WebDAV 密码',
    'image_storage.webdav_root_path': '根目录',
  },
  网络代理: {
    proxy: '全局代理地址',
    'proxy_runtime.enabled': '启用高级代理',
    'proxy_runtime.egress_mode': '出口模式',
    'proxy_runtime.proxy_url': '模型代理地址',
    'proxy_runtime.resource_proxy_url': '资源代理地址',
    'proxy_runtime.clearance.mode': '验证方式',
    'proxy_runtime.clearance.flaresolverr_url': 'FlareSolverr 地址',
    'proxy_runtime.clearance.user_agent': 'User Agent',
    'proxy_runtime.clearance.cf_cookies': 'Cookie',
    'proxy_runtime.clearance.cf_clearance': 'Clearance',
    'proxy_runtime.clearance.timeout_sec': '超时（秒）',
    'proxy_runtime.clearance.refresh_interval': '刷新间隔（秒）',
  },
}
const hint: Record<string, string> = {
  image_min_free_mb: '本地磁盘剩余空间低于此值时清理较早的本地图片。',
  'image_storage.mode': '默认存到本机。切换方式只影响新图片，历史图片仍从原位置读取。',
  'image_storage.s3_endpoint': '填写 S3 API 地址，如 https://s3.example.com，不带桶名或控制台路径。',
  'image_storage.s3_bucket': '使用已有的私有桶。用户通过本站查看图片，无需公开存储桶。',
  'image_storage.s3_region': '填写存储服务指定的区域，留空使用 us-east-1。',
  'image_storage.s3_prefix': '图片按日期分目录保存。留空时从桶的根目录开始。',
  'image_storage.s3_access_key': '仅需指定前缀内对象的读写和删除权限。',
  'image_storage.s3_secret_key': '保存后不显示。更换服务地址时需要重新填写。',
  'image_storage.s3_path_style': '默认自动选择。服务不支持以桶名作为子域名时可开启。',
  'image_storage.webdav_url': '填写 WebDAV 服务地址，包含 http:// 或 https://。',
  'image_storage.webdav_root_path': '新图片会保存在此目录下。',
  proxy: '未单独设置出口的请求使用此地址。支持 HTTP、HTTPS 和 SOCKS5，留空则直连。',
  'proxy_runtime.enabled': '为模型和图片资源单独设置出口。号池中为账号指定的代理始终优先。',
  'proxy_runtime.egress_mode': '跟随全局时使用上方的基础代理，未填写则直连。',
  'proxy_runtime.proxy_url': '模型请求优先使用此地址，留空则跟随全局。',
  'proxy_runtime.resource_proxy_url': '仅用于图片等资源，留空则使用模型请求的出口。',
  'proxy_runtime.clearance.mode': '仅在需要额外网页验证时使用。关闭后仍可使用代理。',
  'proxy_runtime.clearance.flaresolverr_url': '独立验证服务的地址。',
  'proxy_runtime.clearance.user_agent': '手动验证时使用的浏览器标识。',
  'proxy_runtime.clearance.cf_cookies': '已保存的 Cookie 不会回显。',
  'proxy_runtime.clearance.cf_clearance': '已保存的验证凭据不会回显。',
  'proxy_runtime.clearance.timeout_sec': '单次验证请求的最长等待时间。',
  'proxy_runtime.clearance.refresh_interval': '验证结果的缓存时间。',
  image_model_name: '可跨线路选择。创作台优先使用本人上次使用的模型；不可用时，才在已授权模型中选择默认值。',
  image_retention_days: '填 0 永久保留，正整数按天清理本地图片。远程对象的保留时间由存储服务管理。',
  default_upstream_model_name: '只对有权限的用户生效。网页生图会根据账号可用模型选择。',
  image_codex_model: '用于调用画图工具，原生图片接口无需主模型。',
  image_codex_image_model: '全站默认不可用或未指定时，优先使用此项。',
  base_url: '生成结果的地址前缀，例如 https://example.com',
  global_system_prompt: '作为系统指令添加到每次对话前。',
  landing_page: '开启后，未登录访问首页时显示站点介绍和登录入口，不展示任何账号或图片数据。关闭时直接显示登录。',
  image_account_retries: '不适用于内容违规。0 表示不重试。',
  image_account_concurrency: '每个上游账号同时生成的图片数，默认 3，填 0 按 1 计算。网页与 API 共用，实际并发还受密钥和上游限制。',
}
const options: Record<string, [string, string][]> = {
  'image_storage.mode': [
    ['local', '仅本机'],
    ['s3', 'S3 兼容存储（含 MinIO）'],
    ['s3_both', '本机及 S3'],
    ['webdav', '仅 WebDAV'],
    ['both', '本机及 WebDAV'],
  ],
  'proxy_runtime.egress_mode': [
    ['direct', '跟随全局'],
    ['single_proxy', '单代理 / WARP'],
  ],
  'proxy_runtime.clearance.mode': [
    ['none', '关闭'],
    ['manual', '手动 Cookie'],
    ['flaresolverr', 'FlareSolverr'],
  ],
}
type Data = Record<string, any>
const keys = (group: string) => Array.from(new Set(Object.keys(groups[group]).map((k) => k.split('.')[0])))
export default function Settings() {
  const [tab, go] = useState('全局设置'),
    [values, set] = useState<Data>({}),
    [saved, original] = useState<Data>({}),
    [defaults, recommend] = useState<Data>({}),
    [models, rows] = useState<Model[]>([]),
    [busy, wait] = useState(false),
    [url, target] = useState('https://chatgpt.com'),
    [storageAction, action] = useState('')
  const diff = (k: string) => JSON.stringify(values[k]) !== JSON.stringify(saved[k])
  const changed = Object.keys(values).filter(diff)
  async function load(force = true) {
    const result = await api('/api/auth/model-catalog' + (force ? '?refresh=true' : ''))
    rows(result.data)
    if (result.partial) notice('部分账号暂未返回模型')
  }
  useEffect(() => {
    api('/api/settings')
      .then((r) => {
        set(r.config)
        original(r.config)
        recommend(r.recommended)
      })
      .catch(report)
    load(false).catch(report)
  }, [])
  function reset() {
    const v = { ...values }
    for (const k of keys(tab)) if (k in defaults) v[k] = defaults[k]
    if (tab === '图片存储') v.image_storage = { ...saved.image_storage, mode: 'local', enabled: false }
    set(v)
    notice('已恢复本组推荐值，保存后生效')
  }
  async function save() {
    wait(true)
    try {
      const result = await api('/api/settings', Object.fromEntries(changed.map((k) => [k, values[k]])))
      set(result.config)
      original(result.config)
      notice('设置已保存')
    } finally {
      wait(false)
    }
  }
  function field(k: string, title = groups[tab][k]) {
    const path = k.split('.'),
      last = path.pop()!,
      v =
        path.reduce((p, b) => p?.[b], values)?.[last] ??
        (k === 'proxy_runtime.egress_mode'
          ? 'direct'
          : k === 'proxy_runtime.clearance.mode'
            ? 'none'
            : path.reduce((p, b) => p?.[b], defaults)?.[last])
    const secret = /password|cookies|cf_clearance|s3_access_key|s3_secret_key/.test(k)
    const hasCredential = path.reduce((p, b) => p?.[b], saved)?.['has_' + last]
    const change = (value: unknown) => {
      const next = structuredClone(values)
      let root = next
      for (const part of path) root = root[part] ??= {}
      root[last] = value
      set(next)
    }
    let list = options[k]
    if (
      [
        'image_model_name',
        'default_upstream_model_name',
        'image_codex_model',
        'image_codex_image_model',
      ].includes(k)
    ) {
      const all = k === 'image_model_name',
        chat = k === 'default_upstream_model_name',
        controller = k === 'image_codex_model'
      const opts = models.filter((m) =>
        chat
          ? !m.type
          : controller
            ? m.type === 'controller'
            : m.type === 'image' && (all || m.route === 'codex'),
      )
      const ids = new Map(opts.map((m) => [all ? m.public_id || m.id : m.id, all ? imageLabel(m) : m.id]))
      if (v && v !== 'auto' && !ids.has(v)) ids.set(v, v + ' · 当前不可用')
      list = [[chat ? 'auto' : '', '自动选择'], ...ids.entries()]
    }
    return (
      <div className="setting" key={k}>
        <div>
          <b>{title}</b>
          {hint[k] && <p>{hint[k]}</p>}
        </div>
        {list ? (
          <Select title={title} value={v || ''} options={list} onChange={change} />
        ) : k === 'default_thinking_effort' ? (
          <Tabs
            value={v}
            items={[
              ['auto', '自动'],
              ['standard', '标准'],
              ['extended', '扩展'],
              ['max', '最大'],
            ]}
            onChange={change}
          />
        ) : typeof v === 'boolean' ? (
          <input
            type="checkbox"
            role="switch"
            aria-label={title}
            checked={v}
            onChange={(e) => change(e.target.checked)}
          />
        ) : k === 'global_system_prompt' ? (
          <textarea rows={4} value={v || ''} onChange={(e) => change(e.target.value)} />
        ) : (
          <input
            type={secret ? 'password' : typeof v === 'number' ? 'number' : 'text'}
            min="0"
            placeholder={secret && hasCredential ? '已保存，留空保留' : ''}
            autoComplete={secret ? 'new-password' : undefined}
            aria-label={title}
            value={v ?? ''}
            onChange={(e) => change(typeof v === 'number' ? Math.max(0, +e.target.value) : e.target.value)}
          />
        )}
      </div>
    )
  }
  async function test(path: string, body: Data = {}) {
    const { result } = await api('/api/' + path, body)
    notice(
      result?.error ||
        (result?.status ? 'HTTP ' + result.status + ' · ' + result.latency_ms + ' ms' : '') ||
        result?.text ||
        (result?.uploaded != null ? '已同步 ' + result.uploaded + ' 张，失败 ' + result.failed : '测试完成'),
    )
  }
  const storage = values.image_storage
  const storageMode = storage?.enabled ? storage.mode : 'local'
  async function runStorage(op: 'test' | 'sync') {
    if (op === 'sync' && !confirm('将尚未同步的本地原图上传到当前远程存储，保留本地副本。继续吗？')) return
    action(op)
    try {
      await test('image-storage/' + op, op === 'test' ? storage : {})
    } finally {
      action('')
    }
  }
  function storagePanel() {
    const remote = storageMode !== 'local'
    const prefix =
      storageMode === 's3' || storageMode === 's3_both' ? 'image_storage.s3_' : 'image_storage.webdav_'
    return (
      <>
        <div className="setting">
          <div>
            <b>存储方式</b>
            <p>{hint['image_storage.mode']}</p>
          </div>
          <Select
            title="存储方式"
            options={options['image_storage.mode']}
            value={storageMode}
            onChange={(mode) =>
              set({ ...values, image_storage: { ...storage, mode, enabled: mode !== 'local' } })
            }
          />
        </div>
        {remote && (
          <>
            {Object.keys(groups.图片存储)
              .filter((k) => k.startsWith(prefix))
              .map((k) => field(k))}
            <div className="setting">
              <div>
                <b>连接与同步</b>
                <p>测试会写入、读取并删除一个临时文件。保存设置后可同步已有本地图片。</p>
              </div>
              <div className="row wrap">
                <button disabled={!!storageAction || busy} onClick={() => runStorage('test').catch(report)}>
                  {storageAction === 'test' ? '正在测试…' : '测试连接'}
                </button>
                <button
                  disabled={!!storageAction || busy || diff('image_storage')}
                  onClick={() => runStorage('sync').catch(report)}
                >
                  {storageAction === 'sync' ? '正在同步…' : '同步本地图片'}
                </button>
              </div>
            </div>
          </>
        )}
        {field('image_min_free_mb')}
      </>
    )
  }
  const runtime = values.proxy_runtime
  const advanced = runtime?.enabled === true
  const single = runtime?.egress_mode === 'single_proxy'
  const verification = runtime?.clearance?.mode || 'none'
  const networkDirty = keys('网络代理').some(diff)
  const checkingDisabled = busy || networkDirty
  function network() {
    return (
      <div className="network">
        <header>
          <h3>基础代理</h3>
          <button
            disabled={busy || !values.proxy?.trim()}
            onClick={() => test('proxy/test', { url: values.proxy.trim() }).catch(report)}
          >
            测试代理
          </button>
        </header>
        {field('proxy')}
        <header>
          <h3>高级代理</h3>
          {advanced && (
            <button disabled={checkingDisabled} onClick={() => test('proxy/test', { url: '' }).catch(report)}>
              测试出口
            </button>
          )}
        </header>
        {field('proxy_runtime.enabled')}
        {advanced && (
          <>
            {field('proxy_runtime.egress_mode')}
            {single && (
              <>
                {field('proxy_runtime.proxy_url')}
                {field('proxy_runtime.resource_proxy_url')}
              </>
            )}
            {networkDirty && <p>保存网络设置后，可测试实际出口和网页验证。</p>}
            <details>
              <summary>
                <h3>网页验证</h3>
                <small>
                  {options['proxy_runtime.clearance.mode'].find(([key]) => key === verification)?.[1] ||
                    '关闭'}
                </small>
                <ChevronDown />
              </summary>
              {field('proxy_runtime.clearance.mode')}
              {verification === 'flaresolverr' && (
                <>
                  {field('proxy_runtime.clearance.flaresolverr_url')}
                  {field('proxy_runtime.clearance.timeout_sec')}
                </>
              )}
              {verification === 'manual' && (
                <>
                  {field('proxy_runtime.clearance.user_agent')}
                  {field('proxy_runtime.clearance.cf_cookies')}
                  {field('proxy_runtime.clearance.cf_clearance')}
                </>
              )}
              {verification !== 'none' && (
                <>
                  {field('proxy_runtime.clearance.refresh_interval')}
                  <div className="setting">
                    <div>
                      <b>验证测试</b>
                      <p>使用已保存的设置检查目标网页。</p>
                    </div>
                    <div className="row">
                      <input
                        className="grow"
                        aria-label="测试地址"
                        type="url"
                        value={url}
                        onChange={(e) => target(e.target.value)}
                      />
                      <button
                        disabled={checkingDisabled || !url.trim()}
                        onClick={() => test('proxy/clearance/test', { target_url: url.trim() }).catch(report)}
                      >
                        测试验证
                      </button>
                    </div>
                  </div>
                </>
              )}
            </details>
          </>
        )}
      </div>
    )
  }
  return (
    <Page
      title="设置"
      actions={
        <>
          <button className="plain" onClick={reset}>
            恢复推荐值
          </button>
          <Icon label="撤销未保存的修改" disabled={!changed.length} onClick={() => set(saved)}>
            <Undo2 />
          </Icon>
          <button className="primary" disabled={busy || !changed.length} onClick={() => save().catch(report)}>
            保存
          </button>
        </>
      }
    >
      <div className="layout">
        <nav>
          {Object.keys(groups).map((t) => (
            <button key={t} aria-current={t === tab ? 'page' : undefined} onClick={() => go(t)}>
              {t}
              {keys(t).some(diff) && <i />}
            </button>
          ))}
        </nav>
        <section>
          <header>
            <h2>{tab}</h2>
            {tab === '全局设置' && <Refresh load={() => load()} />}
          </header>
          {Object.keys(values).length > 0 &&
            (tab === '网络代理'
              ? network()
              : tab === '图片存储'
                ? storagePanel()
                : Object.keys(groups[tab]).map((k) => field(k)))}
        </section>
      </div>
    </Page>
  )
}
