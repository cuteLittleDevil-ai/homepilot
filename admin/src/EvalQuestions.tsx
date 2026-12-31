import {SceneCriteria,setName,type Scene} from './EvalScene'
import {useState} from 'react'
import {ArrowDownOutlined,ArrowUpOutlined,VerticalAlignTopOutlined} from '@ant-design/icons'
import {Alert,App,Button,Checkbox,Input,Modal,Segmented,Select,Tag} from 'antd'
import './evaluations.css'
import {api,date,useData} from './api'

type Product={ID:string;Name:string;Model:string;SKU:string;Price:number|null;Codes:string[]}
export type Question={scene?:Scene;source?:string;difficulty?:string;pending?:boolean;query:string;kind:string;gold:string[];note?:string;reviewedAt?:string}
type Rule={Query:string;Name:string;Model:string;Capability:string;MaxFen:number}
type Dataset={cases:Question[];products:Product[];rules:Rule[];revision:string}
const price=(fen:number)=>'¥'+(fen/100).toFixed(2)
const describe=(p:Product)=>[p.Name,p.SKU||p.Model,p.Price==null?'价格未知':price(p.Price)].filter(Boolean).join(' · ')

const casesPath=(version:number,split:string)=>'evaluations/cases?version='+version+'&split='+split
export const sourceName=(q:Question)=>q.source==='ask'?'问答转入':q.source==='manual'?'手动新增':'规则生成'
type EditorProps={version:number;split:string;dataset:Dataset;index?:number;initialQuery?:string;close:()=>void;continuous?:boolean;done:(target:string,saved:Dataset)=>void}

