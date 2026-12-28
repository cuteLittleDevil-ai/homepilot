import {Alert,Tag} from 'antd'

type Match={name:string,skus:string[],models:string[],sourceUrl:string}
type Hint={code:string,position?:number,url?:string,matches?:Match[],similar?:boolean}
export type Suggestion={hints?:Hint[],leads?:string[],warning?:string,shared?:boolean,conflict?:string,reasons?:string[]}
export type Suggestions=Record<string,Suggestion>

export function mappingLabel(s?:Suggestion){
 if(!s)return ''
 if(s.conflict)return '规格冲突'
 if(s.warning)return '待复核'
 const hits=s.hints?.filter(h=>h.matches?.length)
 if(hits?.some(h=>!h.position))return '已填型号命中'
 if(hits?.length&&!s.shared&&s.hints?.length===1)return hits[0].similar?'OCR 近似':'OCR 命中'
 if(s.leads?.length)return '同名型号'
 if(s.hints?.length)return s.shared?'系列线索':'型号线索'
 return '暂无型号'
}

export function Mapping({data:s,navigate=false}:{data?:Suggestion,navigate?:boolean}){
 if(!s)return null
 const models=(ids:string[])=>ids?.length?ids.map(id=>navigate?<a key={id} style={{marginRight:8}} href={'#technical?model='+encodeURIComponent(id)}>{id} ↗</a>:<span key={id} style={{marginRight:8}}>{id}</span>):'无技术型号'
 const ocr=s.hints?.filter(h=>h.position)||[]
 return <div style={{marginBlock:12}}>
 <b>型号核对</b>　<Tag color={s.conflict?'red':s.warning?'orange':'blue'}>{mappingLabel(s)}</Tag>
 {(s.reasons?.length?s.reasons:[s.conflict||s.warning].filter(Boolean) as string[]).map((reason,i)=><Alert key={i} style={{marginTop:6}} type={s.conflict?'error':'warning'} title={reason}/>)}
 {ocr.length>0&&(s.shared||ocr.length>1)&&<p><small>详情涉及多款商品或多个型号，请核对具体款式。</small></p>}
 {s.hints?.map(h=><div key={(h.position||0)+'-'+h.code} style={{marginTop:6}}>
 {h.position?<a href={h.url} target="_blank" rel="noreferrer">原图 {h.position} ↗</a>:'已填型号'}　<code>{h.code}</code>
 {h.similar&&<Tag color="orange">疑似字符误读</Tag>}
 {h.matches?.map(m=><div key={m.sourceUrl}><small>
 <a href={m.sourceUrl} target="_blank" rel="noreferrer">{m.name} ↗</a> · {m.skus.join('、')} · {models(m.models)}
 </small></div>)}
 </div>)}
 {!!s.leads?.length&&<p><small>中文产品库同名型号　{models(s.leads)}</small></p>}
 </div>
}

export function rankMapping(model:string,s?:Suggestion){
 if(s?.conflict)return {score:-1,label:'开数冲突'}
 const hits=s?.hints?.filter(h=>h.matches?.some(m=>m.models?.some(x=>x.toLowerCase()===model.toLowerCase())))||[]
 if(hits.some(h=>!h.position))return {score:5,label:'已填型号命中'}
 if(hits.length&&!s?.shared&&s?.hints?.length===1)return hits[0].similar?{score:3,label:'OCR 近似'}:{score:4,label:'OCR 命中'}
 if(s?.leads?.includes(model))return {score:2,label:'同名型号'}
 if(hits.length)return {score:1,label:'系列线索'}
 return {score:0,label:''}
}
