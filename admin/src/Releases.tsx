import {Alert,App,Button,Grid,Input,Modal,Spin,Table,Tag} from 'antd'
import {useEffect,useState} from 'react'
import {DeltaPreview,LightProgress,type LightJob} from './RagLab'
import {ExportOutlined} from '@ant-design/icons'
import './release-ask.css'
import {api,date,useData} from './api'

const reasons={sku:'零售型号重复',device:'技术规格重复',missing:'缺少已发布证据'}
type Conflict={Kind:keyof typeof reasons,Value:string,Batch:string,Name:string}
type Plan={Parent:number,Devices:number,Capabilities:number,Waiting:number,Token:string,Changed:boolean,Conflict:boolean,Conflicts:Conflict[]}
type Version={release_id:number,parent_id:number|null,is_current:boolean,graph_status:string,published_at:string,devices:number,caps:number,note:string}
const status:Record<string,string>={pending:'待同步',ready:'已同步',failed:'同步失败'}
type IndexStatus={release:number,index:{snapshot:string;count:number}|null,lightReady:boolean}
function ReleaseIndexes({version:v,job,disabled,revision,start}:{
 version:Version;job?:LightJob;disabled:boolean;revision:number;start:(v:number)=>void
}){
 const synced=v.graph_status==='ready'
 const {data,error}=useData<IndexStatus>(synced?'rag/index?release='+v.release_id:'',revision)
 const [building,setBuilding]=useState(false)
 const {message}=App.useApp()
 const indexed=data?.release===v.release_id && data.index?.count===v.devices
 const active=!!job?.running && job.snapshot===data?.index?.snapshot
 const waiting=!synced?'待同步':error?'读取失败':!data?'读取中':'待构建'
 async function prepare(){
  setBuilding(true)
  try{
   if(!indexed){
    const result=await api<{release:number,count:number}>('rag/index',{graphVersion:v.release_id,light:false})
    if(result.release!==v.release_id||result.count!==v.devices)throw Error('本地索引与正式版本不一致，请刷新重试。')
   }
   start(v.release_id)
  }catch(e){message.error((e as Error).message)}finally{setBuilding(false)}
 }
 return <div className="release-indexes">
  <span>KG-RAG</span><Tag color={synced?'green':v.graph_status==='failed'?'red':'orange'}>{status[v.graph_status]}</Tag>
  <span>Vector / Hybrid</span><Tag title={error} color={indexed?'green':error?'red':'default'}>{indexed?'已就绪':building?'构建中':waiting}</Tag>
  <span>LightRAG</span><div className="release-actions">
   <Tag color={active?'blue':data?.lightReady?'green':'orange'}>{active?'构建中':data?.lightReady?'已就绪':waiting}</Tag>
   {synced && !data?.lightReady && <Button size="small" type="link" loading={building} disabled={disabled||!data||job?.running}
    title="按需构建本地索引，免费预览 LightRAG 方案，付费前单独确认" onClick={prepare}>一键构建</Button>}
  </div>
 </div>
}
export function Releases({rev}:{rev:number}){
 const [step,update]=useState(0),[note,setNote]=useState(''),[open,show]=useState(false),[busy,wait]=useState(false)
 const [syncing,sync]=useState(0)
 const [preview,setPreview]=useState(0),[light,setLight]=useState(false)
 const [job,setJob]=useState<LightJob>(),[revision,refresh]=useState(0)
 const [progressError,setProgressError]=useState('')
 useEffect(()=>{
  let live=true,timer:number
  async function poll(){
   try{
    const current=await api<LightJob>('rag/light')
    if(!live)return
    setJob(current);setProgressError('')
    if(!current.running)return
   }catch(e){if(!live)return;setProgressError((e as Error).message)}
   timer=window.setTimeout(poll,2000)
  }
  void poll()
  return ()=>{live=false;clearTimeout(timer)}
 },[revision,job?.running])
 const wide=Grid.useBreakpoint().md
 const {message}=App.useApp()
 const {data:p,error}=useData<Plan>('preview',step+rev)
 const versions=useData<Version[]>('releases',step+rev)
 if(error||versions.error)return <Alert type="error" title={error||versions.error}/>
 if(!p||!versions.data)return <Spin/>
 async function project(version:number){
  sync(version)
  try{
   const r=await api<{Models:number,Declarations:number}>('sync',{version})
   message.success('V'+version+' 已同步 '+r.Models+' 个商品、'+r.Declarations+' 条声明')
  }catch(e){message.error((e as Error).message)}finally{sync(0);update(v=>v+1)}
 }
 async function publish(){
  wait(true)
  try{
   const r=await api<{version:number}>('publish',{note,token:p!.Token})
   message.success('已发布 V'+r.version)
   show(false);setNote('');update(v=>v+1)
  }catch(e){message.error((e as Error).message)}finally{wait(false)}
 }
 const indexes=(v:Version)=><ReleaseIndexes version={v} job={job} revision={revision+Number(!!job?.running)}
  disabled={!!syncing||!!preview||!!progressError||!job} start={id=>{setLight(false);setPreview(id);refresh(r=>r+1)}}/>
 const actions=(v:Version)=><div className="release-actions">
   <Button type="primary" ghost disabled={v.graph_status!=='ready'||syncing===v.release_id} href={`#release-ask?version=${v.release_id}`} target="_blank" rel="noopener noreferrer">问答推荐 <ExportOutlined/></Button>
   <Button disabled={!!syncing} loading={syncing===v.release_id} onClick={()=>project(v.release_id)}>{v.graph_status==='ready'?'重新同步':'同步图谱'}</Button></div>
 return <>
 <section className="panel">
 <h3>发布预览 <small>当前版本　{p.Parent?'V'+p.Parent:'未发布'}</small></h3>
 <div className="toolbar"><b>完整快照</b><span>{p.Devices} 个商品</span><span>{p.Capabilities} 条能力</span><span>{p.Waiting} 个已审规格暂缓</span>
 <Button style={{marginLeft:'auto'}} type="primary" disabled={p.Conflict||!p.Changed||!p.Devices} onClick={()=>show(true)}>发布新版本</Button></div>
 {p.Conflict?<Alert type="warning" showIcon title="请核对冲突记录后再发布" description={
  p.Conflicts?.length?p.Conflicts.map(({Kind,Value,Batch,Name})=>
   <div className="release-conflict" key={JSON.stringify([Kind,Value,Batch])}>
    <span>{reasons[Kind]} · <b>{Value}</b></span>
    <span>{Name||Batch}</span>
    <Button size="small" href={'#devices?'+new URLSearchParams({conflict:Batch,kind:Kind,value:Value})}>前往处理</Button>
   </div>):<Button href="#devices">查看商品目录</Button>
 }/>:<Alert type="info" showIcon title={p.Changed?'包含已审核的商城商品与已映射的 MIoT 规格，技术声明随商品保留，不代表实际兼容。':'暂无可发布的变更。商品审核入库后即可发布，无需强制关联 MIoT。'}/>}
 </section>
 <section className="panel" style={{marginTop:20}}><h3>版本记录</h3>
 {progressError&&<Alert type="error" title={progressError}/>}
 {job && !job.trial && (job.running||job.error||job.total>0) && <div className="rag-management"><LightProgress job={job}/></div>}
 {preview>0 && <DeltaPreview automatic release={preview} light={light} setLight={setLight}
  close={()=>setPreview(0)} started={j=>{setPreview(0);setJob(j);refresh(r=>r+1)}}/>}
 <Table<Version> rowKey="release_id" dataSource={versions.data} scroll={wide?{x:1060}:undefined} columns={!wide?[{
  title:'版本与构建状态',render:(_,v)=><div className="release-mobile">
   <div><b>V{v.release_id}</b> {v.is_current&&<Tag color="cyan">当前</Tag>} {v.note}</div>
   <small>{date(v.published_at)} · {v.devices} 款 / {v.caps} 条能力</small>
   {indexes(v)}
   {actions(v)}
  </div>
 }]:[
 {title:'版本',render:(_,v)=><b>V{v.release_id} {v.is_current&&<Tag color="cyan">当前</Tag>}</b>},
 {title:'发布说明',dataIndex:'note'},
 {title:'商品 / 能力',render:(_,v)=>v.devices+' / '+v.caps},
 {title:'发布时间',render:(_,v)=>date(v.published_at)},
 {title:'索引与图谱',width:290,render:(_,v)=>indexes(v)},
 {title:'操作',fixed:'end',width:248,render:(_,v)=>actions(v)}
 ]}/>
 </section>
 <Modal title="确认发布目录" open={open} onCancel={()=>show(false)} onOk={publish} okText="确认发布" okButtonProps={{disabled:!note.trim()}} confirmLoading={busy}>
 <p>新版本将成为当前目录，包含 {p.Devices} 个商品和 {p.Capabilities} 条能力。历史快照保留，图谱需单独同步。</p>
 <Input.TextArea placeholder="填写发布说明" maxLength={250} value={note} onChange={e=>setNote(e.target.value)}/>
 </Modal></>
}
