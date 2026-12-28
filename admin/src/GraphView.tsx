import { useEffect, useRef, useState } from 'react'
import { Alert, Empty, Pagination, Segmented, Select, Spin, Tag } from 'antd'
import { Graph, type IElementEvent, type NodeData } from '@antv/g6'
import { DeviceRelations } from './DeviceRelations'
import { useData } from './api'

type Member = {
  kind: string
  siid: number
  iid: number
  code: string
  access: string[] | null
  status: string
  url: string
}
export type Result = { model: string; name?: string; sku?: string; brand?: string; kind?: string; url?: string; spec: string; members: Member[] }
export type Model = { model: string; id: string; name?: string; version?: number; sku?: string }
type Release = { release_id: number; is_current: boolean; graph_status: string }
const kinds: Record<string, string> = { property: '属性', action: '动作', event: '事件' }
const colors: Record<string, string> = { property: '#117e76', action: '#6954bd', event: '#b3640a' }
const size = 6
const short = (s: string, n: number) => (s.length > n ? s.slice(0, n - 1) + '…' : s)

function Diagram({
  data,
  list,
  active,
  select,
}: {
  data: Result
  list: Member[]
  active: number
  select: (n: number) => void
}) {
  const holder = useRef<HTMLDivElement>(null)
  const [error, setError] = useState(false)
  useEffect(() => {
    const container = holder.current!
    const narrow = container.clientWidth < 465
    const nodes: NodeData[] = [
      {
        id: 'model',
        style: {
          ports: [{ key: 'out', placement: 'right' }],
          x: narrow ? 100 : 115,
          y: 235,
          size: narrow ? [120, 64] : [200, 64],
          radius: 14,
          fill: '#16324b',
          labelText: narrow
            ? short(data.model, 15) + '\n' + short(data.model.split('.').at(-1)!, 15)
            : short(data.model, 25),
          labelFill: '#ffffff',
          labelFontWeight: 600,
        },
      },
    ]
    const edges = list.map((m, i) => {
      const chosen = i === active
      const color = colors[m.kind]
      nodes.push({
        id: String(i),
        style: {
          ports: [{ key: 'in', placement: 'left' }],
          x: narrow ? 310 : 440,
          y: 235 + 74 * (i - (list.length - 1) / 2),
          size: narrow ? [160, 54] : [238, 54],
          radius: 10,
          stroke: color,
          lineWidth: chosen ? 2 : 1,
          fill: chosen ? color : '#fff',
          cursor: 'pointer',
          labelText:
            short(m.code.split('.').at(-1)!, narrow ? 17 : 29) +
            '\n' +
            kinds[m.kind] +
            '   ' +
            m.siid +
            ' / ' +
            m.iid,
          labelFill: chosen ? 'white' : color,
          labelLineHeight: 18,
        },
      })
      return {
        source: 'model',
        target: String(i),
        style: {
          sourcePort: 'out',
          targetPort: 'in',
          stroke: chosen ? color : '#b4c3d3',
          lineWidth: chosen ? 2 : 1.3,
          endArrow: true,
        },
      }
    })
    const graph = new Graph({
      container,
      data: { nodes, edges },
      node: { type: 'rect', style: { labelPlacement: 'center', labelFontSize: narrow ? 14 : 13 } },
      edge: { type: 'cubic-horizontal' },
      animation: false,
      autoResize: true,
      autoFit: 'view',
      padding: 14,
      behaviors: ['drag-canvas', 'zoom-canvas'],
    })
    graph.on('node:click', (ev) => {
      const i = Number((ev as IElementEvent).target.id)
      if (Number.isInteger(i)) select(i)
    })
    graph.render().catch(() => {
      if (!graph.destroyed) setError(true)
    })
    return () => graph.destroy()
  }, [data, active, list, select])
  return (
    <div className="canvas">
      <div style={{ height: '100%' }} ref={holder} />
      {error && <Alert type="error" title="图形渲染失败" />}
    </div>
  )
}

