import { defaultDevice } from './graphDefault'
import { useEffect, useState } from 'react'
import { Alert, Button, Empty, Pagination, Segmented, Select, Spin } from 'antd'
import { api } from './api'
import type { Model, Result } from './GraphView'
import './relations.css'

type Device = Model & { declarations: Map<string, string> }
const categories: Record<string, string> = {
  light: '灯具', switch: '开关', gateway: '网关', motion: '人体传感器', sensor_occupy: '存在传感器',
}

const names: Record<string, string> = {
  'switch.action.toggle': '切换开关', 'switch.property.on': '开关状态',
  'switch.property.mode': '开关模式', 'switch.property.fault': '开关故障',
  'switch.property.anti-flicker': '防闪烁', 'switch.property.wiring-method': '接线方式',
  'switch-sensor.event.click': '单击', 'switch-sensor.event.double-click': '双击',
  'switch-sensor.event.long-press': '长按', 'switch-sensor.property.mode': '按键模式',
  'indicator-light.property.on': '指示灯开关', 'power-consumption.property.electric-power': '实时功率',
  'power-consumption.property.power-consumption': '用电量',
  'power-consumption.property.power-consumption-accumulation-way': '用电量累计方式',
  'light.property.on': '灯光开关', 'light.action.toggle': '切换灯光',
  'light.property.brightness': '亮度', 'light.property.color-temperature': '色温',
  'light.action.brightness-down': '调暗', 'light.action.brightness-up': '调亮',
}

async function readDevice(path: string, model: Model): Promise<Device> {
  const data = await api<Result>(path + '&id=' + encodeURIComponent(model.id))
  const declarations = new Map<string, string>()
  for (const { code, url } of data.members) {
    if (!code.startsWith('device-information.') && !declarations.has(code)) declarations.set(code, url)
  }
  return { ...model, declarations }
}

function links(center: Device, devices: Device[]) {
  return devices.filter(d => d.model !== center.model).map(device => ({
    device, codes: [...center.declarations.keys()].filter(code => device.declarations.has(code)),
  })).filter(link => link.codes.length).sort((a, b) => b.codes.length - a.codes.length)
}

function label(d: Model) {
  if (!d.name && d.model === defaultDevice.model) return defaultDevice.name
  return d.name || categories[d.model.split('.')[1]] || '设备'
}

type Step = { device: Device; codes: string[]; parent?: Step; row: number }

function layers(center: Device, devices: Device[], depth: number, page = 1) {
  const levels: Step[][] = [[{ device: center, codes: [], row: 0 }]]
  const firstPage = links(center, devices).slice((page - 1) * 6, page * 6)
  const allowed = new Set(firstPage.map(row => row.device.id))
  const seen = new Set([center.id])
  for (let i = 1; i <= depth; i++) {
    // Finish the whole frontier before picking one predecessor per shortest path.
    const next = new Map<string, Step>()
    const branchLimit = i === 1 ? 6 : 4
    for (const parent of levels[i - 1]) {
      for (const { device, codes } of links(parent.device, devices)) {
        if (i === 1 && !allowed.has(device.id)) continue
        if (seen.has(device.id) || (next.get(device.id)?.codes.length ?? 0) >= codes.length) continue
        next.set(device.id, { device, codes, parent, row: 0 })
      }
    }
    if (!next.size) break
    const sorted = [...next.values()].sort((a, b) =>
      a.parent!.row - b.parent!.row || b.codes.length - a.codes.length)
    const level = sorted.slice(0, branchLimit)
    level.forEach((step, row) => { step.row = row; seen.add(step.device.id) })
    levels.push(level)
  }
  return levels
}

