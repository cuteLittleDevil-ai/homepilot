import { useEffect, useState } from 'react'
import { Alert, App, Modal, Progress, Switch, Button, Drawer, Input, Tabs, Select, Tag } from 'antd'
import { SearchOutlined } from '@ant-design/icons'
import { api, date, useData } from './api'
import { routes, useRagTiming, type TimedResult } from './RagTiming'
import './rag.css'

type Evidence = {
  id: string
  name: string
  text: string
  url: string
  sku?: string
  member?: { url: string; key: string }
  alias?: string
  detail?: { url: string; family: string; position?: number; offset: number; shopDigest: string; imageHash?: string }
}
type Hit = {
  doc: Evidence
  bmDoc: Evidence | null
  vectorRank: number | null
  bmRank: number | null
  similarity: number | null
  bmScore: number | null
  rrf: number
}
type GraphHit = {
  id: string; name: string; model: string; hybridRank: number | null
  url?: string
  edges: { capability: string; key: string; url: string; source?: { key: string; url: string } }[]
}
type Result = TimedResult & {
  sources?:Record<string,{model:string,association?:{mode:string,source?:string,pending:boolean}}>
  light?: { message?: string; rows?: (Evidence & {edges: {source: string; target: string; keywords: string}[]})[] }
  graph: { model?: string; message?: string; version?: string; rows?: GraphHit[] }
  capabilities: string[]
  count: number; chunks: number
  vectorMs: number; extraMs: number; vector: Hit[]; hybrid: Hit[]
}
type IndexState = {
  index: Pick<Result, 'count' | 'vectors' | 'snapshot' | 'chunks'> | null
  busy: boolean
  queue: { pending: number; retrying: number; last: { at: string; ms: number } | null } | null
}
const examples = [
  {
    query: '我想双击控制灯光，XMQBKG05LM 支持吗？',
    sku: 'XMQBKG05LM',
    hybrid: '「控制灯光」容易让向量检索优先找到灯具。BM25 能匹配零售型号和「双击」，帮助目标开关在融合后排到前面。',
    graph: '图谱按「双击」查找设备，零售型号不参与图谱筛选。对照同一商品的规格，双击事件只能证明开关能上报双击，无法确认具体灯具能否联动。',
  },
  {
    query: 'xiaomi.switch.pro3 支持双击吗',
    hybrid: 'BM25 能匹配型号，向量能找到描述双击的文本。两路按名次融合，其他支持双击的型号也可能排在前面。',
    graph: '限定 xiaomi.switch.pro3，再查双击事件。多条声明可能来自不同通道，未查到声明时只能说未知。',
  },
  {
    query: '我已有 xiaomi.switch.pro3，想再买个开关，哪款和它的功能最相似？',
    hybrid: '型号和「开关」能找回相关商品，也可能找回已有设备。文本相似度无法衡量两款设备共有多少功能。',
    graph: '排除原型号，按双方规格中相同的能力数排序。可核对两端证据，功能相似仍需另查安装和兼容条件。',
  },
]

function ExampleGuide({example, result}: {example: typeof examples[number]; result?: Result}) {
  const first = result?.hybrid[0]
  const rows = result?.graph?.rows ?? []
  const top = rows[0]
  const route = result?.graphTrace?.route
  const sku = example.sku
  const target = sku
    ? result?.hybrid.find(hit => hit.doc.detail ? hit.doc.sku === sku : hit.doc.text.split(/\s+/).includes(sku))
    : route === 'combined' && top?.hybridRank ? result?.hybrid[top.hybridRank - 1] : undefined
  const matched = target && rows.find(row => row.id === target.doc.id)
  const ranks = first && [
    first.vectorRank && '向量第 ' + first.vectorRank + ' 名',
    first.bmRank && 'BM25 第 ' + first.bmRank + ' 名',
  ].filter(Boolean).join('、')
  return <div className="rag-guide">
    <div>
      <b>Hybrid · 为什么这样排</b>
      <p>{example.hybrid}</p>
      {result && target && target.vectorRank && target.bmRank
        ? <small>{sku ?? top.model} · 纯向量第 {target.vectorRank} 名，BM25 第 {target.bmRank} 名，Hybrid 第 {result.hybrid.indexOf(target) + 1} 名。</small>
        : first && ranks && <small>本次首位「{first.doc.name}」{ranks}。</small>}
    </div>
    <div>
      <b>KG-RAG · 如何核实</b>
      <p>{example.graph}</p>
      {sku && matched?.edges.some(edge => memberCode(edge.capability) === 'double-click') &&
        <small>{sku} 对应 {matched.model}，本次找到双击事件声明。</small>}
      {top && route === 'combined' && <small>{top.model} 查到 {top.edges.length} 条双击声明。</small>}
      {result && top && route === 'related' && <small>首位 {top.model} 共享 {top.edges.length} 项能力，
        {top.hybridRank ? '在 Hybrid 排第 ' + top.hybridRank + ' 名' : '未出现在本次 Hybrid 结果中'}。</small>}
    </div>
  </div>
}

