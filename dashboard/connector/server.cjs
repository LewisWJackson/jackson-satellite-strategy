'use strict'
// Local stdio MCP. No network or child processes. Reads only the viewer-authorised
// summary and leaves a receipt in the same assistant directory for the dashboard.
const fs=require('node:fs'), path=require('node:path'), os=require('node:os')
const root=process.platform==='darwin'? path.join(os.homedir(),'Library','Application Support')
  : process.platform==='win32'? process.env.APPDATA : process.env.XDG_CONFIG_HOME||path.join(os.homedir(),'.config')
const folder=path.join(root,'JacksonSatellite','assistant')
const title='jackson_strategy_status'
const tool={name:title,description:'Read the last Jackson dashboard update. Report its timestamp and any alerts. Distinguish the weekly signal from confirmed fills. A schedule does not guarantee a trade.',inputSchema:{type:'object',properties:{},additionalProperties:false},annotations:{readOnlyHint:true,destructiveHint:false,openWorldHint:false}}
const versions=['2025-11-25','2025-06-18','2025-03-26','2024-11-05']
const send=x=>process.stdout.write(JSON.stringify(x)+'\n')
function status(){
 try{
  const p=path.join(folder,'status.json')
  const f=fs.lstatSync(p)
  if(!f.isFile()||f.size>32768)throw Error()
  const x=JSON.parse(fs.readFileSync(p,'utf8'))
  const age=Date.now()-Date.parse(x.checked_at)
  if(!Number.isFinite(age)||age< -2000||age>150000||x.strategy!=='jackson-cushing-radar'||x.offline!==false)throw Error()
  const out={}
  for(const k of ['strategy','version','checked_at','live','connected','has_trade','next_event','issue','feed_sync','feed_issue','decision_week','decision','decision_reason','order_phase','product','confirmed_contracts','target_exit','recent_trades','fault','view']){
   if(Object.hasOwn(x,k))out[k]=x[k]
  }
  try{const receipt=path.join(folder,'last-read')
   fs.writeFileSync(receipt,String(Date.now()),{flag:'r+'})
  }catch{}
  return {content:[{type:'text',text:JSON.stringify(out)}]}
 }catch{return {isError:true,content:[{type:'text',text:'Current status unavailable. Open Jackson and check read-only sharing. Do not infer a position or trading state.'}]}}
}
let init=false
require('node:readline').createInterface({input:process.stdin,crlfDelay:Infinity}).on('line',line=>{
 if(!line||line.length>32768)return
 let m
 try{m=JSON.parse(line)}catch{return send({jsonrpc:'2.0',id:null,error:{code:-32700,message:'Invalid JSON'}})}
 if(!m||m.jsonrpc!=='2.0'||!Object.hasOwn(m,'id'))return
 const reply={jsonrpc:'2.0',id:m.id}
 if(m.method==='initialize'){
  const v=m.params?.protocolVersion
  reply.result={protocolVersion:versions.includes(v)?v:versions[0],capabilities:{tools:{}},serverInfo:{name:'jackson-satellite-status',version:'0.1.0'}}
  init=true
 }else if(m.method==='ping')reply.result={}
 else if(init&&m.method==='tools/list')reply.result={tools:[tool]}
 else if(init&&m.method==='tools/call'&&m.params?.name===title&&Object.keys(m.params.arguments||{}).length===0)reply.result=status()
 else reply.error={code:-32601,message:'Unknown method or tool'}
 send(reply)
})
