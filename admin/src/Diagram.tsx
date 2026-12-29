import { useEffect, useRef, useState } from 'react'
import { Alert } from 'antd'
import { Graph, type IElementEvent, type NodeData } from '@antv/g6'

const short = (s: string, n: number) => (s.length > n ? s.slice(0, n - 1) + '…' : s)

export function Diagram({
  center,
  directed = true,
  list,
  active,
  select,
}: {
  center: string
  directed?: boolean
  list: { title: string; caption: string; color: string }[]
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
          labelText: directed
            ? narrow ? short(center, 15) + '\n' + short(center.split('.').at(-1)!, 15) : short(center, 25)
            : short(center, narrow ? 8 : 14),
          labelMaxWidth: '95%',
          labelFill: '#ffffff',
          labelFontWeight: 600,
        },
      },
    ]
    const edges = list.map((m, i) => {
      const chosen = i === active
      const color = m.color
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
          labelText: short(m.title, directed ? (narrow ? 17 : 29) : (narrow ? 10 : 16)) + '\n' + short(m.caption, narrow ? 10 : 16),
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
          endArrow: directed,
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
    graph.on('aftersizechange', () => {
      if (graph.rendered && !graph.destroyed) void graph.fitView()
    })
    graph.on('node:click', (ev) => {
      const i = Number((ev as IElementEvent).target.id)
      if (Number.isInteger(i)) select(i)
    })
    graph.render().catch(() => {
      if (!graph.destroyed) setError(true)
    })
    return () => graph.destroy()
  }, [center, directed, active, list, select])
  return (
    <div className="canvas">
      <div style={{ height: '100%' }} ref={holder} />
      {error && <Alert type="error" title="图形渲染失败" />}
    </div>
  )
}
