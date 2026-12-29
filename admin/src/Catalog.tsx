import {useState} from 'react'
import {Alert,App,Button,Checkbox,Drawer,Form,Input,Modal,Popconfirm,Select,Table,Tabs,Tag} from 'antd'
import {SearchOutlined} from '@ant-design/icons'
import {api,date,useData} from './api'
import {categoryName} from './categories'
import {Mapping,type Suggestions,type Suggestion} from './Mapping'
import {useAssociations,type Link} from './Association'
import {PriceHistory,type Product} from './Devices'
import {Review,protocols} from './Review'
import {hasClue,type Item,type Snapshot} from './MiShop'
import './catalog.css'

type Goods={batch:string,evidence:string,status:string,quote:Item&{model?:string},binding:Product,price:number|null,anomaly?:string,captured:string}
type Row=Goods&{link?:Link,hint?:Suggestion,issue?:string,reasons:string[],sale?:boolean|null}
type Details={
 pages?:{text:string,url:string,position?:number}[],warning?:string
 specs:{batch:string,version:number,codes:string[]}[]
 history:{at:string,kind:string,note?:string,change?:{old:string,next:string}}[]
}
const yuan=(v:number|null)=>v==null?'暂无报价':'¥'+(v/100).toLocaleString('zh-CN',{minimumFractionDigits:2})
const filters=['全部商品','已关联','未关联','异常'] as const
const linked=(row:Row)=>row.link?row.link.automatic?'自动关联':'人工关联':'未关联'
function ModelPicker({row,close,done}:{row:Row,close:()=>void,done:()=>void}){
 const {message}=App.useApp()
 const [q,search]=useState(''),[next,choose]=useState<string>(),[busy,setBusy]=useState(false)
 const {data,error}=useData<string[]>('directory/models?q='+encodeURIComponent(q.trim()))
 const leads=[...new Set([...(row.hint?.leads||[]),...row.hint?.hints?.flatMap(h=>h.matches?.flatMap(m=>m.models||[])||[])||[]])]
 const options=[...new Set([...leads,...data||[]])].filter(m=>m.toLowerCase().includes(q.toLowerCase().trim())&&m!==row.link?.model)
 const save=async()=>{
  if(!next)return
  setBusy(true)
  try{
   await api('directory/model',{goodsId:row.quote.goodsId,model:row.link?.model||'',batch:row.link?.batch||'',next})
   message.success('已关联 '+next);done()
  }catch(e){message.error((e as Error).message)}finally{setBusy(false)}
 }
 return <Modal open title={row.link?'更换技术型号':'关联技术型号'} onCancel={close} onOk={save} okText="确认关联" cancelText="取消" confirmLoading={busy} okButtonProps={{disabled:!next||!!error}}>
  <p><b>{row.quote.name}</b>　{row.link?.model}</p>
  <Select style={{width:'100%'}} placeholder="输入 MIoT 型号搜索" showSearch={{filterOption:false,onSearch:search}} value={next} onChange={choose} loading={!data&&!error}
   options={options.map(value=>({value,label:value+(leads.includes(value)?' · 匹配线索':'')}))}/>
  {error&&<Alert type="error" title={error}/>}
  <p><small>手动选择会保留到下次更换或解除。不会自动确认设备能力或发布。</small></p>
  {row.link?.batch&&<Alert type="warning" title="更换会撤销原规格的审核绑定，保留历史发布版本。"/>}
 </Modal>
}

function Actions({row,edit,done}:{row:Row,edit:()=>void,done:()=>void}){
 const {message}=App.useApp()
 const remove=async()=>{
  try{
   await api('mi-shop/unlink',{goodsId:row.quote.goodsId,model:row.link?.model,batch:row.link?.batch})
   message.success('已解除，后续采集不会自动绑回');done()
  }catch(e){message.error((e as Error).message)}
 }
 if(!row.quote.goodsId)return null
 return <>
  <Button size="small" type="link" onClick={edit}>{row.link?'更换型号':'关联型号'}</Button>
  {row.link&&<Popconfirm title="解除这款商品的关联？" description="保留商品和技术资料，后续采集不会自动绑回。已发布版本不变。" okText="解除关联" cancelText="取消" onConfirm={remove}>
   <Button size="small" type="link" danger>解除关联</Button>
  </Popconfirm>}
 </>
}

