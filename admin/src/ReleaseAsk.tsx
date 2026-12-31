import {RetrievalMode,RoutingProcess,type Routing} from './RetrievalMode'
import {useEffect,useState} from 'react'
import {Alert,Button,Grid,Input,Select,Spin,Tag} from 'antd'
import {ArrowLeftOutlined,SearchOutlined,PictureOutlined,ExportOutlined,FieldTimeOutlined} from '@ant-design/icons'
import {AddFromAsk} from './EvalQuestions'
import {api,useData} from './api'

type Fusion = {id:string; name:string; fusionRank:number; ranks:number[]; rrf:number}
type Product = Fusion & {
  model:string; sku:string; image:string; url:string
  priceFen:number|null; features:string[]|null; similarity:number; score:number
}
type Version = {release_id:number; devices:number; graph_status:string; is_current:boolean}
type Trace = {
  routing?:Routing
  recall?:{skipped?:boolean; name:string; ms:number; count:number; message?:string}[]
  fusion?:(Fusion & {eligible:boolean})[]
  steps:{name:string; detail:string; ms:number; failed?:boolean}[]
  filters:{label:string; value:string; before:number; after:number}[]
  candidates:number; minScore:number; serverMs:number
}
type Answer = {version:number; items:Product[]; trace:Trace}
type Run = {total:number; items:Product[]; trace?:Trace; error?:string}
const questions = ['150 元以内，哪些开关支持双击？','怎么检测房间里有没有人？','推荐能设置目标湿度的加湿器']
const ms=(value:number)=>value<0.01?'< 0.01 ms':value.toFixed(value<1?2:1)+' ms'
const money=(fen:number)=>'¥'+(fen/100).toLocaleString('zh-CN')

