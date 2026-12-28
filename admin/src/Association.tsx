import {useData} from './api'

export type Link={automatic:boolean,model:string,source?:string,batch?:string,reason?:string}
export function useAssociations(rev:number){
 const {data,error}=useData<Record<string,Link>>('mi-shop/associations',rev)
 return {error,loaded:!!data,find:(id?:number)=>id?data?.['mi-shop-'+id]:undefined}
}
