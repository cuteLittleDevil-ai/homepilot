import {useState} from 'react'
import {categoryName} from './categories'
import {TechnicalHints} from './TechnicalHints'
import {Review} from './Review'
import {Segmented,Alert,Button,Drawer,Input,Select,Spin,Table,Tabs,Tag,Empty} from 'antd'
import {SearchOutlined} from '@ant-design/icons'
import {date,fmt,useData} from './api'

type Member={memberKind:string,siid:number,iid:number,service:string,type:string,description?:string,access?:string[],format?:string}
type Product={Brand:string,Name:string,SKU:string,URL:string,PriceFen?:number,PriceURL?:string,Protocols?:string[],ProtocolURL?:string}
export type Row={binding:Product|null,batch:string,key:string,kind:string,status:string,captured:string,model:string,version:number,category:string,capabilities:number,member:Member|null}
type Fact<T>={payload:T,item_key:string,review_status:string,source_url:string,review_note?:string,captured_at:string,content_hash:string}
type Detail={hints:Record<string,string>,binding?:Product,device:Fact<{model:string,type:string,version:number}>,members:Fact<Member>[],history:{batch:string,captured:string,status:string,payload:unknown}[]}
type List={total:number,items:Row[],categories:string[]|null}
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
function Facts({row,rev}:{row:Row,rev:number}){
 const {data,error}=useData<Detail>('detail/'+row.batch,rev)
 if(!data)return error?<Alert title={error} type="error"/>:<Spin/>
 const {device:d,members,history}=data
 return <>
 <div className="row"><b>{categoryName(row.category)}　{row.model} · V{row.version}</b>{members.length?statusTag(d.review_status):<Tag>待补采</Tag>}</div>
 <p>参考价　<Price product={data.binding}/>　{data.binding?.PriceURL&&<a href={data.binding.PriceURL} target="_blank" rel="noreferrer">价格来源 ↗</a>}</p>
 <p>支持协议　<Protocols product={data.binding}/>　{data.binding?.ProtocolURL&&<a href={data.binding.ProtocolURL} target="_blank" rel="noreferrer">协议来源 ↗</a>}</p>
 <p className="mono">{row.key}</p>
 <div className="row"><small>采集于 {date(d.captured_at)}</small><a href={d.source_url} target="_blank" rel="noreferrer">查看 MIoT 来源 ↗</a></div>
 {data.binding&&<p>{data.binding.Brand} · {data.binding.Name} · <a href={data.binding.URL} target="_blank" rel="noreferrer">{data.binding.SKU} ↗</a></p>}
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

export function Devices({rev,review=false}:{rev:number,review?:boolean}){
 const [q,search]=useState(''),[category,filter]=useState(''),[status,setStatus]=useState(review?'pending':'')
 const [page,go]=useState(1),[row,show]=useState<Row>()
 const [tab,change]=useState('device'),[selected,select]=useState<Row[]>([]),[version,update]=useState(0)
 const queue=review?(tab==='missing'?'missing':'ready'):''
 const params=new URLSearchParams({q,category,status,queue,page:String(page)})
 const {data,error}=useData<List>('items?'+params,rev+version)
 const reset=()=>{go(1);select([])}
 return <section className="panel">
 {review&&<div className="toolbar">
 <Segmented value={tab} options={[{value:'device',label:'商品审核'},{value:'missing',label:'待补采'}]} onChange={x=>{change(x);filter('');reset()}}/>
 {tab==='missing'?<small>缺少规格明细，暂不计入审核进度</small>:<>
 <Review rows={selected} done={()=>{reset();update(v=>v+1)}}/>
 <small>选择一款商品核实，技术提示不影响发布</small></>}</div>}
 <div className="toolbar">
 <Input allowClear prefix={<SearchOutlined/>} placeholder="搜索商品名、型号或协议" value={q} maxLength={160} onChange={e=>{search(e.target.value);reset()}}/>
 <Select showSearch={{optionFilterProp:'label'}} value={category} onChange={x=>{filter(x);reset()}} options={['',...data?.categories||[]].map(value=>({value,label:value?categoryName(value):'全部品类'}))}/>
 <Select value={status} onChange={x=>{setStatus(x);reset()}} options={Object.entries({'':'全部状态',...states}).map(([value,label])=>({value,label}))}/>
 <small>{data?'共 '+fmt(data.total)+' 条':''}</small></div>
 {error?<Alert type="error" title={error}/>:<Table<Row> rowSelection={review&&tab!=='missing'?{type:'radio',selectedRowKeys:selected.map(x=>x.batch+x.key),onChange:(_,rows)=>select(rows),getCheckboxProps:x=>({disabled:x.status!=='pending'})}:undefined} dataSource={data?.items} loading={!data} rowKey={x=>x.batch+x.key} scroll={{x:760}}
 pagination={{current:page,total:data?.total,pageSize:15,showSizeChanger:false,onChange:x=>{go(x);select([])}}}
 columns={[
 {title:'商品类别',width:136,render:(_,x)=><b title={x.category}>{categoryName(x.category)}</b>},
 {title:'商品 / 技术型号',render:(_,x)=><>{x.binding&&<div><b>{x.binding.Name}</b> · {x.binding.SKU}</div>}{x.model} <small>V{x.version}</small></>},
 {title:'参考价',width:110,render:(_,x)=><Price product={x.binding}/>},
 {title:'支持协议',width:148,render:(_,x)=><Protocols product={x.binding}/>},
 {title:'商品审核',width:106,render:(_,x)=>x.capabilities?statusTag(x.status):<Tag>待补采</Tag>},
 ...(review?[]:[{title:'采集日期',width:120,render:(_:unknown,x:Row)=><small>{date(x.captured).split(' ')[0]}</small>}]),
 {title:'操作',width:90,render:(_:unknown,x:Row)=><Button type="link" onClick={()=>show(x)}>详情</Button>}
 ]}/>}
 <Drawer title="规格详情" size={710} open={!!row} onClose={()=>show(undefined)}>{row&&<Facts row={row} rev={rev+version}/>}</Drawer>
 </section>
}
