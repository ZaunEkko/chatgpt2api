export type Batch = { common: string; items: string[] }
export type ImagePlan = { batch?: Batch; error?: string }

// Only split numbered output descriptions, not an ordinary list of constraints
// or references like “把第一张图的猫放到第二张图里”.
const marker =
  /(?:^|[\s，,；;。！？!?:：、])(?:第[ \t]*([0-9０-９一二三四五六七八九十两]+)[ \t]*张(?:图片|图像|图)?|(?:图|image)[ \t]*([0-9０-９一二三四五六七八九十两]+)(?=[ \t]*[:：]))[ \t]*[：:、]?[ \t]*/giu
function ordinal(text: string) {
  const number = text.normalize('NFKC')
  if (/^\d+$/.test(number)) return Number(number)
  return number === '两' ? 2 : ' 一二三四五六七八九十'.indexOf(number)
}

export function imagePlan(input: string): ImagePlan {
  const markers = Array.from(input.matchAll(marker))
  if (markers.length < 2) return {}
  if (markers.length > 10) return { error: '单次最多生成 10 张，请分批提交。' }
  const items: string[] = []
  for (const [index, mark] of markers.entries()) {
    if (ordinal(mark[1] || mark[2]) !== index + 1) {
      return { error: '请从第 1 张开始连续编号，不要跳号或重复。' }
    }
    const part = input
      .slice(mark.index! + mark[0].length, markers[index + 1]?.index)
      .trim()
      .replace(/[，,；;、]+$/, '')
      .trim()
    if (!part) return { error: '请补充第 ' + (index + 1) + ' 张的描述。' }
    items.push(part)
  }
  const common = input
    .slice(0, markers[0].index)
    .trim()
    .replace(
      /(?:请)?(?:帮我)?(?:生成|绘制|画出|画|做|出)\s*[0-9０-９一二三四五六七八九十两]+\s*张(?:图片|图像|图)?/g,
      '',
    )
    .replace(/^[，,；;：:\s]+|[，,；;：:\s]+$/g, '')
  return { batch: { common, items } }
}

export function imagePayload(prompt: string, count: number, batch?: Batch, retry?: number) {
  if (!batch) return { prompt, n: retry === undefined ? count : 1 }
  if (retry !== undefined) {
    const item = batch.items[retry - 1]
    if (!item) throw Error('无法找到这一张的描述，请重新编辑。')
    return { prompt: [batch.common, item].filter(Boolean).join('\n'), n: 1 }
  }
  if (batch.items.length !== count) throw Error('请先确认逐张描述和生成数量。')
  return { prompt: batch.common, prompts: batch.items, n: count }
}
