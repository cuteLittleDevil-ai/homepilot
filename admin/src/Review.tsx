import {useEffect,useMemo,useState} from 'react'
import {App,Button,Checkbox,Form,Input,Modal,Select} from 'antd'
import type {Row,Product} from './Devices'
import {categoryName} from './categories'
import type {Item} from './MiShop'
import {api,useData} from './api'

const protocols=['Wi-Fi','Wi-Fi 2.4 GHz','Wi-Fi 5 GHz','蓝牙','低功耗蓝牙（BLE）','蓝牙 Mesh','Zigbee','Thread','Matter','以太网','红外']
const sourceRules=[{required:true,message:'请填写来源链接'},{pattern:/^https:\/\/[^\s/]+/i,message:'请填写 HTTPS 链接'}]

type Existing={batch:string,goodsId:number,binding:Product}
type Values={shopBatch?:string,price?:string,binding?:{protocols?:string[]},note:string}

export function Review({rows=[],done,link=false,item}:{item?:Item,rows?:Row[],done:()=>void,link?:boolean}){
 const {message}=App.useApp()
 const [status,set]=useState(''),[busy,wait]=useState(false)
 const approving=status==='approved'
 const [form]=Form.useForm()
 const price=Form.useWatch('price',form)
 const chosen=Form.useWatch(['binding','protocols'],form)
 const existing=useData<(Existing & {category?:string})[]>(link&&approving?'mi-shop/unlinked':'')
 const row=rows[0]
 const ranked=useMemo(()=>{
  if(!row || !existing.data)return []
  const clean=(s:string)=>s.toLowerCase().replace(/小米|米家|xiaomi|mijia|\s|[-_（）()]/g,'')
  const target=clean(row.model)
   return existing.data.map(x=>{
   const name=clean(x.binding.Name)
   const tokens=target.match(/[a-z0-9]+|[\u4e00-\u9fff]{2,}/g)||[]
   const overlap=tokens.filter(t=>name.includes(t)).reduce((n,t)=>n+t.length,0)
   const exact=target===name?100:0
   const categoryMatch=x.category===row.category?12:0
   return {...x,score:exact+overlap+categoryMatch}
  }).filter(x=>x.score>0).sort((a,b)=>b.score-a.score||a.binding.Name.localeCompare(b.binding.Name,'zh-CN')).slice(0,5)
 },[row,existing.data])
 const initial=item?{
   price:item.priceFen==null?undefined:(item.priceFen/100).toFixed(2),
   binding:{name:item.name,brand:item.name.match(/^(小米|米家)/)?.[0],url:item.url,
     priceURL:item.priceFen==null?undefined:item.url},
   note:'已核对小米商城商品规格及来源'
 }:undefined
 useEffect(()=>{
  if(link && approving && ranked.length && !form.getFieldValue('shopBatch')){
   const best=ranked[0]
   if(best.score>=12)selectProduct(best.batch)
  }
 },[link,approving,ranked])
 const selectProduct=(batch?:string)=>{
  const b=existing.data?.find(x=>x.batch===batch)?.binding
  form.setFieldsValue({price:b?.PriceFen==null?'':(b.PriceFen/100).toFixed(2),
    binding:{brand:b?.Brand??'',name:b?.Name??'',sku:b?.SKU??'',url:b?.URL??'',
      priceURL:b?.PriceURL??'',protocols:b?.Protocols??[],protocolURL:b?.ProtocolURL??'',confirmed:false}})
 }
 const submit=async({price,binding,note,shopBatch}:Values)=>{
  wait(true)
  try{
   const [yuan,decimals='']=(price||'').split('.')
   const priceFen=price?Number(yuan+decimals.padEnd(2,'0')):undefined
   const fields={...binding,priceFen, ...(!price&&{priceURL:undefined}), ...(!binding?.protocols?.length&&{protocolURL:undefined})}
   if(item){
    await api('mi-shop/review',{goodsId:item.goodsId,digest:item.sha256,binding:fields,note})
    message.success('已入库，可在商品目录查看')
   }else{
    await api('review',{note,shopBatch,binding:approving?fields:undefined,status,items:rows.map(({batch,key})=>({batch,key}))})
    message.success('已审核 '+rows.length+' 条商品记录')
   }
   set('');done()
  }catch(e){message.error((e as Error).message)}finally{wait(false)}
 }
 return <>
 <Button disabled={!row&&!item} type="primary" onClick={()=>set('approved')}>{item?'审核入库':link?'关联国行商品':'审核商品'}</Button>
 {!item&&!link&&<Button disabled={!row} danger onClick={()=>set('rejected')}>拒绝</Button>}
 <Modal title={item?'商城商品审核入库':approving?'核实商品信息':'拒绝商品'} width={680} centered open={!!status} onCancel={()=>set('')} destroyOnHidden confirmLoading={busy} onOk={()=>form.submit()} okText={item?'确认入库':approving?'确认通过':'确认拒绝'} styles={{body:{maxHeight:'70vh',overflowY:'auto',paddingRight:8}}}>
 <Form form={form} initialValues={initial} layout="vertical" className="product-review" clearOnDestroy onFinish={submit} scrollToFirstError>
 {item&&<p>{categoryName(item.category)} · 商城编号 {item.goodsId}　<a href={item.url} target="_blank" rel="noreferrer">核对商城原页 ↗</a><br/><small>入库后可直接参与目录发布，技术型号可按需后续补绑。确认后无法在界面撤销。</small></p>}
 {link&&existing.error&&<p>{existing.error}</p>}
 {link&&!!existing.data?.length&&<Form.Item name="shopBatch" label="关联已入库商城商品（可选）">
 <Select allowClear showSearch={{optionFilterProp:'label'}} placeholder="搜索名称或商城编号，留空新建商品" options={(ranked.length?ranked:existing.data).map(x=>({value:x.batch,label:(x===ranked[0]?'建议 · ':'')+x.binding.Name+' · '+x.goodsId}))} onChange={selectProduct}/>
 </Form.Item>}
 {row&&<p><b>{categoryName(row.category)}</b>　{row.model} · V{row.version}</p>}
 {approving&&<>
 <div className="product-fields">
 {Object.entries({brand:'品牌',name:'商品名称',sku:item?'国行零售型号（选填）':'国行零售型号'}).map(([k,label])=>
 <Form.Item key={k} name={['binding',k]} label={label} rules={[{required:!item||k!=='sku',whitespace:true,message:'请输入'+label}]}><Input maxLength={60}/></Form.Item>)}
 <Form.Item name={['binding','url']} label={item?"商品来源":"型号映射依据"} rules={sourceRules}><Input readOnly={!!item} placeholder="https://" maxLength={1000}/></Form.Item>
 </div>
 <p><b>价格与协议</b>　<small>仅填写有来源的信息，留空表示待核实。</small></p>
 <div className="product-fields">
 <Form.Item name="price" label="参考价（元）" rules={[{pattern:/^\d{1,13}(\.\d{1,2})?$/,message:'请输入非负金额，最多两位小数'}]}>
 <Input prefix="¥" inputMode="decimal" placeholder="待核实" allowClear/>
 </Form.Item>
 <Form.Item name={['binding','protocols']} label="支持的协议">
 <Select mode="tags" allowClear maxCount={20} placeholder="多选或输入后回车" options={protocols.map(value=>({value,label:value}))}/>
 </Form.Item>
 {!!price&&<Form.Item name={['binding','priceURL']} label="价格来源" preserve={false} rules={sourceRules}><Input maxLength={1000} placeholder="https://"/></Form.Item>}
 {!!chosen?.length&&<Form.Item name={['binding','protocolURL']} label="协议来源" preserve={false} rules={sourceRules}><Input maxLength={1000} placeholder="https://"/></Form.Item>}
 </div>
 {item&&<div>
 {!!item.protocolHints?.length&&<p>标题线索　{item.protocolHints.join('、')}</p>}
 {item.evidence?.map(e=><p key={e.kind}><a href={e.url} target="_blank" rel="noreferrer">{e.kind} ↗</a>　<small>{e.text}</small></p>)}
 </div>}
 <Form.Item name={['binding','confirmed']} valuePropName="checked" rules={[{validator:(_,v)=>v?Promise.resolve():Promise.reject(Error('请核实后再确认'))}]}><Checkbox>{item?'已核实商品规格、所填信息和资料使用权限':'已核实商品与技术型号的对应关系、所填信息及资料使用权限'}</Checkbox></Form.Item></>}
 <Form.Item name="note" label="审核意见" rules={[{required:true,whitespace:true,message:'请输入审核意见'}]}><Input.TextArea maxLength={450} rows={2}/></Form.Item>
 </Form></Modal>
 </>
}