function Correction({row,pages}:{row:Row,pages:Details['pages']}){
 const {message}=App.useApp()
 const [open,show]=useState(false),[busy,wait]=useState(false)
 const [form]=Form.useForm()
 const linked=row.evidence!==row.batch
 const selected=Form.useWatch('protocols',form)
 const save=async()=>{
  const values=form.getFieldsValue()
  wait(true)
  try{
   await api('preview/correct',{...values,goodsId:row.quote.goodsId,batch:row.evidence,model:row.link?.model,
    previous:row.binding.SKU,sku:values.sku.trim(),protocolURL:values.protocols?.length?values.protocolURL:''})
   message.success('已修正，正在重新检查发布预览')
   location.hash='releases'
  }catch(e){message.error((e as Error).message)}finally{wait(false)}
 }
 return <>
  <Button type="primary" disabled={linked&&!row.link?.model} onClick={()=>show(true)}>修正发布资料</Button>
  <Modal title={'修正发布资料 · '+row.quote.name} open={open} onCancel={()=>show(false)} onOk={()=>form.submit()}
   confirmLoading={busy} okText="保存并重新检查" destroyOnHidden>
   <Form layout="vertical" form={form} onFinish={save} clearOnDestroy>
    <p>当前零售型号　<b>{row.binding.SKU}</b>　<a href={row.quote.url} target="_blank" rel="noreferrer">核对商城原页 ↗</a></p>
    {pages?.filter(p=>p.position&&p.url.startsWith('https://')&&p.text.includes('产品型号')).map(p=>
     <div key={p.position}><a href={p.url} target="_blank" rel="noreferrer">查看参数原图 {p.position} ↗</a>
      <Button type="link" size="small" onClick={()=>form.setFieldsValue({protocolURL:p.url,note:'核对商城参数原图 '+p.position+' '+p.url})}>采用此图为依据</Button>
     </div>)}
    <Form.Item name="sku" label="正确的零售型号" rules={[{required:true,whitespace:true},{validator:(_,v)=>v?.trim().toLowerCase()===row.binding.SKU.toLowerCase()?Promise.reject('请输入不同的型号'):Promise.resolve()}]}><Input maxLength={180}/></Form.Item>
    <Form.Item name="protocols" label="已核实协议"><Select mode="tags" allowClear options={protocols.map(value=>({value}))}/></Form.Item>
    <Form.Item name="protocolURL" label="协议来源" rules={[{required:!!selected?.length,pattern:/^https:\/\/\S+$/,message:'请填写 HTTPS 来源链接'}]}><Input/></Form.Item>
    <Form.Item name="note" label="核实依据" rules={[{required:true,whitespace:true}]}><Input placeholder="填写核实说明或参数图链接"/></Form.Item>
    {linked&&<Form.Item name="unlink" valuePropName="checked" rules={[{validator:(_,v)=>v?Promise.resolve():Promise.reject('请先确认是否解除错误关联')}]}>
     <Checkbox>确认解除错误关联 {row.link?.model}，以独立商品发布，暂不带入该规格的能力声明</Checkbox>
    </Form.Item>}
   </Form>
  </Modal>
 </>
}

