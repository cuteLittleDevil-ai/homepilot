import {useEffect,useState} from 'react'

export async function api<T>(path:string,body?:unknown):Promise<T>{
 const response=await fetch('/api/'+path,body===undefined?{}:{method:'POST',headers:{'Content-Type':'application/json','X-HomePilot':'admin'},body:JSON.stringify(body)})
 if(!response.ok){
  const detail=await response.json().catch(()=>null)
  throw Error(detail?.error||'请求失败，请刷新重试',{cause:detail})
 }
 return response.json()
}

export function useData<T>(path:string,revision=0):{data?:T,error?:string}{
 const [state,set]=useState<{key:string,data?:T,error?:string}>({key:''})
 const key=path+'#'+revision
 useEffect(()=>{
  if(!path)return
  let current=true
  api<T>(path).then(data=>current&&set({key,data})).catch(e=>current&&set({key,error:e.message}))
  return ()=>{current=false}
 },[key,path])
 return state.key===key?state:{}
}
export const date=(s:string)=>new Date(s).toLocaleString('zh-CN',{hour12:false})
export const fmt=(n:number)=>n.toLocaleString('en-US')
