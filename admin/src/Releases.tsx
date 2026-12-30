import {Alert,App,Button,Grid,Input,Modal,Spin,Table,Tag} from 'antd'
import {useState} from 'react'
import {ReleaseAsk} from './ReleaseAsk'
import {api,date,useData} from './api'

const reasons={sku:'零售型号重复',device:'技术规格重复',missing:'缺少已发布证据'}
type Conflict={Kind:keyof typeof reasons,Value:string,Batch:string,Name:string}
type Plan={Parent:number,Devices:number,Capabilities:number,Waiting:number,Token:string,Changed:boolean,Conflict:boolean,Conflicts:Conflict[]}
type Version={release_id:number,parent_id:number|null,is_current:boolean,graph_status:string,published_at:string,devices:number,caps:number,note:string}
const status:Record<string,string>={pending:'待同步',ready:'已同步',failed:'同步失败'}
export function Releases({rev}:{rev:number}){
 const [step,update]=useState(0),[note,setNote]=useState(''),[open,show]=useState(false),[busy,wait]=useState(false)
 const [syncing,sync]=useState(0)
 const wide=Grid.useBreakpoint().sm
 const [asking,ask]=useState<Version>()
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
 <Table<Version> rowKey="release_id" dataSource={versions.data} scroll={{x:760}} columns={[
 {title:'版本',render:(_,v)=><b>V{v.release_id} {v.is_current&&<Tag color="cyan">当前</Tag>}</b>},
 {title:'发布说明',dataIndex:'note'},
 {title:'商品 / 能力',render:(_,v)=>v.devices+' / '+v.caps},
 {title:'发布时间',render:(_,v)=>date(v.published_at)},
 {title:'图谱状态',render:(_,v)=><Tag color={v.graph_status==='ready'?'green':v.graph_status==='failed'?'red':'orange'}>{status[v.graph_status]}</Tag>},
 {title:'操作',fixed:'end',width:wide?224:122,render:(_,v)=><div className="release-actions">
   <Button type="primary" ghost disabled={v.graph_status!=='ready'||syncing===v.release_id} onClick={()=>ask(v)}>问答推荐</Button>
   <Button disabled={!!syncing} loading={syncing===v.release_id} onClick={()=>project(v.release_id)}>{v.graph_status==='ready'?'重新同步':'同步图谱'}</Button></div>}
 ]}/>
 </section>
 {asking&&<ReleaseAsk version={asking.release_id} devices={asking.devices} close={()=>ask(undefined)}/>}
 <Modal title="确认发布目录" open={open} onCancel={()=>show(false)} onOk={publish} okText="确认发布" okButtonProps={{disabled:!note.trim()}} confirmLoading={busy}>
 <p>新版本将成为当前目录，包含 {p.Devices} 个商品和 {p.Capabilities} 条能力。历史快照保留，图谱需单独同步。</p>
 <Input.TextArea placeholder="填写发布说明" maxLength={250} value={note} onChange={e=>setNote(e.target.value)}/>
 </Modal></>
}
