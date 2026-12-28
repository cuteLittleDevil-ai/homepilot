import {Association,useAssociations} from './Association'
import {useState} from 'react'
import type {TableColumnsType} from 'antd'
import {categoryName} from './categories'
import {TechnicalHints} from './TechnicalHints'
import {Mapping,type Suggestions} from './Mapping'
import {Review} from './Review'
import {Segmented,Alert,Button,Checkbox,Drawer,Input,Select,Spin,Table,Tabs,Tag,Empty} from 'antd'
import {SearchOutlined} from '@ant-design/icons'
import {date,fmt,useData} from './api'

type Member={memberKind:string,siid:number,iid:number,service:string,type:string,description?:string,access?:string[],format?:string}
export type Product={Quote?:{goodsId:number},Brand:string,Name:string,SKU:string,URL:string,PriceFen?:number,PriceURL?:string,Protocols?:string[],ProtocolURL?:string}
export type Row={binding:Product|null,batch:string,key:string,kind:string,status:string,captured:string,model:string,version:number,category:string,capabilities:number,member:Member|null}
type Fact<T>={payload:T,item_key:string,review_status:string,source_url:string,review_note?:string,captured_at:string,content_hash:string}
type Detail={hints:Record<string,string>,binding?:Product,device:Fact<{model:string,type:string,version:number}>,members:Fact<Member>[],history:{batch:string,captured:string,status:string,payload:unknown}[]}
type List={total:number,items:Row[],categories:string[]|null}
type CommunityEntry={source:string,protocol?:string,brand:string,name:string,region?:string,skus:string[],models:string[],sourceUrl:string}
type CommunityIndex={loaded:number,byModel:Record<string,CommunityEntry[]>}
type PricePoint={priceFen:number|null,prevFen?:number|null,observedAt:string,status:string,kind:string,note?:string,url:string}
const states:Record<string,string>={pending:'待审核',approved:'已通过',rejected:'已拒绝',revoked:'已撤销'}
const kinds:Record<string,string>={property:'属性',action:'动作',event:'事件'}
function statusTag(s:string){return <Tag color={({pending:'orange',approved:'green',rejected:'red'} as Record<string,string>)[s]}>{states[s]}</Tag>}
const code=(s:string)=>s?.split(':')[3]||'未知'
function memberName(m:Member){return code(m.service)+'.'+code(m.type)}
function Price({product}:{product?:Product|null}){
 if(product?.PriceFen==null)return <small>待核实</small>
 const fen=product.PriceFen
 return <b>¥{Math.floor(fen/100).toLocaleString('zh-CN')}.{String(fen%100).padStart(2,'0')}</b>
}
function Protocols({product}:{product?:Product|null}){
 return product?.Protocols?.length?<>{product.Protocols.map(x=><Tag color="cyan" key={x}>{x}</Tag>)}</>:<small>待核实</small>
}
function PriceHistory({batch,rev}:{batch:string,rev:number}){
 const {data}=useData<PricePoint[]>('prices/'+encodeURIComponent(batch),rev)
 if(!data?.length)return null
 const yuan=(n:number)=>'¥'+Math.floor(n/100).toLocaleString('zh-CN')+'.'+String(n%100).padStart(2,'0')
 return <div style={{marginTop:16}}>
  <h4>价格历史（{data.length} 条）</h4>
  <Table<PricePoint> size="small" pagination={false} rowKey={x=>x.observedAt+x.kind} dataSource={data} columns={[
   {title:'报价',width:116,render:(_,x)=>x.priceFen==null?<small>暂无报价</small>:<b>{yuan(x.priceFen)}</b>},
   {title:'变动',width:100,render:(_,x)=>{
    if(x.priceFen==null||x.prevFen==null)return <small>{x.kind==='price_quote'?'—':'初始入库'}</small>
    const diff=x.priceFen-x.prevFen
    if(diff===0)return <small>无变化</small>
    return <Tag color={diff<0?'green':'volcano'}>{diff>0?'+':''}{(diff/100).toFixed(2)}</Tag>
   }},
   {title:'状态',width:78,render:(_,x)=>statusTag(x.status)},
   {title:'记录时间',render:(_,x)=><small>{date(x.observedAt)}</small>},
   {title:'来源',width:64,render:(_,x)=><a href={x.url} target="_blank" rel="noreferrer">原页 ↗</a>},
  ]}/>
 </div>
}
function Facts({row,rev}:{row:Row,rev:number}){
 const {data,error}=useData<Detail>('detail/'+row.batch,rev)
 if(!data)return error?<Alert title={error} type="error"/>:<Spin/>
 const {device:d,members,history}=data
 return <>
 <div className="row"><b>{categoryName(row.category)}　{row.model} · V{row.version}</b>{data.binding?statusTag(d.review_status):<Tag>技术资料</Tag>}</div>
 {data.binding&&<>
 <p>参考价　<Price product={data.binding}/>　{data.binding?.PriceURL&&<a href={data.binding.PriceURL} target="_blank" rel="noreferrer">价格来源 ↗</a>}</p>
 <p>支持协议　<Protocols product={data.binding}/>　{data.binding?.ProtocolURL&&<a href={data.binding.ProtocolURL} target="_blank" rel="noreferrer">协议来源 ↗</a>}</p>
 </>}
 <p className="mono">{row.key}</p>
 <div className="row"><small>采集于 {date(d.captured_at)}</small><a href={d.source_url} target="_blank" rel="noreferrer">查看 MIoT 来源 ↗</a></div>
 {data.binding&&<p>{data.binding.Brand} · {data.binding.Name} · <a href={data.binding.URL} target="_blank" rel="noreferrer">{data.binding.SKU} ↗</a></p>}
 {data.binding&&<PriceHistory batch={row.batch} rev={rev}/>}
 {d.review_note&&<p>审核记录　{d.review_note}</p>}
 <Tabs items={[
 {key:'summary',label:'采集概览',children:<TechnicalHints hints={data.hints} count={members.length}/>},
 {key:'members',label:'技术明细 ('+members.length+')',children:members.length?<Table size="small" scroll={{x:640}} pagination={false} rowKey="item_key" dataSource={members} columns={[
 {title:'类别',width:58,render:(_,x)=>kinds[x.payload.memberKind]},
 {title:'服务 / 成员',width:94,render:(_,x)=>x.payload.siid+' / '+x.payload.iid},
 {title:'接口',render:(_,x)=><span className="mono">{memberName(x.payload)}<br/><small>{x.payload.description}</small></span>},
 {title:'权限 · 格式',width:142,render:(_,x)=><small>{[...(x.payload.access||[]),x.payload.format].filter(Boolean).join(' · ')||'—'}</small>},
 {title:'提示',render:(_,x)=>['rejected','revoked'].includes(x.review_status)?'历史排除':data.hints[x.item_key]||'仅供参考'}
 ]}/>:<Empty description="仅采集到目录索引，尚无规格详情"/>},
 {key:'data',label:'采集记录',children:<pre>{JSON.stringify({device:d,members},null,2)}</pre>},
 {key:'history',label:'其他批次',children:history.length?history.map(x=><div key={x.batch}>{date(x.captured)} {statusTag(x.status)}<pre>{JSON.stringify(x.payload,null,2)}</pre></div>):<Empty description="此规格没有其他批次"/>}
 ]}/>
 </>
}

