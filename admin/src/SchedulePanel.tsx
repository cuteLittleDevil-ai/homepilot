import { useEffect, useRef, useState } from 'react'
import { Alert, App, Button, Drawer, Input, InputNumber, Switch, Table, Tag } from 'antd'
import { ClockCircleOutlined, PlayCircleOutlined, SaveOutlined } from '@ant-design/icons'
import { categoryName } from './categories'
import { api, date, useData } from './api'

type ScheduleConfig = {
  enabled: boolean
  timeOfDay: string
  limit: number
  keywords?: string
  ocr: boolean
}
type NewShopItem = {
  goodsId: number
  name: string
  category: string
  priceFen: number | null
  url: string
}
type ChangedPriceItem = {
  goodsId: number
  name: string
  prevPriceFen: number | null
  priceFen: number | null
  anomaly: boolean
  status: string
  note: string
  url: string
}
type SyncReport = {
  total: number
  newProducts: number
  unchanged: number
  priceUpdated: number
  pendingAnomaly: number
  newItems?: NewShopItem[]
  changedItems?: ChangedPriceItem[]
}
type CollectProgress = {
  products: number
  variants: number
}
type CollectionRun = {
  id: string
  trigger: string
  startedAt: string
  finishedAt?: string
  status: string
  error?: string
  progress?: CollectProgress
  report?: SyncReport
}
type ScheduleState = {
  config: ScheduleConfig
  running: boolean
  nextRun?: string | null
  runs: CollectionRun[]
}

const money = (n: number | null | undefined) =>
  n == null ? '暂无报价' : '¥' + (n / 100).toLocaleString('zh-CN', { minimumFractionDigits: 2 })

