import {Tag} from 'antd'

type Role={category:string;code:string;ids?:string[];sources?:string[];recommended?:boolean}
export type Scene={expected:string[];required:string;forbidden:string;roles:Role[];routeOK?:boolean;lightUsed?:boolean}
export const setName=(s:string)=>s==='scene'?'场景集':s==='dev'?'开发集':'测试集'
const lightOnly=(r:Role)=>r.sources?.length===1&&r.sources[0]==='LightRAG'

export function SceneCriteria({scene:s,scored=false,gold}:{scene:Scene;scored?:boolean;gold:string[]}){
 const manual=gold.filter(id=>!s.roles.some(role=>role.ids?.includes(id))).length
 return <section className="scene-criteria">
  <b>预期首轮 · {s.expected.join(' / ')}</b>
  {s.routeOK!=null&&<Tag color={s.routeOK?'cyan':'orange'}>{s.routeOK?'路由符合预期':'路由偏离预期'}</Tag>}
  <div>必要证据 · {s.required}</div>
  <div className="scene-limit">禁止推断 · {s.forbidden}</div>
  {manual>0&&<div className="scene-limit">人工补充 {manual} 款未匹配预设条件的商品，仅计入商品指标。</div>}
  {s.roles.map(role=>{
   const n=role.ids?.filter(id=>gold.includes(id)).length??0
   return <div className="scene-role" key={role.category+role.code}>
    <span>{role.category} · {role.code} · {n} 款候选</span>
    {scored&&<span>{!n?'无参考声明':role.sources?.join(' / ')||'各路前 6 未覆盖'}
     {lightOnly(role)&&<Tag color="blue">仅 LightRAG</Tag>}
     <Tag color={role.recommended?'cyan':'orange'}>{role.recommended?'推荐已覆盖':'推荐缺失'}</Tag>
    </span>}
   </div>
  })}
 </section>
}

export function SceneSummary({scenes}:{scenes:Scene[]}){
 const roles=scenes.flatMap(s=>s.roles)
 const decisions=scenes.filter(s=>s.routeOK!=null)
 const full=scenes.filter(s=>s.roles.every(r=>r.recommended)).length
 return <>
  <div className="eval-stats">
   <div>首轮路由符合预期<b>{decisions.length?decisions.filter(s=>s.routeOK).length+' / '+decisions.length:'不适用'}</b><small>按题核对首轮选路</small></div>
   <div>LightRAG 参与排名<b>{scenes.filter(s=>s.lightUsed).length} / {scenes.length}</b><small>仅该路召回 {roles.filter(lightOnly).length} 项能力</small></div>
   <div>召回覆盖能力<b>{roles.filter(r=>r.sources?.length).length} / {roles.length}</b><small>各路前 6 款取并集</small></div>
   <div>推荐覆盖全部能力<b>{full} / {scenes.length}</b><small>前 3 款覆盖 {roles.filter(r=>r.recommended).length} 项能力</small></div>
  </div>
  <div className="scene-coverage">
   <b>各路前 6 款覆盖</b>
   {['Vector','Hybrid','KG-RAG','LightRAG'].map(name=>{
    const count=roles.filter(r=>r.sources?.includes(name)).length
    return <span key={name}>{name} <b>{count} / {roles.length}</b></span>
   })}
  </div>
  <small>每题按设备类别与能力代码分别核对，未参与的路计为未覆盖，同项可由多路召回。以下商品分数使用各类候选的并集，命中单款不能证明组合完整。必要证据和禁止推断项需人工核实，当前不生成或评判联动承诺。</small>
 </>
}
