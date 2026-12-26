import {useState} from 'react'
import {Review} from './Review'
import {Segmented,Alert,Button,Drawer,Input,Select,Spin,Table,Tabs,Tag,Empty} from 'antd'
import {SearchOutlined} from '@ant-design/icons'
import {date,fmt,useData} from './api'

type Member={memberKind:string,siid:number,iid:number,service:string,type:string,description?:string,access?:string[],format?:string}
export type Row={batch:string,key:string,kind:string,status:string,captured:string,model:string,version:number,category:string,capabilities:number,member:Member|null}
type Fact<T>={payload:T,item_key:string,review_status:string,source_url:string,review_note?:string,captured_at:string,content_hash:string}
type Detail={binding?:{Brand:string,Name:string,SKU:string,URL:string},device:Fact<{model:string,type:string,version:number}>,members:Fact<Member>[],history:{batch:string,captured:string,status:string,payload:unknown}[]}
type List={total:number,items:Row[],categories:string[]|null}
const states:Record<string,string>={pending:'待审核',approved:'已通过',rejected:'已拒绝',revoked:'已撤销'}
const kinds:Record<string,string>={property:'属性',action:'动作',event:'事件'}
function statusTag(s:string){return <Tag color={({pending:'orange',approved:'green',rejected:'red'} as Record<string,string>)[s]}>{states[s]}</Tag>}
const code=(s:string)=>s.split(':')[3]
function memberName(m:Member){return code(m.service)+'.'+code(m.type)}
function Facts({row,rev}:{row:Row,rev:number}){
 const {data,error}=useData<Detail>('detail/'+row.batch,rev)
 if(!data)return error?<Alert title={error} type="error"/>:<Spin/>
 const {device:d,members,history}=data
 const focus=members.find(x=>x.item_key===row.key)||d
 return <>
 <div className="row"><b>{row.model}　V{row.version}</b>{statusTag(focus.review_status)}</div>
 <p className="mono">{row.key}</p>
 <div className="row"><small>采集于 {date(focus.captured_at)}</small><a href={focus.source_url} target="_blank" rel="noreferrer">查看 MIoT 来源 ↗</a></div>
 {data.binding&&<p>{data.binding.Brand} · {data.binding.Name} · <a href={data.binding.URL} target="_blank" rel="noreferrer">{data.binding.SKU} ↗</a></p>}
 {focus.review_note&&<p>审核记录　{focus.review_note}</p>}
 <Tabs items={[
 {key:'members',label:'能力声明 ('+members.length+')',children:members.length?<Table size="small" scroll={{x:640}} pagination={false} rowKey="item_key" dataSource={members} columns={[
 {title:'类别',width:58,render:(_,x)=>kinds[x.payload.memberKind]},
 {title:'服务 / 成员',width:94,render:(_,x)=>x.payload.siid+' / '+x.payload.iid},
 {title:'接口',render:(_,x)=><span className="mono">{memberName(x.payload)}<br/><small>{x.payload.description}</small></span>},
 {title:'权限 · 格式',width:142,render:(_,x)=><small>{[...(x.payload.access||[]),x.payload.format].filter(Boolean).join(' · ')||'—'}</small>},
 {title:'状态',render:(_,x)=>statusTag(x.review_status)}
 ]}/>:<Empty description="仅采集到目录索引，尚无规格详情"/>},
 {key:'data',label:'采集记录',children:<pre>{JSON.stringify({device:d,members},null,2)}</pre>},
 {key:'history',label:'其他批次',children:history.length?history.map(x=><div key={x.batch}>{date(x.captured)} {statusTag(x.status)}<pre>{JSON.stringify(x.payload,null,2)}</pre></div>):<Empty description="此规格没有其他批次"/>}
 ]}/>
 </>
}

export function Devices({rev,review=false}:{rev:number,review?:boolean}){
 const [q,search]=useState(''),[category,filter]=useState(''),[status,setStatus]=useState(review?'pending':'')
 const [page,go]=useState(1),[row,show]=useState<Row>()
 const [kind,change]=useState('device'),[selected,select]=useState<Row[]>([]),[version,update]=useState(0)
 const params=new URLSearchParams({q,category,status,kind,page:String(page)})
 const {data,error}=useData<List>('items?'+params,rev+version)
 const reset=()=>{go(1);select([])}
 return <section className="panel">
 {review&&<div className="toolbar">
 <Segmented value={kind} options={[{value:'device',label:'规格与商品映射'},{value:'capability',label:'能力声明'}]} onChange={x=>{change(x);reset()}}/>
 <span>已选 {selected.length} 条</span>
 <Review rows={selected} done={()=>{reset();update(v=>v+1)}}/>
 <small>{kind==='device'?'逐条核实商品映射':'可批量确认已核实的能力'}</small></div>}
 <div className="toolbar">
 <Input allowClear prefix={<SearchOutlined/>} placeholder="搜索技术型号或规格 URN" value={q} maxLength={160} onChange={e=>{search(e.target.value);reset()}}/>
 <Select showSearch value={category} onChange={x=>{filter(x);reset()}} options={['',...data?.categories||[]].map(value=>({value,label:value||'全部品类'}))}/>
 <Select value={status} onChange={x=>{setStatus(x);reset()}} options={Object.entries({'':'全部状态',...states}).map(([value,label])=>({value,label}))}/>
 <small>{data?'共 '+fmt(data.total)+' 条':''}</small></div>
 {error?<Alert type="error" title={error}/>:<Table<Row> rowSelection={review?{type:kind==='device'?'radio':'checkbox',selectedRowKeys:selected.map(x=>x.batch+x.key),onChange:(_,rows)=>select(rows),getCheckboxProps:x=>({disabled:x.status!=='pending'})}:undefined} dataSource={data?.items} loading={!data} rowKey={x=>x.batch+x.key} scroll={{x:870}}
 pagination={{current:page,total:data?.total,pageSize:15,showSizeChanger:false,onChange:x=>{go(x);select([])}}}
 columns={[
 {title:'技术型号',render:(_,x)=><b>{x.model}</b>},
 {title:kind==='device'?'品类':'能力接口',render:(_,x)=>x.member?<span>{memberName(x.member)}<br/><small>{kinds[x.member.memberKind]} · {x.member.siid} / {x.member.iid}</small></span>:x.category},
 {title:'版本',width:68,render:(_,x)=>'V'+x.version},
 {title:'能力数',width:82,render:(_,x)=>x.capabilities||'—'},
 {title:'审核状态',width:106,render:(_,x)=>statusTag(x.status)},
 {title:'采集日期',width:120,render:(_,x)=><small>{date(x.captured).split(' ')[0]}</small>},
 {title:'操作',width:90,render:(_,x)=><Button type="link" onClick={()=>show(x)}>详情</Button>}
 ]}/>}
 <Drawer title="规格详情" size={710} open={!!row} onClose={()=>show(undefined)}>{row&&<Facts row={row} rev={rev+version}/>}</Drawer>
 </section>
}
