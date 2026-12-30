import { useState } from 'react'
import { Button, Drawer, Empty, Select, Tag } from 'antd'
import { FieldTimeOutlined } from '@ant-design/icons'

type Stage = { name: string; ms: number }
export const routes = {
  model: '型号查询', capability: '能力查询', combined: '型号与能力核验', related: '关联扩展',
  skip: '未识别查询条件', multiple: '多个起始型号',
}
type GraphTrace = {
  route?: keyof typeof routes
  status: 'ok' | 'empty' | 'skipped' | 'missing' | 'failed'
  version: string; codes: number; hybrid: number; products: number; edges: number; added: number
  steps: Stage[]
}
type Startup = {
  startupMs: number; stages: Stage[]
  bgeDeltaMB: number; weightsMB: number; rssMB: number
}
export type TimedResult = {
  graphTrace?: GraphTrace
  startup: Startup
  timing: { sqlMs: number; serviceMs: number; serverMs: number; graphMs?: number; lightMs?: number }
  stages: Stage[]
  snapshot: string; model: string; encoded: number; vectors: number
}
type Run = {
  graphTrace?: GraphTrace
  at: number; total: number; topK: number; stages: Stage[]
  startup?: Startup; snapshot?: string; model?: string; encoded?: number; vectors?: number
}
const key = 'homepilot.rag.timings.v1'
const labels: Record<string, string> = {
  light: 'LightRAG 本地查询', graph: '知识图谱 · KG-RAG',
  sql: 'PostgreSQL 取数', verify: '核对审核状态与证据', imports: 'Python 依赖与输入', documents: '生成文本与快照',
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
      (!r.graphTrace || (Array.isArray(r.graphTrace.steps) && typeof r.graphTrace.version === 'string' &&
        [r.graphTrace.codes, r.graphTrace.hybrid, r.graphTrace.products, r.graphTrace.edges, r.graphTrace.added].every(Number.isFinite) &&
        r.graphTrace.steps.every((s: Stage) => typeof s?.name === 'string' && Number.isFinite(s.ms)))) &&
      (!r.startup || (Number.isFinite(r.startup.startupMs) && Array.isArray(r.startup.stages) &&
        r.startup.stages.every((s: Stage) => typeof s?.name === 'string' && Number.isFinite(s.ms)))) &&
      r.stages.every((s: Stage) => typeof s?.name === 'string' && Number.isFinite(s.ms))).slice(0, 20)
  } catch { /* Private browsing or invalid storage. */ }
  return []
}

function measure(total: number, topK: number, result?: TimedResult): Run {
  const base = { at: Date.now(), total, topK }
  if (!result) return { ...base, stages: [] }
  const { sqlMs, serviceMs, serverMs, graphMs = 0, lightMs = 0 } = result.timing
  const { snapshot, model, encoded, vectors } = result
  const pythonMs = result.stages.reduce((sum, s) => sum + s.ms, 0)
  return { ...base, graphTrace: result.graphTrace, startup: result.startup, snapshot, model, encoded, vectors, stages: [
    ...result.stages, ...(graphMs || result.graphTrace ? [{ name: 'graph', ms: graphMs }] : []), ...(lightMs ? [{name: 'light', ms: lightMs}] : []), { name: 'verify', ms: sqlMs },
    { name: 'service', ms: Math.max(0, serviceMs - pythonMs) },
    { name: 'go', ms: Math.max(0, serverMs - sqlMs - serviceMs - graphMs - lightMs) },
    { name: 'browser', ms: Math.max(0, total - serverMs) },
  ] }
}

const scopes = {
  light: { title: 'LightRAG · 本地查询', stages: ['light'], note: '包含独立进程启动、加载图谱、本地 BGE 编码、检索和商品证据核验。' },
  vector: { title: 'Vector · 向量检索', stages: ['query', 'search', 'rank'], note: '包含问题向量化和向量召回。' },
  hybrid: { title: 'Hybrid · 混合检索新增耗时', stages: ['bm25', 'rrf'], note: '复用向量结果，仅统计 BM25 关键词排名和 RRF 融合。' },
  graph: { title: 'KG-RAG · 图查询', stages: ['graph'], note: '仅统计图查询阶段，不含后续 PostgreSQL 证据核验。' },
}
type Scope = keyof typeof scopes