function Review({version,split,dataset,index,initialQuery,close,continuous,done}:EditorProps){
 const {message}=App.useApp()
 const create=index==null
 const q=create?undefined:dataset.cases[index],rule=create?undefined:dataset.rules[index]
 const source=q?.source??(create?initialQuery==null?'manual':'ask':undefined)
 const [target,setTarget]=useState(split)
 const [kind,setKind]=useState(q?.kind??'其他')
 const [difficulty,setDifficulty]=useState(q?.difficulty??'中等')
 const [query,edit]=useState(q?.query??initialQuery??'')
 const [gold,select]=useState<string[]>(q?.gold??[])
 const [note,explain]=useState(q?.note??'')
 const [empty,mark]=useState(!!q?.reviewedAt&&!gold.length)
 const pending=!empty&&!gold.length
 const [busy,wait]=useState(false)
 const [error,setError]=useState('')
 const suggested=q?.scene&&new Set(q.scene.roles.flatMap(role=>role.ids??[]))
 const products=new Map(dataset.products.map(p=>[p.ID,p]))
 function move(from:number,to:number){
  if(busy||from===to||to<0||to>=gold.length)return
  const next=[...gold]
  const [id]=next.splice(from,1)
  next.splice(to,0,id)
  select(next)
 }
 async function save(){
  if(busy)return
  wait(true)
  try{
   const saved=await api<Dataset>(casesPath(version,target),{create,index,...(source?{source,kind,difficulty}:{}),pending,query,empty,gold:empty?[]:gold,note,revision:dataset.revision,reviewedAt:q?.reviewedAt??''})
   message.success('已保存至 V'+version+' '+setName(target)+(pending?'，待补答案':''))
   done(target,saved)
  }catch(e){setError((e as Error).message);wait(false)}
 }
 const basis=rule&&[rule.Name&&'品名含「'+rule.Name+'」',rule.Model,rule.Capability,rule.MaxFen>0&&'参考价 ≤ '+price(rule.MaxFen)].filter(Boolean)
 return <Modal open width={740} title={(create?source==='ask'?'问答转评测':'新增题目':'人工审核 · 第 '+(index+1)+' 题')+' · V'+version} okText={continuous&&dataset.cases.some((item,i)=>i!==index&&!item.reviewedAt)?'确认并审核下一题':pending&&create?'保存为待补答案':'确认题目和答案'} cancelText="取消"
   onCancel={()=>!busy&&close()} confirmLoading={busy} okButtonProps={{disabled:!query.trim()||(!create&&pending)}} onOk={save}>
  <div className="eval-editor">
   {create&&<Segmented value={target} onChange={setTarget} options={[{value:'dev',label:'开发集'},{value:'test',label:'测试集'}]}/>}
   {q?.scene&&<SceneCriteria scene={q.scene} gold={empty?[]:gold}/>}
   {!q?.scene&&rule&&basis&&<small>初始题目 · {rule.Query}<br/>初始候选依据 · {basis.join('、')}。请独立判断是否有错选或漏选。</small>}
   {source&&<div className="eval-fields">
    <Select aria-label="题目分类" value={kind} onChange={setKind} options={['型号','能力','预算','场景','边界','其他'].map(value=>({value,label:'分类 · '+value}))}/>
    <Select aria-label="题目难度" value={difficulty} onChange={setDifficulty} options={['简单','中等','困难'].map(value=>({value,label:'难度 · '+value}))}/>
   </div>}
   <Input.TextArea readOnly={!!q?.scene} aria-label="评测问题" placeholder="请输入要评测的商品问题" value={query} maxLength={200} autoSize onChange={e=>edit(e.target.value)}/>
   {create&&<small>{source==='ask'&&'已带入原问题，请独立判断参考答案。'}暂不选商品可保存为待补答案，补齐前不计分。</small>}
   <Checkbox checked={empty} onChange={e=>mark(e.target.checked)}>此题在该版本下应不推荐任何商品</Checkbox>
   {suggested&&<small>{empty?'取消勾选“不推荐任何商品”后可添加答案。':`添加参考商品 · 可搜索 V${version} 全部 ${dataset.products.length} 款商品，未匹配预设条件的商品也可以保存。`}</small>}
   <Select mode="multiple" aria-label="可接受的商品" value={empty?[]:gold} disabled={empty||busy} maxTagCount={3} onChange={select}
     placeholder="搜索品名、型号或能力代码，可选多款" showSearch={{optionFilterProp:'search'}}
     options={dataset.products.map(p=>({value:p.ID,label:describe(p)+(suggested&&!suggested.has(p.ID)?' · 未匹配预设条件':''),search:[describe(p),p.Model,...p.Codes].join(' ')}))}/>
   {!empty&&gold.length>0&&<>
    {gold.length>1&&<small>参考答案顺序 · 可置顶、上移或下移。顺序仅用于展示，不影响评测得分。</small>}
    <div className="eval-evidence">{gold.map((id,i)=>{
     const p=products.get(id)!
     return <div key={id} className="eval-answer">
      <div className="eval-answer-title">
       <b>{i+1}. {describe(p)}</b>
       {gold.length>1&&<div className="eval-move">
        <Button size="small" title="置顶" aria-label={`置顶第 ${i+1} 款`} icon={<VerticalAlignTopOutlined/>} disabled={busy||i===0} onClick={()=>move(i,0)}/>
        <Button size="small" title="上移" aria-label={`上移第 ${i+1} 款`} icon={<ArrowUpOutlined/>} disabled={busy||i===0} onClick={()=>move(i,i-1)}/>
        <Button size="small" title="下移" aria-label={`下移第 ${i+1} 款`} icon={<ArrowDownOutlined/>} disabled={busy||i===gold.length-1} onClick={()=>move(i,i+1)}/>
       </div>}
      </div>
      {suggested&&!suggested.has(id)&&<small className="scene-limit">人工补充 · 计入商品命中，不计入预设能力覆盖。</small>}
      <details><summary>能力声明（{p.Codes.length}）</summary><small>{p.Codes.length?p.Codes.join(' · '):'无正式能力声明'}</small></details>
     </div>
    })}</div>
   </>}
   <Input.TextArea aria-label="审核依据" value={note} maxLength={500} autoSize={{minRows:2,maxRows:5}} placeholder="审核依据或例外，例如为什么应当留空" onChange={e=>explain(e.target.value)}/>
   <small>保存后仅影响该正式版本和题集的后续评测，已有报告保留原答案。</small>
   {error&&<Alert type="error" title={error}/>}
  </div>
 </Modal>
}

function orderedRows(data:Dataset){
 const rows=data.cases.map((q,i)=>({q,i}))
 return [...rows.slice(data.rules.length).reverse(),...rows.slice(0,data.rules.length)]
}