function ProductCard({item:p,rank,trace}:{item:Product; rank:number; trace:Trace}){
  const [failed,setFailed]=useState(false)
  const model=[p.sku,p.model].filter(Boolean).join(' · ')
  const reasons=trace.filters.map(f=>{
    if(f.label==='预算' && p.priceFen!=null)return '参考价 '+money(p.priceFen)+'，符合「'+f.value+'」'
    if(f.label==='图谱声明')return '图谱已声明「'+f.value+'」'
    return f.label+'「'+f.value+'」'
  })
  const bonus=Math.round(p.score-p.similarity-p.rrf)
  return <article className="release-product">
    <div className="release-photo">
      {!failed && /^https:\/\/[^/]+\.mi-img\.com\//i.test(p.image)
        ? <img src={p.image} alt={p.name} referrerPolicy="no-referrer" onError={()=>setFailed(true)}/>
        : <span><PictureOutlined/> 暂无图片</span>}
    </div>
    <div>
      <div className="release-product-title">
        <b><i>#{rank}</i>{p.name}</b>
        <span>{p.priceFen==null?'价格待核实':money(p.priceFen)}</span>
      </div>
      <div className="release-model">{model || '型号待核实'}</div>
      <p className="ask-reason">{reasons.length?reasons.join('，')+'。':'根据检索排名和商品资料与问题的语义相似度入选。'}</p>
      <div className="release-features">
        {p.features?.length ? <><span>能力声明</span>{p.features.map(f=><Tag key={f} color="cyan">{f}</Tag>)}</>
          : <span>具体能力请核实。</span>}
      </div>
      {p.fusionRank>0?<><div className="ask-ranks">
        <b>融合 #{p.fusionRank}</b>
        {trace.recall?.map((r,i)=>p.ranks[i]>0 && <span key={r.name}>{r.name} #{p.ranks[i]}</span>)}
      </div>
      <div className="ask-score">相似度 {p.similarity.toFixed(5)} + RRF {p.rrf.toFixed(5)}{bonus>0 && ' + 条件加分 1'} ≈ <b>排序分 {p.score.toFixed(5)}</b></div></>:<Tag color="cyan">正式目录精确匹配</Tag>}
      {p.url.startsWith('https://') && <a href={p.url} target="_blank" rel="noreferrer">查看商品来源 <ExportOutlined/></a>}
    </div>
  </article>
}

function RecallBreakdown({trace:t}:{trace:Trace}){
  return <div className="ask-routes">
    {t.recall?.map(r=><div key={r.name}>
      <div><b>{r.name}</b>{r.skipped?<span>{r.name==='LightRAG'?'见路由决策':'未选用'}</span>:<><span>{r.count} 款</span><span>{ms(r.ms)}</span></>}</div>
      {r.message && <div className="ask-route-note">{r.message}</div>}
    </div>)}
  </div>
}

function FusionList({trace:t}:{trace:Trace}){
  return <details className="ask-fusion">
    <summary>查看原始名次与融合得分</summary>
    <small>每路贡献 1 /（60 + 名次），未命中不计分，同一路只计一次。</small>
    {t.fusion?.map(row=><div key={row.id} className="ask-entry">
      <div className="ask-heading"><b>#{row.fusionRank} {row.name}</b><span>{row.rrf.toFixed(5)}</span></div>
      <div className="ask-ranks">
        <b className={row.eligible?'':'ask-excluded'}>{row.eligible?'进入精排':'已过滤'}</b>
        {t.recall?.map((r,i)=>row.ranks[i]>0 && <span key={r.name} title={`贡献 ${(1/(60+row.ranks[i])).toFixed(6)}`}>{r.name} #{row.ranks[i]}</span>)}
      </div>
    </div>)}
  </details>
}

function CallTrace({run}:{run:Run}){
  const wide=Grid.useBreakpoint().lg
  const t=run.trace
  if(!t)return null
  return <details className="panel ask-trace" open={wide||!!run.error}>
    <summary className="ask-heading"><span><FieldTimeOutlined/> 调用链路</span><b>{ms(run.total)}</b></summary>
    <small>浏览器往返总耗时，服务端处理 {ms(t.serverMs)}</small>
    <ol>{t.steps.map((step,i)=><li key={i} className={step.failed?'ask-failed':''}>
      <div className="ask-heading"><b>{step.name}</b><span>{ms(step.ms)}</span></div>
      <div className="ask-bar"><div style={{width:Math.min(100,100*step.ms/(t.serverMs||1))+'%'}}/></div>
      <div>{step.detail}</div>
      {step.name==='并行召回' && !t.steps.slice(i+1).some(s=>s.name==='并行召回') && <RecallBreakdown trace={t}/>}
      {step.name==='RRF 融合' && !t.steps.slice(i+1).some(s=>s.name==='RRF 融合') && !!t.fusion?.length && <FusionList trace={t}/>}
      {step.name==='条件筛选' && !t.steps.slice(i+1).some(s=>s.name==='条件筛选') && <div className="ask-filters">
        {t.filters.length ? t.filters.map(f=><div key={f.label+f.value}>
          <span>{f.label} · {f.value}</span><b>{f.before} → {f.after} 款</b>
        </div>) : '未识别到明确条件，全部召回商品参与精排。'}
      </div>}
    </li>)}</ol>
    {!run.error && (t.routing?.routes[0]==='正式目录'?<p>直接匹配正式目录并核对条件，无需融合和精排。</p>:t.candidates===0 ? <p>召回商品未通过筛选，未执行 BGE 精排。</p> : <div className="ask-rules">
      <b>排序规则</b>
      <p>将各路名次换算成 RRF 分相加，再加上本地 BGE 对商品名称、型号和能力标签计算的余弦相似度。命中指定品类、型号或能力统一加 1 分，不叠加。预算只用于筛选。</p>
      <p>保留排序分至少 0.48 且与最高分相差不超过 0.13 的前 3 款。本次筛选分数线为 {t.minScore.toFixed(4)}。</p>
    </div>)}
  </details>
}

export function ReleaseAsk({version}:{version:number}){
  const {data,error}=useData<Version[]>('releases')
  const choices=data?.filter(v=>v.graph_status==='ready')
  const current=choices?.find(v=>v.release_id===version)
  const [query,edit]=useState('')
  useEffect(()=>{
    const old=document.title
    document.title='商品问答 · '+(current?'V'+version+' · ':'')+'HomePilot'
    return ()=>{document.title=old}
  },[current,version])
  return <main className="ask-page">
    <a href="#releases"><ArrowLeftOutlined/> 发布管理</a>
    <header><div><h1>商品问答</h1><small>正式版商品检索 · 条件核验 · 推荐依据</small></div>
      {choices && <Select aria-label="测试版本" placeholder="选择已同步版本" value={current?.release_id}
        style={{width:232,maxWidth:'100%'}} onChange={v=>{location.hash='release-ask?version='+v}}
        options={choices.map(v=>({value:v.release_id,label:'正式版 V'+v.release_id+(v.is_current?'（当前）':'（历史）')+' · '+v.devices+' 款'}))}/>}
    </header>
    {error?<Alert type="error" title={error}/>:!data?<Spin/>:!current?<Alert type="warning" showIcon title="此版本不存在或图谱尚未同步，请选择已同步的版本。"/>:
      <AskTest key={version} version={version} query={query} edit={edit}/>}
  </main>
}

function AskTest({version,query,edit}:{version:number;query:string;edit:(text:string)=>void}){
  const [run,setRun]=useState<Run>()
  const [adaptive,setAdaptive]=useState(false)
  const [busy,setBusy]=useState(false)
  async function ask(text:string){
    if(busy||!text.trim())return
    edit(text)
    setBusy(true)
    setRun(undefined)
    const start=performance.now()
    try{
      const result=await api<Answer>('releases/recommend',{version,query:text.trim(),adaptive})
      if(result.version!==version || !result.trace?.recall)throw Error('未取得所选版本的调用记录，请检查后台。')
      setRun({...result,total:performance.now()-start})
    }catch(e){
      const detail=(e as Error).cause as Partial<Answer>|undefined
      setRun({items:[],total:performance.now()-start,error:(e as Error).message,trace:detail?.version===version?detail.trace:undefined})
    }finally{setBusy(false)}
  }
  const blocked=run?.trace?.filters.find(f=>!f.after)
  return <div className="release-ask">
    <section className="panel ask-input">
      <RetrievalMode adaptive={adaptive} disabled={busy} change={v=>{setAdaptive(v);setRun(undefined)}}/>
      <div className="release-question">
        <Input.TextArea autoSize={{minRows:1,maxRows:4}} size="large" aria-label="商品问题" disabled={busy} allowClear maxLength={200}
          value={query} placeholder="输入用途、型号、功能或预算，例如，想给卧室装一盏能调亮度的灯"
          onChange={e=>{edit(e.target.value);setRun(undefined)}}
          onPressEnter={e=>{if(!e.nativeEvent.isComposing && !e.shiftKey){e.preventDefault();void ask(query)}}}/>
        <Button type="primary" size="large" icon={<SearchOutlined/>} loading={busy}
          disabled={!query.trim()} onClick={()=>void ask(query)}>提问</Button>
      </div>
      {adaptive&&<small className="routing-hint">按关联场景、型号、能力依次判断，未命中则先查本地索引。LightRAG 用于关联场景，或索引首查失败、仍有合格商品却无推荐时补检。</small>}
      <div className="release-examples">试试这些问题{(adaptive?[...questions,'开关怎么联动客厅灯？']:questions).map(q=>
        <Button size="small" key={q} disabled={busy} onClick={()=>void ask(q)}>{q}</Button>)}</div>
    </section>
    {busy && <div role="status"><Spin/>　正在检索 V{version} 商品与图谱…</div>}
    {run?.trace?.routing&&<RoutingProcess routing={run.trace.routing}/>}
    {run && <div className="ask-body">
      <section className="ask-results">
        <div className="ask-heading"><h3>推荐结果 <Tag color="cyan">V{version}</Tag></h3>
          {!run.error && <span>{run.trace?.candidates} 款候选 · 推荐 {run.items.length} 款</span>}
          {!run.error&&<AddFromAsk version={version} query={query}/>}
        </div>

        {!run.error && run.trace?.recall?.some(r=>r.message) && <div className="ask-partial">
          {run.trace.recall.filter(r=>r.message).map(r=><div key={r.name}>{r.name} 未参与排名。{r.message}</div>)}
        </div>}
        {run.error ? <Alert type="error" showIcon title={run.error}/> : !run.items.length ?
          <Alert showIcon type="info" title={'V'+version+' 召回结果中未找到符合条件的商品'}
            description={blocked?'按「'+blocked.value+'」筛选后没有剩余商品，可调整条件再试。':'没有商品达到最低排序分，可尝试更具体的品名或功能。'}/> :
          run.items.map((p,i)=><ProductCard key={p.id} item={p} rank={i+1} trace={run.trace!}/>)}
      </section>
      <CallTrace run={run}/>
    </div>}
    <small>每次提问独立检索，仅使用所选版本。价格为发布时参考价，图片来自商城。能力声明不能证明设备间可联动。</small>
  </div>
}
