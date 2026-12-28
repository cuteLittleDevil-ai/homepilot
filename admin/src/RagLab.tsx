import { useState } from 'react'
import { Alert, Button, Drawer, Input, Tabs, Select, Tag } from 'antd'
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
  const [building, setBuilding] = useState(false)
  const [notice, setNotice] = useState('')
  const busy = searching || building
  async function build() {
    if (busy) return
    setBuilding(true)
    setData(undefined)
    setError('')
    setNotice('')
    try {
      const result = await api<Pick<Result, 'count' | 'vectors' | 'encoded' | 'snapshot' | 'timing' | 'graph'>>('rag/index', {})
      if (!result.graph) throw Error("请重启管理后台以启用 KG-RAG")
      if (result.graph.message) setError(result.graph.message)
      setNotice(`向量与关键词索引已就绪 · 快照 ${result.snapshot.slice(0, 10)} · ${result.count} 个商品 · 复用 ${result.vectors - result.encoded} 个向量 · 新建 ${result.encoded} 个 · 总耗时 ${result.timing.serverMs.toFixed(1)} ms（取数 ${result.timing.sqlMs.toFixed(1)} ms，索引服务 ${result.timing.serviceMs.toFixed(1)} ms，图谱 ${result.timing.graphMs?.toFixed(1)} ms）${result.graph.message ? "" : " · 已建预览图"}`)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBuilding(false)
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
      <div className="rag-examples"><small>示例</small>{examples.map(({query: q}) =>
        <Button key={q} size="small" type="text" aria-pressed={example?.query === q} disabled={busy} onClick={() => edit(q)}>{q}</Button>)}{timing.panel}</div>
      {example && <ExampleGuide example={example} result={data} />}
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
        <Button size="small" loading={building} disabled={searching} onClick={build}>构建索引</Button>
      </div>
    </div>
    {notice && <Alert type="success" showIcon title={notice} />}
    {error && <Alert type="error" showIcon title={error} />}
    <div className="rag-meta">
      <Tag color="cyan">采集实验预览</Tag>
      {data && <span title={data.snapshot}>结果快照 {data.snapshot.slice(0, 10)} · {data.model}</span>}
      <small>{!index?.count && "首次使用请构建索引。"}排名不能证明兼容性或自动化支持。</small>
    </div>
    {busy && <Alert type="info" showIcon title={building ? "正在构建向量与 BM25 索引…" : "正在检索并核对证据…"} />}
    {data && <div className="rag-grid">
      <Ranking sources={data.sources} onTime={() => timing.showLatest('vector')} rows={data.vector} hybrid={false} time={'向量检索 ' + data.vectorMs + ' ms'} />
      <Ranking sources={data.sources} onTime={() => timing.showLatest('hybrid')} rows={data.hybrid} hybrid time={'复用向量，另耗 ' + data.extraMs + ' ms'} />
      <GraphRanking result={data} onTime={() => timing.showLatest('graph')} />
    </div>}
    <small>图谱支持精确型号、能力核验和关联扩展。在「原始证据」中展开能力查看各通道声明。向量与 BM25 各召回最多 50 个商品。Hybrid 将向量和 BM25 名次按 1 / (60 + 名次) 相加，箭头表示相对纯向量的排名变化。</small>
  </div>
}