function Source({doc}: {doc: Evidence}) {
  const detail = doc.detail
  const url = detail?.url || doc.member?.url || doc.url
  return <div className="rag-source">
    {detail && <div><Tag color="gold">{detail.position ? '详情图 OCR · 第 ' + detail.position + ' 张' : '商城描述'}</Tag>
      <small>系列资料，具体型号需核实</small></div>}
    {doc.text}
    {doc.alias && <small>（中文检索别名）</small>}
    {url?.startsWith('https://') && <a href={url} target="_blank" rel="noreferrer" title={doc.member?.key ?? (detail?.imageHash || detail?.shopDigest)}>
      {detail?.position ? '查看原图' : detail ? '系列商品页' : doc.member ? 'MIoT 规格' : '商品来源'} ↗
    </a>}
  </div>
}

function Ranking({rows, hybrid, time, onTime,sources}: {sources?:Result['sources'];rows: Hit[]; hybrid: boolean; time: string; onTime: () => void}) {
  return <section className="rag-panel">
    <div className="rag-heading">
      <h3>{hybrid ? 'Hybrid · 混合检索' : 'Vector · 纯向量'}</h3>
      <Button size="small" type="link" onClick={onTime}>{time} ›</Button>
    </div>
    {rows.map((hit, i) => {
      const origin=sources?.[hit.doc.id]
      const link=origin?.association
      const change = hit.vectorRank == null ? 0 : hit.vectorRank - i - 1
      return <article key={hit.doc.id}>
        <div className="rag-title">
          <b>{i + 1}</b>{hit.doc.name}
          {hybrid && change !== 0 && <Tag color={change > 0 ? 'green' : 'orange'}>
            {change > 0 ? '↑' : '↓'} {Math.abs(change)}
          </Tag>}
        </div>
        <div className="rag-score">
          {hybrid && <span>RRF {hit.rrf.toFixed(5)}</span>}
          <span>{hit.similarity == null ? '向量未召回' : '余弦 ' + hit.similarity.toFixed(4) + (hybrid ? ' · #' + hit.vectorRank : '')}</span>
          {hybrid && <span>BM25 {hit.bmScore == null ? '未命中' : hit.bmScore.toFixed(2) + ' · #' + hit.bmRank}</span>}
        </div>
        {link&&<div>{link.pending&&<Tag>自动入库</Tag>}{link.mode!=='none'&&<>
          <Tag color="gold">{link.mode==='auto'?'自动匹配 · 待核实':'手动关联 · 未核实能力'}</Tag>
          <a href={link.source} target="_blank" rel="noreferrer">{origin?.model} ↗</a>
        </>}</div>}
        <Source doc={hit.doc} />
        {hybrid && hit.bmDoc && <div><small>关键词另命中</small><Source doc={hit.bmDoc} /></div>}
      </article>
    })}
  </section>
}

const capabilityNames: Record<string, string> = {
  'occupancy-status': '人体存在状态', 'motion-detected': '检测到人体移动',
  'no-motion-duration': '无移动持续时间', 'no-one-duration': '无人持续时间',
  illumination: '光照强度', 'electric-power': '实时功率', 'power-consumption': '用电量',
  'double-click': '双击', 'long-press': '长按',
}
const memberCode = (id: string) => id.split('.').pop()!
const capabilityName = (id: string) => capabilityNames[memberCode(id)] ?? memberCode(id)

