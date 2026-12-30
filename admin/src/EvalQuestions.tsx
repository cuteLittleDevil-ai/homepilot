import {useState} from 'react'
import {Alert,Button,Checkbox,Input,Modal,Select,Tag} from 'antd'
import {api,date,useData} from './api'

type Product={ID:string;Name:string;Model:string;SKU:string;Price:number|null;Codes:string[]}
type Question={query:string;kind:string;gold:string[];note?:string;reviewedAt?:string}
type Rule={Query:string;Name:string;Model:string;Capability:string;MaxFen:number}
type Dataset={cases:Question[];products:Product[];rules:Rule[];revision:string}
const price=(fen:number)=>'¥'+(fen/100).toFixed(2)
const describe=(p:Product)=>[p.Name,p.SKU||p.Model,p.Price==null?'价格未知':price(p.Price)].filter(Boolean).join(' · ')

function Review({dataset,index,path,close,done}:{dataset:Dataset;index:number;path:string;close:()=>void;done:()=>void}){
 const q=dataset.cases[index],rule=dataset.rules[index]
 const [query,edit]=useState(q.query)
 const [gold,select]=useState(q.gold)
 const [note,explain]=useState(q.note??'')
 const [empty,mark]=useState(!!q.reviewedAt&&!gold.length)
 const [busy,wait]=useState(false)
 const [error,setError]=useState('')
 async function save(){
  wait(true)
  try{
   await api(path,{index,query,empty,gold:empty?[]:gold,note,revision:dataset.revision,reviewedAt:q.reviewedAt??''})
   done()
  }catch(e){setError((e as Error).message);wait(false)}
 }
 const basis=[rule.Name&&'品名含「'+rule.Name+'」',rule.Model,rule.Capability,rule.MaxFen>0&&'参考价 ≤ '+price(rule.MaxFen)].filter(Boolean)
 return <Modal open width={740} title={'人工审核 · 第 '+(index+1)+' 题'} okText="确认题目和答案" cancelText="取消"
   onCancel={()=>!busy&&close()} confirmLoading={busy} okButtonProps={{disabled:!query.trim()||(!empty&&!gold.length)}} onOk={save}>
  <div className="eval-editor">
   <small>初始题目 · {rule.Query}<br/>初始候选依据 · {basis.join('、')}。请独立判断是否有错选或漏选。</small>
   <Input.TextArea aria-label="评测问题" value={query} maxLength={200} autoSize onChange={e=>edit(e.target.value)}/>
   <Checkbox checked={empty} onChange={e=>mark(e.target.checked)}>此题在该版本下应不推荐任何商品</Checkbox>
   <Select mode="multiple" aria-label="可接受的商品" value={empty?[]:gold} disabled={empty} onChange={select}
     placeholder="搜索品名、型号或能力代码，可选多款" showSearch={{optionFilterProp:'search'}}
     options={dataset.products.map(p=>({value:p.ID,label:describe(p),search:[describe(p),p.Model,...p.Codes].join(' ')}))}/>
   {!empty&&gold.length>0&&<div className="eval-evidence">{dataset.products.filter(p=>gold.includes(p.ID)).map(p=><div key={p.ID}>
    <b>{describe(p)}</b><br/><small>{p.Codes.length?p.Codes.join(' · '):'无正式能力声明'}</small>
   </div>)}</div>}
   <Input.TextArea aria-label="审核依据" value={note} maxLength={500} autoSize={{minRows:2,maxRows:5}} placeholder="审核依据或例外，例如为什么应当留空" onChange={e=>explain(e.target.value)}/>
   <small>保存后仅影响该正式版本和题集的后续评测，已有报告保留原答案。</small>
   {error&&<Alert type="error" title={error}/>}
  </div>
 </Modal>
}

export function EvalQuestions({version,split}:{version:number;split:string}){
 const [revision,reload]=useState(0)
 const path='evaluations/cases?version='+version+'&split='+split
 const {data,error}=useData<Dataset>(path,revision)
 const [index,pick]=useState<number>()
 if(error)return <Alert type="error" title={error}/>
 if(!data)return <section className="panel">正在读取评测题…</section>
 const reviewed=data.cases.filter(q=>q.reviewedAt).length
 const names=new Map(data.products.map(p=>[p.ID,p.Name]))
 return <section className="panel">
  <div className="eval-line"><h3>题目与参考答案 · V{version}</h3>
   <Tag color={reviewed===data.cases.length?'green':'orange'}>人工已审 {reviewed} / {data.cases.length}</Tag>
  </div>
  <small>初稿按正式目录规则生成，未经人工确认的题目仅供试跑。可修改问题、增减可接受的商品，或明确要求留空。</small>
  {data.cases.map((q,i)=><div key={i} className="eval-question">
   <div className="eval-line"><b>{i+1}. {q.query}</b>
    <Button size="small" onClick={()=>pick(i)}>{q.reviewedAt?'修改标注':'审核答案'}</Button>
   </div>
   <small>{q.kind} · {q.reviewedAt?'人工已审 '+date(q.reviewedAt):'待审核'} · {q.gold.length} 款</small>
   <div>{q.gold.length?q.gold.map(id=><Tag key={id} title={id}>{names.get(id)}</Tag>):<Tag color="orange">预期不推荐商品</Tag>}</div>
   {q.note&&<small>{q.note}</small>}
  </div>)}
  {index!=null&&<Review dataset={data} index={index} path={path} close={()=>pick(undefined)} done={()=>{pick(undefined);reload(v=>v+1)}}/>}
 </section>
}
