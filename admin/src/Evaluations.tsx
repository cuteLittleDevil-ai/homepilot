import {SceneCriteria,SceneSummary,setName} from './EvalScene'
import {RetrievalMode,RoutingProcess,type Routing} from './RetrievalMode'
import {useEffect,useState} from 'react'
import {Alert,Button,Collapse,Empty,Progress,Segmented,Select,Spin,Tag} from 'antd'
import {CaretRightOutlined} from '@ant-design/icons'
import {api,date,useData} from './api'
import {EvalQuestions,sourceName,type Question as EvalQuestion} from './EvalQuestions'

type Metric={name:string;k:number;recall:number;hit:number;p50:number;p95:number;positive:number;emptyCorrect:number;violations:number;notes:number}
type Result={ids:string[];matches:number;ms:number;note?:string}
type Stage={name:string;ms:number;detail:string
 routes?:{name:string;count:number;ms:number;message?:string;ids?:string[]}[]
 filters?:{label:string;value:string;before:number;after:number}[]}
type Question=EvalQuestion&{routing?:Routing;steps?:Stage[];results?:Result[]}
type Report={
 adaptive?:boolean
 id:string;status:'running'|'complete'|'failed'|'cancelled';error?:string;started:string;elapsedMs:number
 version:number;snapshot:string;split:string;revision:string;done:number;cases:Question[];metrics:Metric[];names:Record<string,string>
}
type History={reports:Report[];error?:string;dev:number;test:number;scene:number;revision:string}
type Version={release_id:number;graph_status:string;is_current:boolean}
const labels={running:'运行中',complete:'已完成',failed:'中断',cancelled:'已停止'}
const pct=(n:number)=>(n*100).toFixed(1)+'%'
const ms=(n:number)=>n>0&&n<0.1?'< 0.1 ms':n>=1000?(n/1000).toFixed(2)+' s':n.toFixed(1)+' ms'


function ScoreTable({report:r}:{report:Report}){
 const final=r.metrics.at(-1)!
 const decisions=r.cases.flatMap(q=>q.routing?[q.routing]:[])
 const negatives=r.done-final.positive
 return <>
  {r.split==='scene'&&<SceneSummary scenes={r.cases.slice(0,r.done).flatMap(q=>q.scene?[q.scene]:[])}/>}
  <div className="eval-stats">
   <div>最终命中率 Hit@3<b>{final.positive?pct(final.hit):'—'}</b><small>{final.positive} 道有目标商品的题</small></div>
   <div>应答为空的题<b>{negatives?final.emptyCorrect+' / '+negatives:'—'}</b><small>正确返回空结果</small></div>
   <div>误推荐题数<b>{final.violations}</b><small>包含参考集合外的商品</small></div>
   <div>问答 P95<b>{ms(final.p95)}</b><small>服务端端到端耗时</small></div>
  </div>
  {decisions.length>0&&<small>LightRAG 选用 {decisions.filter(d=>d.routes.includes('LightRAG')).length} / {decisions.length} 题 · 平均每题 {(decisions.reduce((n,d)=>n+d.routes.length,0)/decisions.length).toFixed(2)} 组检索 · 补检 {decisions.filter(d=>d.fallback).length} / {decisions.length} 题 · 平均路由决策 {ms(decisions.reduce((n,d)=>n+d.ms,0)/decisions.length)}。Vector 和 Hybrid 共享一次检索，目录直查计一组。</small>}
  <div className="eval-scroll">
   <table><thead><tr><th>阶段</th><th>截取</th><th>召回率 Recall</th><th>命中率 Hit</th><th>P50</th><th>P95</th><th>未参与</th></tr></thead>
   <tbody>{r.metrics.map(m=><tr key={m.name}>
    <th>{m.name}</th><td>前 {m.k}</td>
    {[m.recall,m.hit].map((v,i)=><td key={i}>{!m.positive||m.notes===r.done?'—':<span className="eval-meter"><i style={{width:pct(v)}}/>{pct(v)}</span>}</td>)}
    <td>{m.notes===r.done?'—':ms(m.p50)}</td><td>{m.notes===r.done?'—':ms(m.p95)}</td><td>{m.notes} 题</td>
   </tr>)}</tbody></table>
  </div>
  <small>召回率按每题找回的参考商品比例取平均，命中率按至少找回一款的题数计算。无目标商品的题单列。{r.adaptive?'仅统计自适应最终推荐，展开题目查看路由。':'未参与按未命中计，不计入耗时分位数。RRF 耗时累计至融合结束，最终推荐只取前 3 款。'}</small>
 </>
}

function RouteSummary({q}:{q:Question}){
 const route=q.routing
 if(!route)return null
 const first=route.fallback?route.routes.slice(0,-1):route.routes
 const last=q.results?.at(-1)
 return <div className="eval-path">
  <span>首轮</span><b>{first.join(' / ')}</b>
  {route.fallback&&<><span>→ 补检</span><b>{route.routes.at(-1)}</b></>}
  {last&&<span>→ {last.ids.length?'推荐 '+last.ids.length+' 款':'无推荐'} · {ms(last.ms)}</span>}
 </div>
}

