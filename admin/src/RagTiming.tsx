import { useState } from 'react'
import { Button, Drawer, Empty, Select, Tag } from 'antd'
import { FieldTimeOutlined } from '@ant-design/icons'

type Stage = { name: string; ms: number }
type Startup = {
  startupMs: number; stages: Stage[]
  bgeDeltaMB: number; weightsMB: number; rssMB: number
}
export type TimedResult = {
  startup: Startup
  timing: { sqlMs: number; serviceMs: number; serverMs: number; graphMs?: number }
  stages: Stage[]
  snapshot: string; model: string; encoded: number; vectors: number
}
type Run = {
  at: number; total: number; topK: number; stages: Stage[]
  startup?: Startup; snapshot?: string; model?: string; encoded?: number; vectors?: number
}
const key = 'homepilot.rag.timings.v1'
const labels: Record<string, string> = {
  graph: 'Neo4j 能力路径与排序',
  sql: 'PostgreSQL 取数', verify: 'PostgreSQL 批量核对证据', imports: 'Python 依赖与输入', documents: '生成文本与快照',
  service: '检索服务通信与处理', warmup: 'BGE 推理预热', torch: '加载 PyTorch', transformers: '加载 Transformers', fingerprint: '计算模型指纹',
  tokenizer: '加载分词器', model: '加载 BGE 模型', connect: '连接 Qdrant',
  scan: '检查向量索引', sync: '增量编码与同步', query: '问题向量化',
  search: 'Qdrant 相似度查询', rank: '向量结果整理与去重', bm25: 'BM25 关键词排名',
  rrf: 'RRF 排名融合', process: '进程启停与数据交接', go: 'Go 请求处理', browser: '传输与响应解析',
}
const duration = (ms: number) => ms >= 1000 ? (ms / 1000).toFixed(2) + ' s' :
  ms > 0 && ms < 0.01 ? '< 0.01 ms' : ms.toFixed(2) + ' ms'

function loadHistory(): Run[] {
  try {
    const saved = JSON.parse(localStorage.getItem(key) || '[]')
    if (Array.isArray(saved)) return saved.filter(r => Number.isFinite(r?.at) &&
      Number.isFinite(r.total) && Array.isArray(r.stages) &&
      (!r.startup || (Number.isFinite(r.startup.startupMs) && Array.isArray(r.startup.stages) &&
        r.startup.stages.every((s: Stage) => typeof s?.name === 'string' && Number.isFinite(s.ms)))) &&
      r.stages.every((s: Stage) => typeof s?.name === 'string' && Number.isFinite(s.ms))).slice(0, 20)
  } catch { /* Private browsing or invalid storage. */ }
  return []
}

function measure(total: number, topK: number, result?: TimedResult): Run {
  const base = { at: Date.now(), total, topK }
  if (!result) return { ...base, stages: [] }
  const { sqlMs, serviceMs, serverMs, graphMs = 0 } = result.timing
  const { snapshot, model, encoded, vectors } = result
  const pythonMs = result.stages.reduce((sum, s) => sum + s.ms, 0)
  return { ...base, startup: result.startup, snapshot, model, encoded, vectors, stages: [
    ...result.stages, ...(graphMs ? [{ name: 'graph', ms: graphMs }] : []), { name: 'verify', ms: sqlMs },
    { name: 'service', ms: Math.max(0, serviceMs - pythonMs) },
    { name: 'go', ms: Math.max(0, serverMs - sqlMs - serviceMs - graphMs) },
    { name: 'browser', ms: Math.max(0, total - serverMs) },
  ] }
}

export function useRagTiming() {
  const [runs, setRuns] = useState(loadHistory)
  const [selected, select] = useState<number>()
  const [temporary, setTemporary] = useState(false)
  function record(total: number, topK: number, result?: TimedResult) {
    const next = [measure(total, topK, result), ...runs].slice(0, 20)
    setRuns(next)
    try { localStorage.setItem(key, JSON.stringify(next)) }
    catch { setTemporary(true) }
  }
  const current = runs.find(r => r.at === selected)
  const panel = <>
    <Button icon={<FieldTimeOutlined />} onClick={() => select(runs[0]?.at ?? 0)}>
      耗时链路{runs[0] && ' · ' + (runs[0].stages.length ? '' : '失败 ') + duration(runs[0].total)}
    </Button>
    <Drawer title="检索耗时链路" size={620} open={selected !== undefined} onClose={() => select(undefined)}
      footer={<small>{temporary ? '浏览器存储不可用，仅保留在本页。' : '本浏览器保留最近 20 次，不保存问题和检索结果。'}</small>}>
      {runs.length === 0 ? <Empty description="完成一次检索后，可在这里查看耗时。" /> : <>
        <Select aria-label="选择检索记录" style={{width:'100%'}} value={selected} onChange={select}
          options={runs.map((r,i) => ({value:r.at,label:
            (i === 0 ? '最近 · ' : '') + new Date(r.at).toLocaleString('zh-CN',{hour12:false}) +
            ' · Top ' + r.topK + ' · ' + duration(r.total) + (r.stages.length ? '' : ' · 失败')}))} />
        {current && <Breakdown run={current} />}
      </>}
    </Drawer>
  </>
  return { record, panel, showLatest: () => select(runs[0]?.at) }
}

function Breakdown({run}: {run: Run}) {
  const peak = run.stages.reduce<Stage | undefined>((best, s) => !best || s.ms > best.ms ? s : best, undefined)
  const share = (s: Stage) => run.total > 0 ? 100 * s.ms / run.total : 0
  return <div className="rag-trace">
    <div className="rag-trace-summary">
      <div><small>请求总耗时</small><div className="rag-total">{duration(run.total)}</div></div>
      {peak && <div><small>最耗时环节</small><div>{labels[peak.name]} · {share(peak).toFixed(1)}%</div></div>}
    </div>
    {!peak ? <p>请求失败，仅记录从发起请求到收到错误的耗时。</p> : <>
      <small>{run.model} · 快照 {run.snapshot?.slice(0,10)} · {run.vectors} 个向量 · 新建 {run.encoded}</small>
      {run.startup && <details className="rag-startup">
        <summary>服务启动 {duration(run.startup.startupMs)} · BGE 内存增量 {run.startup.bgeDeltaMB} MB</summary>
        <p>启动时一次性加载，不计入本次请求。内存增量为加载分词器、模型及预热前后的进程常驻内存差值。</p>
        <p>模型参数 {run.startup.weightsMB} MB · 启动后进程总计 {run.startup.rssMB} MB</p>
        {run.startup.stages.map(s => <div key={s.name}><span>{s.name === 'imports' ? 'Python 依赖' : labels[s.name]}</span>{duration(s.ms)}</div>)}
      </details>}
      {run.stages.map((s,i) => <div key={s.name}>
        {(s.name === 'process' || s.name === 'service') && <div className="rag-residual">其余开销 · 按各层耗时差额计算</div>}
        <div className={'rag-step' + (s === peak ? ' peak' : '')}>
          <span>{i < run.stages.length - 3 && <small>{String(i+1).padStart(2,'0')}</small>}{labels[s.name]}</span>
          <div className="rag-track"><div style={{width:share(s)+'%'}} /></div>
          <span>{duration(s.ms)}</span>
          <span>{share(s) < 0.1 && s.ms > 0 ? '<0.1' : share(s).toFixed(1)}%</span>
        </div>
      </div>)}
      <p><Tag color="cyan">计时范围</Tag>从发出请求到解析完结果，不含页面渲染。Hybrid 仅增加 BM25 和 RRF。</p>
    </>}
  </div>
}