export function EvalQuestions({version,split,onSaved}:{version:number;split:string;onSaved:(target:string)=>void}){
 const {data:initial,error}=useData<Dataset>(casesPath(version,split))
 const [saved,setSaved]=useState<Dataset>()
 const data=saved??initial
 const [group,setGroup]=useState('todo')
 const [continuous,setContinuous]=useState(false)
 const [index,pick]=useState<number|'new'>()
 if(error)return <Alert type="error" title={error}/>
 if(!data)return <section className="panel">正在读取评测题…</section>
 const reviewed=data.cases.filter(q=>q.reviewedAt).length
 const pending=data.cases.filter(q=>q.pending).length
 const ordered=orderedRows(data)
 const todo=ordered.filter(({q})=>!q.reviewedAt)
 const visible=group==='todo'?todo:ordered.filter(({q})=>q.reviewedAt)
 function close(){
  setContinuous(false)
  pick(undefined)
 }
 function done(target:string,updated:Dataset){
  onSaved(target)
  if(target===split){
   setSaved(updated)
   if(index==='new')setGroup(updated.cases.at(-1)?.reviewedAt?'done':'todo')
   if(continuous){
    const next=orderedRows(updated).find(({q})=>!q.reviewedAt)
    if(next){pick(next.i);return}
   }
  }
  close()
 }
 const names=new Map(data.products.map(p=>[p.ID,p.Name]))
 return <section className="panel">
  <div className="eval-line"><h3>题目与参考答案 · V{version}</h3>
   <Tag color={reviewed===data.cases.length?'green':'orange'}>人工已审 {reviewed} / {data.cases.length}</Tag>
   {split!=='scene'&&<Button type="primary" onClick={()=>pick('new')}>新增题目</Button>}
  </div>
  {pending>0&&<small>{pending} 题待补答案，本次可评测 {data.cases.length-pending} 题。</small>}
  {split==='scene'?<small>场景题按固定问题核对候选商品。题干、预期首轮和证据要求保持一致，可从当前版本全部商品中补充答案。人工补充款计入商品命中，能力覆盖仍按预设条件核对。</small>:<small>内置题初稿按正式目录规则生成，未经人工确认的题目仅供试跑。可修改问题、增减可接受的商品，或明确要求留空。</small>}
  <div className="eval-line">
   <Segmented value={group} onChange={setGroup} options={[{value:'todo',label:'待审核 · '+todo.length},{value:'done',label:'已审核 · '+reviewed}]}/>
   {group==='todo'&&todo.length>0&&<Button onClick={()=>{setContinuous(true);pick(todo[0].i)}}>连续审核</Button>}
  </div>
  {!visible.length&&<small>{group==='todo'?'本题集已全部审核，可在「已审核」中修改标注。':'暂无已审核题目。'}</small>}
  {visible.map(({q,i})=><div key={i} className="eval-question">
   <div className="eval-line"><b>{i+1}. {q.query}</b>
    <Button size="small" onClick={()=>pick(i)}>{q.pending?'补充答案':q.reviewedAt?'修改标注':'审核答案'}</Button>
   </div>
   <small>{sourceName(q)} · {q.kind}{q.difficulty&&' · '+q.difficulty}{!q.pending&&<> ·  {q.reviewedAt?'人工已审 '+date(q.reviewedAt):'待审核'} · {q.gold.length} 款</>}</small>
   {q.scene&&<SceneCriteria scene={q.scene} gold={q.gold}/>}
   <div>{q.pending?<Tag color="orange">待补答案 · 暂不计分</Tag>:q.gold.length?q.gold.map(id=><Tag key={id} title={id}>{names.get(id)}</Tag>):<Tag color="orange">预期不推荐商品</Tag>}</div>
   {q.note&&<small>{q.note}</small>}
  </div>)}
  {index!=null&&<Review key={index} continuous={continuous} dataset={data} index={index==='new'?undefined:index} version={version} split={split} close={close} done={done}/>}
 </section>
}

export function AddFromAsk({version,query}:{version:number;query:string}){
 const [open,toggle]=useState(false)
 const {data,error}=useData<Dataset>(open?casesPath(version,'dev'):'')
 const close=()=>toggle(false)
 return <>
  <Button size="small" onClick={()=>toggle(true)} loading={open&&!data&&!error}>加入评测集</Button>
  {open&&error&&<Alert type="error" title={error} closable onClose={close}/>}
  {open&&data&&<Review version={version} split="dev" dataset={data} initialQuery={query.trim()} close={close} done={close}/>}
 </>
}
