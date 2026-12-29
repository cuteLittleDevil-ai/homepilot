import { defaultDevice, defaultEntity } from './graphDefault'
import { useMemo, useState } from 'react'
import { Alert, Button, Drawer, Empty, Pagination, Select, Spin, Tag } from 'antd'
import { useData } from './api'
import { Diagram } from './Diagram'

type Evidence = { kind?: string; description: string; chunks: string[] }
type Entity = Evidence & { id: string }
type Relation = Evidence & { source: string; target: string }
type View = {
  nodes: Entity[]
  edges: Relation[]
  sources: Record<string, { name: string; url: string; text: string }>
}
const pageSize = 6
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
  const [page, setPage] = useState(1)
  const [active, select] = useState(0)
  const links = graph.edges.filter(e => e.source === center.id || e.target === center.id)
    .map(e => ({ ...e, neighbor: e.source === center.id ? e.target : e.source }))
  const visible = links.slice((page - 1) * pageSize, page * pageSize)
  const edge = visible[active]
  return <>
    <div className="toolbar">
      <span>{links.length} 条候选关系</span>
      {links.length > 0 && <small>点击节点查看关系，选择「展开关系」继续探索</small>}
    </div>
    <div className="explore light-explore">
      {edge ? <Diagram center={center.id === defaultEntity ? defaultDevice.name : center.id} directed={false} active={active} select={select}
        list={visible.map(e => ({ title: e.neighbor, caption: e.kind?.replaceAll(',', '、') || '相关', color: '#6954bd' }))} />
        : <Empty description="该实体暂无关联节点" />}
      <div className="inspector" key={page + '-' + active}>
        {edge && <>
          <Tag color="purple">候选关系</Tag>
          <h3>{center.id} ↔ {edge.neighbor}</h3>
          <Button size="small" type="primary" onClick={() => expand(edge.neighbor)}>展开关系</Button>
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
    <div className="light-pages">
      <Pagination size="small" showLessItems hideOnSinglePage total={links.length} current={page}
        pageSize={pageSize} showSizeChanger={false} onChange={p => { setPage(p); select(0) }} />
      {edge && <Select aria-label="查看本页关系" value={active} onChange={select}
        options={visible.map((e, i) => ({ label: e.neighbor, value: i }))} />}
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