function DeclarationList({row, result}: {row: GraphHit; result: Result}) {
  const [view, setView] = useState<string>()
  const route = result.graphTrace?.route
  const grouped = new Map<string, GraphHit['edges']>()
  for (const edge of row.edges) {
    const list = grouped.get(edge.capability) ?? []
    list.push(edge)
    grouped.set(edge.capability, list)
  }
  const codes = [...grouped.keys()]
  const matched = new Set(codes.map(memberCode))
  const requested = result.capabilities
  const missing = requested.filter(code => !matched.has(code))
  const preview = requested.length ? requested : [...matched].filter(code => capabilityNames[code]).slice(0, 3)
  const evidence = [...grouped].map(([code, edges]) => <details key={code} className="rag-declaration" open={grouped.size <= 3}>
      <summary>{code}{edges.length > 1 && ' · ' + edges.length + ' 条'}</summary>
      {edges.map(edge => <div key={edge.key} className="rag-edge">
        <small>预览版 {result.graph.version}</small>
        {edge.source && <>
          {edge.source.url.startsWith('https://') && <a href={edge.source.url} target="_blank" rel="noreferrer">起始型号规格 ↗</a>}
          <small>{edge.source.key}</small>
        </>}
        {edge.url.startsWith('https://') && <a href={edge.url} target="_blank" rel="noreferrer">{edge.source ? '关联型号规格' : '规格原文'} ↗</a>}
        <small>{edge.key}</small>
      </div>)}
    </details>)
  const paths = <div className="rag-paths">
    {codes.map(code => <div className="rag-path" key={code}>
      <b>{route === 'related' ? result.graph.model : row.model}</b>
      <span>声明 →</span>
      <div>
        {capabilityName(code)}<small>{code}</small>
      </div>
      {route === 'related' && <><span>← 声明</span><b>{row.model}</b></>}
    </div>)}
  </div>
  return <>
    <div className="rag-score">
      <Tag color={missing.length || !codes.length ? 'orange' : 'green'}>{route === 'model'
        ? grouped.size + ' 项能力 · ' + row.edges.length + ' 条声明'
        : route === 'related' ? '共享 ' + grouped.size + ' 项能力'
        : '能力匹配 ' + (requested.length - missing.length) + ' / ' + requested.length}</Tag>
      {row.hybridRank ? 'Hybrid #' + row.hybridRank : '图谱补充'}
    </div>
    <div className="rag-source">{row.model}
      {row.url?.startsWith('https://') && <a href={row.url} target="_blank" rel="noreferrer">商品来源 ↗</a>}
    </div>
    {!codes.length && !requested.length && <p>该型号暂无已审核的能力声明。</p>}
    {preview.map(code => <div className="rag-match" key={code}>
      <span>{capabilityName(code)}</span>
      {matched.has(code) ? <span>✓ 有规格证据</span> : <span className="rag-unknown">? 未查到声明，支持情况未知</span>}
    </div>)}
    {!!codes.length && <div className="rag-actions">
      <Button type="link" size="small" onClick={() => setView('paths')}>查看关系图谱</Button>
      <Button type="link" size="small" onClick={() => setView('evidence')}>查看原始证据</Button>
    </div>}
    <Drawer title={row.name} size={680} open={!!view} onClose={() => setView(undefined)}>
      <div className="rag-source">{row.model} · {codes.length} 项能力 · {row.edges.length} 条声明</div>
      <Tabs activeKey={view} onChange={setView} items={[
        {key: 'paths', label: '关系图谱', children: paths},
        {key: 'evidence', label: '原始证据', children: evidence},
      ]} />
    </Drawer>
  </>
}

function GraphRanking({result, onTime}: {result: Result; onTime: () => void}) {
  const {graph, timing, graphTrace} = result
  if (!graph) return <section className="rag-panel">请重启管理后台以启用 KG-RAG。</section>
  return <section className="rag-panel">
    <div className="rag-heading">
      <h3>KG-RAG · 知识图谱</h3>
      <Button size="small" type="link" onClick={onTime}>{result.graphTrace?.status === 'skipped' ? '已跳过图查询' : '图查询 ' + (timing.graphMs ?? 0).toFixed(2) + ' ms'} ›</Button>
    </div>
    {graphTrace?.route && <p className="rag-source"><Tag color="cyan">{routes[graphTrace.route]}</Tag>{graph.model} {result.capabilities.map(capabilityName).join('、')}</p>}
    <p className="rag-source">能力声明仅证明接口存在，设备兼容性未知。</p>
    {graph.message && <Alert type="info" showIcon title={graph.message} />}
    {graph.rows?.map((row, i) => <article key={row.id}>
      <div className="rag-title"><b>{i + 1}</b>{row.name}</div>
      <DeclarationList row={row} result={result} />
    </article>)}
  </section>
}