function Details({q,r}:{q:Question;r:Report}){
 const chips=(ids:string[],ranked:boolean)=>ids.length?ids.map((id,i)=><Tag key={id} title={id} color={!ranked?'default':q.gold.includes(id)?'cyan':'orange'}>{ranked?'#'+(i+1)+' ':''}{r.names[id]}</Tag>):'无'
 return <div className="eval-detail">
  <small>{sourceName(q)} · {q.difficulty&&q.difficulty+' · '}{q.reviewedAt?'人工已审 · '+date(q.reviewedAt):'待审核'} {q.note}</small>
  {q.scene&&<SceneCriteria scene={q.scene} gold={q.gold} scored={!!q.results}/>}
  {q.routing&&<RoutingProcess routing={q.routing}/>}
  {q.routing&&(q.steps?.length?<section className="eval-stages">
   <strong>实际执行过程</strong>
   <small>按调用顺序展示。每路列出前 6 款，点击查看商品。并行耗时不可相加。</small>
   <ol>{q.steps.map((step,i)=><li key={i}>
    <div className="eval-line"><b>{step.name==='并行召回'?(q.steps!.slice(0,i).some(s=>s.routes)?'补检召回':'首轮召回'):step.name}</b><span>{ms(step.ms)}</span></div>
    {step.routes?.length?step.routes.map(route=>route.message?
     <small key={route.name}>{route.name} 未参与排名 · {route.message}</small>:
     <details key={route.name}><summary>{route.name} · 召回 {route.count} 款 · {ms(route.ms)}</summary>
      {chips(route.ids??[],true)}
     </details>):<small>{step.detail}</small>}
    {step.filters?.map((f,j)=><small key={j}>{f.label}「{f.value}」 · {f.before} → {f.after} 款</small>)}
   </li>)}</ol>
  </section>:<small>这份历史报告未保存分步耗时和召回商品，重新评测后可查看。</small>)}
  <div><b>参考商品</b><span>{chips(q.gold,false)}</span></div>
  {q.results?.map((x,i)=><div key={i}><b>{r.metrics[i].name}<small>{x.note?'未参与':ms(x.ms)}</small></b>
   <span>{x.note||chips(x.ids,true)}</span></div>)}
 </div>
}

function outcome(q:Question){
 const x=q.results?.at(-1)
 if(!x)return '待评测'
 if(x.matches<x.ids.length)return '含误推荐'
 if(!q.gold.length)return '正确留空'
 return x.matches?'命中':'未命中'
}

function ReportView({r}:{r:Report}){
 const [issues,onlyIssues]=useState(false)
 const rows=r.cases.flatMap((q,index)=>{
  const result=outcome(q)
  const missing=q.results&&q.scene?.roles.some(role=>!role.recommended)
  const issue=result==='未命中'||result==='含误推荐'||!!missing||q.scene?.routeOK===false
  if(issues&&!issue)return []
  return [{key:String(index),label:<div className="eval-row"><div className="eval-line">
   <span>{index+1}. {q.query}</span><span>{q.scene&&q.results&&<>
    {q.scene.routeOK!=null&&<Tag color={q.scene.routeOK?'cyan':'orange'}>{q.scene.routeOK?'路由符合':'路由偏离'}</Tag>}
    <Tag color={missing?'orange':'cyan'}>能力 {q.scene.roles.filter(role=>role.recommended).length}/{q.scene.roles.length}</Tag>
   </>}<small>{q.kind} · 参考 {q.gold.length} 款</small> <Tag color={issue?'orange':q.results?'cyan':'default'}>{result}</Tag></span>
  </div><RouteSummary q={q}/></div>,children:<Details q={q} r={r}/>}]
 })
 return <>
  <section className="panel">
   <div className="eval-line"><h3>V{r.version} · {setName(r.split)} · {r.adaptive?'自适应 RAG':'四路全量'} <Tag color={r.status==='complete'?'green':r.status==='running'?'processing':'orange'}>{labels[r.status]}</Tag></h3>
    <span>{r.done} / {r.cases.length} 题 · {ms(r.elapsedMs)}</span></div>
   <small title={r.snapshot}>{date(r.started)} · 题库 {r.revision} · 快照 {r.snapshot.slice(0,10)}</small>
   <div><Tag color={r.cases.every(c=>c.reviewedAt)?'green':'orange'}>{r.cases.every(c=>c.reviewedAt)?'人工已审':'试跑 · 人工已审 '+r.cases.filter(c=>c.reviewedAt).length+' / '+r.cases.length+'，仅供调试'}</Tag></div>
   {r.status==='running'&&<Progress percent={Math.floor(r.done/r.cases.length*100)}/>}
   {r.error&&<Alert type="error" title={r.error}/>}
   {r.done>0?<ScoreTable report={r}/>:<Empty description={r.status==='running'?'正在运行第 1 题…':'尚无完成的题目'}/>}
  </section>
  <section className="panel">
   <div className="eval-line"><h3>逐题核对</h3>
    <Segmented value={issues?'issues':'all'} options={[{value:'all',label:'全部'},{value:'issues',label:r.split==='scene'?'仅看问题':'仅看推荐错误'}]} onChange={v=>onlyIssues(v==='issues')}/>
   </div>
   <small>{r.adaptive?'展开题目查看选路依据、每轮召回和筛选过程。':'展开对比原始排名。'}绿色标注命中的参考商品，橙色标注集合外商品。最终推荐至少命中一款且不含集合外商品才标记为命中。</small>
   {rows.length?<Collapse items={rows}/>:<Empty description="已完成的题目里没有推荐错误"/>}
  </section>
 </>
}

