import { useEffect, useState } from 'react'
import { Alert, App, Dropdown, Checkbox, Segmented, Modal, Progress, Switch, Button, Drawer, Input, Tabs, Select, Tag } from 'antd'
import { DownOutlined, SearchOutlined } from '@ant-design/icons'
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
type Release = {release_id: number; graph_status: string; is_current: boolean; devices: number}
type GraphHit = {
  sku?: string
  id: string; name: string; model: string; hybridRank: number | null
  url?: string
  edges: { capability: string; key: string; url: string; source?: { key: string; url: string } }[]
}
type Result = TimedResult & {
  release?: number
  sources?:Record<string,{model:string,sku?:string,association?:{mode:string,source?:string,pending:boolean}}>
  light?: { message?: string; rows?: (Evidence & {model?: string; edges: {source: string; target: string; keywords: string}[]})[] }
  graph: { model?: string; message?: string; version?: string; rows?: GraphHit[] }
  capabilities: string[]
  count: number; chunks: number
  vectorMs: number; extraMs: number; vector: Hit[]; hybrid: Hit[]
}
type IndexState = {
  release?: number
  index: Pick<Result, 'count' | 'vectors' | 'snapshot' | 'chunks'> | null
  busy: boolean
  queue: { pending: number; retrying: number; last: { at: string; ms: number } | null } | null
}
const examples = [
  {
    label: 'Hybrid · 查型号',
    query: 'XMQBKG05LM 支持双击吗？',
    sku: 'XMQBKG05LM',
    guide: '向量检索会找到许多提到双击的开关。BM25 还能匹配完整型号，观察融合后目标商品的名次变化。',
    check: '点开目标商品核对型号和双击事件。系列商品页可能涵盖多款开关，仅凭排名无法确认支持双击。',
  },
  {
    label: 'KG-RAG · 找相似设备',
    query: '我已有 xiaomi.switch.pro3，想再买个开关，哪款和它的功能最相似？',
    guide: 'Hybrid 可能找回已有的开关。KG-RAG 排除原型号，按两款设备规格中共有的能力数量排序。',
    check: '点开首位商品，对照两款开关的能力和规格来源。安装条件和兼容性仍需单独核实。',
  },
  {
    scene: true,
    label: 'LightRAG · 找联动设备',
    query: '晚上回家开门自动亮灯，不用摸黑找开关，有哪些设备可以联动？',
    guide: '把需求拆成感知开门、判断光线和执行亮灯。LightRAG 沿实体和关系查找原文，看看它找到了哪些不同角色的设备。',
    check: '点开商品查看候选关系和原文，核对触发条件、灯具和网关要求。同一场景下的候选设备未必能直接联动。',
  },
]
const capabilityExample = {
  label: '能力核验',
  query: 'xiaomi.switch.pro3 支持双击吗',
  guide: 'KG-RAG 先限定 xiaomi.switch.pro3，再查双击事件。对比 Hybrid 是否还返回了其他型号。',
  check: '点开商品核对事件所在的按键通道。多条声明可能来自不同通道，缺少声明时只能判为未知。',
}

function ExampleResult({example, result}: {example: typeof examples[number]; result: Result}) {
  const {sku} = example
  if (sku) {
    const index = result.hybrid.findIndex(({doc}) => doc.sku === sku || (!doc.sku && !doc.detail && doc.text.split(/\s+/).includes(sku)))
    const hit = result.hybrid[index]
    if (!hit) return <>本次 Hybrid 返回的商品中未找到型号 {sku}。</>
    return <>{sku} · {[hit.vectorRank && '向量第 ' + hit.vectorRank + ' 名',
      hit.bmRank && 'BM25 第 ' + hit.bmRank + ' 名', 'Hybrid 第 ' + (index + 1) + ' 名'].filter(Boolean).join('、')}。</>
  }
  if (example.scene) {
    const rows = result.light?.rows
    if (!rows?.length) return <>{result.light?.message || '本次没有 LightRAG 候选商品。'}</>
    return <>LightRAG 找到 {rows.length} 款候选商品，按排名展示前 {Math.min(rows.length, 3)} 款：{rows.slice(0, 3).map(row => row.name).join('、')}。</>
  }
  const top = result.graph?.rows?.[0]
  const route = result.graphTrace?.route
  if (top && route === 'related' && Number(result.graph.version) > 0) return <>正式版 V{result.graph.version} 中，首位 {top.model} 与原型号共享 {top.edges.length} 项能力。</>
  if (top && route === 'related') return <>首位 {top.model} 与原型号共享 {top.edges.length} 项能力，
    {top.hybridRank ? '在 Hybrid 排第 ' + top.hybridRank + ' 名' : '未出现在本次 Hybrid 结果中'}。</>
  if (top && route === 'combined') {
    const count = top.edges.filter(edge => memberCode(edge.capability) === 'double-click').length
    if (count) return <>{top.model} 查到 {count} 条双击事件声明。</>
  }
  return <>{result.graph?.message || '本次没有足够的图谱证据。'}</>
}