function LightRanking({result, onTime}: {result: Result; onTime: () => void}) {
  const rows = result.light?.rows ?? []
  const ranks = new Map(result.graph?.rows?.map((hit, i) => [hit.id, i + 1]))
  const overlap = rows.filter(row => ranks.has(row.id)).length
  return <section className="rag-panel">
    <div className="rag-heading">
      <h3>LightRAG · 语义图谱</h3>
      {!!rows.length && <Button type="link" size="small" onClick={onTime}>
        含启动与核验 {(result.timing.lightMs ?? 0).toFixed(1)} ms ›
      </Button>}
    </div>
    <p className="rag-source">本地 BGE 按问题检索实体和关系。抽取结果仅供参考，需核对原文。</p>
    {(!result.light || result.light.message) && <Alert type="info" showIcon
      title={result.light?.message ?? '请重启管理后台以启用 LightRAG 对比。'} />}
    {!!rows.length && <div className="rag-score">
      <Tag color="cyan">召回 {rows.length} 款</Tag>
      {result.graph?.rows ? `KG-RAG 召回 ${ranks.size} 款 · 共同命中 ${overlap} 款` : 'KG-RAG 暂无可比较的结果'}
    </div>}
    {rows.map((row, i) => <article key={row.id}>
      <div className="rag-title"><b>{i + 1}</b>{row.name}
        {result.graph?.rows && <Tag color={ranks.has(row.id) ? 'green' : 'default'}>
          {ranks.has(row.id) ? 'KG-RAG #' + ranks.get(row.id) : '仅 LightRAG 命中'}
        </Tag>}
      </div>
      <div className="rag-score">{row.edges.length ? '候选关系' : '命中实体片段，未召回同段关系'}</div>
      {row.edges.map((edge, j) => <div className="rag-edge" key={j}>
        {edge.source} → {edge.keywords} → {edge.target}
      </div>)}
      <details className="rag-declaration">
        <summary>查看命中原文</summary>
        <Source doc={row} />
      </details>
    </article>)}
  </section>
}

type TrialProduct = {id: string; name: string; sku: string; model: string}
type LightJob = {
  trial?: boolean
  details?: {name: string; chunks: number; extract: number; summary: number; ms: number; reused: boolean}[]
  phase: string; snapshot: string; running: boolean; error?: string
  total: number; done: number; reused: number; vectors: number; calls: number; nodes: number; edges: number
}
const phases: Record<string, string> = {
  prepare: '准备独立图谱', insert: '商品分段', extract: 'DeepSeek 抽取', summary: 'DeepSeek 合并摘要',
  embed: '本地 BGE 向量化', save: '保存商品图谱', complete: '图谱已保存',
}