function ProductDetail({row,edit,done,rev,conflict}:{row:Row,edit:()=>void,done:()=>void,rev:number,conflict?:URLSearchParams}){
 const p=row.quote
 const {data,error}=useData<Details>('directory/details/'+encodeURIComponent(row.batch)+'?model='+encodeURIComponent(row.link?.model||''),rev)
 const ocr=data?.pages?.filter(x=>x.position)||[]
 const protocols=row.binding.Protocols||[]
 const text=data?.pages?.find(x=>!x.position)?.text
 const duplicate=conflict?.get('kind')==='sku'&&row.binding.SKU===conflict.get('value')
 return <>
  {conflict&&<Alert type="warning" showIcon title={duplicate?'零售型号重复 · '+row.binding.SKU:'请核对发布证据与技术规格'}
   description="请先核对商品规格和详情图原图，只修正错误的记录。"
   action={duplicate&&row.quote.goodsId?<Correction row={row} pages={ocr}/>:undefined}/>}
  <div className="catalog-heading">
   {p.imageUrl&&<img src={p.imageUrl} alt="" referrerPolicy="no-referrer"/>}
   <div><h3>{p.name}</h3><b>{yuan(row.price)}</b>　<a href={p.url} target="_blank" rel="noreferrer">商品来源 ↗</a>
   <p>{categoryName(p.category)}　{p.goodsId}　{row.binding.SKU}</p></div>
  </div>
  {row.reasons.length>0&&<section className="catalog-alert"><div className="catalog-alert-title"><Tag color="red">异常原因 · {row.reasons.length}</Tag><b>需要核对</b></div>{row.reasons.map((reason,i)=><div className="catalog-alert-reason" key={i}><span className="catalog-alert-index">{i+1}</span><span>{reason}</span></div>)}</section>}
  <div className="catalog-link"><Tag color={row.link?'cyan':'default'}>{linked(row)}</Tag><b>{row.link?.model}</b>
  <Actions row={row} edit={edit} done={done}/></div>
  {row.link?.source&&<a href={row.link.source} target="_blank" rel="noreferrer">{row.link.reason} ↗</a>}
  {row.status==='pending'&&<div className="catalog-link"><small>自动入库，仅在正式发布前需要核实。</small><Review item={p} done={done}/></div>}
  {(error||data?.warning)&&<Alert type="warning" title={error||data?.warning}/>}
  <Tabs items={[
   {key:'info',label:'商品资料',children:<>
    <p>{text||p.description||'暂无商品描述'}</p>
    <h4>协议与网关</h4>
    {protocols.length?<a href={row.binding.ProtocolURL} target="_blank" rel="noreferrer">{protocols.join('、')} ↗</a>:<small>暂无已核实协议</small>}
    {hasClue(p)&&<p>商城线索（待核实）　{p.protocolHints?.join('、')}</p>}
    {p.evidence?.map((x,i)=><p key={i}><a href={x.url} target="_blank" rel="noreferrer">{x.kind} ↗</a>　{x.text}</p>)}
    {ocr.filter(x=>/需.{0,16}网关/.test(x.text)).slice(0,2).map(x=><p key={x.position}><a href={x.url} target="_blank" rel="noreferrer">详情图 {x.position} ↗</a>　{x.text.match(/.{0,8}需.{0,16}网关.{0,25}/)?.[0]}（系列线索）</p>)}
    <PriceHistory batch={row.evidence} rev={rev}/>
   </>},
   {key:'tech',label:'设备能力',children:<>
    <p>规格声明仅供参考，不能据此确认网关兼容性或联动支持。</p>
    {!data?.specs.length&&<small>{row.link?'暂无接口明细':'尚未关联技术型号'}</small>}
    {data?.specs.filter(s=>s.codes.length||!data.specs.some(t=>t.version===s.version&&t.codes.length)).map(s=><div key={s.batch}><h4>V{s.version} · {s.codes.length} 种接口</h4>{s.codes.map(c=><Tag key={c}>{c}</Tag>)}</div>)}
    <Mapping data={row.hint}/>
   </>},
   {key:'ocr',label:'详情图 OCR（'+ocr.length+'）',children:ocr.length?ocr.map(x=><div key={x.position}><a href={x.url} target="_blank" rel="noreferrer">原图 {x.position} ↗</a><p>{x.text}</p></div>):<small>暂无识别文字</small>},
   {key:'history',label:'操作历史',children:data?.history.map((h,i)=><p key={i}><small>{date(h.at)}</small>　{h.change?(h.change.old||'未关联')+' → '+(h.change.next||'已解除'):h.note||({shop_product:'商品入库',auto_model:'匹配技术型号',shop_link:'核实绑定'} as Record<string,string>)[h.kind]}</p>)}
  ]}/>
 </>
}

