import { defaultDevice, defaultEntity } from './graphDefault'
import { useMemo, useState } from 'react'
import { Alert, Button, Drawer, Empty, Pagination, Select, Spin, Tag } from 'antd'
import { useData } from './api'

type Evidence = { kind?: string; description: string; chunks: string[] }
type Entity = Evidence & { id: string }
type Relation = Evidence & { source: string; target: string }
type View = {
  nodes: Entity[]
  edges: Relation[]
  sources: Record<string, { name: string; url: string; text: string }>
}
const normalize = (value: string) => value.toLowerCase().replace(/\s/g, '')

function Proof({ record, sources }: { record: Evidence; sources: View['sources'] }) {
  const [open, setOpen] = useState(false)
  const [page, setPage] = useState(1)
  const id = record.chunks[page - 1]
  const source = sources[id]
  return <>
    <p className="light-description">{record.description || '没有抽取描述'}</p>
    {source ? <>
      <Button onClick={() => setOpen(true)}>查看原文 · {record.chunks.length} 个片段</Button>
      <Drawer title="LightRAG · 原文溯源" size={580} open={open} onClose={() => setOpen(false)}>
        <h3>{source.name}</h3>
        <p className="mono">{id}</p>
        <div className="toolbar">
          <Pagination simple={{ readOnly: true }} current={page} total={record.chunks.length}
            pageSize={1} onChange={setPage} showSizeChanger={false} hideOnSinglePage />
          {source.url?.startsWith('https://') && <a href={source.url} target="_blank" rel="noreferrer">查看商品来源 ↗</a>}
        </div>
        <pre>{source.text}</pre>
      </Drawer>
    </> : <small>没有可追溯的原文片段</small>}
  </>
}

function Neighborhood({ center, graph, expand }: { center: Entity; graph: View; expand: (id: string) => void }) {
  const [selected, select] = useState('')
  const levels: { entity: Entity; edge?: Relation; parent?: Entity }[][] = [[{ entity: center }]]
  const seen = new Set([center.id])
  for (let depth = 1; depth <= 3; depth++) {
    const next: typeof levels[number] = []
    for (const parent of levels[depth - 1]) for (const edge of graph.edges) {
      const id = edge.source === parent.entity.id ? edge.target : edge.target === parent.entity.id ? edge.source : ''
      if (!id || seen.has(id)) continue
      const entity = graph.nodes.find(n => n.id === id)
      if (entity) next.push({ entity, edge, parent: parent.entity })
    }
    if (!next.length) break
    const unique = [...new Map(next.map(item => [item.entity.id, item])).values()].slice(0, depth === 1 ? 6 : 4)
    unique.forEach(item => seen.add(item.entity.id))
    levels.push(unique)
  }
  const steps = levels.flat().slice(1)
  const active = steps.find(step => step.entity.id === selected) ?? steps[0]
  const edge = active?.edge
  const height = Math.max(430, ...levels.map(level => level.length * 64))
  const y = (level: number, row: number) => (row + .5) * height / levels[level].length
  return <>
    <div className="toolbar">
      <span>分层展示 {steps.length} 个关联实体</span>
      <small>按 LightRAG 返回关系逐跳展开，最多 3 跳</small>
    </div>
    <div className="relation-view light-explore">
      {steps.length ? <div className="relation-scroll"><div className="relation-map" style={{ minWidth: levels.length * 176 }}>
        <div className="relation-head">{levels.map((level, i) => <div key={i}>{i ? `第 ${i} 跳 · ${level.length}` : '中心实体'}</div>)}</div>
        <div className="relation-body" style={{ height }}><svg width="100%" height="100%" viewBox={`0 0 ${levels.length * 200} ${height}`} preserveAspectRatio="none" aria-hidden="true">
          {levels.map((level, i) => level.map(item => { if (!item.parent) return null; const row = level.indexOf(item); const parentRow = levels[i - 1].findIndex(p => p.entity.id === item.parent!.id); const x = i * 200
            return <path key={item.entity.id} d={`M${x-40} ${y(i-1,parentRow)} C${x} ${y(i-1,parentRow)} ${x-18} ${y(i,row)} ${x+40} ${y(i,row)}`} fill="none" stroke={active?.entity.id === item.entity.id ? '#6954bd' : '#afc1d3'} strokeWidth={active?.entity.id === item.entity.id ? 3 : 1.5} />
          }))}
        </svg>{levels.map((level, i) => <div className="relation-column" key={i}>{level.map(item => <button className={'device-node' + (!i ? ' center' : '')} key={item.entity.id} onClick={() => i && select(item.entity.id)} aria-pressed={active?.entity.id === item.entity.id}>
          <b>{item.entity.id === defaultEntity ? defaultDevice.name : item.entity.id}</b>{i > 0 && <span>{item.edge?.kind?.replaceAll(',', '、') || '相关'}</span>}
        </button>)}</div>)}</div>
      </div>
      </div> : <Empty description="该实体暂无关联节点" />}
      <div className="inspector" key={active?.entity.id}>
        {edge && <>
          <Tag color="purple">候选关系</Tag>
          <h3>{active?.parent?.id} ↔ {active?.entity.id}</h3>
          <Button size="small" type="primary" onClick={() => expand(active!.entity.id)}>展开关系</Button>
          <p>{edge.kind?.replaceAll(',', '、')}</p>
          <Proof record={edge} sources={graph.sources} />
        </>}
        <details open={!edge}>
          <summary>中心实体</summary>
          <div className="light-entity-id">{center.id === defaultEntity ? <><b>{defaultDevice.name}</b><small>{defaultDevice.model} · {defaultDevice.sku}</small></> : center.id}</div>
          <Proof record={center} sources={graph.sources} />
        </details>
      </div>
    </div>
  </>
}

