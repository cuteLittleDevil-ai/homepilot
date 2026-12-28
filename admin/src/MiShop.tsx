export type Item={
  sha256:string,
  description?:string,name:string,family:string,category:string,goodsId:number,storeSku:number,
  priceFen:number|null,marketPriceFen:number|null,onSale:boolean|null,stock:boolean|null,
  url:string,imageUrl?:string,capturedAt:string,protocolHints?:string[],
  evidence?:{kind:string,text:string,url:string}[]
}
export type Snapshot={admitted?:number[],items:Item[],capturedAt?:string}
function clues(item:Item){
 const params=item.evidence?.find(e=>e.kind==='参数图')
 const matches=params?.text.match(/低功耗蓝牙[（( ]*mesh[）)]?|蓝牙[ ]*mesh|蓝牙|bluetooth[ ]*mesh|bluetooth|wi[-‐‑ ]?fi|zigbee|matter|thread/gi)
 const labels=[...new Set([...(item.protocolHints||[]),...(matches||[])])]
 const gateway=item.evidence?.some(e=>e.kind==='网关要求')
 return {labels,gateway}
}
export function hasClue(item:Item){
 const {labels,gateway}=clues(item)
 return labels.length>0||gateway
}