export function Catalog({rev}:{rev:number}){
 const params=new URLSearchParams(location.hash.split('?')[1])
 const conflict=params.get('conflict')
 const [version,update]=useState(0),[q,search]=useState(()=>new URLSearchParams(location.hash.split('?')[1]).get('model')||''),[category,setCategory]=useState(''),[sale,setSale]=useState(''),[mode,setMode]=useState('')
 const [filter,setFilter]=useState<number>(0),[selected,show]=useState(conflict||''),[editing,edit]=useState('')
 const v=rev+version
 const {data,error}=useData<Goods[]>('directory',v)
 const links=useAssociations(v)
 const hints=useData<Suggestions>('community/suggestions',v)
 const snapshot=useData<Snapshot>('mi-shop',v)
 const latest=new Map(snapshot.data?.items.map(x=>[x.goodsId,x]))
 const rows:Row[]=(data||[]).map(x=>{
  const hint=hints.data?.[x.evidence], current=latest.get(x.quote.goodsId)
  const link=x.quote.model?{model:x.quote.model,automatic:false}:links.find(x.quote.goodsId)
  const reasons=[...(x.anomaly?[x.anomaly]:[]),...(hint?.reasons||[hint?.conflict,hint?.warning].filter(Boolean) as string[])]
  return {...x,hint,link,sale:current?current.onSale:x.quote.onSale,reasons,issue:reasons.join(' · ')}
 })
 const groups=[rows,rows.filter(r=>r.link),rows.filter(r=>!r.link),rows.filter(r=>r.issue)]
 const result=groups[filter].filter(r=>(!category||r.quote.category===category)&&(!sale||String(r.sale??'unknown')===sale)&&(!mode||linked(r)===mode)&&[r.quote.name,r.quote.goodsId,r.binding.SKU,r.link?.model].join(' ').toLowerCase().includes(q.trim().toLowerCase()))
 const row=rows.find(x=>x.batch===selected||x.evidence===selected),target=rows.find(x=>x.batch===editing)
 function done(){show('');edit('');update(n=>n+1)}
 const failure=error||links.error||hints.error||snapshot.error
 return <div className="catalog">
  {conflict&&<div className="toolbar"><Button href="#releases">返回发布管理</Button>
   {data&&!rows.some(x=>x.batch===conflict||x.evidence===conflict)&&<span>目录中已找不到这条记录，请返回发布管理重新检查。</span>}
  </div>}
  <div className="catalog-counts">{filters.map((label,i)=><button key={label} aria-pressed={filter===i} onClick={()=>{setFilter(i);setMode('');search('');setCategory('');setSale('')}}>{label}<strong>{groups[i].length}</strong></button>)}</div>
  <section className="panel">
   <div className="toolbar">
    <Input allowClear prefix={<SearchOutlined/>} placeholder="搜索商品、商城编号或型号" value={q} onChange={e=>search(e.target.value)}/>
    <Select value={category} onChange={setCategory} options={['',...new Set(rows.map(r=>r.quote.category))].map(value=>({value,label:value?categoryName(value):'全部品类'}))}/>
    <Select value={mode} onChange={x=>{setMode(x);setFilter(0)}} options={['','自动关联','人工关联','未关联'].map(value=>({value,label:value||'全部关联状态'}))}/>
    <Select value={sale} onChange={setSale} options={Object.entries({'':'全部在售状态',true:'在售',false:'未在售',unknown:'状态未知'}).map(([value,label])=>({value,label}))}/>
    <small>共 {result.length} 款</small>
   </div>
   {failure&&<Alert type="warning" title={failure}/>}
   <Table<Row> rowKey="batch" dataSource={result} loading={!failure&&(!data||!links.loaded||!hints.data)} pagination={{pageSize:12,showSizeChanger:false}} scroll={{x:920}} columns={[
    {title:'商品',render:(_,r)=><><b>{r.quote.name}</b><br/><small>{categoryName(r.quote.category)} · {r.quote.goodsId||r.binding.SKU}</small> {r.issue&&<Tag color="orange" title={r.issue}>异常</Tag>}{r.reasons.map((reason,i)=><div key={i}><small className="catalog-issue">{reason}</small></div>)}</>},
    {title:'价格',width:120,render:(_,r)=><><b>{yuan(r.price)}</b><br/><small>{r.sale==null?'状态未知':r.sale?'在售':'未在售'}</small></>},
    {title:'技术型号',width:228,render:(_,r)=><><Tag color={!r.link?'default':r.link.automatic?'green':'blue'}>{linked(r)}</Tag><div><small>{r.link?.model}</small></div></>},
    {title:'操作',width:246,render:(_,r)=><><Button type="link" size="small" onClick={()=>show(r.batch)}>详情</Button><Actions row={r} edit={()=>edit(r.batch)} done={done}/></>}
   ]}/>
  </section>
  <Drawer title="商品详情" size={710} open={!!row} onClose={()=>show('')} destroyOnHidden
   extra={conflict&&<Button href="#releases">返回发布管理</Button>}>
   {row&&<ProductDetail key={row.batch} row={row} conflict={selected===conflict?params:undefined} edit={()=>edit(row.batch)} done={done} rev={v}/>}
  </Drawer>
  {target&&<ModelPicker row={target} close={()=>edit('')} done={done}/>}
 </div>
}
