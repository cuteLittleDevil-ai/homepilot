import { useState } from 'react'
import { Alert, Button, Input, Select, Tag } from 'antd'
import { SearchOutlined } from '@ant-design/icons'
import { api } from './api'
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
  vectorRank: number
  bmRank: number | null
  similarity: number
  bmScore: number | null
  rrf: number
}
type Result = TimedResult & {
  count: number; chunks: number
  vectorMs: number; extraMs: number; vector: Hit[]; hybrid: Hit[]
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
      const change = hit.vectorRank - i - 1
      return <article key={hit.doc.id}>
        <div className="rag-title">
          <b>{i + 1}</b>{hit.doc.name}
          {hybrid && change !== 0 && <Tag color={change > 0 ? 'green' : 'orange'}>
            {change > 0 ? '↑' : '↓'} {Math.abs(change)}
          </Tag>}
        </div>
        <div className="rag-score">
          {hybrid && <span>RRF {hit.rrf.toFixed(5)}</span>}
          <span>余弦 {hit.similarity.toFixed(4)}{hybrid && ' · #' + hit.vectorRank}</span>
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
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  function edit(value: string) {
    setQuery(value)
    setError('')
    setData(undefined)
  }
  async function run() {
    if (busy || !query.trim()) return
    setBusy(true)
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
      setBusy(false)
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
        <Button type="primary" size="large" icon={<SearchOutlined />} loading={busy}
          disabled={!query.trim()} onClick={run}>开始对比</Button>
      </div>
      <div className="rag-examples"><small>示例</small>{examples.map(q =>
        <Button key={q} size="small" type="text" disabled={busy} onClick={() => edit(q)}>{q}</Button>)}{timing.panel}</div>
    </div>
    {error && <Alert type="error" showIcon title={error} />}
    <div className="rag-meta">
      <Tag color="cyan">已审核采集预览</Tag>
      {data && <span title={data.snapshot}>快照 {data.snapshot.slice(0, 10)} · {data.count} 个商品 · {data.chunks} 条文本 · {data.model}</span>}
      {data && <Tag color="blue">Qdrant · {data.vectors} 个向量 · 复用 {data.vectors - data.encoded} · 新建 {data.encoded}</Tag>}
      <small>仅对比召回，排名不能证明兼容性或自动化支持。</small>
    </div>
    {busy && <Alert type="info" showIcon title="正在本地加载模型、同步向量索引并计算排名…" />}
    {data && <div className="rag-grid">
      <Ranking onTime={timing.showLatest} rows={data.vector} hybrid={false} time={'含模型加载 ' + data.vectorMs + ' ms'} />
      <Ranking onTime={timing.showLatest} rows={data.hybrid} hybrid time={'复用向量，另耗 ' + data.extraMs + ' ms'} />
    </div>}
    <small>两路均按商品去重。Hybrid 将向量和 BM25 名次按 1 / (60 + 名次) 相加，箭头表示相对纯向量的排名变化。</small>
  </div>
}
