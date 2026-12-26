import {useState} from 'react'
import {App,Button,Checkbox,Form,Input,Modal} from 'antd'
import type {Row} from './Devices'
import {api} from './api'

export function Review({rows,done}:{rows:Row[],done:()=>void}){
 const {message}=App.useApp()
 const [status,set]=useState(''),[busy,wait]=useState(false)
 const approving=status==='approved'
 const device=rows[0]?.kind==='device'
 const [form]=Form.useForm()
 const submit=async(values:object)=>{
  wait(true)
  try{
   await api('review',{...values,status,items:rows.map(({batch,key})=>({batch,key}))})
   message.success('已审核 '+rows.length+' 条记录')
   set('');done()
  }catch(e){message.error((e as Error).message)}finally{wait(false)}
 }
 return <>
 <Button disabled={!rows.length||(device&&rows.length!==1)} type="primary" onClick={()=>set('approved')}>审核通过</Button>
 <Button disabled={!rows.length} danger onClick={()=>set('rejected')}>拒绝</Button>
 <Modal title={(approving?'通过':'拒绝')+' · '+rows.length+' 条记录'} open={!!status} onCancel={()=>set('')} destroyOnHidden confirmLoading={busy} onOk={()=>form.submit()} okText="确认审核">
 <Form form={form} layout="vertical" clearOnDestroy onFinish={submit}>
 <ul style={{maxHeight:135,overflow:'auto'}}>{rows.map(r=><li key={r.batch+r.key}>{r.model} · V{r.version} {r.member&&[r.member.siid,r.member.memberKind,r.member.iid,r.member.type.split(':')[3]].join(' / ')}</li>)}</ul>
 {device&&approving&&<>
 {Object.entries({brand:'品牌',name:'商品名称',sku:'国行零售型号',url:'型号映射依据（HTTPS）'}).map(([k,label])=>
 <Form.Item key={k} name={['binding',k]} label={label} rules={[{required:true,whitespace:true}]}><Input maxLength={k==='url'?1000:60}/></Form.Item>)}
 <Form.Item name={['binding','confirmed']} valuePropName="checked" rules={[{validator:(_,v)=>v?Promise.resolve():Promise.reject(Error('请核实后再确认'))}]}><Checkbox>已核实国行型号、接口映射及资料使用权限</Checkbox></Form.Item></>}
 <Form.Item name="note" label="审核意见" rules={[{required:true,whitespace:true}]}><Input.TextArea maxLength={450} rows={2}/></Form.Item>
 </Form></Modal>
 </>
}
