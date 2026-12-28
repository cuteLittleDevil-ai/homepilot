import {App,Button,Popconfirm,Tag} from 'antd'
import {api,useData} from './api'

type Link={automatic:boolean,model:string,source?:string,batch?:string,reason?:string}
export function useAssociations(rev:number,enabled=true){
 const {data,error}=useData<Record<string,Link>>(enabled?'mi-shop/associations':'',rev)
 const byBatch=new Map<string,number>()
 for(const [id,link] of Object.entries(data||{}))if(link.batch)byBatch.set(link.batch,Number(id.slice(8)))
 return {error,loaded:!!data,goods:(batch:string)=>byBatch.get(batch),find:(id?:number)=>id?data?.['mi-shop-'+id]:undefined}
}

export function Association({link,id,done}:{link?:Link,id?:number,done?:()=>void}){
 const {message}=App.useApp()
 if(!link||!id)return <Tag>未关联</Tag>
 const remove=async()=>{
  try{
   await api('mi-shop/unlink',{goodsId:id,model:link.model,batch:link.batch})
   message.success('已解除关联，后续采集不会自动绑回')
   done?.()
  }catch(e){message.error((e as Error).message)}
 }
 return <div>
  <Tag color={link.automatic?'green':'blue'}>{link.automatic?'自动关联':'人工关联'}</Tag>
  <small style={{overflowWrap:'anywhere'}}>{link.model}</small>
  {done&&<div style={{marginTop:8}}>
    {link.source&&<a href={link.source} target="_blank" rel="noreferrer">{link.reason} ↗</a>}
    <Popconfirm title="解除这款商品的关联？" description="保留商品和技术资料，后续采集不会自动绑回。已发布版本不变。" okText="解除关联" cancelText="取消" onConfirm={remove}>
     <Button size="small" type="link" danger>解除关联</Button>
    </Popconfirm>
  </div>}
 </div>
}
