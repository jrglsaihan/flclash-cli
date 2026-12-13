'use strict';
const $=id=>document.getElementById(id);
const token=location.hash.slice(1)||sessionStorage.getItem('access');
if(token){sessionStorage.setItem('access',token);history.replaceState(null,'','/')}
let state, busy=false,lastRows='',lastLogs='',noticeTimer,again=0;
const samples=[];
function element(tag,text){
 const el=document.createElement(tag);
 if(text!==undefined)el.textContent=text;
 return el;
}
function speed(n){
 const u=['B/s','KiB/s','MiB/s','GiB/s'];let i=0;
 while(n>=1024&&i<3){n/=1024;i++}
 return n.toFixed(i&&n<10?1:0)+' '+u[i];
}
function chart(){
 const c=$('chart'), d=window.devicePixelRatio||1;
 const w=c.clientWidth,h=c.clientHeight;c.width=w*d;c.height=h*d;
 const g=c.getContext('2d');g.scale(d,d);
 g.strokeStyle='#0c3762';g.lineWidth=1;g.beginPath();
 for(let x=0;x<w;x+=30){g.moveTo(x,0);g.lineTo(x,h)}
 for(let y=12;y<h;y+=24){g.moveTo(0,y);g.lineTo(w,y)}
 g.stroke();
 const peak=Math.max(1024,...samples.flat());
 ['#03e0f2','#5597ff'].forEach((color,k)=>{
 const line=new Path2D();
 samples.forEach((p,i)=>{
 const x=w-(samples.length-i-1)*w/59,y=h-10-k*4-p[k]/peak*(h-38);
 if(i===0)line.moveTo(x,y);else line.lineTo(x,y)
 });
 g.strokeStyle=color;g.lineWidth=2.3;g.lineJoin='round';g.stroke(line);
 line.lineTo(w,h);line.lineTo(w-(samples.length-1)*w/59,h);
 const fill=g.createLinearGradient(0,0,0,h);fill.addColorStop(0,color+'66');fill.addColorStop(1,color+'06');g.fillStyle=fill;g.fill(line);
 });
}
function options(id,arr,n){
 const sel=$(id),key=JSON.stringify(arr);
 if(sel.dataset.list!==key){
 sel.replaceChildren(...(arr||[]).map((name,i)=>new Option(name,i+1)));
 sel.dataset.list=key;
 }
 sel.value=n;sel.disabled=state.Testing||!arr?.length;
}
function showRows(){
 const q=$('filter').value.toLocaleLowerCase(),nodes=state.Nodes||[];
 const key=JSON.stringify([q,state.Revision,state.Testing,state.Current,nodes]);
 if(key===lastRows)return;
 lastRows=key;
 const fragment=document.createDocumentFragment();
 nodes.forEach((p,i)=>{
 if(!p.Name.toLocaleLowerCase().includes(q))return;
 const selected=p.Name===state.Current,tr=element('tr');
 if(selected)tr.className='selected';
 const radio=element('input');radio.type='radio';radio.name='selected';
 radio.checked=selected;radio.disabled=state.Testing||!state.Selectable;
 radio.setAttribute('aria-label','选择 '+p.Name);
 radio.onchange=()=>request('use',i+1,p.Name);
 const first=element('td');first.append(radio);
 const delay=element('td');
 if(p.MS){
 const bars=element('span');bars.className='bars';
 for(const cutoff of [Infinity,300,160,50]){const b=element('b');if(p.MS<cutoff)b.className='good';bars.append(b)}
 delay.append(bars,p.MS+' ms');
 }else if(p.Reason){delay.append(element('span',p.Reason));delay.firstChild.className='fail'}
 else delay.textContent='—';
 const button=element('button','测试');button.disabled=state.Testing;
 button.setAttribute('aria-label','测试 '+p.Name);button.onclick=()=>request('test',i+1,p.Name);
 const last=element('td');last.append(button);
 tr.append(first,element('td',p.Name),element('td',p.Protocol),delay,last);
 fragment.append(tr);
 });
 $('empty').hidden=!!fragment.childNodes.length;$('nodes').replaceChildren(fragment);
}
function message(t,sticky=false){
 clearTimeout(noticeTimer);$('feedback').textContent=t;$('feedback').hidden=!t;
 if(!sticky)noticeTimer=setTimeout(()=>{$('feedback').hidden=true},6500)
}
function render(s){
 if(document.body.classList.contains('offline'))message('');
 document.body.classList.remove('offline');state=s;
 $('link').replaceChildren(element('i'),'本机连接');
 $('mode').textContent=s.Mode+' 已启动';$('version').textContent='v'+s.Version;
 $('elapsed').textContent='运行 '+[Math.floor(s.Seconds/3600),Math.floor(s.Seconds/60)%60,s.Seconds%60].map(n=>String(n).padStart(2,'0')).join(':');
 $('profile').textContent=s.Profiles[s.Profile-1];$('current').textContent=s.Current||'—';$('current').title=s.Current;
 $('up').textContent=speed(s.Up);$('down').textContent=speed(s.Down);
 samples.push([s.Down,s.Up]);if(samples.length>60)samples.shift();chart();
 options('profiles',s.Profiles,s.Profile);options('groups',s.Groups,s.Group);
 $('test').disabled=s.Testing||!s.Nodes?.length;
 $('test').lastElementChild.textContent=s.Testing?'测试中…':'测试延迟';
 showRows();
 const logKey=JSON.stringify(s.Logs);
 if(lastLogs!==logKey){
 lastLogs=logKey;
 const events=$('events');
 events.replaceChildren(...(s.Logs||[]).map(entry=>{
 const row=element('div');row.append(element('time',entry.slice(0,8)),element('span',entry.slice(10)));return row
 }));events.scrollTop=events.scrollHeight;
 }
 if(s.Error)message(s.Error);
}
async function request(Op='state',Index=0,Name=''){
 if(busy){if(Op==='state')return;const previous=state?.Revision;await busy;if(previous!==state?.Revision){message('配置已变化，请再试一次。');return}return request(Op,Index,Name)}
 let done;busy=new Promise(r=>{done=r});
 try{
 const res=await fetch('/api',{method:'POST',headers:{Authorization:'Bearer '+token,'Content-Type':'application/json'},body:JSON.stringify({Op,Index,Name,Revision:state?.Revision||0})});
 if(!res.ok)throw Error(res.status);
 const data=await res.json();
 if(state&&(state.Group!==data.Group||state.Profile!==data.Profile))$('filter').value='';
 if(Op!=='state')lastRows='';
 render(data);again=0
 }catch(e){
 document.body.classList.add('offline');$('link').replaceChildren(element('i'),'未连接');
 $('mode').textContent='状态未知';$('down').textContent=$('up').textContent='—';
 document.querySelectorAll('select,button,input[type=radio]').forEach(x=>x.disabled=true);
 lastRows='';message('无法连接本机服务。请在运行中的终端重新输入 ui 打开页面。',true);again++;
 }finally{busy=false;done()}
}
$('profiles').onchange=e=>request('switch',Number(e.target.value));
$('groups').onchange=e=>request('group',Number(e.target.value));
$('test').onclick=()=>request('test');
$('filter').oninput=()=>{if(state)showRows()};
window.addEventListener('resize',chart);
setInterval(()=>{if(!document.hidden&&again<4)request()},1200);
document.addEventListener('visibilitychange',()=>{if(!document.hidden)request()});
request();
