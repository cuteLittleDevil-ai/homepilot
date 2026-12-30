import {useEffect,useState} from 'react'
import {Alert,Button,Grid,Input,Select,Spin,Tag} from 'antd'
import {ArrowLeftOutlined,SearchOutlined,PictureOutlined,ExportOutlined,FieldTimeOutlined} from '@ant-design/icons'
import {api,useData} from './api'

type Product = {
  id:string; name:string; model:string; sku:string; image:string; url:string
  priceFen:number|null; features:string[]|null; similarity:number; score:number
}
type Version = {release_id:number; devices:number; graph_status:string; is_current:boolean}
type Trace = {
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
  const bonus=p.score-p.similarity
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
      <p className="ask-reason">{reasons.length?reasons.join('，')+'。':'根据问题与商品资料的语义相似度入选。'}</p>
      <div className="release-features">
        {p.features?.length ? <><span>能力声明</span>{p.features.map(f=><Tag key={f} color="cyan">{f}</Tag>)}</>
          : <span>具体能力请核实。</span>}
      </div>
      <div className="ask-score">相似度 {p.similarity.toFixed(4)}{bonus>0 && ' + 条件加分 '+bonus.toFixed(0)} = 排序分 {p.score.toFixed(4)}</div>
      {p.url.startsWith('https://') && <a href={p.url} target="_blank" rel="noreferrer">查看商品来源 <ExportOutlined/></a>}
    </div>
  </article>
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
      {step.name==='条件筛选' && <div className="ask-filters">
        {t.filters.length ? t.filters.map(f=><div key={f.label+f.value}>
          <span>{f.label} · {f.value}</span><b>{f.before} → {f.after} 款</b>
        </div>) : '未识别到明确条件，全部商品参与语义检索。'}
      </div>}
    </li>)}</ol>
    {!run.error && (t.candidates===0 ? <p>没有符合筛选条件的商品，未调用 BGE，也未排序。</p> : <div className="ask-rules">
      <b>排序规则</b>
      <p>本地 BGE 比较问题与商品名称、型号和能力标签的余弦相似度。命中指定品类、型号或能力统一加 1 分，不叠加。预算只用于筛选。</p>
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
    <header><div><h1>商品问答</h1><small>使用正式图谱和本地 BGE 测试推荐结果</small></div>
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
  const [busy,setBusy]=useState(false)
  async function ask(text:string){
    if(busy||!text.trim())return
    edit(text)
    setBusy(true)
    setRun(undefined)
    const start=performance.now()
    try{
      const result=await api<Answer>('releases/recommend',{version,query:text.trim()})
      if(result.version!==version || !result.trace)throw Error('未取得所选版本的调用记录，请检查后台。')
      setRun({...result,total:performance.now()-start})
    }catch(e){
      const detail=(e as Error).cause as Partial<Answer>|undefined
      setRun({items:[],total:performance.now()-start,error:(e as Error).message,trace:detail?.version===version?detail.trace:undefined})
    }finally{setBusy(false)}
  }
  const blocked=run?.trace?.filters.find(f=>!f.after)
  return <div className="release-ask">
    <section className="panel ask-input">
      <div className="release-question">
        <Input.TextArea autoSize={{minRows:1,maxRows:4}} size="large" aria-label="商品问题" disabled={busy} allowClear maxLength={200}
          value={query} placeholder="输入用途、型号、功能或预算，例如，想给卧室装一盏能调亮度的灯"
          onChange={e=>{edit(e.target.value);setRun(undefined)}}
          onPressEnter={e=>{if(!e.nativeEvent.isComposing && !e.shiftKey){e.preventDefault();void ask(query)}}}/>
        <Button type="primary" size="large" icon={<SearchOutlined/>} loading={busy}
          disabled={!query.trim()} onClick={()=>void ask(query)}>提问</Button>
      </div>
      <div className="release-examples">试试这些问题{questions.map(q=>
        <Button size="small" key={q} disabled={busy} onClick={()=>void ask(q)}>{q}</Button>)}</div>
    </section>
    {busy && <div role="status"><Spin/>　正在查询 V{version} 商品和能力声明…</div>}
    {run && <div className="ask-body">
      <section className="ask-results">
        <div className="ask-heading"><h3>推荐结果 <Tag color="cyan">V{version}</Tag></h3>
          {!run.error && <span>{run.trace?.candidates} 款候选 · 推荐 {run.items.length} 款</span>}
        </div>
        {run.error ? <Alert type="error" showIcon title={run.error}/> : !run.items.length ?
          <Alert showIcon type="info" title={'V'+version+' 未找到符合条件的商品'}
            description={blocked?'按「'+blocked.value+'」筛选后没有剩余商品，可调整条件再试。':'没有商品达到最低排序分，可尝试更具体的品名或功能。'}/> :
          run.items.map((p,i)=><ProductCard key={p.id} item={p} rank={i+1} trace={run.trace!}/>)}
      </section>
      <CallTrace run={run}/>
    </div>}
    <small>每次提问独立检索，仅使用所选版本。价格为发布时参考价，图片来自商城。能力声明不能证明设备间可联动。</small>
  </div>
}