function Explore({ data }: { data: Result }) {
  const [kind, setKind] = useState(''),
    [page, go] = useState(1),
    [active, select] = useState(0)
  const all = data.members.filter((m) => !kind || m.kind === kind)
  const members = all.slice((page - 1) * size, page * size)
  const m = members[active]
  return (
    <>
      <div className="toolbar">
        <Segmented
          options={Object.entries({ '': '全部', ...kinds }).map(([value, label]) => ({
            label,
            value,
          }))}
          value={kind}
          onChange={(k) => {
            setKind(k)
            go(1)
            select(0)
          }}
        />
        <small>共 {all.length} 条声明 · 点击能力节点查看依据</small>
      </div>
      {m ? (
        <>
          <div className="explore">
            <Diagram data={data} list={members} active={active} select={select} />
            <div className="inspector">
              <h3>声明详情</h3>
              <Tag color={colors[m.kind]}>{kinds[m.kind]}</Tag>{' '}
              <Tag>{m.status === 'published' ? '已发布声明' : '技术参考'}</Tag>
              <p className="mono">{m.code}</p>
              <small>服务实例 / 成员编号</small>
              <p>
                {m.siid} / {m.iid}
              </p>
              <small>接口权限</small>
              <p>{m.access?.join(' · ') || '未声明'}</p>
              {data.brand && (
                <>
                  <small>品牌与型号</small>
                  <p>
                    {data.brand} · {data.sku}
                  </p>
                </>
              )}
              <small>规格 URN</small>
              <p className="mono">{data.spec}</p>
              <a href={m.url} target="_blank" rel="noreferrer">
                查看 MIoT 证据 ↗
              </a>
            </div>
          </div>
          <Pagination
            style={{ marginTop: 18 }}
            total={all.length}
            current={page}
            pageSize={size}
            showSizeChanger={false}
            onChange={(p) => {
              go(p)
              select(0)
            }}
          />
        </>
      ) : data.members.length === 0 ? (
        <div className="inspector" style={{ maxWidth: 520 }}>
          <h3>{data.name || data.model}</h3>
          <Tag color="cyan">{data.kind === 'shop_product' ? '独立商城商品' : '无接口声明'}</Tag>
          {data.brand && (
            <>
              <small>品牌与型号</small>
              <p>
                {data.brand} · {data.sku || '待核实'}
              </p>
            </>
          )}
          <small>标识</small>
          <p className="mono">{data.model}</p>
          {data.url && (
            <a href={data.url} target="_blank" rel="noreferrer">
              查看商品来源 ↗
            </a>
          )}
          <p style={{ marginTop: 12 }}>
            <small>该商品未关联 MIoT 技术声明，已在目录与知识图谱中独立发布。</small>
          </p>
        </div>
      ) : (
        <Empty description="此规格没有所选类型的能力" />
      )}
    </>
  )
}

function ModelPicker({ version, relations }: { version: number; relations: boolean }) {
  const path = 'graph?version=' + version
  const { data: models, error } = useData<Model[]>(path)
  const [chosen, choose] = useState('')
  const id = chosen || models?.[0]?.id
  const result = useData<Result>(!relations && id ? path + '&id=' + encodeURIComponent(id) : '')
  if (error) return <Alert type="error" title={error} />
  if (!models) return <Spin />
  if (!models.length) return <Empty description="暂无具备能力详情的规格" />
  if (relations) return <DeviceRelations models={models} path={path} />
  return (
    <>
      <div className="toolbar">
        <Select
          style={{ width: '100%' }}
          showSearch={{ optionFilterProp: 'label' }}
          value={id}
          onChange={choose}
          options={models.map((m) => ({
            value: m.id,
            label:
              (m.name ? m.name + '  ·  ' : '') +
              m.model +
              (m.sku ? '  ·  ' + m.sku : m.version ? '  ·  V' + m.version : ''),
          }))}
        />
      </div>
      {result.error ? (
        <Alert type="error" title={result.error} />
      ) : result.data ? (
        <Explore key={id} data={result.data} />
      ) : (
        <Spin />
      )}
    </>
  )
}

export default function GraphView() {
  const { data, error } = useData<Release[]>('releases')
  const [mode, setMode] = useState('设备关系')
  const [choice, change] = useState<number>()
  if (error) return <Alert type="error" title={error} />
  if (!data) return <Spin />
  const ready = data.filter((v) => v.graph_status === 'ready')
  const version = choice ?? ready.find((v) => v.is_current)?.release_id ?? 0
  return (
    <section className="panel">
      <div className="toolbar">
        <Segmented options={['设备关系', '单设备能力']} value={mode} onChange={setMode} />
        <Select
          style={{ width: 230 }}
          value={version}
          onChange={change}
          options={[
            { value: 0, label: '采集预览 · PostgreSQL' },
            ...ready.map((v) => ({
              value: v.release_id,
              label: 'Neo4j · V' + v.release_id + (v.is_current ? '（当前）' : '（历史）'),
            })),
          ]}
        />
        <small>
          {version ? '已发布声明' : '采集声明仅供参考'} · 共享能力不代表兼容或联动
        </small>
      </div>
      <ModelPicker key={version} version={version} relations={mode === '设备关系'} />
    </section>
  )
}
