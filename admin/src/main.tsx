import { lazy, Suspense } from 'react'
const GraphView = lazy(() => import('./GraphView'))
import { MiShop } from './MiShop'
import { Releases } from './Releases'
import { categoryName } from './categories'
import { Devices } from './Devices'
import { createRoot } from 'react-dom/client'
import { useState, useEffect } from 'react'
import { App, ConfigProvider, Button, Alert, Spin, Empty } from 'antd'
import zhCN from 'antd/locale/zh_CN'
import {
  AppstoreOutlined,
  ClusterOutlined,
  FolderOpenOutlined,
  ShoppingOutlined,
  DatabaseOutlined,
  ControlOutlined,
  AuditOutlined,
  ReloadOutlined,
  HomeFilled,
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
  current: number
  classes: { name: string; n: number }[] | null
}
function Dashboard({ rev }: { rev: number }) {
  const { data: d, error } = useData<Overview>('overview', rev)
  if (error) return <Alert type="error" title={error} />
  if (!d) return <Spin />
  const stats = [
    ['国行商品', d.products, DatabaseOutlined],
    ['有参考价', d.priced, ClusterOutlined],
    ['已知协议', d.withProtocols, ControlOutlined],
    ['待审核商品', d.pending, AuditOutlined],
  ] as const
  return (
    <>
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
            商品品类分布 <small>数量前 7 的品类</small>
          </h3>
          {d.classes?.map((x) => (
            <div className="bar" key={x.name}>
              <span>{categoryName(x.name)}</span>
              <div>
                <i style={{ width: (x.n * 100) / d.classes![0].n + '%' }} />
              </div>
              <b>{fmt(x.n)}</b>
            </div>
          )) ?? <Empty description="暂无已核实的国行商品"><Button href="#mi-shop">查看商城报价</Button></Empty>}
        </section>
        <section className="panel">
          <h3>商品审核进度</h3>
          {!d.total ? <Empty description="暂无商品审核记录" /> : <>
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
    hint: '查看国行商品、参考价和协议的核实情况',
    view: (rev: number) => <Dashboard rev={rev} />,
  },
  {
    id: 'mi-shop',
    title: '商城采集',
    icon: ShoppingOutlined,
    hint: '小米商城公开报价，按单个规格展示。价格与库存以实际下单页面为准。',
    view: (rev: number) => <MiShop rev={rev} />,
  },
  {
    id: 'devices',
    title: '商品目录',
    icon: DatabaseOutlined,
    hint: '查看已核实的国行商品及价格、协议来源',
    view: (rev: number) => <Devices rev={rev} />,
  },
  {
    id: 'review',
    title: '审核中心',
    icon: AuditOutlined,
    hint: '核实国行商品、参考价与通信协议。接口声明仅供参考。',
    view: (rev: number) => <Devices key={rev} rev={rev} review />,
  },
  {
    id: 'technical',
    title: '技术资料',
    icon: FolderOpenOutlined,
    hint: '尚未关联国行商品的 MIoT 规格。仅供查阅，不计入商品审核进度。',
    view: (rev: number) => <Devices key={rev} rev={rev} technical />,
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
    hint: '按版本和设备追溯属性、事件与动作',
    view: (rev: number) => (
      <Suspense fallback={<Spin />}>
        <GraphView key={rev} />
      </Suspense>
    ),
  },
]
function Shell() {
  const [hash, setHash] = useState(location.hash)
  const [rev, refresh] = useState(0)
  useEffect(() => {
    const change = () => setHash(location.hash)
    addEventListener('hashchange', change)
    return () => removeEventListener('hashchange', change)
  }, [])
  const page = pages.find((p) => '#' + p.id === hash) || pages[0]
  return (
    <div className="layout">
      <aside>
        <div className="brand">
          <HomeFilled />
          HomePilot
        </div>
        <small>数据管理</small>
        <nav>
          {pages.map((p) => (
            <a key={p.id} href={'#' + p.id} className={p === page ? 'active' : ''}>
              <p.icon />
              {p.title}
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
          <Button icon={<ReloadOutlined />} onClick={() => refresh((v) => v + 1)}>
            刷新
          </Button>
        </header>
        <div key={page.id}>{page.view(rev)}</div>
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