export function useRagTiming() {
  const [runs, setRuns] = useState(loadHistory)
  const [selected, select] = useState<number>()
  const [scope, setScope] = useState<Scope>()
  const [temporary, setTemporary] = useState(false)
  function record(total: number, topK: number, result?: TimedResult) {
    const next = [measure(total, topK, result), ...runs].slice(0, 20)
    setRuns(next)
    try { localStorage.setItem(key, JSON.stringify(next)) }
    catch { setTemporary(true) }
  }
  const current = runs.find(r => r.at === selected)
  const panel = <>
    <Button icon={<FieldTimeOutlined />} onClick={() => { setScope(undefined); select(runs[0]?.at ?? 0) }}>
      耗时链路{runs[0] && ' · ' + (runs[0].stages.length ? '' : '失败 ') + duration(runs[0].total)}
    </Button>
    <Drawer title={scope ? scopes[scope].title : '检索耗时链路'} size={620} open={selected !== undefined} onClose={() => select(undefined)}
      footer={scope ? null : <small>{temporary ? '浏览器存储不可用，仅保留在本页。' : '本浏览器保留最近 20 次，不保存问题和检索结果。'}</small>}>
      {scope && current ? <Breakdown run={current} scope={scope} /> : runs.length === 0 ? <Empty description="完成一次检索后，可在这里查看耗时。" /> : <>
        <Select aria-label="选择检索记录" style={{width:'100%'}} value={selected} onChange={select}
          options={runs.map((r,i) => ({value:r.at,label:
            (i === 0 ? '最近 · ' : '') + new Date(r.at).toLocaleString('zh-CN',{hour12:false}) +
            ' · Top ' + r.topK + ' · ' + duration(r.total) + (r.stages.length ? '' : ' · 失败')}))} />
        {current && <Breakdown key={current.at} run={current} />}
      </>}
    </Drawer>
  </>
  return { record, panel, showLatest: (view: Scope) => { setScope(view); select(runs[0]?.at) } }
}

function Breakdown({run: request, scope}: {run: Run; scope?: Scope}) {
  const stages = scope ? request.stages.filter(s => scopes[scope].stages.includes(s.name)) : request.stages
  if (scope && !stages.length) return <Empty description="本次请求没有该阶段的计时数据。" />
  const run = scope ? { ...request, stages, total: stages.reduce((sum, s) => sum + s.ms, 0) } : request
  const peak = run.stages.reduce<Stage | undefined>((best, s) => !best || s.ms > best.ms ? s : best, undefined)
  const share = (s: Stage) => run.total > 0 ? 100 * s.ms / run.total : 0
  return <div className="rag-trace">
    <div className="rag-trace-summary">
      <div><small>{scope ? '本阶段耗时' : '请求总耗时'}</small><div className="rag-total">{duration(run.total)}</div></div>
      {peak && stages.length > 1 && <div><small>最耗时环节</small><div>{labels[peak.name]} · {share(peak).toFixed(1)}%</div></div>}
    </div>
    {!peak ? <p>请求失败，仅记录从发起请求到收到错误的耗时。</p> : <>
      {scope !== 'graph' && <small>{run.model} · 快照 {run.snapshot?.slice(0,10)} · {run.vectors} 个向量 · 新建 {run.encoded}</small>}
      {!scope && run.startup && <details className="rag-startup">
        <summary>服务启动 {duration(run.startup.startupMs)} · BGE 内存增量 {run.startup.bgeDeltaMB} MB</summary>
        <p>启动时一次性加载，不计入本次请求。内存增量为加载分词器、模型及预热前后的进程常驻内存差值。</p>
        <p>模型参数 {run.startup.weightsMB} MB · 启动后进程总计 {run.startup.rssMB} MB</p>
        {run.startup.stages.map(s => <div key={s.name}><span>{s.name === 'imports' ? 'Python 依赖' : labels[s.name]}</span>{duration(s.ms)}</div>)}
      </details>}
      {run.stages.map((s,i) => <div key={s.name}>
        {(s.name === 'process' || s.name === 'service') && <div className="rag-residual">其余开销 · 按各层耗时差额计算</div>}
        <div className={'rag-step' + (s === peak ? ' peak' : '')}>
          <span>{(scope || i < run.stages.length - 3) && <small>{String(i+1).padStart(2,'0')}</small>}{labels[s.name]}</span>
          <div className="rag-track"><div style={{width:share(s)+'%'}} /></div>
          <span>{duration(s.ms)}</span>
          <span>{share(s) < 0.1 && s.ms > 0 ? '<0.1' : share(s).toFixed(1)}%</span>
        </div>
        {s.name === 'graph' && run.graphTrace && <GraphDetails trace={run.graphTrace} total={s.ms} />}
      </div>)}
      <p><Tag color="cyan">计时范围</Tag>{scope ? scopes[scope].note : '从发出请求到解析完结果，不含页面渲染。'}</p>
    </>}
  </div>
}