function ExampleGuide({example, result}: {example: typeof examples[number]; result?: Result}) {
  return <div className="rag-guide">
    <div>
      <b>{example.label}</b>
      <p>{example.guide}</p>
    </div>
    <div>
      <b>{result ? '本次结果' : '如何核实'}</b>
      {result && <p><ExampleResult example={example} result={result} /></p>}
      <small>{example.check}</small>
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

function ScoreDetails({hit, hybrid, sources}: {hit: Hit; hybrid: boolean; sources: Result['sources']}) {
  const origin = sources?.[hit.doc.id]
  const link = origin?.association
  return <>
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
  </>
}

const capabilityNames: Record<string, string> = {
  'occupancy-status': '人体存在状态', 'motion-detected': '检测到人体移动',
  'no-motion-duration': '无移动持续时间', 'no-one-duration': '无人持续时间',
  illumination: '光照强度', 'electric-power': '实时功率', 'power-consumption': '用电量',
  'double-click': '双击', 'long-press': '长按',
}
const memberCode = (id: string) => id.split('.').pop()!
const capabilityName = (id: string) => capabilityNames[memberCode(id)] ?? memberCode(id)

function sourceLabel(result: Result) {
  return Number(result.graph?.version) > 0
    ? '正式版 V' + result.graph.version
    : '采集预览 · ' + result.snapshot.slice(0, 10)
}

function DeclarationList({row, result}: {row: GraphHit; result: Result}) {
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
        <small>{sourceLabel(result)}</small>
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
      {Number(result.graph.version) > 0 ? sourceLabel(result) : row.hybridRank ? 'Hybrid #' + row.hybridRank : '图谱补充'}
    </div>
    <div className="rag-source">{row.model}
      {row.url?.startsWith('https://') && <a href={row.url} target="_blank" rel="noreferrer">商品来源 ↗</a>}
    </div>
    {!codes.length && !requested.length && <p>该型号暂无可用的能力声明。</p>}
    {preview.map(code => <div className="rag-match" key={code}>
      <span>{capabilityName(code)}</span>
      {matched.has(code) ? <span>✓ 有规格证据</span> : <span className="rag-unknown">? 未查到声明，支持情况未知</span>}
    </div>)}
    {!!codes.length && <Tabs items={[
      {key: 'paths', label: '关系图谱', children: paths},
      {key: 'evidence', label: '原始证据', children: evidence},
    ]} />}
  </>
}

const methods = {vector: 'Vector', hybrid: 'Hybrid', graph: 'KG-RAG', light: 'LightRAG'}
const hybridCaption = '(Vector+BM25+RRF)'
type Method = keyof typeof methods
const methodKeys = Object.keys(methods) as Method[]
type Card = {id: string; name: string; models: string; metric: string; detail: React.ReactNode}
type Column = {key: Method; caption: string; time: string; info?: string; cards: Card[]}

function resultColumns(result: Result): Column[] {
  const {graph, graphTrace, light, timing} = result
  const published = Number(graph?.version) > 0
  const kg = graph?.rows ?? []
  const semantic = light?.rows ?? []
  const ranks = new Map(kg.map((row, i) => [row.id, i + 1]))
  const overlap = semantic.filter(row => ranks.has(row.id)).length
  function models(row: {id: string; sku?: string; model?: string}, released = false) {
    const source = released ? undefined : result.sources?.[row.id]
    const sku = source?.sku || row.sku
    const model = source?.model || row.model
    // The catalog uses a numeric goods ID when no MIoT model is linked.
    const miot = model && !/^\d+$/.test(model) && model !== sku ? model : undefined
    return [sku, miot].filter(Boolean).join(' · ') || '未知'
  }
  const ranked = (hits: Hit[], hybrid: boolean) => hits.map((hit, i) => {
    const change = hit.vectorRank == null ? 0 : hit.vectorRank - i - 1
    const movement = !change ? '' : (change > 0 ? ' · ↑' : ' · ↓') + Math.abs(change)
    return {
      id: hit.doc.id, name: hit.doc.name, models: models(hit.doc),
      metric: hybrid ? 'RRF ' + hit.rrf.toFixed(5) + movement : '余弦 ' + (hit.similarity?.toFixed(4) ?? '未知'),
      detail: <ScoreDetails hit={hit} hybrid={hybrid} sources={result.sources} />,
    }
  })
  return [
    {key: 'vector', caption: '纯向量', time: result.vectorMs + ' ms', cards: ranked(result.vector, false)},
    {key: 'hybrid', caption: hybridCaption, time: '增量 ' + result.extraMs + ' ms', cards: ranked(result.hybrid, true)},
    {
      key: 'graph', caption: graphTrace?.route ? routes[graphTrace.route] : '结构化图谱',
      time: graphTrace?.status === 'skipped' ? '跳过查询' : (timing.graphMs ?? 0).toFixed(1) + ' ms',
      info: graph ? graph.message : '请重启管理后台以启用 KG-RAG。',
      cards: kg.map(row => ({
        id: row.id, name: row.name, models: models(row, published),
        metric: published ? row.edges.length + ' 条声明' : ({auto: '自动关联 · ', manual: '手动关联 · '}[result.sources?.[row.id]?.association?.mode ?? ''] ?? '') + row.edges.length + ' 条声明 · ' + (row.hybridRank ? 'Hybrid #' + row.hybridRank : '图谱补充'),
        detail: <>
          <p className="rag-source">{graph.model} {result.capabilities.map(capabilityName).join('、')} · 能力声明仅证明接口存在，设备兼容性未知。</p>
          <DeclarationList row={row} result={result} />
        </>,
      })),
    },
    {
      key: 'light', caption: '语义图谱', time: '含启动 ' + (timing.lightMs ?? 0).toFixed(1) + ' ms',
      info: light ? light.message : '请重启管理后台以启用 LightRAG 对比。',
      cards: semantic.map(row => ({
        id: row.id, name: row.name, models: models(row),
        metric: (row.edges.length ? row.edges.length + ' 条候选关系' : '实体片段') +
          (ranks.has(row.id) ? ' · KG #' + ranks.get(row.id) : kg.length ? ' · KG 未命中' : ''),
        detail: <>
          <p className="rag-source">本地 BGE 检索实体和关系。候选关系需核对原文。
            {graph?.rows && ` 与 KG-RAG 共同命中 ${overlap} 款。`}</p>
          {row.edges.map((edge, j) => <div className="rag-edge" key={j}>
            {edge.source} → {edge.keywords} → {edge.target}
          </div>)}
          <h4>命中原文</h4>
          <Source doc={row} />
        </>,
      })),
    },
  ]
}

type Selection = {method: Method; card: Card}

function RankMatrix({columns, select, result}: {result: Result; columns: Column[]; select: (value: Selection) => void}) {
  type Product = {id: string; name: string; best: number; ranks: Map<Method, number>}
  const products = new Map<string, Product>()
  for (const {key, cards} of columns) {
    cards.forEach(({id, name}, i) => {
      const row = products.get(id) ?? {id, name, best: i + 1, ranks: new Map<Method, number>()}
      row.best = Math.min(row.best, i + 1)
      row.ranks.set(key, i + 1)
      products.set(id, row)
    })
  }
  const rows = [...products.values()].sort((a, b) => a.best - b.best || b.ranks.size - a.ranks.size)
  return <section className="rag-panel rag-matrix">
    {columns.map(column => column.info && <p key={column.key} className="rag-source">
      {methods[column.key]} · {column.info}
    </p>)}
    <div className="rag-matrix-scroll">
      <table aria-label="商品排名矩阵">
        <thead><tr>
          <th scope="col">商品 · {rows.length} 款</th>
          {columns.map(({key}) => <th scope="col" key={key}>{methods[key]}<br/><small>{sourceLabel(result)}</small></th>)}
        </tr></thead>
        <tbody>{rows.map(row => <tr key={row.id}>
          <th scope="row">{row.name}</th>
          {columns.map(({key, cards}) => {
            const rank = row.ranks.get(key)
            return <td key={key}>{rank
              ? <button data-rank={rank} aria-label={row.name + ' · ' + methods[key] + ' 第 ' + rank + ' 名'}
                  title={cards[rank - 1].metric + ' · 查看证据'}
                  onClick={() => select({method: key, card: cards[rank - 1]})}>{rank}</button>
              : <span aria-label="未出现在本次结果">--</span>}</td>
          })}
        </tr>)}</tbody>
      </table>
    </div>
    <small>按所选列中的最佳名次排列，同名次优先展示命中列数多的商品。点击名次查看证据，双短线表示本次结果中未出现。</small>
  </section>
}

function Results({result, visible, matrix, onTime}: {matrix: boolean; result: Result; visible: Method[]; onTime: (key: Method) => void}) {
  const [selected, select] = useState<Selection>()
  const columns = resultColumns(result).filter(column => visible.includes(column.key))
  const [active, setActive] = useState<string>()
  return <>
    {matrix ? <RankMatrix result={result} columns={columns} select={select} /> : <div className="rag-grid" data-columns={columns.length}>
      {columns.map(({key, caption, time, info, cards}) => <section key={key} className="rag-panel">
        <div className="rag-heading">
          <h3>{methods[key]}{key === 'hybrid' && <> <small>{caption}</small></>}</h3>
          {key !== 'hybrid' && <small>{caption}</small>}
        </div>
        <div className="rag-heading">
          <Tag color={Number(result.graph.version) > 0 ? 'cyan' : undefined}>{sourceLabel(result)}</Tag>
        </div>
        <div className="rag-heading">
          <small>命中 {cards.length} 款</small>
          <Button type="link" size="small" onClick={() => onTime(key)}>{time} ›</Button>
        </div>
        {(info || !cards.length) && <p className="rag-source">{info || '暂无命中商品'}</p>}
        {cards.map((card, i) => <button key={card.id} className="rag-card"
          data-active={active === card.id} onMouseEnter={() => setActive(card.id)} onMouseLeave={() => setActive(undefined)}
          onFocus={() => setActive(card.id)} onBlur={() => setActive(undefined)}
          title={card.name + ' · 查看证据'}
          onClick={() => select({method: key, card})}>
          <b>{i + 1}</b><strong>{card.name}</strong>
          <span className="rag-model">型号 {card.models}</span>
          <span>{card.metric}</span>
        </button>)}
      </section>)}
    </div>}
    <Drawer title={selected && <>
      {methods[selected.method]}{selected.method === 'hybrid' && ' ' + hybridCaption} · {sourceLabel(result)} · {selected.card.name}
    </>} size={680}
      open={!!selected} onClose={() => select(undefined)}>
      {selected?.card.detail}
    </Drawer>
  </>
}

type TrialProduct = {id: string; name: string; sku: string; model: string}
export type LightJob = {
  elapsedMs?: number
  trial?: boolean
  base?: string
  removed: number; removals: number; restored: number; cached: number; retries: number
  current?: {name: string; operation: string; chunks: number; extract: number; summary: number; vectors: number; ms: number}
  details?: {name: string; chunks: number; extract: number; summary: number; ms: number; reused: boolean}[]
  phase: string; snapshot: string; running: boolean; error?: string
  total: number; done: number; reused: number; vectors: number; calls: number; nodes: number; edges: number
}
const phases: Record<string, string> = {
  prepare: '准备独立图谱', remove: '移除过期证据', insert: '商品分段', extract: 'DeepSeek 抽取', summary: 'DeepSeek 合并摘要',
  checkpoint: '保存断点', retry: '等待重试 DeepSeek', embed: '本地 BGE 向量化', save: '保存商品图谱', complete: '图谱已保存',
}

function lightCount(job: LightJob) {
  return job.removed < job.removals
    ? `已清理旧证据 ${job.removed} / ${job.removals} 款`
    : `已处理 ${job.done} / ${job.total} 款商品`
}

function LightDuration({job}: {job: LightJob}) {
  // A worker already running during the upgrade has no server-side timer.
  const legacy = job.elapsedMs == null && job.snapshot === import.meta.env.VITE_LIGHT_SNAPSHOT
  const start = legacy ? Number(import.meta.env.VITE_LIGHT_START_MS) : 0
  const [sample, setSample] = useState(() => performance.now())
  const [now, setNow] = useState(sample)
  useEffect(() => {
    const received = performance.now()
    setSample(received)
    setNow(received)
  }, [job])
  useEffect(() => {
    if (!job.running) return
    const timer = window.setInterval(() => setNow(performance.now()), 1000)
    return () => clearInterval(timer)
  }, [job.running])
  const [stopped, setStopped] = useState<number>()
  useEffect(() => {
    if (!start || job.running) return
    const key = 'light-finished-' + start
    let end = Date.now()
    try {
      end = Number(localStorage.getItem(key)) || end
      localStorage.setItem(key, String(end))
    } catch { /* Storage is optional. */ }
    setStopped(end)
  }, [start, job.running])
  if (job.elapsedMs == null && !start) return null
  const ms = job.elapsedMs == null ? (job.running ? Date.now() : stopped ?? Date.now()) - start
    : job.elapsedMs + (job.running ? now - sample : 0)
  const seconds = Math.floor(Math.max(0, ms) / 1000)
  const clock = [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60]
    .map(n => String(n).padStart(2, '0')).join(':')
  return <b aria-live="off" title={legacy ? '按本次建图进程启动时间估算' : '从本次建图开始计时，包含准备、重试与保存'}>总耗时 {legacy && '约 '}{clock}</b>
}

export function LightProgress({job}: {job: LightJob}) {
  const item = job.current
  const cleaning = item?.operation === 'remove'
  const complete = !job.running && !job.error && job.phase === 'complete'
  return <section className="rag-panel" aria-live="polite">
    <div className="rag-heading">
      <h3>LightRAG · {job.trial ? '10 款试跑' : job.base ? '增量更新' : '全量建图'}</h3>
      <Tag color={job.error ? 'error' : complete ? 'success' : 'processing'}>
        {job.error ? '失败 · ' : ''}{phases[job.phase]}
      </Tag>
    </div>
    <div className="rag-score">
      <b>{lightCount(job)}</b>
      <LightDuration job={job}/>
      <span>复用 {job.reused} 款</span>
      {job.restored > 0 && <span>断点恢复 {job.restored} 款</span>}
      {job.cached > 0 && <span>复用响应 {job.cached} 次</span>}
      <span>本次 DeepSeek 请求 {job.calls} 次{job.retries > 0 && `（含重试 ${job.retries} 次）`}</span>
      <span>BGE 编码 {job.vectors} 条</span>
      <span title={job.snapshot}>快照 {job.snapshot.slice(0, 10)}</span>
    </div>
    <Progress percent={complete ? 100 : Math.min(99, Math.floor((job.done + job.removed) * 100 / (job.total + job.removals)))}
      status={job.error ? 'exception' : complete ? 'success' : 'active'} />
    <div className="rag-source">{complete
      ? `已独立保存至 LightRAG ${job.trial ? '试跑图谱' : '本地图谱'}，共 ${job.nodes} 个实体、${job.edges} 条候选关系。${job.trial ? '' : '可在对应数据源下开始对比。候选关系尚未发布为业务事实。'}`
      : job.removed < job.removals ? '先逐款清理旧证据。重建共享实体和关系时也会调用 DeepSeek 合并摘要。'
      : '逐款分段、抽取实体和关系、向量化并保存。进度按清理和商品处理的总步数计算。'}</div>
    {item && (job.running || job.error) && <div className="rag-current">
      <div className="rag-score">
        <Tag color={job.error ? 'error' : 'processing'}>{job.error ? '中断' : '处理中'}</Tag>
        <b>{item.name}</b>
      </div>
      <div className="rag-source">
        {cleaning ? '清理旧证据' : '写入商品'}{!['remove', 'insert'].includes(job.phase) && ' · ' + phases[job.phase]}
        {!cleaning && ` · 约 ${item.chunks} 个分片`}
      </div>
      <div className="rag-score">
        <span>抽取 {item.extract} 次</span><span>合并 {item.summary} 次</span>
        <b>本款请求 {item.extract + item.summary} 次</b>
        <span>BGE 编码 {item.vectors} 条</span><span>耗时 {(item.ms / 1000).toFixed(1)} 秒</span>
      </div>
    </div>}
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

type DeltaPlan = {message: string} | {
  full?: boolean; fullEstimate: number; base: string; snapshot: string; signature: string; reused: number; total: number; estimate: number
  removed: number; removals: number; inserted: number
  changes: {id: string; kind: string; name: string; chunks: number}[]
}

function DeltaSummary({release, revision, running}: {release: number; revision: number; running?: boolean}) {
  const {data, error} = useData<DeltaPlan>('rag/light/incremental?release=' + release, revision)
  if (error) return <span role="status">商品变化暂不可用。{error}</span>
  if (!data) return <span>正在比对商品与本地图谱…</span>
  if ('message' in data) return <span>商品变化 · {data.message}</span>

  const added = data.changes.filter(item => item.kind === '新增').length
  const removed = data.changes.filter(item => item.kind === '移除').length
  const changed = data.changes.length
  const total = data.total + removed
  if (!changed) return <span>商品无变化，无需更新图谱。</span>
  const incremental = changed * 100 < total * 15
  const percent = (100 * changed / total).toFixed(1)
  const rate = percent === '15.0' && incremental ? '略低于 15%' : percent + '%'
  return <div className="rag-delta">
    <div className="rag-meta">
      <strong>商品变化 · {changed} / {total} 款（{rate}）</strong>
      <span>未变 {data.reused} · 新增 {added} · 更新 {changed - added - removed} · 移除 {removed}</span>
    </div>
    <div>
      <Tag color={incremental ? 'cyan' : 'orange'}>{incremental ? '建议增量构建' : '建议全量构建'}</Tag>
      仅变化率低于 15% 时推荐增量。{removed > 0 && '对比总数含已移除商品。'}
      {running && '当前任务继续运行。'}
    </div>
  </div>
}

export function DeltaPreview({release, close, started, light, setLight, automatic}: {
  automatic?: boolean
  release: number
  close: () => void; started: (job: LightJob) => void; light: boolean; setLight: (value: boolean) => void
}) {
  const [full, setFull] = useState(false)
  const path = 'rag/light/incremental?release=' + release + (automatic ? '&mode=' + (full ? 'full' : 'auto') : '')
  const {data, error} = useData<DeltaPlan>(path)
  const plan = data && 'signature' in data ? data : undefined
  const [sending, setSending] = useState(false)
  const [failure, setFailure] = useState('')
  async function submit() {
    if (!light || sending || !plan || failure) return
    setSending(true)
    try {
      started(await api<LightJob>(path, {signature: plan.signature}))
    } catch (e) {
      setFailure((e as Error).message)
      setSending(false)
    }
  }
  const resume = plan && (plan.removed > 0 || plan.inserted > 0)
  return <Modal open style={automatic ? {top:24} : undefined} title={automatic ? `V${release} · LightRAG 构建预览` : 'LightRAG 增量构建预览'} width={650} onCancel={() => !sending && close()} onOk={submit}
    okText={plan?.full ? '确认付费并全量构建' : resume ? '确认付费并继续' : '确认付费并增量构建'} cancelText="关闭" confirmLoading={sending} closable={!sending}
    cancelButtonProps={{disabled: sending}} okButtonProps={{disabled: !plan || !light || !!failure}}>
    {automatic && <Segmented disabled={sending} value={full ? 'full' : 'auto'} options={[{label:'优先复用',value:'auto'},{label:'全量构建',value:'full'}]}
      onChange={v => {setFull(v === 'full'); setLight(false); setFailure('')}}/>}
    {!data && !error && <p>正在比对商品和已完成的本地图谱…</p>}
    {data && 'message' in data && <Alert type="info" showIcon title={data.message}/>}
    {plan && <>
      <p>{plan.full ? <Tag color="blue">全量构建</Tag> : <Tag color="cyan">增量构建</Tag>}
        {plan.full && !full && '没有匹配的原文，已预估全量构建。'}
        {plan.base && <>基线 {plan.base.slice(0,10)} → </>}目标 {plan.snapshot.slice(0,10)}</p>
      <p>共 {plan.total} 款，复用 <b>{plan.reused}</b> 款，待写入 <b>{plan.total-plan.reused-plan.inserted}</b> 款。</p>
      {resume && <Alert type="info" showIcon title="已找到匹配的断点"
        description={`已清理旧证据 ${plan.removed} / ${plan.removals} 款，已写入 ${plan.inserted} 款。确认后从上次未完成的步骤继续。`} />}
      {!plan.full && <p>全量约 {plan.fullEstimate.toLocaleString()} 个分片，当前方案约 {plan.estimate.toLocaleString()} 个。
        需从副本移除 {plan.changes.filter(item => item.kind === '移除').length} 款范围外商品。旧图谱保留。</p>}
      <p>本次快照的全部变更</p>
      <div style={{maxHeight: 'min(28vh, 220px)', marginBottom:12, overflow: 'auto'}}>
        {plan.changes.map(item => <div key={item.id} style={{padding:'8px 0', borderTop:'1px solid #e7edf3', overflowWrap:'anywhere'}}>
          <Tag color={item.kind === '移除' ? 'orange' : 'cyan'}>{item.kind}</Tag>
          {item.name}{item.chunks > 0 && <small> · 约 {item.chunks} 个分片</small>}
        </div>)}
      </div>

      <Alert type="warning" showIcon title={`预计抽取约 ${plan.estimate.toLocaleString()} 个分片，按用量计费`}
        description="变更商品的名称、型号、规格、商城文本（含 OCR）及相关共享实体摘要可能发送给 DeepSeek。增量构建遇网络异常时每个请求最多自动重试 2 次。重试和合并摘要可能额外计费。"/>
      <p><Switch aria-label="允许 DeepSeek 抽取" checked={light} onChange={setLight} disabled={sending}/>　DeepSeek 抽取</p>
    </>}
    {(failure || error) && <Alert type="error" showIcon title={failure || error}/>}
  </Modal>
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
  const releases = useData<Release[]>('releases')
  const ready = releases.data?.filter(r => r.graph_status === 'ready') ?? []
  const [selection, setSelection] = useState<number>()
  const graphVersion = selection ?? ready[0]?.release_id ?? 0
  const loadingVersions = !releases.data && !releases.error
  const [query, setQuery] = useState(examples[0].query)
  const example = [...examples, capabilityExample].find(item => item.query === query.trim())
  const [matrix, setMatrix] = useState(false)
  const [visible, setVisible] = useState(methodKeys)
  const [topK, setTopK] = useState(10)
  const [data, setData] = useState<Result>()
  const [revision, setRevision] = useState(0)
  const status = useData<IndexState>(loadingVersions ? '' : 'rag/index?release=' + graphVersion, revision)
  const releaseMismatch = !!status.data && (status.data.release ?? 0) !== graphVersion
  const index = releaseMismatch ? undefined : status.data?.index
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
  const [previewing, setPreviewing] = useState(false)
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
  }, [building, picking, previewing])
  const busy = searching || building || releaseMismatch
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
      const result = await api<Pick<Result, 'count' | 'vectors' | 'encoded' | 'snapshot' | 'timing' | 'graph'> & {light?: LightJob}>('rag/index', {light: withLight, graphVersion})
      if (withLight && !result.light) throw Error('后台未启动 LightRAG，请更新并重启管理后台')
      if (result.light) setJob(result.light)
      if (!result.graph) throw Error("请重启管理后台以启用 KG-RAG")
      if (result.graph.message) setError(result.graph.message)
      setNotice(`向量与关键词索引已就绪 · 快照 ${result.snapshot.slice(0, 10)} · ${result.count} 个商品 · 复用 ${result.vectors - result.encoded} 个向量 · 新建 ${result.encoded} 个 · 本地耗时 ${result.timing.serverMs.toFixed(1)} ms（取数 ${result.timing.sqlMs.toFixed(1)} ms，索引服务 ${result.timing.serviceMs.toFixed(1)} ms，图谱 ${(result.timing.graphMs ?? 0).toFixed(1)} ms）${result.graph.message || graphVersion ? "" : " · 已建预览图"}`)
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
    if (busy || loadingVersions || !query.trim()) return
    setSearching(true)
    setNotice('')
    setData(undefined)
    setError('')
    const start = performance.now()
    try {
      const result = await api<Result>('rag/compare', { query, topK, graphVersion })
      if ((result.release ?? 0) !== graphVersion || (graphVersion > 0 && Number(result.graph?.version) !== graphVersion)) {
        throw Error('返回的检索版本与所选版本不一致，请刷新并检查后台。')
      }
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
      <div className="rag-meta rag-sources">
        <label htmlFor="rag-version">四路数据源</label>
        <Select id="rag-version" value={loadingVersions ? undefined : graphVersion} loading={loadingVersions}
          disabled={building || searching || loadingVersions} placeholder="读取版本…" style={{width: 244, maxWidth: '100%'}}
          onChange={value => {setSelection(value); setNotice(''); setLight(false); edit(query)}}
          options={[
            ...ready.map(r => ({value:r.release_id, label:'正式版 V' + r.release_id + (r.is_current ? '（当前）' : '（历史）') + ' · ' + r.devices + ' 款'})),
            {value:0, label:'采集预览'},
          ]} />
        <span>{graphVersion ? '四种检索均使用正式版 V' + graphVersion : '四种检索均使用采集预览'}
          {(data || index) && ' · ' + (data?.count ?? index?.count) + ' 款'}</span>
      </div>
      {releaseMismatch && <Alert type="error" title="后台未切换到所选版本，请更新并重启管理后台。"/>}
      {graphVersion > 0 && status.data && !releaseMismatch && !index && !building && <Alert type="info" title={`V${graphVersion} 尚未构建本地索引`} action={<Button size="small" onClick={() => setManage(true)}>索引与图谱管理</Button>} />}
      {releases.error && <Alert type="warning" title="发布版本读取失败，当前仅可使用采集预览。"/>}
      <div className="rag-query">
        <Input size="large" aria-label="检索问题" maxLength={200} allowClear disabled={busy}
          value={query} onChange={e => edit(e.target.value)} onPressEnter={run} placeholder="输入型号、能力或使用需求" />
        <Select size="large" aria-label="返回数量" disabled={busy} value={topK}
          options={[3, 5, 10].map(value => ({value, label: 'Top ' + value}))}
          onChange={value => {setTopK(value); edit(query)}} />
        <Button type="primary" size="large" icon={<SearchOutlined />} loading={searching}
          disabled={building || releaseMismatch || loadingVersions || !query.trim()} onClick={run}>开始对比</Button>
      </div>
      <div className="rag-examples">
        <small>示例</small>
        {examples.map(({query: q, label}) =>
          <Button key={q} size="small" type="text" title={q} aria-pressed={example?.query === q}
            disabled={busy} onClick={() => edit(q)}>{label}</Button>)}
        <Dropdown disabled={busy} trigger={['click']} menu={{
          items: [{key: 'capability', label: capabilityExample.label}],
          onClick: () => edit(capabilityExample.query),
        }}>
          <Button size="small" type="text" disabled={busy} aria-pressed={example === capabilityExample}>
            {example === capabilityExample ? capabilityExample.label : '更多示例'} <DownOutlined aria-hidden="true" />
          </Button>
        </Dropdown>
        {example && <Button size="small" type="link" onClick={() => modal.info({
          title: example.query, width: 740, content: <ExampleGuide example={example} result={data} />,
        })}>解读示例</Button>}
        <div className="rag-tools">{timing.panel}
          <Button size="small" disabled={loadingVersions} onClick={() => setManage(true)}>索引与图谱管理</Button>
        </div>
      </div>
      {(job?.running || building || job?.error || status.error || progressError) &&
        <Button type="link" size="small" danger={!!(job?.error || status.error || progressError)}
          onClick={() => setManage(true)}>
          {building ? '正在构建本地索引' : job?.running ? `LightRAG · ${lightCount(job)}` : '查看索引异常'}
        </Button>}
    </div>
    <Drawer title={'索引与图谱管理 · ' + (graphVersion ? '正式版 V' + graphVersion : '采集预览')} size={760} open={manage} onClose={() => setManage(false)}>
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
          <Button type="primary" size="small" disabled={busy || job?.running}
            onClick={() => setPreviewing(true)}>增量构建 LightRAG</Button>
          {!graphVersion && <Button size="small" disabled={busy || !light || job?.running}
            onClick={() => setPicking(true)}>选 10 款试跑</Button>}
          <Button size="small" loading={buildMode === 'light'}
            disabled={busy || !light || job?.running} onClick={confirmBuild}>全量构建 LightRAG</Button>
          <span>{job?.running ? '正在建图。' : '增量预览免费，确认抽取后按用量计费。'}「开始对比」仅在本地查询。</span>
          {manage && !building && <DeltaSummary release={graphVersion} key={job?.running ? 'running' : 'idle'} revision={revision} running={job?.running} />}
        </div>
        {buildMode === 'light' && <Alert type="info" showIcon title="正在构建本地索引，完成后启动 LightRAG 建图…" />}
        {!building && job?.total ? <LightProgress job={job} /> : null}
        {progressError && <Alert type="warning" showIcon title="暂时无法读取 LightRAG 进度，正在重试。请勿重复发起抽取。" />}
        {notice && <Alert type="success" showIcon title={notice} />}
        {error && <Alert type="error" showIcon title={error} />}
      </div>
    </Drawer>
    {previewing && <DeltaPreview release={graphVersion} light={light} setLight={setLight} close={() => setPreviewing(false)} started={current => {
      setPreviewing(false)
      setJob(current)
      setError('')
      setNotice('')
    }} />}
    {picking && <TrialPicker close={() => setPicking(false)} started={current => {
      setPicking(false)
      setJob(current)
      setError('')
      setNotice('')
    }} />}
    {error && !manage && <Alert type="error" showIcon title={error} />}
    <div className="rag-meta rag-controls">
      <Segmented options={['并排对比', '排名矩阵']} value={matrix ? '排名矩阵' : '并排对比'}
        onChange={value => setMatrix(value === '排名矩阵')} />
      <div role="group" aria-label="显示检索列" className="rag-meta">
        {methodKeys.map(key => <Checkbox key={key} checked={visible.includes(key)}
          disabled={visible.length === 1 && visible.includes(key)}
          onChange={e => setVisible(e.target.checked ? [...visible, key] : visible.filter(k => k !== key))}>
          {methods[key]}
        </Checkbox>)}
      </div>
      {data && <small title={data.snapshot + ' · ' + data.model}>{Number(data.graph?.version) > 0 ? '正式版 V' + data.graph.version + ' · 快照 ' + data.snapshot.slice(0, 10) : '采集快照 ' + data.snapshot.slice(0, 10)}</small>}
      {!index?.count && !data && <small>首次使用请先构建本地索引。</small>}
    </div>
    {searching && <Alert type="info" showIcon title="正在检索并核对证据…" />}
    {data && <Results matrix={matrix} visible={visible} result={data} onTime={timing.showLatest} />}
    <small>点击商品查看证据，排名不能证明兼容性。图谱支持精确型号、能力核验和关联扩展。在「原始证据」中展开能力查看各通道声明。向量与 BM25 各召回最多 50 个商品。Hybrid 将向量和 BM25 名次按 1 / (60 + 名次) 相加，箭头表示相对纯向量的排名变化。</small>
  </div>
}