export function Evaluations(){
 const releases=useData<Version[]>('releases')
 const ready=releases.data?.filter(v=>v.graph_status==='ready')??[]
 const [selection,select]=useState<number>()
 const version=selection??ready[0]?.release_id
 const [adaptive,setAdaptive]=useState(false)
 const [split,setSplit]=useState('dev')
 const [view,change]=useState('cases')
 const [history,show]=useState<History>()
 const [chosen,choose]=useState('')
 const [refresh,reload]=useState(0)
 const [busy,wait]=useState(false)
 const [error,setError]=useState('')
 const [pollError,setPollError]=useState('')
 useEffect(()=>{
  let live=true,timer:number
  async function poll(){
   try{
    const data=await api<History>('evaluations?version='+(version??0))
    if(!live)return
    show(data);setPollError('')
    if(!data.reports.some(r=>r.status==='running'))return
   }catch(e){if(!live)return;setPollError((e as Error).message)}
   timer=window.setTimeout(poll,1800)
  }
  void poll()
  return ()=>{live=false;clearTimeout(timer)}
 },[refresh,version])
 const reports=history?.reports??[]
 const active=reports.find(r=>r.status==='running')
 const report=reports.find(r=>r.id===chosen)??reports[0]
 async function submit(){
  if(busy)return
  wait(true);setError('')
  try{
   const result=await api<{id:string}>(active?'evaluations/'+active.id+'/cancel':'evaluations',active?{}:{version,split,adaptive})
   choose(result.id);change('results')
  }catch(e){setError((e as Error).message)}
  finally{wait(false);reload(x=>x+1)}
 }
 const problem=error||pollError||history?.error||releases.error
 return <div className="evaluations">
  <section className="panel">
   <div className="eval-line"><h3>批量评测</h3><Tag color="cyan">本地运行 · 不调用 DeepSeek</Tag></div>
   {history?<div className="eval-controls">
    <Select aria-label="评测版本" placeholder="选择正式版本" value={version} disabled={!!active||busy} onChange={select}
     options={ready.map(v=>({label:'正式版 V'+v.release_id+(v.is_current?'（当前）':'（历史）'),value:v.release_id}))}/>
    <Segmented value={split} disabled={!!active||busy} onChange={setSplit}
     className="eval-splits" options={(['dev','test','scene'] as const).map(value=>({value,label:setName(value)+' · '+history[value]+' 题'}))}/>
    <RetrievalMode adaptive={active?!!active.adaptive:adaptive} disabled={!!active||busy} change={setAdaptive}/>
    <Button type={active?'default':'primary'} loading={busy} disabled={!active&&!version} icon={active?undefined:<CaretRightOutlined/>} onClick={submit}>{active?'停止 V'+active.version+' 评测':'开始评测'}</Button>
   </div>:!problem&&<Spin/>}
   <small>初稿根据发布时的型号、价格与能力声明确定参考商品。评测检索覆盖和推荐约束，不验证设备联动。运行期间会占用本地检索服务，离开页面后仍会继续。</small>
   {problem&&<Alert type="error" title={problem}/>}
  </section>
  <Segmented className="eval-tabs" options={[{label:'题目与答案',value:'cases'},{label:'报告与历史',value:'results'}]} value={view} onChange={change}/>
  {view==='cases' ? version ? <EvalQuestions key={version+'-'+split} version={version} split={split} onSaved={target=>{setSplit(target);reload(x=>x+1)}}/> : <Empty description="请先同步正式图谱"/> : report?<><div className="eval-line"><b>最近记录 · {reports.length}</b>
   <Select aria-label="历史评测" value={report.id} onChange={choose} options={reports.map(r=>({value:r.id,label:date(r.started)+' · V'+r.version+' · '+setName(r.split)+' · '+(r.adaptive?'自适应 RAG':'四路全量')+' · '+labels[r.status]}))}/>
  </div><ReportView key={report.id} r={report}/></>:history&&<section className="panel"><Empty description="还没有评测记录，可先运行开发集建立基线。"/></section>}
 </div>
}
