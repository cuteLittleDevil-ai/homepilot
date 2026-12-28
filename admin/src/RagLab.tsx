import { useState } from 'react'
import { Alert, Button, Input, Select, Tag } from 'antd'
import { SearchOutlined } from '@ant-design/icons'
import { api, date, useData } from './api'
import { useRagTiming, type TimedResult } from './RagTiming'
import './rag.css'

type Evidence = {
  id: string
  name: string
  text: string
  url: string
  member?: { url: string; key: string }
  alias?: string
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
type Result = TimedResult & {
  count: number; chunks: number
  vectorMs: number; extraMs: number; vector: Hit[]; hybrid: Hit[]
}
type IndexState = {
  index: Pick<Result, 'count' | 'vectors' | 'snapshot' | 'chunks'> | null
  busy: boolean
  queue: { pending: number; retrying: number; last: { at: string; ms: number } | null } | null
}
const examples = ['哪些开关可以查看用电量？', 'xiaomi.switch.pro3', '人体存在状态', '哪些设备支持双击？']

function Source({doc}: {doc: Evidence}) {
  const url = doc.member?.url || doc.url
  return <div className="rag-source">
    {doc.text}
    {doc.alias && <small>（中文检索别名）</small>}
    {url?.startsWith('https://') && <a href={url} target="_blank" rel="noreferrer" title={doc.member?.key}>
      {doc.member ? 'MIoT 规格' : '商品来源'} ↗
    </a>}
  </div>
}

function Ranking({rows, hybrid, time, onTime}: {rows: Hit[]; hybrid: boolean; time: string; onTime: () => void}) {
  return <section className="rag-panel">
    <div className="rag-heading">
      <h3>{hybrid ? 'Hybrid · 混合检索' : 'Vector · 纯向量'}</h3>
      <Button size="small" type="link" onClick={onTime}>{time} ›</Button>
    </div>
    {rows.map((hit, i) => {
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
        <Source doc={hit.doc} />
        {hybrid && hit.bmDoc && <div><small>关键词另命中</small><Source doc={hit.bmDoc} /></div>}
      </article>
    })}
  </section>
}

export function RagLab() {
  const timing = useRagTiming()
  const [query, setQuery] = useState(examples[0])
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
      const result = await api<Pick<Result, 'count' | 'vectors' | 'encoded' | 'snapshot' | 'timing'>>('rag/index', {})
      setNotice(`索引已就绪 · 快照 ${result.snapshot.slice(0, 10)} · ${result.count} 个商品 · 复用 ${result.vectors - result.encoded} 个向量 · 新建 ${result.encoded} 个 · 总耗时 ${result.timing.serverMs.toFixed(1)} ms（取数 ${result.timing.sqlMs.toFixed(1)} ms，索引服务 ${result.timing.serviceMs.toFixed(1)} ms）`)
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
      <div className="rag-examples"><small>示例</small>{examples.map(q =>
        <Button key={q} size="small" type="text" disabled={busy} onClick={() => edit(q)}>{q}</Button>)}{timing.panel}</div>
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
      <Tag color="cyan">已审核采集预览</Tag>
      {data && <span title={data.snapshot}>结果快照 {data.snapshot.slice(0, 10)} · {data.model}</span>}
      <small>{!index?.count && "首次使用请构建索引。"}排名不能证明兼容性或自动化支持。</small>
    </div>
    {busy && <Alert type="info" showIcon title={building ? "正在构建向量与 BM25 索引…" : "正在检索并核对证据…"} />}
    {data && <div className="rag-grid">
      <Ranking onTime={timing.showLatest} rows={data.vector} hybrid={false} time={'向量检索 ' + data.vectorMs + ' ms'} />
      <Ranking onTime={timing.showLatest} rows={data.hybrid} hybrid time={'复用向量，另耗 ' + data.extraMs + ' ms'} />
    </div>}
    <small>向量与 BM25 各召回最多 50 个商品。Hybrid 将向量和 BM25 名次按 1 / (60 + 名次) 相加，箭头表示相对纯向量的排名变化。</small>
  </div>
}