export function SchedulePanel({ rev, onDone }: { rev: number; onDone?: () => void }) {
  const { message } = App.useApp()
  const [tick, setTick] = useState(0)
  const { data, error } = useData<ScheduleState>('schedule', rev + tick)
  const [cfg, setCfg] = useState<ScheduleConfig>({ enabled: false, timeOfDay: '03:00', limit: 3, keywords: '', ocr: false })
  const [dirty, setDirty] = useState(false)
  const [saving, setSaving] = useState(false)
  const [triggering, setTriggering] = useState(false)
  const [selected, setSelected] = useState<CollectionRun>()

  useEffect(() => {
    if (data?.config && !dirty) setCfg(data.config)
  }, [data?.config, dirty])

  useEffect(() => {
    if (!data?.running) return
    const timer = setInterval(() => setTick((v) => v + 1), 1500)
    return () => clearInterval(timer)
  }, [data?.running])
  const awaitingResult = useRef(false)
  useEffect(() => {
    if (!data) return
    if (data.running) awaitingResult.current = true
    else if (awaitingResult.current) {
      awaitingResult.current = false
      onDone?.()
    }
  }, [data, onDone])
  const activeRun = data?.runs?.find((r) => r.status === 'running')

  const save = async () => {
    setSaving(true)
    try {
      await api('schedule', cfg)
      setDirty(false)
      setTick((v) => v + 1)
      message.success(cfg.enabled ? `已开启每日 ${cfg.timeOfDay} 自动采集` : '已保存采集配置')
    } catch (e) {
      message.error((e as Error).message)
    } finally {
      setSaving(false)
    }
  }

  const runNow = async () => {
    setTriggering(true)
    try {
      await api('schedule/run', {})
      message.success('已启动手动采集与变化记录，稍候自动刷新结果')
      awaitingResult.current = true
      setTick((v) => v + 1)
    } catch (e) {
      message.error((e as Error).message)
    } finally {
      setTriggering(false)
    }
  }

  if (error) return <Alert type="error" title={error} style={{ marginBottom: 16 }} />

  return (
    <section className="panel" style={{ marginBottom: 16 }}>
      <div className="toolbar" style={{ flexWrap: 'wrap', gap: 12 }}>
        <a href="#devices">查看商品目录 ↗</a>
        <b>
          <ClockCircleOutlined /> 每日采集配置
        </b>
        <span>
          定时每日更新{' '}
          <Switch
            checked={cfg.enabled}
            onChange={(enabled) => {
              setCfg((c) => ({ ...c, enabled }))
              setDirty(true)
            }}
          />
        </span>
        <span>
          执行时间{' '}
          <Input
            type="time"
            style={{ width: 112 }}
            value={cfg.timeOfDay}
            onChange={(e) => {
              setCfg((c) => ({ ...c, timeOfDay: e.target.value }))
              setDirty(true)
            }}
          />
        </span>
        <span>
          每品类上限{' '}
          <InputNumber
            min={1}
            max={20}
            style={{ width: 72 }}
            value={cfg.limit}
            onChange={(v) => {
              if (typeof v === 'number') {
                setCfg((c) => ({ ...c, limit: v }))
                setDirty(true)
              }
            }}
          />
        </span>
        <Button icon={<SaveOutlined />} loading={saving} disabled={!dirty} onClick={save}>
          保存配置
        </Button>
        <Button
          type="primary"
          icon={<PlayCircleOutlined />}
          loading={triggering || data?.running}
          onClick={runNow}
        >
          {data?.running ? '采集中…' : '手动更新一次'}
        </Button>
        <small>
          {data?.running
            ? activeRun?.progress?.variants
              ? `采集中：已抓取 ${activeRun.progress.products} 个系列 · ${activeRun.progress.variants} 个规格…`
              : '正在连接小米商城采集…'
            : data?.nextRun
              ? '下次自动执行：' + date(data.nextRun)
              : '未开启定时，可随时手动更新'}
        </small>
      </div>

      {!!data?.runs?.length && (
        <Table<CollectionRun>
          size="small"
          style={{ marginTop: 12 }}
          rowKey="id"
          pagination={{ pageSize: 5, hideOnSinglePage: true }}
          dataSource={data.runs}
          columns={[
            {
              title: '开始时间',
              width: 168,
              render: (_, r) => <small>{date(r.startedAt)}</small>,
            },
            {
              title: '方式',
              width: 78,
              render: (_, r) => <Tag>{r.trigger === 'daily' ? '每日定时' : '手动更新'}</Tag>,
            },
            {
              title: '状态',
              width: 84,
              render: (_, r) => (
                <Tag color={r.status === 'succeeded' ? 'green' : r.status === 'failed' ? 'red' : 'processing'}>
                  {r.status === 'succeeded' ? '已完成' : r.status === 'failed' ? '失败' : '运行中'}
                </Tag>
              ),
            },
            {
              title: '新增与变化摘要',
              render: (_, r) => {
                if (r.error) return <small style={{ color: '#cf1322' }}>{r.error}</small>
                if (!r.report) {
                  return r.progress?.variants ? (
                    <Tag color="processing">
                      已采集 {r.progress.products} 个系列 · {r.progress.variants} 个规格
                    </Tag>
                  ) : (
                    <small>正在连接小米商城采集…</small>
                  )
                }
                const p = r.report
                return (
                  <>
                    <Tag color={p.newProducts ? 'blue' : undefined}>新增待审 {p.newProducts}</Tag>
                    <Tag color={p.priceUpdated ? 'cyan' : undefined}>价格变动 {p.priceUpdated}</Tag>
                    {p.pendingAnomaly > 0 && <Tag color="orange">异常待核 {p.pendingAnomaly}</Tag>}
                    <small>未变化 {p.unchanged} · 共 {p.total}</small>
                  </>
                )
              },
            },
            {
              title: '明细',
              width: 86,
              render: (_, r) =>
                r.report ? (
                  <Button type="link" size="small" onClick={() => setSelected(r)}>
                    查看变化
                  </Button>
                ) : null,
            },
          ]}
        />
      )}

      <Drawer
        title="采集新增与价格变化明细"
        size={680}
        open={!!selected}
        onClose={() => setSelected(undefined)}
      >
        {selected?.report && (
          <>
            <p>
              执行于 {date(selected.startedAt)} · {selected.trigger === 'daily' ? '每日定时' : '手动更新'}
            </p>
            <h4>新增商品（已入库 {selected.report.newItems?.length || 0} 条）</h4>
            {selected.report.newItems?.length ? (
              <Table<NewShopItem>
                size="small"
                pagination={false}
                rowKey="goodsId"
                dataSource={selected.report.newItems}
                columns={[
                  {
                    title: '商品名称',
                    render: (_, x) => (
                      <>
                        <b>{x.name}</b>
                        <br />
                        <small>
                          {categoryName(x.category)} · {x.goodsId}
                        </small>
                      </>
                    ),
                  },
                  { title: '报价', width: 110, render: (_, x) => money(x.priceFen) },
                  {
                    title: '来源',
                    width: 68,
                    render: (_, x) => (
                      <a href={x.url} target="_blank" rel="noreferrer">
                        商城 ↗
                      </a>
                    ),
                  },
                ]}
              />
            ) : (
              <p>
                <small>本次无新增商品。</small>
              </p>
            )}

            <h4 style={{ marginTop: 20 }}>
              已有商品价格变化（{selected.report.changedItems?.length || 0} 条）
            </h4>
            {selected.report.changedItems?.length ? (
              <Table<ChangedPriceItem>
                size="small"
                pagination={false}
                rowKey="goodsId"
                dataSource={selected.report.changedItems}
                columns={[
                  {
                    title: '商品名称',
                    render: (_, x) => (
                      <>
                        <b>{x.name}</b>
                        <br />
                        <small>{x.note}</small>
                      </>
                    ),
                  },
                  {
                    title: '价格变动',
                    width: 170,
                    render: (_, x) => (
                      <>
                        <small>{money(x.prevPriceFen)} → </small>
                        <b>{money(x.priceFen)}</b>
                      </>
                    ),
                  },
                  {
                    title: '状态',
                    width: 82,
                    render: (_, x) => (
                      <Tag color={x.anomaly ? 'orange' : 'green'}>
                        {x.anomaly ? '异常待核' : '已记录'}
                      </Tag>
                    ),
                  },
                ]}
              />
            ) : (
              <p>
                <small>本次已有商品价格均无变化。</small>
              </p>
            )}
          </>
        )}
      </Drawer>
    </section>
  )
}