function Neighborhood({ center, devices, choose, depth, page = 1 }: {
  center: Device; devices: Device[]; choose: (id: string) => void; depth: number; page?: number
}) {
  const [selected, select] = useState('')
  const levels = layers(center, devices, depth, page)
  const steps = levels.flat()
  if (steps.length === 1) return <Empty description="此型号与当前版本的其他型号没有共同能力声明，请切换中心设备。" />
  const active = steps.find(s => s.device.id === selected) ?? levels.at(-1)![0]
  const route: Step[] = []
  for (let s: Step | undefined = active; s?.parent; s = s.parent) route.unshift(s)
  const height = Math.max(430, ...levels.map(level => level.length * 56))
  const y = (level: number, row: number) => (row + 0.5) * height / levels[level].length
  return <>
    <div className="toolbar">
      <span>关联 {steps.length - 1} 个型号{levels.length <= depth && ' · 最远 ' + (levels.length - 1) + ' 跳'}</span>
      <small>每个型号展示一条最短路径，数字表示与上一级共享的能力数</small>
    </div>
    <div className="relation-view">
      <div className="relation-scroll">
        <div className="relation-map" style={{minWidth: levels.length * 176}}>
          <div className="relation-head">
            {levels.map((level, i) => <div key={i}>{i ? '第 ' + i + ' 跳 · ' + level.length : '中心设备'}</div>)}
          </div>
          <div className="relation-body" style={{height}}>
            <svg width="100%" height="100%" viewBox={'0 0 ' + levels.length * 200 + ' ' + height}
              preserveAspectRatio="none" aria-hidden="true">
              {levels.map((level, i) => level.map(s => {
                if (!s.parent) return null
                const x = i * 200
                const start = y(i - 1, s.parent.row), end = y(i, s.row)
                return <path key={s.device.id} d={`M${x-40} ${start} C${x} ${start} ${x-18} ${end} ${x+40} ${end}`}
                  fill="none" stroke={route.includes(s) ? '#078478' : '#afc1d3'} strokeWidth={route.includes(s) ? 3 : 1.5} />
              }))}
            </svg>
            {levels.map((level, i) => <div className="relation-column" key={i}>
              {level.map(s => <button key={s.device.id} title={s.device.model} disabled={!i}
                className={'device-node' + (i ? '' : ' center')} onClick={() => select(s.device.id)}
                aria-pressed={route.includes(s)} aria-label={s.device.model}>
                <b>{label(s.device)}</b><span>{s.device.model}</span>
                {!i && s.device.model === defaultDevice.model && <span>{defaultDevice.sku}</span>}
                {i > 0 && <i>{s.codes.length}</i>}
              </button>)}
            </div>)}
          </div>
        </div>
      </div>
      <div className="inspector" key={active.device.id}>
        <small>选中路径 · {route.length} 跳</small>
        <h3>{active.device.model}</h3>
        <Button size="small" onClick={() => choose(active.device.id)}>以此设备为中心</Button>
        {route.map((s, i) => <details className="hop-detail" key={s.device.id} open={i === 0}>
          <summary>第 {i+1} 跳 · 共享 {s.codes.length} 项能力
            <span>{s.parent!.device.model} → {s.device.model}</span>
          </summary>
          {s.codes.map(code => <div className="relation-proof" key={code}>
            {names[code] && <b>{names[code]}</b>}
            <div>{code}</div>
            {[s.parent!.device, s.device].map((d,j) => {
              const url = d.declarations.get(code)
              return url?.startsWith('https://') && <a key={d.id} href={url} target="_blank" rel="noreferrer"
                title={d.model}>{j ? '终点' : '起点'}设备规格 ↗</a>
            })}
          </div>)}
        </details>)}
      </div>
    </div>
  </>
}

export function DeviceRelations({ models, path, compact = false }: { models: Model[]; path: string; compact?: boolean }) {
  const [devices, setDevices] = useState<Device[]>()
  const [error, setError] = useState('')
  const [depth, setDepth] = useState(2)
  const [compactPage, setCompactPage] = useState(1)
  const [chosen, choose] = useState('')
  useEffect(() => {
    let cancelled = false
    async function load() {
      // Preview lists newest specifications first. Keep one specification per model.
      const seen = new Set<string>()
      const unique = models.filter(m => {
        if (seen.has(m.model)) return false
        seen.add(m.model)
        return true
      })
      const rows: Device[] = []
      for (let i = 0; i < unique.length && !cancelled; i += 4) {
        rows.push(...await Promise.all(unique.slice(i, i + 4).map(m => readDevice(path, m))))
      }
      if (!cancelled) {
        const example = rows.find(d => d.model === defaultDevice.model)
        const first = example && links(example, rows).length ? example : rows.find(d => links(d, rows).length)
        choose(first?.id ?? rows[0]?.id)
        setDevices(rows)
      }
    }
    load().catch(e => { if (!cancelled) setError(e.message) })
    return () => { cancelled = true }
  }, [path, models])
  if (error) return <Alert type="error" title={'设备关系读取失败，' + error} />
  if (!devices) return <Spin />
  const center = devices.find(d => d.id === chosen)!
  return <>
    {!compact && <div className="toolbar">
      <label htmlFor="center-device">中心设备</label>
      <Select id="center-device" style={{width:340,maxWidth:'100%'}} showSearch={{optionFilterProp:'label'}}
        value={chosen} onChange={value => {choose(value);setCompactPage(1)}} options={devices.map(d => ({value:d.id,
          label: label(d) + ' · ' + d.model + (d.model === defaultDevice.model ? ' · ' + defaultDevice.sku : '') + (d.version ? ' · V' + d.version : '')}))} />
      <Segmented aria-label="关系深度" value={depth} onChange={setDepth}
        options={[1, 2, 3].map(value => ({value, label: value + ' 跳'}))} />
      <small>{devices.length} 个型号 · 同型号取首份规格，排除设备基础信息</small>
    </div>}
    {compact && <div className="compact-relations">
      <span>{links(center, devices).length} 个直接关联型号</span>
      <Segmented aria-label="对比关系深度" value={depth} onChange={setDepth}
        options={[1, 2].map(value => ({value, label: value + ' 跳'}))} />
      <Pagination size="small" current={compactPage} pageSize={1} total={Math.ceil(links(center, devices).length / 6)}
        showSizeChanger={false} onChange={setCompactPage} />
    </div>}
    <Neighborhood key={chosen + ':' + depth + ':' + compactPage} depth={depth} center={center}
      devices={devices} choose={choose} page={compact ? compactPage : undefined} />
  </>
}