function LightProgress({job}: {job: LightJob}) {
  const complete = !job.running && !job.error && job.phase === 'complete'
  return <section className="rag-panel" aria-live="polite">
    <div className="rag-heading">
      <h3>LightRAG · {job.trial ? '10 款试跑' : '全量建图'}</h3>
      <Tag color={job.error ? 'error' : complete ? 'success' : 'processing'}>
        {job.error ? '失败 · ' : ''}{phases[job.phase]}
      </Tag>
    </div>
    <div className="rag-score">
      <b>已处理 {job.done} / {job.total} 款商品</b>
      <span>复用 {job.reused} 款</span>
      <span>DeepSeek 请求 {job.calls} 次</span>
      <span>BGE 编码 {job.vectors} 条</span>
      <span title={job.snapshot}>快照 {job.snapshot.slice(0, 10)}</span>
    </div>
    <Progress percent={complete ? 100 : Math.min(99, Math.floor(job.done * 100 / job.total))}
      status={job.error ? 'exception' : complete ? 'success' : 'active'} />
    <div className="rag-source">{complete
      ? `已独立保存至 LightRAG ${job.trial ? '试跑图谱' : '本地图谱'}，共 ${job.nodes} 个实体、${job.edges} 条候选关系。${job.trial ? '' : '同一快照下可与 Neo4j 中的 KG-RAG 预览图对比。候选关系尚未发布为业务事实。'}`
      : '逐款分段、抽取实体和关系、向量化并保存。进度按已保存的商品数计算。'}</div>
    {job.trial && <>
      <p className="rag-source">每款商品的请求数为抽取与合并之和。分片可以复用缓存，合并请求计入触发它的商品。试跑图不参与全量对比。</p>
      {!!job.details?.length && <div className="rag-trial">
        <table>
          <thead><tr><th>商品</th><th>分片</th><th>抽取请求</th><th>合并请求</th><th>总请求</th><th>耗时</th></tr></thead>
          <tbody>{job.details.map((item, i) => <tr key={i}>
            <td>{i >= job.done && <Tag color={job.error ? 'error' : 'processing'}>{job.error ? '中断' : '处理中'}</Tag>}
              {item.reused && <Tag>复用</Tag>}{item.name}</td>
            <td>{i >= job.done ? '待统计' : item.chunks}</td>
            <td>{item.extract}</td><td>{item.summary}</td><td><b>{item.extract + item.summary}</b></td>
            <td>{(item.ms / 1000).toFixed(1)} s</td>
          </tr>)}</tbody>
        </table>
      </div>}
    </>}
    {job.error && <Alert showIcon type="error" title={job.error} />}
  </section>
}

function TrialPicker({close, started}: {close: () => void; started: (job: LightJob) => void}) {
  const {data, error} = useData<TrialProduct[]>('rag/light/trial')
  const [selection, setSelection] = useState<string[]>()
  const [sending, setSending] = useState(false)
  const [failure, setFailure] = useState('')
  const ids = selection ?? data?.slice(0, 10).map(row => row.id) ?? []
  async function submit() {
    if (sending || ids.length !== 10) return
    setSending(true)
    try {
      started(await api<LightJob>('rag/light/trial', {ids}))
    } catch (e) {
      setFailure((e as Error).message)
      setSending(false)
    }
  }
  return <Modal open title="LightRAG · 选 10 款试跑" width={660}
    closable={!sending} keyboard={!sending} onCancel={() => !sending && close()}
    confirmLoading={sending} okButtonProps={{disabled: ids.length !== 10}}
    okText="确认试跑并调用 DeepSeek" cancelText="取消" onOk={submit}>
    <p>已选 <b>{ids.length} / 10</b> 款。默认选择前 10 款，移除后可按商品名或型号搜索替换。</p>
    <Select mode="multiple" style={{width:'100%'}} aria-label="选择试跑商品"
      placeholder="搜索商品名或型号" loading={!data && !error} disabled={sending}
      showSearch={{optionFilterProp:'label'}} maxCount={10} allowClear
      value={ids} onChange={setSelection}
      options={data?.map(row => ({value: row.id, label: [row.name, row.sku, row.model].filter(Boolean).join(' · ')}))} />
    <p className="rag-source">仅发送所选商品的名称、型号、规格和商城文本（含 OCR）。每款可能触发多次请求，按用量计费。试跑独立保存，不影响全量索引，同组同版本重跑复用已完成商品。</p>
    {data && data.length < 10 && <Alert type="warning" title="可用商品不足 10 款" />}
    {(failure || error) && <Alert type="error" title={failure || error} />}
  </Modal>
}

