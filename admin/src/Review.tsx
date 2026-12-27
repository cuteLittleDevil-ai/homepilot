import {useState} from 'react'
import {App,Button,Checkbox,Form,Input,Modal,Select} from 'antd'
import type {Row} from './Devices'
import {categoryName} from './categories'
import {api} from './api'

const protocols=['Wi-Fi','Wi-Fi 2.4 GHz','Wi-Fi 5 GHz','蓝牙','低功耗蓝牙（BLE）','蓝牙 Mesh','Zigbee','Thread','Matter','以太网','红外']
const sourceRules=[{required:true,message:'请填写来源链接'},{pattern:/^https:\/\/[^\s/]+/i,message:'请填写 HTTPS 链接'}]

type Values={price?:string,binding?:{protocols?:string[]},note:string}

export function Review({rows,done,link=false}:{rows:Row[],done:()=>void,link?:boolean}){
 const {message}=App.useApp()
 const [status,set]=useState(''),[busy,wait]=useState(false)
 const approving=status==='approved'
 const [form]=Form.useForm()
 const price=Form.useWatch('price',form)
 const chosen=Form.useWatch(['binding','protocols'],form)
 const submit=async({price,binding,note}:Values)=>{
  wait(true)
  try{
   const [yuan,decimals='']=(price||'').split('.')
   const priceFen=price?Number(yuan+decimals.padEnd(2,'0')):undefined
   await api('review',{note,binding:approving?{...binding,priceFen}:undefined,status,items:rows.map(({batch,key})=>({batch,key}))})
   message.success('已审核 '+rows.length+' 条商品记录')
   set('');done()
  }catch(e){message.error((e as Error).message)}finally{wait(false)}
 }
 const row=rows[0]
 return <>
 <Button disabled={!row} type="primary" onClick={()=>set('approved')}>{link?'关联国行商品':'审核商品'}</Button>
 {!link&&<Button disabled={!row} danger onClick={()=>set('rejected')}>拒绝</Button>}
 <Modal title={approving?'核实商品信息':'拒绝商品'} width={680} centered open={!!status} onCancel={()=>set('')} destroyOnHidden confirmLoading={busy} onOk={()=>form.submit()} okText={approving?'确认通过':'确认拒绝'} styles={{body:{maxHeight:'70vh',overflowY:'auto',paddingRight:8}}}>
 <Form form={form} layout="vertical" className="product-review" clearOnDestroy onFinish={submit} scrollToFirstError>
 {row&&<p><b>{categoryName(row.category)}</b>　{row.model} · V{row.version}</p>}
 {approving&&<>
 <div className="product-fields">
 {Object.entries({brand:'品牌',name:'商品名称',sku:'国行零售型号'}).map(([k,label])=>
 <Form.Item key={k} name={['binding',k]} label={label} rules={[{required:true,whitespace:true,message:'请输入'+label}]}><Input maxLength={60}/></Form.Item>)}
 <Form.Item name={['binding','url']} label="型号映射依据" rules={sourceRules}><Input placeholder="https://" maxLength={1000}/></Form.Item>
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
 <Form.Item name={['binding','confirmed']} valuePropName="checked" rules={[{validator:(_,v)=>v?Promise.resolve():Promise.reject(Error('请核实后再确认'))}]}><Checkbox>已核实商品与技术型号的对应关系、所填信息及资料使用权限</Checkbox></Form.Item></>}
 <Form.Item name="note" label="审核意见" rules={[{required:true,whitespace:true,message:'请输入审核意见'}]}><Input.TextArea maxLength={450} rows={2}/></Form.Item>
 </Form></Modal>
 </>
}
