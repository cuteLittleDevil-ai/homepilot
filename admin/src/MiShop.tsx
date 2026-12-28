import {Association,useAssociations} from './Association'
import {Review} from './Review'
import {useState} from 'react'
import {Alert,App,Button,Drawer,Empty,Input,Select,Spin,Table,Tag} from 'antd'
import {SearchOutlined} from '@ant-design/icons'
import {categoryName} from './categories'
import {api,date,fmt,useData} from './api'

export type Item={
  sha256:string,
  name:string,family:string,category:string,goodsId:number,storeSku:number,
  priceFen:number|null,marketPriceFen:number|null,onSale:boolean|null,stock:boolean|null,
  url:string,imageUrl?:string,capturedAt:string,protocolHints?:string[],
  evidence?:{kind:string,text:string,url:string}[]
}
export type Snapshot={admitted?:number[],items:Item[],capturedAt?:string}
const money=(n:number|null)=>n==null?'暂无报价':'¥'+(n/100).toLocaleString('zh-CN',{minimumFractionDigits:2})
function external(url:string,text:string){
  return /^https:\/\//.test(url)?<a href={url} target="_blank" rel="noreferrer">{text} ↗</a>:null
}

function clues(item:Item){
 const params=item.evidence?.find(e=>e.kind==='参数图')
 const matches=params?.text.match(/低功耗蓝牙[（( ]*mesh[）)]?|蓝牙[ ]*mesh|蓝牙|bluetooth[ ]*mesh|bluetooth|wi[-‐‑ ]?fi|zigbee|matter|thread/gi)
 const labels=[...new Set([...(item.protocolHints||[]),...(matches||[])])]
 const gateway=item.evidence?.some(e=>e.kind==='网关要求')
 return {labels,gateway}
}
export function hasClue(item:Item){
 const {labels,gateway}=clues(item)
 return labels.length>0||gateway
}
function Hints({item}:{item:Item}){
 const {labels,gateway}=clues(item)
 if(!labels.length&&!gateway)return <small>待核实</small>
 return <>{labels.map(h=><Tag color="cyan" key={h}>{h}</Tag>)}{gateway&&<Tag color="gold">网关提示</Tag>}</>
}

export function MiShop({rev,onAdmit}:{rev:number,onAdmit?:()=>void}){
 const {message}=App.useApp()
 const [version,update]=useState(0)
 const links=useAssociations(rev+version)
 const {data,error}=useData<Snapshot>('mi-shop',rev+version)
 const [q,search]=useState(''),[category,select]=useState(''),[row,show]=useState<Item>(),[syncing,setSyncing]=useState(false)
 const syncPrices=async()=>{
  setSyncing(true)
  try{
   const r=await api<{total:number,newProducts:number,unchanged:number,priceUpdated:number,pendingAnomaly:number}>('mi-shop/sync-prices',{})
   message.success(`价格同步完成：变动 ${r.priceUpdated} 条，异常待核 ${r.pendingAnomaly} 条，未变 ${r.unchanged} 条，新商品 ${r.newProducts} 条`)
   update(v=>v+1)
   onAdmit?.()
  }catch(e){message.error((e as Error).message)}finally{setSyncing(false)}
 }
 if(error)return <Alert type="error" title={error}/>
 if(!data)return <Spin/>
 if(!data.items?.length)return <section className="panel"><Empty description="暂无商城报价。请在项目根目录执行 make collect-mi 后刷新。"/></section>
 const categories=[...new Set(data.items.map(x=>x.category))]
 const items=data.items.filter(x=>(!category||x.category===category)&&[x.name,x.family,x.goodsId,x.storeSku].join(' ').toLowerCase().includes(q.trim().toLowerCase()))
 const action=(item:Item)=>data.admitted?.includes(item.goodsId)?<Tag color="green">已入库</Tag>:onAdmit?<Review item={item} done={()=>{show(undefined);onAdmit()}}/>:null
 return <section className="panel">
  <div className="toolbar">
   <Input allowClear prefix={<SearchOutlined/>} placeholder="搜索商品名称或商城编号" value={q} onChange={e=>search(e.target.value)}/>
   <Select value={category} onChange={select} options={['',...categories].map(value=>({value,label:value?categoryName(value):'全部品类'}))}/>
   <Button loading={syncing} onClick={syncPrices}>同步价格变化</Button>
   <small>共 {fmt(items.length)} 个规格{links.loaded&&` · 已关联 ${items.filter(x=>links.find(x.goodsId)).length} 个`} · {data.capturedAt&&date(data.capturedAt)}</small>
  </div>
  {links.error&&<Alert type="warning" title={links.error}/>}
  <Table<Item> rowKey="goodsId" dataSource={items} scroll={{x:810}} pagination={{pageSize:12,showSizeChanger:false}} columns={[
   {title:'商品规格',render:(_,x)=><><b>{x.name}</b><br/><small>{categoryName(x.category)} · {x.goodsId}</small></>},
   {title:'商城售价',width:138,sorter:(a,b)=>(a.priceFen??Infinity)-(b.priceFen??Infinity),render:(_,x)=><><b style={{color:'#087e78'}}>{money(x.priceFen)}</b>{x.marketPriceFen!=null&&x.priceFen!=null&&x.marketPriceFen>x.priceFen&&<div><small><del>{money(x.marketPriceFen)}</del></small></div>}</>},
   {title:'技术型号',width:230,render:(_,x)=>links.loaded?<Association id={x.goodsId} link={links.find(x.goodsId)}/>:null},
   {title:'库存提示',width:104,render:(_,x)=>x.onSale===false?'未在售':x.stock==null?'未知':x.stock?'有货':'暂无库存'},
   {title:'操作',width:onAdmit?248:220,render:(_,x)=><>{action(x)}<Button type="link" onClick={()=>show(x)}>详情</Button>{external(x.url,'商城')}</>}
  ]}/>
  <small>商城编号不能替代国行零售型号。报价与协议线索仅供审核参考，不自动发布。</small>
  <Drawer title="商城规格与来源" size={520} footer={row&&onAdmit?action(row):null} open={!!row} onClose={()=>show(undefined)}>
   {row&&<>
    <h3>{row.name}</h3>
    {links.loaded&&<Association id={row.goodsId} link={links.find(row.goodsId)} done={()=>{show(undefined);update(v=>v+1)}}/>}
    <Hints item={row}/>
    <p>{row.family} · {categoryName(row.category)}</p>
    <p>售价　<b>{money(row.priceFen)}</b>　市场价　{money(row.marketPriceFen)}</p>
    <p>商城商品编号　{row.goodsId}　SKU　{row.storeSku||'未知'}</p>
    <p>采集于 {date(row.capturedAt)}　{external(row.url,'小米商城')}　{row.imageUrl&&external(row.imageUrl,'商品图')}</p>
    <Alert type="info" showIcon title="以下为商品系列线索，需核对具体规格。网关要求不能证明设备支持直连。"/>
    {row.protocolHints?.length?<p>标题提及　{row.protocolHints.join('、')}</p>:null}
    {row.evidence?.map(e=><div key={e.kind}><p><b>{e.kind}</b>　{external(e.url,'核对原图')}</p><p>识别片段　{e.text}</p></div>)}
    {!row.evidence?.length&&!row.protocolHints?.length&&<p>未提取到协议线索，请核对官方参数页。</p>}
   </>}
  </Drawer>
 </section>
}
