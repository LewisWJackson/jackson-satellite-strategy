'use strict'
const $=id=>document.getElementById(id)
const show=(id,yes)=>$(id).hidden=!yes
const set=(id,v)=>$(id).textContent=v
const money=n=>n.toLocaleString('en-US',{style:'currency',currency:'USD'})
const stamp=s=>!!s&&!s.startsWith('0001')
const dt=(s,clock=false)=>new Date(s).toLocaleString('en-US',{month:'short',day:'numeric',year:clock?undefined:'numeric',hour:clock?'numeric':undefined,minute:clock?'2-digit':undefined,timeZone:'America/New_York'})
const token=location.hash.slice(1)||sessionStorage.getItem('local')
if(location.hash){history.replaceState(null,'','/');sessionStorage.setItem('local',token)}
let data,days=365,busy=false,lastRender='',timer,reset=false,firstView=true,available=false
const headers={'Authorization':'Bearer '+token,'Content-Type':'application/json'}
function el(type,txt,cls){
 const e=document.createElement(type);e.textContent=txt||'';if(cls)e.className=cls;return e
}
function toast(msg){set('notice',msg);show('notice',true);clearTimeout(timer);timer=setTimeout(()=>show('notice',false),6000)}
async function post(op,other={},msg=''){
 if(busy&&!['close','stop'].includes(op))return false
 busy=true
 let button=$(op==='import'?'save':op)
 const label=button?.textContent
 if(button){button.disabled=true;if(op!=='sync')button.textContent=op==='import'?'Checking permissions…':op==='review'?'Checking contract…':'Working…'}
 try{
  let r=await fetch('/api/action',{method:'POST',headers,body:JSON.stringify({Op:op,...other})})
  if(!r.ok)throw Error((await r.json()).message||'Unable to confirm this change.')
  if(msg)toast(msg)
  return true
 }catch(e){
  const err=e.name==='TypeError'?'Connection lost. Check the service before retrying.':e.message
  if(op==='import'){set('keyerror',err);show('keyerror',true)}else toast(err)
  return false
 }finally{
  busy=false
  if(button){if(op!=='sync')button.textContent=label;button.disabled=false}
  await refresh()
 }
}
function draw(){
 if(!data)return
 const src=data.History||[],last=src.at(-1)
 const values=src.filter(r=>!days||Date.parse(last.Captured)-Date.parse(r.Captured)<=days*86400000)
 const svg=$('chart')
 svg.replaceChildren()
 show('chart-empty',values.length<2)
 if(values.length<2)return
 const W=svg.clientWidth<470?425:660,H=171
 svg.setAttribute('viewBox','0 0 '+W+' '+H)
 function shape(name,props,parent=svg){
  let e=document.createElementNS('http://www.w3.org/2000/svg',name)
  Object.entries(props).forEach(([k,v])=>e.setAttribute(k,v));parent.append(e);return e
 }
 const label=(x,y,v,a='start')=>shape('text',{x,y,fill:'#677c76','text-anchor':a,'font-size':W===425?12:11,'font-family':'ui-monospace,monospace'}).textContent=v
 const grad=shape('linearGradient',{id:'area',x1:'0',x2:'0',y1:'0',y2:'1'},shape('defs',{}))
 shape('stop',{offset:'0%','stop-color':'#298d73','stop-opacity':'.21'},grad)
 shape('stop',{offset:'100%','stop-color':'#298d73','stop-opacity':'.015'},grad)
 const nums=values.map(x=>x.KBbl/1000),times=values.map(x=>Date.parse(x.Captured))
 let low=Math.min(...nums),hi=Math.max(...nums)
 const step=Math.max(.1,Math.ceil((hi-low)/3.5*10)/10)
 low=Math.floor(low*10)/10
 const X=n=>39+(n-times[0])/(times.at(-1)-times[0])*(W-51),Y=n=>138-(n-low)/(step*4)*125
 for(let i=0;i<5;i++){let val=low+i*step,y=Y(val);shape('path',{d:'M39 '+y+'H'+(W-9),stroke:'#e1e9e4','stroke-dasharray':'3 4'});label(30,y+4,val.toFixed(1),'end')}
 let end=W===425?3:5
 for(let i=0;i<=end;i++){
  let t=times[0]+(times.at(-1)-times[0])*i/end
  label(X(t),161,new Date(t).toLocaleDateString('en-US',days===0?{year:'numeric'}:days===90?{month:'short',day:'numeric'}:{month:'short',year:'2-digit'}),i===0?'start':i===end?'end':'middle')
 }
 const line=nums.map((n,i)=>(i?'L':'M')+X(times[i]).toFixed(1)+' '+Y(n).toFixed(1)).join(' ')
 shape('path',{d:line+' L'+(W-12)+' 139H39Z',fill:'url(#area)'})
 shape('path',{d:line,fill:'none',stroke:'#11745f','stroke-width':'2.3','stroke-linejoin':'round','stroke-linecap':'round'})
 for(let i=0;i<nums.length;i++){
  let x=X(times[i]),y=Y(nums[i])
  if(i===nums.length-1||days===90)shape('circle',{cx:x,cy:y,r:i===nums.length-1?5:3.1,fill:i===nums.length-1?'#e98236':'#11745f',stroke:'white','stroke-width':1.5})
  let start=i?(x+X(times[i-1]))/2:36,finish=i===nums.length-1?W:(x+X(times[i+1]))/2
  let target=shape('rect',{x:start,y:2,width:finish-start,height:141,fill:'transparent'})
  let text=dt(values[i].Captured)+' · '+nums[i].toFixed(3)+' million barrels'
  shape('title',{},target).textContent=text
  target.onpointerenter=()=>set('latest',text)
 }
 svg.onpointerleave=()=>set('latest','Latest pass · '+dt(last.Captured))
}
function render(){
 const d=data,h=d.History||[],a=h.at(-2),b=h.at(-1),f=d.Signal,t=d.Trade
 const online=d.Connected,locked=d.Live||!!t
 renderTrades(d)
 const old=b&&(Date.now()-Date.parse(b.Captured)>7*86400000)
 set('version',d.Version);set('service',d.Offline?'Offline inspection':'Local service on')
 document.querySelector('.service').classList.remove('lost')
 const dispute=t?.Phase==='Check Coinbase'
 set('mode',dispute?'Check Coinbase':d.Live?'Live':t?'Managing exit':'Trading off')
 $('mode').className='tag'+(d.Live?' on':t?' amber':'')
 show('warning',!!(d.Problem||d.FeedError))
 set('warning',[d.Problem,d.FeedError].filter(Boolean).join(' '))
 const sig=f.Side==='BUY'?'Long oil':f.Side==='SELL'?'Short oil':'No entry'
 set('signal',sig);set('reason',f.Reason||'Waiting for the next Monday cutoff.')
 const key=[h.length,d.LastSync,d.Version].join(' ')
 if(key!==lastRender){
  if(a&&b){const v=(b.KBbl-a.KBbl)/1000
   set('delta',(v>0?'+':'')+v.toFixed(3));$('delta').append(el('span',' million bbl'))
   set('dates',dt(a.Captured)+' → '+dt(b.Captured))
   set('latest','Latest pass · '+dt(b.Captured))
   set('fresh',old?'Stale reading':'Latest pair');$('fresh').className='tag small '+(old?'amber':'on')
  }
  set('update',stamp(d.LastSync)?'Last radar sync · '+dt(d.LastSync,true)+' ET':'Waiting for the first sync')
  lastRender=key;draw()
 }
 if(!busy)$('sync').disabled=d.Offline
 const known=!!d.AccountLabel
 set('account',online?d.AccountLabel:known?'Reconnect required':'Disconnected')
 show('connect',!online);show('connected',online)
 if(!busy){
  set('connect',known?'Reconnect saved key':'Link trading account')
  $('connect').disabled=d.Offline||!d.Node
 }
 set('margin',stamp(d.MarginAt)?money(d.Margin):'—')
 set('marginlabel',stamp(d.MarginAt)?'Margin · '+dt(d.MarginAt,true)+' ET':'Futures margin')
 show('forget',(online||known)&&!locked)
 show('connected',online||known)
 show('sizing',online||locked)
 set('bridge',d.Offline?'Offline preview. No account access.':!d.Node?'Node.js 22 or newer is required for Coinbase.':!online?'You can use the radar without connecting.':'Connected · View and Trade')
 if(!reset&&d.CapCents>0){$('amount').value=(d.CapCents/100).toFixed(2);reset=true}
 $('amount').disabled=locked||d.Offline
 const preview=(d.Preview||[]),age=preview.length?Date.now()-Date.parse(preview[0].At):Infinity
 const match=!!(online&&age>=0&&age<=300000&&Math.round(Number($('amount').value)*100)===d.CapCents)
 renderSetup(d,match)
 show('review',!locked)
 $('review').disabled=!online||busy||!Number($('amount').value)||d.Offline
 show('enable',!!match&&!locked)
 show('reviewed',!!match&&!locked)
 if(match&&!locked){
  let body=$('reviewed');body.replaceChildren(el('div',preview[0].Contract,'instrument'),el('p','Expires '+dt(preview[0].Expiry)))
  for(let x of preview){
   let row=(title,v)=>{const r=el('div','','row line');r.append(el('span',title),el('b',v));body.append(r)}
   row(x.Side+' · '+x.Quantity+' contracts',money(x.Exposure))
   row('Overnight margin budget',money(x.Margin))
   row('Estimated entry fee',money(x.Fee))
   if(x.Liquidation)row('Est. liquidation price',money(x.Liquidation))
  }
  body.append(el('p','This preview expires in five minutes. The service rechecks prices and margin at entry. Exit fees also apply.'))
 }
 if(!match)$('consent').checked=false
 $('start').disabled=busy||!available||!match||locked||!$('consent').checked||d.Offline||d.Fault
 show('stop',d.Live);show('close',!!t&&!d.Flatten&&!dispute&&t.Phase!=='Closing');show('position',!!t)
 show('reconcile',dispute)
 if(t){
  const host=$('position');host.replaceChildren(el('div','ORDER STATUS','eyebrow'),el('strong',t.Phase),el('p',t.Entry.Symbol+' · '+t.Entry.Side+' · '+t.Held+' contracts confirmed'))
  if(d.Open?.Gross!=null)host.append(el('p','Estimated open P&L · '+money(d.Open.Gross)+' before fees'))
  if(d.Flatten)host.append(el('p','Close requested. Verify the fill.'))
 }
 set('nextlabel',t?'SCHEDULED EXIT':d.Next===f.Entry?'ENTRY WINDOW':'NEXT DECISION')
 set('next',dt(d.Next,true)+' ET')
 set('nextcopy',locked?'Keep this computer awake and online. The service continues when this page closes.':'Review your exposure before enabling live orders.')
 const events=$('events');events.replaceChildren()
 for(let e of d.Events||[]){let r=el('div','','event');r.append(el('span',dt(e.At,true),'muted'),el('b',e.Kind),el('span',e.Message));events.append(r)}
 if(!d.Events?.length)events.append(el('p','No activity yet.'))
}
function renderSetup(d,reviewed){
 const locked=d.Live||!!d.Trade
 show('onboard',!locked)
 const [step,title,copy]=d.Offline?['OFFLINE','Dashboard preview','Account access is disabled.']:
  !d.Node?['SETUP','Node.js is missing','Return to your setup chat for help with Node.js 22 or newer.']:
  !d.Connected&&d.AccountLabel?['1 OF 3','Reconnect Coinbase','Try the saved key before creating another.']:
  !d.Connected?['1 OF 3','Connect Coinbase','Choose the key file you downloaded from Coinbase. Trading stays off.']:
  !reviewed?['2 OF 3','Set your maximum exposure','Enter a dollar amount below to check contract size and costs. No order will be placed.']:
  ['3 OF 3','Review your schedule','Check the figures below. Start Live enables recurring orders when the strategy qualifies.']
 set('setupstep',step);set('setuptitle',title);set('setupcopy',copy)
 if(firstView){
  firstView=false
  if(!d.Offline&&d.Node&&!d.Fault&&!locked&&!d.Connected&&!d.AccountLabel&&!sessionStorage.getItem('viewOnly'))openForm()
 }
 if(($('dialog').open&&!busy)&&(d.Connected||locked||d.Offline||!d.Node))$('dialog').close()
 checkImport()
 const x=d.Link||{}
 show('unshare',!!x.Sharing);show('sharinghelp',!!x.Sharing)
 for(const id of ['claude','other','unshare'])$(id).disabled=d.Offline||busy
 set('assistantstatus',x.Sharing?(stamp(x.LastRead)?'Last assistant read · '+dt(x.LastRead,true)+' ET':'Sharing on · No read confirmed yet'):'Sharing off')
 if(x.Sharing){
  set('extensionfolder',x.Folder)
  set('localmcp',JSON.stringify({mcpServers:{jackson:{command:x.Node||'node',args:[x.Script]}}},null,2))
 }
}
function renderTrades(d){
 const t=d.Trade,o=d.Open,r=d.Completed||[],uncertain=t?.Phase==='Check Coinbase'
 set('tradephase',t?.Phase||(d.Live?'Waiting for signal':'Trading off'))
 set('held',uncertain?'Check Coinbase':t?.Held?(t.Entry.Side==='BUY'?'Long ':'Short ')+t.Held:t?'Awaiting fill':'No open trade')
 set('heldcopy',t?t.Entry.Symbol+(o?' · Entry '+money(o.Entry):''):'No position recorded here.')
 const fresh=!uncertain&&o?.Gross!=null&&Date.now()-Date.parse(o.QuoteTime)<90000
 set('openprofit',fresh?money(o.Gross):'—')
 set('markcopy',fresh?'Before fees · '+money(o.Mark)+' at '+dt(o.QuoteTime,true)+' ET':t?'No current exit quote.':'Waiting for a confirmed entry.')
 const net=r.every(x=>x.AfterFees!=null)
 set('closedprofit',r.length?money(r.reduce((s,x)=>s+(net?x.AfterFees:x.Gross),0)):'—')
 set('closedcopy',r.length?r.length+' complete · '+(net?'After reported order fees':'Before fees'):'No completed trades yet.')
 const list=$('fills');list.replaceChildren()
 if(!r.length)list.append(el('p','Entry and exit prices will appear after both fills are confirmed.','emptymsg'))
 for(const x of r){
  const row=el('div','','fillrow')
  const title=el('div');title.append(el('b',x.Contract),el('p',(x.Side==='BUY'?'Long':'Short')+' · '+x.Quantity+' contract'+(x.Quantity===1?'':'s')))
  const prices=el('div');prices.append(el('b',money(x.Entry)+' → '+money(x.Exit)),el('p',dt(x.Opened)+' → '+dt(x.Closed)))
  const result=el('div');result.append(el('b',money(x.AfterFees??x.Gross)),el('p',x.Fees!=null?'Fees '+money(x.Fees):'Before fees'))
  row.append(title,prices,result);list.append(row)
 }
}
for(const id of ['claude','other'])$(id).onclick=()=>{
 if(!data.Offline&&confirm('Allow a local AI app to read the strategy summary and last five completed trades when asked?'))post(id,{Consent:true},'Read-only sharing enabled. Complete setup in your AI app.')
}
$('unshare').onclick=()=>post('unshare',{},'Sharing stopped.')
async function refresh(){
 try{
  const r=await fetch('/api/state',{headers,cache:'no-store',signal:AbortSignal.timeout(7000)})
  if(!r.ok)throw Error()
  data=await r.json();available=true;show('fatal',false);render()
 }catch{
  set('fatal','This session is unavailable. Reopen the Jackson app. Check Coinbase directly if an order could be open.');show('fatal',true)
  document.querySelector('.service').classList.add('lost');set('service','Disconnected')
  set('mode','Status unknown');$('mode').className='tag amber'
  available=false
  if($('dialog').open)$('dialog').close()
  set('tradephase','Status unknown');set('held','Check Coinbase');set('openprofit','—');set('markcopy','Dashboard disconnected.')
  for(const id of ['start','review','connect','save'])$(id).disabled=true
 }
}
document.querySelectorAll('[data-page]').forEach(b=>b.onclick=()=>{
 for(const n of document.querySelectorAll('[data-page]')){n.classList.toggle('current',n===b);show(n.dataset.page,n===b)}
 if(b.dataset.page==='overview')draw()
})
document.querySelectorAll('[data-days]').forEach(b=>b.onclick=()=>{
 days=Number(b.dataset.days)
 for(const n of document.querySelectorAll('[data-days]'))n.classList.toggle('current',n===b)
 draw()
})
$('sync').onclick=()=>post('sync',{},'Radar sync complete.')
let readingFile=false
function importAvailable(){
 return available&&data?.Node&&!data.Offline&&!data.Fault&&!data.Connected&&!data.Live&&!data.Trade&&$('dialog').open
}
function checkImport(){
 const inactive=busy||readingFile||!importAvailable()
 $('choose').disabled=inactive
 set('choose',readingFile?'Checking Coinbase access…':'Choose JSON file and connect')
 $('save').disabled=inactive||!$('owner').checked||!$('paste').value.trim()
}
function openForm(){
 show('keyerror',false);$('dialog').showModal();checkImport()
}
for(const id of ['paste','owner'])$(id).oninput=()=>{show('keyerror',false);checkImport()}
$('choose').onclick=()=>{
 if(!importAvailable()||readingFile||busy)return
 $('key').reset();show('keyerror',false);$('file').click()
}
$('file').onchange=async e=>{
 const file=e.currentTarget.files[0]
 if(!file||!importAvailable()||readingFile||busy)return
 if(!file.name.toLowerCase().endsWith('.json')||file.size>16384||!file.size){
  set('keyerror','Choose the JSON file downloaded from Coinbase.');show('keyerror',true);$('file').value='';return
 }
 readingFile=true;checkImport()
 try{
  const raw=await file.text()
  if(importAvailable()&&file===$('file').files[0])await connectKey(raw)
 }catch{
  set('keyerror','Could not read that file. Choose the JSON file again.');show('keyerror',true)
 }finally{readingFile=false;$('file').value='';checkImport()}
}
$('connect').onclick=async()=>{
 if(data.AccountLabel&&await post('restore'))return
 if(!available||data.Live||data.Trade||data.Connected)return
 openForm()
}
$('later').onclick=$('x').onclick=()=>{sessionStorage.setItem('viewOnly','yes');$('dialog').close()}
$('dialog').oncancel=()=>sessionStorage.setItem('viewOnly','yes')
$('dialog').onclose=()=>{$('key').reset();checkImport()}
async function connectKey(raw){
 if(!importAvailable()||busy)return
 $('key').reset()
 if(await post('import',{Key:raw,Consent:true})){
  $('dialog').close()
  if(available&&data.Connected){$('amount').focus();$('sizing').scrollIntoView({block:'center'})}
 }
 checkImport()
}
$('key').onsubmit=async e=>{
 e.preventDefault()
 checkImport()
 if(!$('save').disabled)await connectKey($('paste').value)
}
$('forget').onclick=()=>{if(confirm('Remove the saved key on this computer?'))post('forget',{},'Local key removed.')}
$('amount').oninput=()=>{if(data){reset=true;render()}}
$('review').onclick=async()=>{$('consent').checked=false;if(await post('review',{Amount:$('amount').value})&&available&&!$('reviewed').hidden)$('reviewed').scrollIntoView({block:'start'})}
$('consent').onchange=()=>render()
$('start').onclick=()=>post('start',{Amount:$('amount').value,Consent:$('consent').checked},'Live schedule enabled.')
$('stop').onclick=()=>post('stop',{},'New entries stopped.')
$('reconcile').onclick=()=>{if(confirm('Have you checked Coinbase, resolved any uncertain orders and confirmed that no NOL positions or orders remain?'))post('reconcile',{Consent:true},'Reconciled. Trading remains off.')}
$('close').onclick=()=>{if(confirm('Stop new entries and request a real close of this strategy’s position?'))post('close',{},'Close requested. Verify the fill.')}
window.addEventListener('resize',draw)
refresh();setInterval(refresh,5000)
