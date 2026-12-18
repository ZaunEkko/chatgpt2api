import { useState, useEffect, useRef } from 'react'
import { Upload, Mic, Square, X, SlidersHorizontal } from 'lucide-react'
import { Icon, Pop, Tabs } from './ui'
import { report, size } from './api'
export const ratios: [string, number, number][] = [
  ['1:1', 1024, 1024],
  ['2:3', 1024, 1536],
  ['3:2', 1536, 1024],
  ['3:4', 1024, 1365],
  ['4:3', 1365, 1024],
  ['9:16', 1088, 1920],
  ['16:9', 1920, 1088],
  ['1:1 (2K)', 2048, 2048],
  ['16:9 (2K)', 2560, 1440],
  ['9:16 (2K)', 1440, 2560],
  ['16:9 (4K)', 3840, 2160],
  ['9:16 (4K)', 2160, 3840],
]
export const initial = {
  quality: 'auto',
  width: 1024,
  height: 1024,
  count: 1,
  ratio: '1:1',
  format: 'png',
  background: 'auto',
}
export type Params = typeof initial
export function Parameters({ value: v, set }: { value: Params; set: (p: Params) => void }) {
  const pick = (patch: Partial<Params>) => set({ ...v, ...patch })
  return (
    <Pop
      plain
      wide
      title="图片参数"
      trigger={
        <>
          <SlidersHorizontal />
          {v.ratio === 'custom' ? v.width + '×' + v.height : v.ratio} · {v.count} 张
          {v.format && v.format !== 'png' ? ' · ' + v.format.toUpperCase() : ''}
        </>
      }
    >
      <div className="stack">
        <header>
          <b>图片参数</b>
          <button type="button" className="plain" onClick={() => set(initial)}>
            恢复默认
          </button>
        </header>
        <div className="row between">
          质量
          <Tabs
            value={v.quality}
            items={[
              ['auto', '自动'],
              ['low', '低'],
              ['medium', '中'],
              ['high', '高'],
            ]}
            onChange={(quality) => pick({ quality })}
          />
        </div>
        <div className="row between">
          格式
          <Tabs
            value={v.format || 'png'}
            items={[
              ['png', 'PNG'],
              ['jpeg', 'JPEG'],
              ['webp', 'WebP'],
              ['gif', 'GIF'],
            ]}
            onChange={(format) =>
              // JPEG has no alpha channel, so a transparent background falls back to auto.
              pick({ format, background: format === 'jpeg' && v.background === 'transparent' ? 'auto' : v.background })
            }
          />
        </div>
        <div className="row between">
          背景
          <Tabs
            value={v.background || 'auto'}
            items={[
              ['auto', '自动'],
              ['transparent', '透明'],
              ['opaque', '不透明'],
            ]}
            onChange={(background) =>
              pick({ background, format: background === 'transparent' && v.format === 'jpeg' ? 'png' : v.format })
            }
          />
        </div>
        <div className="row between">
          尺寸
          <div className="row">
            {(['width', 'height'] as const).map((key, i) => (
              <label key={key} className="dim">
                {i ? 'H' : 'W'}
                <input
                  aria-label={i ? '高度' : '宽度'}
                  type="number"
                  min={1}
                  max={8192}
                  value={v[key] || ''}
                  onChange={(e) => pick({ [key]: +e.target.value, ratio: 'custom' })}
                />
              </label>
            ))}
          </div>
        </div>
        <div className="row between">
          数量
          <Tabs
            items={Array.from({ length: 10 }, (_, i) => String(i + 1))}
            value={String(v.count)}
            onChange={(v) => pick({ count: +v })}
          />
        </div>
        <header>
          宽高比
          <button
            className="plain"
            aria-pressed={v.ratio === 'auto'}
            onClick={() => set({ ...v, ratio: 'auto' })}
          >
            自动尺寸
          </button>
        </header>
        <div className="ratio">
          {ratios.map(([ratio, width, height]) => (
            <button
              type="button"
              aria-pressed={ratio === v.ratio}
              onClick={() => pick({ ratio, width, height })}
              key={ratio}
            >
              <i
                style={{
                  width: Math.min(21, (21 * width) / height),
                  height: Math.min(21, (21 * height) / width),
                }}
              />
              {ratio}
            </button>
          ))}
        </div>
      </div>
    </Pop>
  )
}
export function RecordAudio({
  file,
  set,
  disabled,
}: {
  file: File | null
  set: (f: File | null) => void
  disabled: boolean
}) {
  const input = useRef<HTMLInputElement>(null),
    rec = useRef<MediaRecorder | null>(null),
    ctx = useRef<AudioContext | null>(null),
    frame = useRef(0),
    alive = useRef(true)
  const [url, src] = useState(''),
    [busy, wait] = useState(false),
    [level, meter] = useState(0),
    [recording, record] = useState(false)
  useEffect(() => {
    const u = file ? URL.createObjectURL(file) : ''
    src(u)
    return () => URL.revokeObjectURL(u)
  }, [file])
  function cleanup() {
    cancelAnimationFrame(frame.current)
    ctx.current?.close().catch(() => {})
    ctx.current = null
    rec.current?.stream.getTracks().forEach((t) => t.stop())
    rec.current = null
  }
  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
      cleanup()
    }
  }, [])
  async function start() {
    if (recording) {
      rec.current?.stop()
      return
    }
    wait(true)
    let stream: MediaStream | undefined
    try {
      if (!navigator.mediaDevices?.getUserMedia || !window.MediaRecorder)
        throw Error('请在 HTTPS 或本机地址下录音，或上传音频')
      stream = await navigator.mediaDevices.getUserMedia({ audio: true })
      if (!alive.current) {
        stream.getTracks().forEach((t) => t.stop())
        return
      }
      const r = (rec.current = new MediaRecorder(stream)),
        chunks: Blob[] = []
      r.ondataavailable = (e) => {
        if (e.data.size) chunks.push(e.data)
      }
      r.onstop = () => {
        cleanup()
        if (!alive.current) return
        record(false)
        if (!chunks.length) return report('未录到声音，请重新录制')
        const ext = r.mimeType.split(';')[0].split('/')[1] || 'webm'
        set(new File(chunks, ['录音', Date.now()].join('-') + '.' + ext, { type: r.mimeType }))
      }
      r.onerror = () => {
        record(false)
        cleanup()
        report('录音失败，请重新录制')
      }
      r.start()
      set(null)
      record(true)
      if (window.AudioContext) {
        const a = (ctx.current = new AudioContext()),
          an = a.createAnalyser()
        a.createMediaStreamSource(stream).connect(an)
        const data = new Uint8Array(an.frequencyBinCount)
        const tick = () => {
          an.getByteFrequencyData(data)
          meter(Math.max(...data))
          frame.current = requestAnimationFrame(tick)
        }
        tick()
      }
    } catch (e) {
      stream?.getTracks().forEach((t) => t.stop())
      cleanup()
      record(false)
      report(e)
    } finally {
      wait(false)
    }
  }
  return (
    <div className="row wrap">
      <input
        hidden
        type="file"
        ref={input}
        accept="audio/*"
        onChange={(e) => {
          set(e.target.files?.[0] || null)
          e.target.value = ''
        }}
      />
      <button disabled={disabled || busy || recording} onClick={() => input.current?.click()}>
        <Upload />
        选择音频
      </button>
      <button disabled={disabled || busy} onClick={start}>
        {recording ? (
          <>
            <Square />
            停止录音
          </>
        ) : (
          <>
            <Mic />
            开始录音
          </>
        )}
      </button>
      {recording && <meter value={level} max={255} />}
      {file && (
        <>
          <audio controls src={url} />
          <small>
            {file.name} · {size(file.size)}
          </small>
          <Icon label="移除录音" onClick={() => set(null)}>
            <X />
          </Icon>
        </>
      )}
    </div>
  )
}
