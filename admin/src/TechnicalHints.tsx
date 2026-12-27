import {Alert} from 'antd'

export function TechnicalHints({hints,count}:{hints:Record<string,string>,count:number}){
 if(!count)return <Alert type="info" showIcon title="仅有目录信息，尚未采集规格详情。"/>
 const reasons=new Map<string,number>()
 for(const reason of Object.values(hints)) reasons.set(reason,(reasons.get(reason)||0)+1)
 return <Alert type="info" showIcon title="技术提示 · 无需审核" description={<>
  已采集 {count} 条接口声明，仅供参考。不能据此确认价格、通信协议或设备兼容性。
  {reasons.size>0&&<p>以下声明仅保留在采集区，不影响商品发布。</p>}
  {[...reasons].map(([reason,n])=><div key={reason}>{reason} · {n} 条</div>)}
 </>}/>
}