const graphLabels: Record<string, string> = {
  model: '定位型号并查询声明', expand: '筛选可用于扩展的能力', evidence: '关联两端的声明证据',
  prepare: '识别查询路径与整理候选', driver: '创建驱动与只读会话',
  transaction: '连接 Neo4j，开启读事务', snapshot: '核对图版本与快照',
  paths: '提交能力路径与排序查询', records: '读取并解析返回记录',
  finish: '结束事务与资源处理', merge: '整理图谱响应与待核验证据',
}
const graphStates = {
  ok: '查询完成', empty: '无匹配结果', skipped: '跳过 Neo4j',
  missing: '快照尚未建图', failed: '图谱调用失败',
}
function GraphDetails({trace, total}: {trace: GraphTrace; total: number}) {
  const published = Number(trace.version) > 0
  const success = trace.status === 'ok'
  const slowest = trace.steps.reduce((best, step) => Math.max(best, step.ms), 0)
  return <details className="rag-graph-trace" open>
    <summary>图谱调用过程 · {trace.route && routes[trace.route] + " · "}{graphStates[trace.status]}</summary>
    {trace.status !== 'skipped' && <>
      <small>{published ? '正式版 V' : '采集预览 '}{trace.version} · {trace.codes} 项指定能力{!published && ' · Hybrid 前 ' + trace.hybrid + ' 名'}</small>
      {success && <div className="rag-graph-counts">命中 {trace.products} 件商品 · {trace.edges} 条声明{!published && ' · 图谱额外召回 ' + trace.added + ' 件'}</div>}
    </>}
    {trace.steps.map((step, i) => <div key={i} className="rag-graph-step">
      <span>{graphLabels[step.name] ?? step.name}</span>
      <div className="rag-track"><div style={{width: (total ? step.ms / total * 100 : 0) + '%',
        background: step.ms === slowest ? '#d47a19' : undefined}} /></div>
      <span>{duration(step.ms)}</span>
    </div>)}
    {trace.status !== 'skipped' && <small>{trace.route === 'related'
      ? '起始型号 → 共享能力 → 其他型号，按共享能力数排序，核对两端证据。'
      : trace.route === 'model' ? '精确型号 → 全部通道声明 → 原始证据。'
      : trace.route === 'combined' ? '精确型号 → 指定能力 → 各通道证据。'
      : '指定能力 → 声明该能力的型号 → 原始证据。按覆盖数排序。' + (published ? '' : '同分参考 Hybrid 名次。')}</small>}
    <small>分项已计入图谱总耗时。{trace.status !== 'skipped' && '驱动按需读取结果，查询执行时间可能分布在提交和读取两步。'}</small>
  </details>
}