function Explorer({ graph, snapshot }: { graph: View; snapshot: string }) {
  const [path, setPath] = useState<string[]>([])
  const options = useMemo(() => graph.nodes.map(n => ({
    label: n.id === defaultEntity ? defaultDevice.name + ' · ' + defaultDevice.model + ' · ' + defaultDevice.sku
      : n.id === defaultDevice.model ? defaultDevice.model + ' · MIoT 型号' : n.id,
    value: n.id,
  })), [graph])
  const center = graph.nodes.find(n => n.id === (path.at(-1) ?? defaultEntity))
    ?? graph.nodes.find(n => n.id === defaultDevice.model)
    ?? graph.nodes[0]
  return <>
    <div className="toolbar">
      <Tag color="purple">本地快照 · {snapshot.slice(0, 10)}</Tag>
      <span>{graph.nodes.length.toLocaleString()} 个实体 · {graph.edges.length.toLocaleString()} 条关系</span>
      <small>模型抽取的候选关系，需核对原文</small>
    </div>
    <div className="toolbar">
      <label htmlFor="entity-search">中心实体</label>
      <Select id="entity-search" style={{ flex: 1 }} value={center.id} options={options}
        showSearch={{ filterOption: (q, option) => normalize(option?.label ?? '').includes(normalize(q)) || normalize(option?.value ?? '').includes(normalize(q)) }}
        notFoundContent="未找到匹配的实体" onChange={value => setPath([value])} />
      {path.length > 1 && <Button onClick={() => setPath(path.slice(0, -1))}>返回上一级</Button>}
    </div>
    {path.length > 1 && <p className="light-path">{path.join(' › ')}</p>}
    <Neighborhood key={center.id} center={center} graph={graph}
      expand={next => setPath([...(path.length ? path : [center.id]), next])} />
  </>
}

export function LightGraph() {
  const status = useData<{ index: { snapshot: string } | null }>('rag/index')
  const snapshot = status.data?.index?.snapshot
  const graph = useData<View>(snapshot ? 'rag/light/graph?snapshot=' + encodeURIComponent(snapshot) : '')
  const error = status.error || graph.error
  return <section className="panel">
    <h3>LightRAG · 实体与关系</h3>
    {error ? <Alert type="warning" title={error} action={<a href="#rag">RAG 实验室</a>} />
      : status.data && !snapshot ? <Empty description="暂无检索快照，请先在 RAG 实验室构建索引" />
      : graph.data && snapshot ? <Explorer key={snapshot} graph={graph.data} snapshot={snapshot} /> : <Spin />}
  </section>
}
