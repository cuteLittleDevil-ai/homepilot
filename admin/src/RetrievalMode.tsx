import {Segmented,Tag} from 'antd'
import './retrieval-mode.css'

export type Routing={reason:string;routes:string[];fallback?:string;ms:number;checks?:string[];review?:string;lightStatus?:string;lightDetail?:string}

export function RetrievalMode({adaptive,disabled,change}:{adaptive:boolean;disabled:boolean;change:(value:boolean)=>void}){
 return <Segmented aria-label="检索策略" disabled={disabled} value={adaptive?'adaptive':'all'}
  options={[{label:'四路全量',value:'all'},{label:'自适应 RAG',value:'adaptive'}]}
  onChange={v=>change(v==='adaptive')}/>
}

export function RoutingProcess({routing:r}:{routing:Routing}){
 const initial=r.fallback?r.routes.slice(0,-1):r.routes
 const light=r.lightStatus??(r.checks?'未完成':r.routes.includes('LightRAG')?'已选用':'跳过')
 return <section className="routing-process">
  <header><strong>路由决策</strong><span>规则匹配 {r.ms.toFixed(2)} ms</span></header>
  <ol>
   <li><b>识别问题</b><span>{r.checks?.join(' → ')||r.reason}</span></li>
   <li><b>首轮检索</b><span>{initial.join(' / ')}{r.checks&&' · '+r.reason}</span></li>
   <li><b>补检判断</b><span>{r.review}{r.review&&'。'}{r.fallback||(r.review?'无需补检':'未记录补检')}</span></li>
  </ol>
  <footer><strong>LightRAG</strong><Tag color={light==='跳过'?'default':light==='未参与排名'?'orange':'cyan'}>{light}</Tag>
   <span>{r.lightDetail??(r.checks?'尚未完成判断':'历史报告仅保留选路结果。')}</span>
  </footer>
 </section>
}