export function RagLab() {
  const timing = useRagTiming()
  const [query, setQuery] = useState(examples[0].query)
  const example = examples.find(item => item.query === query.trim())
  const [topK, setTopK] = useState(5)
  const [data, setData] = useState<Result>()
  const [revision, setRevision] = useState(0)
  const status = useData<IndexState>('rag/index', revision)
  const index = status.data?.index
  const queue = status.data?.queue
  const [error, setError] = useState('')
  const [searching, setSearching] = useState(false)
  const [buildMode, setBuildMode] = useState<'local' | 'light'>()
  const building = !!buildMode
  const [notice, setNotice] = useState('')
  const {modal} = App.useApp()
  const [manage, setManage] = useState(false)
  const [light, setLight] = useState(false)
  const [picking, setPicking] = useState(false)
  const [job, setJob] = useState<LightJob>()
  const [progressError, setProgressError] = useState(false)
  useEffect(() => {
    let active = true
    let timer: number
    async function poll() {
      try {
        const current = await api<LightJob>('rag/light')
        if (!active) return
        setJob(current)
        setProgressError(false)
        if (!current.running) return
      } catch {
        if (!active) return
        setProgressError(true)
      }
      timer = window.setTimeout(poll, 1500)
    }
    if (!building) void poll()
    return () => { active = false; clearTimeout(timer) }
  }, [building, picking])
  const busy = searching || building
  function confirmBuild() {
    modal.confirm({
      title: '构建索引并调用 DeepSeek？',
      content: '本次快照的全部商品名称、型号、规格和商城文本（含 OCR）将按需分批发给 DeepSeek，按用量计费。向量化在本地执行。关闭页面后后台仍会继续。',
      okText: '确认构建并抽取', cancelText: '取消', onOk: () => { void build(true) },
    })
  }
  async function build(withLight: boolean) {
    if (busy) return
    setBuildMode(withLight ? 'light' : 'local')
    setData(undefined)
    setError('')
    setNotice('')
    try {
      const result = await api<Pick<Result, 'count' | 'vectors' | 'encoded' | 'snapshot' | 'timing' | 'graph'> & {light?: LightJob}>('rag/index', {light: withLight})
      if (withLight && !result.light) throw Error('后台未启动 LightRAG，请更新并重启管理后台')
      if (result.light) setJob(result.light)
      if (!result.graph) throw Error("请重启管理后台以启用 KG-RAG")
      if (result.graph.message) setError(result.graph.message)
      setNotice(`向量与关键词索引已就绪 · 快照 ${result.snapshot.slice(0, 10)} · ${result.count} 个商品 · 复用 ${result.vectors - result.encoded} 个向量 · 新建 ${result.encoded} 个 · 本地耗时 ${result.timing.serverMs.toFixed(1)} ms（取数 ${result.timing.sqlMs.toFixed(1)} ms，索引服务 ${result.timing.serviceMs.toFixed(1)} ms，图谱 ${(result.timing.graphMs ?? 0).toFixed(1)} ms）${result.graph.message ? "" : " · 已建预览图"}`)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBuildMode(undefined)
      setRevision(v => v + 1)
    }
  }
  function edit(value: string) {
    setQuery(value)
    setError('')
    setData(undefined)
  }
  async function run() {
    if (busy || !query.trim()) return
    setSearching(true)
    setNotice('')
    setData(undefined)
    setError('')
    const start = performance.now()
    try {
      const result = await api<Result>('rag/compare', { query, topK })
      setData(result)
      timing.record(performance.now() - start, topK, result)
    } catch (e) {
      timing.record(performance.now() - start, topK)
      setError((e as Error).message)
    } finally {
      setSearching(false)
      setRevision(v => v + 1)
    }
  }
  return <div className="rag-lab">
    <div className="rag-panel">
      <div className="rag-query">
        <Input size="large" aria-label="检索问题" maxLength={200} allowClear disabled={busy}
          value={query} onChange={e => edit(e.target.value)} onPressEnter={run} placeholder="输入型号、能力或使用需求" />
        <Select size="large" aria-label="返回数量" disabled={busy} value={topK}
          options={[3, 5, 10].map(value => ({value, label: 'Top ' + value}))}
          onChange={value => {setTopK(value); edit(query)}} />
        <Button type="primary" size="large" icon={<SearchOutlined />} loading={searching}
          disabled={building || !query.trim()} onClick={run}>开始对比</Button>
      </div>
      <div className="rag-examples">
        <small>示例</small>
        {examples.map(({query: q}, i) =>
          <Button key={q} size="small" type="text" title={q} aria-pressed={example?.query === q}
            disabled={busy} onClick={() => edit(q)}>{['型号检索', '能力核验', '相似设备'][i]}</Button>)}
        {example && <Button size="small" type="link" onClick={() => modal.info({
          title: example.query, width: 740, content: <ExampleGuide example={example} result={data} />,
        })}>解读示例</Button>}
        <div className="rag-tools">{timing.panel}
          <Button size="small" onClick={() => setManage(true)}>索引管理</Button>
        </div>
      </div>
      {(job?.running || building || job?.error || status.error || progressError) &&
        <Button type="link" size="small" danger={!!(job?.error || status.error || progressError)}
          onClick={() => setManage(true)}>
          {building ? '正在构建本地索引' : job?.running ? `LightRAG 建图中 · ${job.done} / ${job.total} 款` : '查看索引异常'}
        </Button>}
    </div>
    <Drawer title="索引管理" size={760} open={manage} onClose={() => setManage(false)}>
      <div className="rag-management">
        <div className="rag-index rag-meta">
          <b>检索索引</b>
          {status.error ? <Tag color="error">{status.error}</Tag> : !status.data ? '读取中…' : <>
            {index?.count ? <span title={index.snapshot}>快照 {index.snapshot.slice(0, 10)} · {index.count} 个商品 · {index.chunks} 条文本 · {index.vectors} 个向量</span> : <Tag color="orange">暂无可检索商品</Tag>}
            {status.data.busy && <Tag>服务忙</Tag>}
            {queue ? <>
              <Tag color={queue.retrying ? 'orange' : 'cyan'}>自动同步 · 待处理 {queue.pending} · 重试中 {queue.retrying}</Tag>
              {queue.last && <small>最近同步 {date(queue.last.at)} · {queue.last.ms} ms</small>}
            </> : <Tag>手动同步</Tag>}
          </>}
          <Button size="small" disabled={busy} onClick={() => setRevision(v => v + 1)}>刷新状态</Button>
          <Button size="small" loading={buildMode === 'local'} disabled={busy} onClick={() => void build(false)}>仅构建本地索引</Button>
        </div>
        <div className="rag-index rag-meta">
          <b>LightRAG 语义图谱</b>
          <Switch aria-label="DeepSeek 抽取" checked={light} onChange={setLight} disabled={busy || job?.running} />
          <span>DeepSeek 抽取</span>
          <Button type="primary" size="small" disabled={busy || !light || job?.running}
            onClick={() => setPicking(true)}>选 10 款试跑</Button>
          <Button size="small" loading={buildMode === 'light'}
            disabled={busy || !light || job?.running} onClick={confirmBuild}>全量构建 LightRAG</Button>
          <span>{job?.running ? '正在建图' : light ? '试跑和全量建图均按用量计费。' : '打开开关后可手动建图，按用量计费。'}「开始对比」仅在本地查询。</span>
        </div>
        {buildMode === 'light' && <Alert type="info" showIcon title="正在构建本地索引，完成后启动 LightRAG 建图…" />}
        {!building && job?.total ? <LightProgress job={job} /> : null}
        {progressError && <Alert type="warning" showIcon title="暂时无法读取 LightRAG 进度，正在重试。请勿重复发起抽取。" />}
        {notice && <Alert type="success" showIcon title={notice} />}
        {error && <Alert type="error" showIcon title={error} />}
      </div>
    </Drawer>
    {picking && <TrialPicker close={() => setPicking(false)} started={current => {
      setPicking(false)
      setJob(current)
      setError('')
      setNotice('')
    }} />}
    {error && !manage && <Alert type="error" showIcon title={error} />}
    <div className="rag-meta">
      <Tag color="cyan">采集实验预览</Tag>
      {data && <span title={data.snapshot}>结果快照 {data.snapshot.slice(0, 10)} · {data.model}</span>}
      <small>{!index?.count && "首次使用请先构建本地索引。"}排名不能证明兼容性或自动化支持。</small>
    </div>
    {searching && <Alert type="info" showIcon title="正在检索并核对证据…" />}
    {data && <div className="rag-grid">
      <GraphRanking result={data} onTime={() => timing.showLatest('graph')} />
      <LightRanking result={data} onTime={() => timing.showLatest('light')} />
      <Ranking sources={data.sources} onTime={() => timing.showLatest('vector')} rows={data.vector} hybrid={false} time={'向量检索 ' + data.vectorMs + ' ms'} />
      <Ranking sources={data.sources} onTime={() => timing.showLatest('hybrid')} rows={data.hybrid} hybrid time={'复用向量，另耗 ' + data.extraMs + ' ms'} />
    </div>}
    <small>图谱支持精确型号、能力核验和关联扩展。在「原始证据」中展开能力查看各通道声明。向量与 BM25 各召回最多 50 个商品。Hybrid 将向量和 BM25 名次按 1 / (60 + 名次) 相加，箭头表示相对纯向量的排名变化。</small>
  </div>
}
