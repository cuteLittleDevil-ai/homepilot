import {useState} from 'react'
import {Alert,Button,Input,Modal,Tag} from 'antd'
import {ArrowUpOutlined,PictureOutlined,ExportOutlined} from '@ant-design/icons'
import {api} from './api'
import './release-ask.css'

type Product = {
  id:string; name:string; model:string; sku:string; image:string; url:string
  priceFen:number|null; features:string[]|null
}
type Answer = {version:number; items:Product[]}
const questions = ['150 元以内，哪些开关支持双击？','怎么检测房间里有没有人？','推荐能设置目标湿度的加湿器']

function ProductCard({item:p}:{item:Product}){
  const [failed,setFailed]=useState(false)
  const model=[p.sku,p.model].filter(Boolean).join(' · ')
  return <article className="release-product">
    <div className="release-photo">
      {!failed && /^https:\/\/[^/]+\.mi-img\.com\//i.test(p.image)
        ? <img src={p.image} alt={p.name} referrerPolicy="no-referrer" onError={()=>setFailed(true)}/>
        : <span><PictureOutlined/> 暂无图片</span>}
    </div>
    <div>
      <div className="release-product-title">
        <b>{p.name}</b>
        <span>{p.priceFen==null?'价格待核实':'¥'+(p.priceFen/100).toLocaleString('zh-CN')}</span>
      </div>
      <div className="release-model">{model || '型号待核实'}</div>
      <div className="release-features">
        {p.features?.length ? <><span>能力声明</span>{p.features.map(f=><Tag key={f} color="cyan">{f}</Tag>)}</>
          : <span>按商品资料匹配，具体能力请核实。</span>}
      </div>
      {p.url.startsWith('https://') && <a href={p.url} target="_blank" rel="noreferrer">查看商品来源 <ExportOutlined/></a>}
    </div>
  </article>
}

export function ReleaseAsk({version,devices,close}:{version:number;devices:number;close:()=>void}){
  const [query,edit]=useState('')
  const [answer,setAnswer]=useState<Answer>()
  const [busy,setBusy]=useState(false)
  const [error,setError]=useState('')
  async function ask(text:string){
    if(busy||!text.trim())return
    edit(text)
    setBusy(true)
    setAnswer(undefined)
    setError('')
    try{
      const result=await api<Answer>('releases/recommend',{version,query:text.trim()})
      if(result.version!==version)throw Error('返回的商品版本不一致，请重新提问。')
      setAnswer(result)
    }catch(e){setError((e as Error).message)}
    finally{setBusy(false)}
  }
  return <Modal open width={750} footer={null} onCancel={close}
    title={<>商品问答　<Tag color="cyan">正式版 V{version}</Tag></>}>
    <div className="release-ask">
      <p>仅从本版 {devices} 款商品中推荐。可询问用途、型号、功能或预算。</p>
      <div className="release-question">
        <Input.TextArea autoSize={{minRows:1,maxRows:4}} size="large" aria-label="商品问题" disabled={busy} allowClear maxLength={200}
          value={query} placeholder="例如，想给卧室装一盏能调亮度的灯"
          onChange={e=>{edit(e.target.value);setAnswer(undefined);setError('')}}
          onPressEnter={e=>{if(!e.nativeEvent.isComposing && !e.shiftKey){e.preventDefault();void ask(query)}}}/>
        <Button type="primary" size="large" icon={<ArrowUpOutlined/>} loading={busy}
          disabled={!query.trim()} onClick={()=>void ask(query)}>提问</Button>
      </div>
      <div className="release-examples">{questions.map(q=>
        <Button size="small" key={q} disabled={busy} onClick={()=>void ask(q)}>{q}</Button>)}</div>
      <div role="status">
        {busy && '正在核对正式图谱和商品资料…'}
        {error && <Alert type="error" showIcon title={error}/>}
        {answer && (answer.items.length ? <>
          <div className="release-answer">为你推荐 {answer.items.length} 款商品 <small>按相关性排序</small></div>
          {answer.items.map(p=><ProductCard key={p.id} item={p}/>)}
        </> : <Alert showIcon type="info" title={'V'+version+' 未找到符合条件的商品'}
          description="可换用品类或型号提问，或放宽预算和功能要求。"/>)}
      </div>
      <small>本地语义检索 · 价格为发布时参考价，图片来自商城。能力声明不能证明设备间可联动。</small>
    </div>
  </Modal>
}