function ShopFacts({row,rev}:{row:Row,rev:number}){
 const b=row.binding!
 return <>
 <div className="row"><b>{categoryName(row.category)} · {b.Brand}</b>{statusTag(row.status)}</div>
 <h3>{b.Name}</h3>
 <p>商城编号　{b.Quote?.goodsId}　<a href={b.URL} target="_blank" rel="noreferrer">商品来源 ↗</a></p>
 <p>国行零售型号　{b.SKU||'待核实'}</p>
 <p>参考价　<Price product={b}/>　{b.PriceURL&&<a href={b.PriceURL} target="_blank" rel="noreferrer">价格来源 ↗</a>}</p>
 <p>支持协议　<Protocols product={b}/>　{b.ProtocolURL&&<a href={b.ProtocolURL} target="_blank" rel="noreferrer">协议来源 ↗</a>}</p>
 <p>采集于 {date(row.captured)}</p>

 <PriceHistory batch={row.batch} rev={rev}/>

 </>
}

export function Devices({rev,review=false,technical=false}:{rev:number,review?:boolean,technical?:boolean}){
 const [q,search]=useState(()=>technical?new URLSearchParams(location.hash.split('?')[1]).get('model')?.slice(0,160)||'':''),[category,filter]=useState(''),[status,setStatus]=useState('')
 const [association,setAssociation]=useState('')
 const [communityOnly,setCommunityOnly]=useState(false)
 const [page,go]=useState(1),[row,show]=useState<Row>()
 const [tab,change]=useState('ready'),[version,update]=useState(0)
 const queue=technical?tab:review?'review':'products'
 const params=new URLSearchParams({q,category,status,queue,association,page:String(page),...(technical&&communityOnly?{community:'1'}:{})})
 const {data,error}=useData<List>('items?'+params,rev+version)
 const community=useData<CommunityIndex>(technical?'community/index':'',rev)
 const links=useAssociations(rev+version,!technical)
 const goods=(x:Row)=>x.binding?.Quote?.goodsId||links.goods(x.batch)
 const mapping=useData<Suggestions>(technical?'':'community/suggestions',rev+version)
 const hitsOf=(model?:string)=>model?community.data?.byModel?.[model.toLowerCase()]||[]:[]
 const reset=()=>go(1)
 const columns:TableColumnsType<Row>=technical?[
  {title:'设备类别',render:(_,x)=><b>{categoryName(x.category)}</b>},
  {title:'技术型号',dataIndex:'model'},
  {title:'社区对照（零售型号）',render:(_,x)=>{
   const hits=hitsOf(x.model)
   const skus=[...new Set(hits.flatMap(h=>h.skus||[]))]
   if(!hits.length)return <small>—</small>
   return <>{skus.length?skus.map(s=><Tag color="green" key={s}>{s}</Tag>):<Tag color="blue">有条目</Tag>}{hits[0].protocol&&<Tag color="cyan">{hits[0].protocol}</Tag>}</>
  }},
  {title:'版本',width:80,render:(_,x)=>'V'+x.version},
  {title:'接口声明',width:112,render:(_,x)=>x.capabilities?fmt(x.capabilities)+' 条':'未采集'},
  {title:'采集日期',width:124,render:(_,x)=><small>{date(x.captured).split(' ')[0]}</small>},
 ]:[
  {title:'商品类别',width:140,render:(_,x)=><b title={x.category}>{categoryName(x.category)}</b>},
  {title:'商品 / 型号',render:(_,x)=><>{x.binding&&<div><b>{x.binding.Name}</b>{x.binding.SKU&&' · '+x.binding.SKU}</div>}{links.loaded&&goods(x)?<Association id={goods(x)} link={links.find(goods(x))}/>:<small>{x.model}</small>}
  {(mapping.data?.[x.batch]?.conflict||mapping.data?.[x.batch]?.warning)&&<Tag color="orange">需核对</Tag>}</>},
  {title:'参考价',width:110,render:(_,x)=><Price product={x.binding}/>},
  {title:'支持协议',width:148,render:(_,x)=><Protocols product={x.binding}/>},
  {title:'商品审核',width:106,render:(_,x)=>statusTag(x.status)},
 ]
 columns.push({title:'操作',width:90,render:(_,x)=><Button type="link" onClick={()=>show(x)}>详情</Button>})
 const empty=!technical&&!q&&!category&&!status
 return <section className="panel">
 <div className="toolbar">
 {!technical&&!review&&<Select style={{width:130}} value={association} onChange={v=>{setAssociation(v);reset()}} options={[{value:'',label:'全部关联状态'},{value:'auto',label:'自动关联'},{value:'manual',label:'人工关联'},{value:'none',label:'未关联'}]}/>}
 {technical&&<Segmented value={tab} options={[{value:'ready',label:'有接口明细'},{value:'missing',label:'仅目录索引'}]} onChange={x=>{change(x);filter('');reset()}}/>}
 <Input allowClear prefix={<SearchOutlined/>} placeholder={technical?'搜索技术型号或规格 URN':'搜索商品名、型号或协议'} value={q} maxLength={160} onChange={e=>{search(e.target.value);reset()}}/>
 <Select showSearch={{optionFilterProp:'label'}} value={category} onChange={x=>{filter(x);reset()}} options={['',...data?.categories||[]].map(value=>({value,label:value?categoryName(value):'全部品类'}))}/>
 {technical&&<Checkbox checked={communityOnly} onChange={e=>{setCommunityOnly(e.target.checked);reset()}}>只看社区命中</Checkbox>}
 {review&&<Button href="#technical">从技术资料关联商品</Button>}
 {review&&<Select value={status} onChange={x=>{setStatus(x);reset()}} options={Object.entries({'':'全部状态',...states}).map(([value,label])=>({value,label}))}/>}
 <small>{data?'共 '+fmt(data.total)+' 条':''}{technical&&community.data?.loaded?' · 社区对照表已加载 '+fmt(community.data.loaded)+' 条':''}</small></div>
 {links.error&&<Alert type="warning" title={links.error}/>}
 {mapping.error&&<Alert type="warning" title={"型号核对失败 · "+mapping.error}/>}
 {error?<Alert type="error" title={error}/>:<Table<Row> dataSource={data?.items} loading={!data} rowKey={x=>x.batch+x.key} scroll={{x:760}}
 locale={{emptyText:empty?<Empty description={review?'暂无商品审核记录。未关联商品的规格已单独收录。':'暂无已核实的国行商品。可从技术资料中选取规格，核实商品信息。'}><Button href="#mi-shop">查看商城报价</Button></Empty>:<Empty description="没有符合筛选条件的记录"/>}}
 pagination={{current:page,total:data?.total,pageSize:15,showSizeChanger:false,onChange:go}}
 columns={columns}/>}
 <Drawer title={technical?'技术资料详情':'商品详情'} size={710} open={!!row} onClose={()=>show(undefined)}
 footer={(technical||review)&&row?.status==='pending'&&row.capabilities>0?<Review link={technical} rows={[row]} done={()=>{show(undefined);reset();update(v=>v+1)}}/>:null}>
 {row&&links.loaded&&goods(row)&&<Association id={goods(row)} link={links.find(goods(row))} done={()=>{show(undefined);update(v=>v+1)}}/>}
 {row&&mapping.data?.[row.batch]&&<details open={!!(mapping.data[row.batch].conflict||mapping.data[row.batch].warning)} style={{marginBlock:12}}><summary style={{cursor:'pointer'}}>查看匹配依据</summary><Mapping navigate data={mapping.data[row.batch]}/></details>}
 {row?.kind==='shop_product'?<ShopFacts row={row} rev={rev+version}/>:row&&<Facts row={row} rev={rev+version}/>}</Drawer>
 </section>
}
