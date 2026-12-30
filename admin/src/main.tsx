import { lazy, Suspense } from 'react'
const GraphView = lazy(() => import('./GraphView'))
import {Catalog} from "./Catalog"
import { hasClue, type Snapshot } from './MiShop'
import { SchedulePanel } from './SchedulePanel'
import { RagLab } from './RagLab'
import { ReleaseAsk } from './ReleaseAsk'
import { Evaluations } from './Evaluations'
import { Releases } from './Releases'
import { categoryName } from './categories'
import { Devices } from './Devices'
import { createRoot } from 'react-dom/client'
import { useState, useEffect } from 'react'
import { App, ConfigProvider, Button, Alert, Spin, Empty, Segmented } from 'antd'
import zhCN from 'antd/locale/zh_CN'
import {
  AppstoreOutlined,
  ClusterOutlined,
  FolderOpenOutlined,
  ShoppingOutlined,
  DatabaseOutlined,
  ControlOutlined,
  AuditOutlined,
  ExperimentOutlined,
  BarChartOutlined,
  ReloadOutlined,
  HomeFilled,
  MenuFoldOutlined,
  MenuUnfoldOutlined,
} from '@ant-design/icons'
import { useData, date, fmt } from './api'
import './style.css'

type Overview = {
  products: number
  priced: number
  withProtocols: number
  technical: number
  pending: number
  approved: number
  rejected: number
  total: number
  captured: string
  classes: { name: string; n: number }[] | null
  current: number
}
function Dashboard({ rev }: { rev: number }) {
  const { data: d, error } = useData<Overview>('overview', rev)
  const shop = useData<Snapshot>('mi-shop', rev)
  const items = shop.data?.items ?? []
  const counts = new Map<string, number>()
  for (const x of items) counts.set(x.category, (counts.get(x.category) ?? 0) + 1)
  const [distribution, setDistribution] = useState('最近采集')
  const categories = distribution === '国行商品'
    ? (d?.classes ?? []).map(({name,n}) => [name,n] as const)
    : [...counts].sort((a,b) => b[1]-a[1]).slice(0,7)
  if (error) return <Alert type="error" title={error} />
  if (!d) return <Spin />
  const stats = [
    ['国行商品', d.products, DatabaseOutlined],
    ['有参考价', d.priced, ClusterOutlined],
    ['已核实协议', d.withProtocols, ControlOutlined],
    ['自动入库待核实', d.pending, AuditOutlined],
  ] as const
  return (
    <>
      {shop.error ? <Alert type="error" title={shop.error} /> : !shop.data ? <Spin /> :
        <section className="panel source shop-summary">
          <ShoppingOutlined />
          <b>最近采集 · {fmt(items.length)} 个规格</b>
          <small>{counts.size} 个品类　{items.filter(x=>x.priceFen!=null).length} 个有报价　{items.filter(hasClue).length} 个有协议或网关线索</small>
          <Button type="primary" href="#devices">查看商品目录</Button>
        </section>}
      <div className="stats">
        {stats.map(([title, n, Icon]) => (
          <div className="panel stat" key={title}>
            <span>{title}</span>
            <Icon />
            <strong>{fmt(n)}</strong>
          </div>
        ))}
      </div>
      <div className="dash">
        <section className="panel">
          <h3>
            品类分布 <small>数量前 7</small>
          </h3>
          <Segmented options={['最近采集', '国行商品']} value={distribution} onChange={setDistribution} />
          {categories.length ? categories.map(([name,n]) => (
            <div className="bar" key={name}>
              <span>{categoryName(name)}</span>
              <div>
                <i style={{ width: (n * 100) / categories[0][1] + '%' }} />
              </div>
              <b>{fmt(n)}</b>
            </div>
          )) : <Empty description={distribution === '最近采集' ? '暂无最近采集' : '暂无已核实的国行商品'} />}
        </section>
        <section className="panel">
          <h3>发布资料核实进度</h3>
          {!d.total ? <Empty description="商品采集入库后计入进度" /> : <>
          <div className="rate">
            {d.total ? ((1 - d.pending / d.total) * 100).toFixed(1) : 0}% <small>已处理</small>
          </div>
          <div className="track">
            <i style={{ width: ((d.total - d.pending) * 100) / (d.total || 1) + '%' }} />
          </div>
          {(
            [
              ['待审核', d.pending],
              ['已通过', d.approved],
              ['已拒绝', d.rejected],
              ['已撤销', d.total - d.pending - d.approved - d.rejected],
            ] as const
          ).map(([t, n]) => (
            <div className="row" key={t}>
              {t}
              <b>{fmt(n)}</b>
            </div>
          ))}</>}
        </section>
      </div>
      <section className="panel source">
        <FolderOpenOutlined /> <a href="#technical">技术资料 · {fmt(d.technical)} 条未关联规格</a>
        <small>最近采集　{d.captured ? date(d.captured) : '暂无'}</small>
        <span>正式目录　{d.current ? 'V' + d.current : '未发布'}</span>
      </section>
    </>
  )
}
const pages = [
  {
    id: 'home',
    title: '工作台',
    icon: AppstoreOutlined,
    hint: '最近采集按规格统计，国行商品、参考价和已知协议按核实结果统计。',
    view: (rev: number) => <Dashboard rev={rev} />,
  },
  {
    id: 'mi-shop',
    title: '商城采集',
    icon: ShoppingOutlined,
    hint: '小米商城公开报价、每日定时采集配置及新增与价格变化记录。',
    view: (rev: number) => <SchedulePanel rev={rev} />,
  },
  {
    id: 'devices',
    title: '商品目录',
    icon: DatabaseOutlined,
    hint: '采集后自动入库并匹配型号，发现错误可直接更换或解除。',
    view: (rev: number) => <Catalog rev={rev} />,
  },
  {
    id: 'technical',
    title: '技术资料',
    icon: FolderOpenOutlined,
    hint: '尚未人工确认的 MIoT 规格。自动关联不会改变审核状态。',
    view: (rev: number) => <Devices key={rev} rev={rev} />,
  },
  {
    id: 'releases',
    title: '发布管理',
    icon: ControlOutlined,
    hint: '预览完整目录，发布版本并检查图谱状态',
    view: (rev: number) => <Releases key={rev} rev={rev} />,
  },
  {
    id: 'graph',
    title: '知识图谱',
    icon: ClusterOutlined,
    hint: '对照 KG-RAG 设备声明与 LightRAG 语义关系，追溯原始证据',
    view: (rev: number) => (
      <Suspense fallback={<Spin />}>
        <GraphView key={rev} />
      </Suspense>
    ),
  },
  {
    id: 'rag',
    title: 'RAG 实验室',
    icon: ExperimentOutlined,
    hint: '用同一问题对比 KG-RAG、LightRAG、纯向量与混合检索',
    view: (rev: number) => <RagLab key={rev} />,
  },
  {
    id: 'evaluations',
    title: '评测中心',
    icon: BarChartOutlined,
    hint: '在同一正式快照上比较四路检索、RRF 融合与最终推荐',
    view: (rev: number) => <Evaluations key={rev} />,
  },
]
function Shell() {
  const [collapsed, setCollapsed] = useState(false)
  const [hash, setHash] = useState(location.hash)
  const [rev, refresh] = useState(0)
  useEffect(() => {
    const change = () => setHash(location.hash)
    addEventListener('hashchange', change)
    return () => removeEventListener('hashchange', change)
  }, [])
  if (hash.split('?')[0] === '#release-ask') {
    const version = Number(new URLSearchParams(hash.split('?')[1]).get('version'))
    return <ReleaseAsk version={version} />
  }
  const page = hash === '#review' ? pages.find(p=>p.id==='devices')! : pages.find((p) => '#' + p.id === hash.split('?')[0]) || pages[0]
  return (
    <div className={page.id === 'rag' ? 'layout rag-layout' + (collapsed ? ' rag-folded' : '') : 'layout'}>
      <aside>
        <div className="brand">
          <HomeFilled />
          <span>HomePilot</span>
        </div>
        <small>数据管理</small>
        <nav>
          {pages.map((p) => (
            <a key={p.id} title={p.title} href={'#' + p.id} className={p === page ? 'active' : ''}>
              <p.icon />
              <span>{p.title}</span>
            </a>
          ))}
        </nav>
        <footer>
          <i /> 本地工作区
        </footer>
      </aside>
      <main>
        <header>
          <div>
            <h1>{page.title}</h1>
            <small>{page.hint}</small>
          </div>
          <div className="rag-meta">
            {page.id === 'rag' && <Button className="rag-fold" aria-expanded={!collapsed}
              icon={collapsed ? <MenuUnfoldOutlined /> : <MenuFoldOutlined />}
              onClick={() => setCollapsed(!collapsed)}>{collapsed ? '展开导航' : '收起导航'}</Button>}
            <Button icon={<ReloadOutlined />} onClick={() => refresh((v) => v + 1)}>刷新</Button>
          </div>
        </header>
        <div key={hash}>{page.view(rev)}</div>
      </main>
    </div>
  )
}
createRoot(document.getElementById('root')!).render(
  <ConfigProvider
    locale={zhCN}
    theme={{
      token: { colorPrimary: '#087e78', colorText: '#162940', borderRadius: 8, fontSize: 14 },
    }}
  >
    <App>
      <Shell />
    </App>
  </ConfigProvider>,
)
