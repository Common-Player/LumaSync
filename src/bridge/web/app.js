'use strict';
const $ = s => document.querySelector(s);
const esc = s => String(s ?? '').replace(/[&<>"']/g,x=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'})[x]);
const ico = (name,size=19) => `<svg aria-hidden="true" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round">${symbols[name]||''}</svg>`;
const btn=(act,icon,text='',cls='',id='',title='')=>`<button type="button" class="${cls} ${text?'':'square'}" data-act="${act}" data-id="${esc(id)}" ${title?'aria-label="'+esc(title)+'" title="'+esc(title)+'"':''}>${icon?ico(icon,18):''}${text?'<span>'+esc(text)+'</span>':''}</button>`;
const dot=(txt,cls='')=>`<span class="badge ${cls}"><i></i>${esc(txt)}</span>`;
const size=n=>{let v=n||0,i=0;while(v>=1024&&i<4){v/=1024;i++}return v.toFixed(i&&v<10?1:0)+' '+['B','KB','MB','GB','TB'][i]};
const short=id=>id?.slice(0,7)||'';
const tabs=[['layout-grid','同步概览'],['monitor-smartphone','我的设备'],['history','近期动态'],['circle-help','使用帮助']];
const modal=$('#modal');
let state,tab=0,events=[],error='',busy=false,refreshing=false,timer,seq=0,submitTask=null;
const getDev=id=>state.devices.find(d=>d.deviceID===id);
const myName=()=>getDev(state.id)?.name||'本机';
const deviceName=id=>getDev(id)?.name||'设备 '+short(id);
const peers=()=>state.devices.filter(d=>d.deviceID!==state.id);
const online=id=>!!state.connections?.[id]?.connected;
// "Never connected" doesn't mean an invitation has reached the other device.
const firstContact=id=>!online(id)&&(state.awaiting||[]).includes(id);
const offlineStatus=id=>firstContact(id)?'尚未连通':'未连接';
const pendingDevices=()=>Object.entries(state.pending||{}).filter(([id])=>id!==state.id&&!getDev(id));
// The version selects the exact same snapshot as the pairing ID in state.
const qrSource=()=>'code.png?v='+encodeURIComponent(state.pairVersion);
// Syncthing's PNG encoder emits eight pixels per module. Whole-pixel modules
// keep long pairing IDs readable on both standard and high-density screens.
function fitQR(){
 const image=$('#modal[open] .bigqr');
 if(!image?.naturalWidth)return;
 const modules=image.naturalWidth/8, scale=window.devicePixelRatio||1;
 const limit=Math.min(340,image.parentElement.clientWidth);
 const pixels=Math.floor(limit*scale/modules);
 if(pixels>0)image.style.width=(pixels*modules/scale)+'px';
}
modal.addEventListener('load',e=>{if(e.target.matches('.bigqr'))fitQR()},true);
window.addEventListener('resize',fitQR);
function pairNotice(){
 const {lan,wan,relay}=state.pairRoutes||{};
 const routes=[lan>0&&'局域网',wan>0&&'公网',relay>0&&'中继'].filter(Boolean);
 const available=routes.length?'含'+routes.join('、')+'地址。':'暂未获取网络地址。';
 return `<p>${available}仅发给信任的人。</p>${relay>0?'':'<small>尚未获取中继地址，配对 ID 会自动更新。</small>'}`;
}
function pairDetails(){
 return `<details class="pair-details"><summary>查看配对 ID 和纯设备 ID ${ico('chevron-down',16)}</summary>
 <label for="pairValue">配对 ID · 与二维码内容相同</label>
 <textarea id="pairValue" readonly rows="3" spellcheck="false">${esc(state.pairCode)}</textarea>
 <div class="raw-id"><span>纯设备 ID · 兼容旧版</span>${btn('copy','copy','复制纯设备 ID','textlink mini',state.id)}</div>
 <div class="code">${esc(state.id)}</div></details>`;
}
const paired=f=>f.devices.map(d=>d.deviceID).filter(id=>id!==state.id);
const folder=id=>state.folders.find(f=>f.id===id);
const kind=(name,local=false)=>local?(state.platform==='android'?'smartphone':state.platform==='windows'?'monitor':'laptop'):/手机|android|pixel|oppo|小米|华为|phone|vivo/i.test(name)?'smartphone':/mac|笔记本/i.test(name)?'laptop':'monitor';
function show(selector,html){const el=$(selector);if(el._html!==html){el.innerHTML=html;el._html=html}}
function toast(msg){const t=$('#toast');t.textContent=msg;t.classList.add('show');clearTimeout(timer);timer=setTimeout(()=>t.classList.remove('show'),3000)}
function fail(e){const msg=e.message||String(e);if(modal.open&&$('.err'))$('.err').textContent=msg;else toast(msg)}
async function api(action,opts={}){
 const res=await fetch('api',{method:'POST',headers:{'X-Luma':'1','Content-Type':'application/json'},body:JSON.stringify({action,...opts})});
 const data=await res.json();if(!res.ok)throw Error(data.error||'操作失败，请重试');return data;
}
async function refresh(force=false){
 if(refreshing&&!force)return;
 const n=++seq;refreshing=true;
 try{
  let s=await api('state'),list=tab===2?(await api('activity')).events||[]:[];
  if(n!==seq)return;
  state=s;events=list;error='';
 }catch(e){if(n!==seq)return;error='无法连接本机同步服务，请重新打开轻同步。'}
 finally{if(n===seq){refreshing=false;render()}}
}
function folderStatus(f){
 const s=f.stats||{}, ids=paired(f), current=ids.filter(online),remote=current.map(id=>f.progress?.[id]);
 if(f.paused)return ['已暂停','gray'];
 if(s.error||s.pullErrors||s.errors||s.state==='error')return ['需要处理','red'];
 if(s.state?.includes('scan'))return ['正在扫描','blue'];
 if(s.state==='unknown'||!s.state)return ['准备中','gray'];
 if(!ids.length)return ['仅本机','gray'];
 if(!current.length)return ['等待设备上线','gray'];
 if(s.needTotalItems>0||s.state.includes('sync')||remote.some(r=>r?.remoteState==='valid'&&(r.needItems||r.needDeletes||r.completion<100))){
  const pct=Math.floor(Math.min(s.globalBytes?100*s.inSyncBytes/s.globalBytes:100,...remote.map(v=>v?.completion??100)));
  return ['同步中'+(pct<100?' '+Math.max(0,pct)+'%':''),'blue'];
 }
 if(remote.some(v=>v?.remoteState==='paused'))return ['对方已暂停','gray'];
 if(remote.some(v=>v?.remoteState!=='valid'))return ['等待对方接收','amber'];
 if(ids.length>current.length)return ['部分设备离线','gray'];
 if(s.state!=='idle')return ['正在检查','blue'];
 return ['已同步','green'];
}
function deviceCard(d){
 const id=d.deviceID,me=id===state.id,conn=state.connections?.[id],connected=online(id);
 const status=me?'本机':connected?(/relay/i.test(conn.type)?'中继连接':conn.isLocal?'局域网直连':'互联网直连'):offlineStatus(id);
 return `<button class="row dev" data-act="device" data-id="${id}"><span class="tile ${me?'':'violet'}">${ico(kind(d.name,me),23)}</span><div class="grow"><strong>${esc(deviceName(id))}</strong><small>${short(id)} · ${me?'我的设备':state.folders.filter(f=>paired(f).includes(id)).length+' 个共享文件夹'}</small></div>${dot(status,me||connected?'green':firstContact(id)?'amber':'gray')}${ico('chevron-right',17)}</button>`;
}
function deviceInvites(){
 return pendingDevices().map(([id,d])=>`<div class="invite request">${ico('link-2')}<div class="grow"><strong><bdi>${esc(d?.name||'未命名设备')}</bdi></strong><small>请求连接 · 请核对 ID <b>${esc(short(id))}</b></small></div><div class="request-actions">${btn('reject',null,'忽略','ghost mini',id)}${btn('acceptDevice',null,'确认连接','primary mini',id)}</div></div>`).join('');
}
function invites(){
 let html=deviceInvites();
 for(const [id,v] of Object.entries(state.offers||{}))for(const [from,o] of Object.entries(v.offeredBy||{})){
  if(!getDev(from)||paired(folder(id)||{devices:[]}).includes(from))continue;
  html+=`<div class="invite">${ico('folder-plus')}<div class="grow"><strong>${esc(deviceName(from))} 发来共享邀请</strong><small>${esc(o.label||id)}</small></div>${btn('offer',null,'查看','primary mini',JSON.stringify([id,from]))}</div>`;
 }
 return html;
}
function overview(){
 const list=peers(),up=list.filter(d=>online(d.deviceID)).length, folders=state.folders;
 const statuses=folders.map(folderStatus),needs=statuses.filter(x=>x[1]==='red').length;
 const waiting=folders.filter(f=>!paired(f).length).length, inviting=list.some(d=>firstContact(d.deviceID));
 let title=!list.length?'连接你的设备':!up?(inviting?'设备尚未连通':'等待设备上线'):!folders.length?'设备已连接':needs?needs+' 个文件夹需要处理':waiting?waiting+' 个文件夹尚未共享':statuses.every(x=>x[0]==='已同步')?'文件已同步':statuses.some(x=>x[1]==='blue')?'正在同步文件':'同步概况';
 let desc=!list.length?(pendingDevices().length?'请核对上方的设备 ID，只确认你信任的设备。':'一台设备发送邀请，另一台确认后即可共享文件夹。'):!up?(inviting?'对方收到邀请后点「确认连接」。若没收到，请在「管理设备」更新地址。':'请在另一台设备上打开轻同步，或到「管理设备」尝试重连。'):!folders.length?'选择本机文件夹，或接收其他设备的共享邀请。':up+' / '+list.length+' 台设备在线　·　'+statuses.filter(x=>x[0]==='已同步').length+' / '+folders.length+' 个文件夹已同步';
 return `<section class="hero"><div><h2>${title}</h2><p>${desc}</p>${list.length?btn('devices','monitor-smartphone','管理设备','primary'):btn('pair','plus','添加设备','primary')}</div><img src="scene.svg" alt=""></section>
 <div class="section-title"><h3>同步文件夹 <b>${folders.length}</b></h3>${btn('new','folder-plus','添加文件夹','outline')}</div>
 ${folders.length?`<div class="stack">${folders.map((f,i)=>{
 const s=f.stats||{},p=paired(f);
 return `<article class="card folder"><div class="row"><span class="tile">${ico('folder',24)}</span><div class="grow"><strong>${esc(f.label)}</strong><small title="${esc(f.path)}">${esc(f.path)}</small></div>${dot(...statuses[i])}${btn('manage','ellipsis','','ghost',f.id,'管理文件夹')}</div>
 ${s.error||s.watchError||s.pullErrors?'<div class="note warn">'+esc(s.error||s.watchError||'部分文件无法同步，请检查权限和可用空间。')+'</div>':''}
 <div class="meta"><span>${s.localFiles??'—'} 个文件　·　${s.localBytes==null?'—':size(s.localBytes)}</span>
 ${btn('share','share-2',p.length?'共享给 '+p.length+' 台设备':'设置共享','ghost mini',f.id)}
 ${btn('pause',f.paused?'play':'pause','','ghost',f.id,f.paused?'继续同步':'暂停同步')}${btn('open','folder-open','','ghost',f.id,'打开文件夹')}</div></article>`}).join('')}</div>`:`<section class="card empty"><img src="folder.svg" alt=""><h4>还没有同步文件夹</h4><p>只有你主动选择的文件夹才会参与同步。</p>${btn('new',null,'选择文件夹','textlink')}</section>`}`;
}
function devicesPage(){
 return `<section class="card identity"><div><div class="eyebrow">本机 ID 前 7 位 · 仅供核对</div><div class="idline">${short(state.id)}</div></div>
 <button class="qrframe" data-act="myid" aria-label="放大二维码"><img alt="本机二维码" src="${qrSource()}"></button>
 <div class="pair-notice">${pairNotice()}</div>
 <div class="inline identity-actions">${btn('copyPair','copy','复制配对 ID','primary')}${btn('myid','qr-code','查看二维码','outline')}</div></section>
 <div class="section-title"><h3>我的设备 <b>${state.devices.length}</b></h3>${btn('pair','plus','添加设备','primary')}</div>
 <div class="card">${[getDev(state.id),...peers()].map(deviceCard).join('')}</div>
 ${peers().some(d=>!online(d.deviceID))?'<p class="hint">对方收到邀请后只需确认一次。若未收到，请点开设备，选择「更新地址」并粘贴对方最新的配对 ID。</p>':''}`;
}
function activityPage(){
 return `<div class="statgrid">${[['arrow-up','已发送',state.stats?.outBytesTotal],['arrow-down','已接收',state.stats?.inBytesTotal]].map(([i,t,v])=>`<div class="card row"><span class="tile">${ico(i,22)}</span><div class="grow"><small>${t}</small><h3>${size(v)}</h3></div></div>`).join('')}</div>
 <div class="section-title"><h3>文件变动</h3><small>本次运行 · 最近 60 条</small></div>
 <section class="card">${!events.length?`<div class="empty">${ico('history',38)}<h4>还没有文件变动</h4><p>本机和其他设备的文件变化会显示在这里。</p></div>`:events.slice().reverse().map(e=>{
 const d=e.data,del=d.action==='deleted';
 return `<div class="row event"><span class="tile ${del?'orange':''}">${ico(del?'trash-2':d.type==='dir'?'folder':'file-text')}</span><div class="grow"><strong title="${esc(d.path)}">${esc(d.path)}</strong><small>${esc(d.label||d.folder)} · ${e.type==='RemoteChangeDetected'?'来自其他设备':'本机'}${del?'删除':'更新'}</small></div><small>${new Date(e.time).toLocaleTimeString('zh-CN',{hour12:false})}</small></div>`;
 }).join('')}</section>`;
}
function helpPage(){
 const help=[
 ['怎样让三台设备一起同步？','在第一台点「添加设备」，扫码、粘贴对方的配对 ID 或选择附近设备，分别向另两台发送邀请。收到邀请后核对设备名称和 ID 前 7 位，点一次「确认连接」即可。第一台添加文件夹并勾选另两台，其余设备收到共享邀请后各自选择保存位置。'],
 ['配对 ID 和纯设备 ID 有什么区别？','在「我的设备」点「复制配对 ID」，把整段内容粘贴到另一台设备。它与二维码内容相同，含设备 ID 和当前可用的网络地址，仅发给信任的人。连接旧版时可在「查看二维码」中展开查看纯设备 ID，它不含地址。页面上的前 7 位仅供核对。'],
 ['第一台电脑关机了怎么办？','同一目录需要有在线副本才能传输。想让另两台独立同步，从其中一台向另一台发送邀请，对方确认后，分别在同一文件夹的「管理共享」中勾选对方。'],
 ['为什么对方没收到邀请？','保持两端运行并允许本地网络访问。跨网络配对时，如提示尚未获取中继地址，稍后再复制配对 ID。地址变化后，在「我的设备」点开对方设备，选择「更新地址」重扫二维码或粘贴新配对 ID。旧的截图和剪贴板内容不会自动更新。'],
 ['设备断开后怎么办？','轻同步会自动尝试重连。仅当已配对的设备持续离线时，0.3.1 才会尝试 Syncthing 的备用公共中继。通过中继连接后，轻同步仍会尝试直连。此功能可能需要两端都升级到 0.3.1。若仍未连接，可点开设备，选择「更新地址」并粘贴对方最新的配对 ID。'],
 ['会同步哪些文件？','只同步你选择的文件夹及其子目录。接收时推荐选择空目录。选用已有目录会合并内容，目录里原有文件也会发给对方。请只连接可信设备。'],
 ['删除文件后可以恢复吗？','双向同步会传播修改和删除。在接收到远端替换或删除的设备上，旧文件保存在同步目录下的隐藏文件夹 .stversions，每个文件最多 5 版，保留约 30 天。本机发起的删除不在本机留版本。重要文件请另做备份。'],
 ['文件通过哪里传输？','优先局域网直连，也可通过互联网直连或 Syncthing 中继传输。设备发现服务会接收设备 ID 和网络地址。文件在设备间加密传输。使用手机网络会消耗流量。'],
 ['关闭窗口后还能继续吗？','电脑关闭窗口后在菜单栏或托盘继续运行，退出应用会停止同步。安卓依靠前台服务，系统省电设置或后台时限可能中断同步，重新打开应用即可继续。']
 ];
 return `<section class="card guide">${help.map(([q,a],i)=>`<details ${i===0?'open':''}><summary>${q}${ico('chevron-down',17)}</summary><p>${a}</p></details>`).join('')}</section>
 <p class="hint">轻同步 LumaSync 0.3.1 试用版　·　内置 Syncthing v2.2.0（MPL 2.0）</p>`;
}
function render(){
 show('#tabs',tabs.map(([icon,name],i)=>btn('nav',icon,name,tab===i?'selected':'',i)).join(''));
 show('#head',`<h1>${tabs[tab][1]}</h1><div class="engine">${dot(error?'服务未连接':state?'服务运行中':'启动中',error?'red':'green')}${btn('refresh','refresh-cw','','ghost',null,'刷新状态')}</div>`);
 show('#warnings',error?`<div class="invite">${ico('triangle-alert')}${error}</div>`:state&&tab<2?invites():'');
 if(!state)return;
 show('#me',`<button data-act="myid" title="查看本机二维码"><span class="localIcon">${ico(kind('',true),21)}</span><div class="grow"><strong>${esc(myName())}</strong><small>本机 · ${short(state.id)}</small></div>${ico('qr-code',17)}</button>`);
 show('#panel',[overview,devicesPage,activityPage,helpPage][tab]());
 if(modal.open){
  if($('#around'))nearby();
  if($('#modalInvites'))show('#modalInvites',error?'':deviceInvites());
  const info=$('#deviceConnection');
  if(info)show('#deviceConnection',deviceConnection(info.dataset.id));
  const qr=$('.bigqr'),value=$('#pairValue');
  if(qr&&qr.getAttribute('src')!==qrSource()){
   const next=qr.cloneNode(false);
   next.src=qrSource();
   qr.replaceWith(next);
  }
  if(value&&value.value!==state.pairCode)value.value=state.pairCode;
  if($('#pairNotice'))show('#pairNotice',pairNotice());
 }
}

function dialog(title,html,submit,action,cls='primary'){
 submitTask=action;
 modal.innerHTML=`<form><div class="dialoghead"><h3 id="title">${esc(title)}</h3>${btn('close','x','','ghost','','关闭')}</div><div class="body">${html}<div class="feedback" role="status"></div><div class="err" role="alert"></div></div>${submit?`<footer>${btn('close',null,'取消','ghost')}<button class="${cls}" type="submit">${esc(submit)}</button></footer>`:''}</form>`;
 if(!modal.open)modal.showModal();
 modal.scrollTop=0;
}
const field=(name,value='',label='显示名称',placeholder='')=>`<label class="field">${esc(label)}<input autocomplete="off" id="${name}" maxlength="100" value="${esc(value)}" placeholder="${esc(placeholder)}"></label>`;
const choices=ids=>`<div class="field share-title">共享给 ${peers().length?btn('all',null,'全选','textlink mini'):''}</div><div class="checks">${peers().map(d=>`<label>${ico(kind(d.name),20)}<span class="grow">${esc(deviceName(d.deviceID))}<small>${short(d.deviceID)} · ${online(d.deviceID)?'已连接':offlineStatus(d.deviceID)}</small></span><input type="checkbox" name="peers" value="${d.deviceID}" ${ids.includes(d.deviceID)?'checked':''}></label>`).join('')||'<p>还没有其他设备。添加设备后，记得到这里设置共享。</p>'}</div>`;
const selected=()=>[...document.querySelectorAll('input[name=peers]:checked')].map(i=>i.value);
async function finish(action,options,msg){
 const result=await api(action,options);
 if(result.needsConfirm)return false;
 modal.close();await refresh(true);toast(msg);return true;
}
// Keep the QR code and any text the user is editing in place as requests arrive.
function inviteSlot(){
 return `<div id="modalInvites" aria-live="polite">${error?'':deviceInvites()}</div>`;
}
function idView(){
 dialog('我的二维码',`${inviteSlot()}<div class="center"><img class="bigqr" src="${qrSource()}" alt="本机配对二维码"><h4>${esc(myName())} · ${short(state.id)}</h4>
 <p>在另一端点「添加设备」，扫码或粘贴配对 ID。</p>
 <div class="inline copy-actions">${btn('copyPair','copy','复制配对 ID','primary')}</div>
 <div class="pair-notice" id="pairNotice">${pairNotice()}</div></div>${pairDetails()}`);
}
function nearby(){
 const ids=state.nearby||[];
 show('#around',ids.length?ids.map(id=>`<button class="near" data-act="near" type="button" data-id="${id}">${ico('monitor-smartphone')}${short(id)} ${ico('arrow-right',16)}</button>`).join(''):'<p>正在查找同一网络上的设备…</p>');
}
function pairInput(text){
 // Preserve every byte of a pairing link, especially the encoded address.
 const input=text.trim(),link=/^lumasync:\/\//i.test(input);
 let id=input.replace(/\s+/g,'');
 if(link){
  try{
   const u=new URL(input);
   id=u.host.toLowerCase()==='pair'&&!u.username&&!u.password?u.searchParams.get('id'):'';
  }catch{id=''}
 }
 if(!/^[A-Z2-7-]{52,63}$/i.test(id||''))throw Error('请扫码或粘贴完整的配对 ID。前 7 位仅供核对。');
 const key=id.replace(/-/g,'').toUpperCase();
 const known=state.devices.find(d=>d.deviceID.replace(/-/g,'')===key);
 return {value:link?input:id.toUpperCase(),known,link,check:key.slice(0,7)};
}
function pair(target=''){
 dialog(target?'更新地址':'添加设备',
 `${inviteSlot()}
 ${target?`<p class="wrap">请扫描「${esc(deviceName(target))}」的最新二维码，或粘贴它的配对 ID。请核对设备 ID 前 7 位 <b>${esc(short(target))}</b>。</p>`:
 `<div class="mycode"><div class="grow"><small>本机 ID · 前 7 位</small><strong>${short(state.id)}</strong></div>${btn('myid','qr-code','我的二维码','outline mini')}</div>
 <div class="field">附近的设备<small>请核对对方 ID 的前 7 位</small></div><div id="around"></div>`}
 <div class="field"><label for="otherID">对方的配对 ID</label>${window.Android?.scan?btn('scanCode','scan-line','扫码','textlink mini'):''}</div>
 <textarea id="otherID" rows="3" autocomplete="off" autocapitalize="off" spellcheck="false" placeholder="粘贴配对 ID，也支持旧版配对信息或纯设备 ID"></textarea>
 ${target?'':field('name','','设备备注（可选）','例如，家里的电脑')}
 <p class="fine" id="pairHint"></p>`,target?'更新地址':'发送邀请',async()=>{
  const {value,known}=pairInput($('#otherID').value);
  if(target&&known?.deviceID!==target)throw Error('配对 ID 与所选设备不符，请核对设备。');
  const updating=known&&known.deviceID!==state.id;
  await finish('addDevice',{id:value,name:updating?known.name:$('#name')?.value||''},updating?'已提交设备信息，连接状态见「我的设备」':'正在尝试连接，对方收到邀请后请确认');
 });
 const input=$('#otherID');
 input.oninput=()=>{
  $('.err').textContent='';
  let entry;
  try{entry=pairInput(input.value)}catch{}
  const updating=target||(entry?.known&&entry.known.deviceID!==state.id);
  if($('#name'))$('#name').closest('label').hidden=!!updating;
  $('#modal button[type=submit]').textContent=updating?'更新地址':'发送邀请';
  const hint=updating?'更新地址会保留原有共享和设备备注。':'对方收到邀请后，只需点一次「确认连接」。';
  $('#pairHint').textContent=entry?'请核对 '+entry.check+'。'+(entry.link?hint:'纯设备 ID 不含地址，跨网络连接建议使用配对 ID。'):hint;
 };
 input.oninput();
 if(!target)nearby();
}
function updateLabel(){
 const b=$('#modal button[type=submit]');
 if(b&&$('#path')&&$('.checks'))b.textContent=selected().length?'确认添加':'仅添加到本机';
}
modal.addEventListener('change',updateLabel);
function folderDialog(offer=null){
 const accepting=!!offer;
 dialog(accepting?'接收共享文件夹':'添加文件夹',`${accepting?`<p>${esc(deviceName(offer.from))} 想与你同步「${esc(offer.name)}」。建议选择一个空文件夹。</p>`:''}
 <label class="field" for="path">本机文件夹</label>
 <div class="picker"><input id="path" placeholder="请选择文件夹" readonly>${btn('pick','folder-open','选择','outline')}</div>
 ${field('name',offer?.name||'','文件夹名称','默认使用目录名')}
 ${accepting?'':choices([])}
 <div class="note">${ico('info',17)}<span>双向同步会把新增、修改和删除传到共享设备。重要文件请另做备份。</span></div>
 ${accepting?btn('decline',null,'暂不接收','textlink mini',JSON.stringify([offer.id,offer.from])):''}`,accepting?'确认接收':'确认添加',async()=>{
  const path=chosenPath(),name=$('#name').value.trim()||basename(path),ids=selected();
  if(!path)throw Error('请先选择本机文件夹');
  const opts={...offer,name,path,peers:ids};
  if(!await finish(accepting?'accept':'addFolder',opts,accepting?'已接收，正在检查文件':ids.length?'已添加，请在对方设备接收':'已添加到本机，可随时设置共享')){
    dialog('这个文件夹里已有文件',`<p class="wrap">${esc(path)}</p><p>继续后，两边的内容会合并，本机已有的文件也会发给「${esc(deviceName(offer.from))}」。如果不希望共享，请取消并重新选择空文件夹。</p>`,'合并并同步',()=>finish('accept',{...opts,confirm:true},'已开始同步'));
  }
 });
 updateLabel();
}
function deviceConnection(id){
 const connected=online(id),recovery=state.recovery?.[id];
 const update=btn('updateAddress','link-2','更新地址','outline mini',id);
 const actions=`<div class="inline copy-remote">${btn('copy','copy','复制纯设备 ID','outline mini',id)}${connected||error?update:''}</div>`;
 if(error)return actions+`<p class="fine">${esc(error)}</p>`;
 if(connected){
  const relay=/relay/i.test(state.connections[id].type);
  const hint=relay?(recovery==='direct'?'已通过中继连接，正在尝试直连。':'已通过中继连接，轻同步会继续尝试直连。'):'已连接，断开后会自动尝试重连。';
  return actions+`<p class="fine">${hint}</p>`;
 }
 const initial=firstContact(id);
 const status=initial?offlineStatus(id):recovery==='relay'?'正在尝试备用公共中继':recovery==='retrying'?'正在自动重连':offlineStatus(id);
 const hint=initial?'对方收到邀请后点「确认连接」。如果没收到，请用对方最新的配对 ID 更新地址。'
  :recovery==='relay'?'请保持两端运行。网络变更后，可用对方最新的配对 ID 更新地址。'
  :'请保持两端运行。轻同步会自动尝试重连，持续离线时会寻找可用的公共中继。';
 return actions+`<div class="retry"><strong>${status}</strong><p>${hint}</p><div class="inline">${btn('retry','refresh-cw','尝试重连','outline mini',id)}${update}</div></div>`;
}
function deviceDialog(id){
 const me=id===state.id;
 const local=`<div class="inline identity-actions">${btn('copyPair','copy','复制配对 ID','primary')}${btn('myid','qr-code','查看二维码','outline')}</div>
 <div class="pair-notice" id="pairNotice">${pairNotice()}</div>${pairDetails()}`;
 const remote=`<p>对方的纯设备 ID</p><div class="code">${esc(id)}</div>
 <div id="deviceConnection" data-id="${esc(id)}"></div>`;
 dialog(me?'本机信息':'设备信息',`${me?local:remote}${field('name',deviceName(id),me?'本机名称':'设备备注')}
 ${!me?btn('forget','link-2-off','移除设备','dangerlink',id):'<p class="fine">已有连接可能保留原来的设备备注。</p>'}`,'保存',()=>finish('rename',{id,name:$('#name').value},'名称已保存'));
 if(!me)show('#deviceConnection',deviceConnection(id));
}
function share(id,additional=''){
 const f=folder(id);if(!f)return;
 dialog('管理共享',`<h4>${esc(f.label)}</h4><p class="wrap">${esc(f.path)}</p>${choices([...paired(f),additional])}${peers().length?'':btn('pair','plus','添加设备','textlink')}<p class="fine">勾选的设备可以接收并修改此文件夹。取消勾选会停止向该设备同步，已传输的文件仍会保留。</p>`,'保存共享',()=>finish('share',{id,peers:selected()},'已更新共享设备'));
}
function manage(id){
 const f=folder(id);
 dialog('管理文件夹',`<h4>${esc(f.label)}</h4><p class="wrap">${esc(f.path)}</p><p>${dot(...folderStatus(f))}</p>
 <div class="options">${btn('open','folder-open','打开本机文件夹','',id)}${btn('share','share-2','管理共享','',id)}${btn('pause',f.paused?'play':'pause',f.paused?'继续同步':'暂停同步','',id)}${f.paused?'':btn('scan','refresh-cw','立即扫描','',id)}${btn('remove','trash-2','移除文件夹','dangerlink',id)}</div>`);
}
const basename=path=>path.split(/[\\/]/).filter(Boolean).pop()||'';
// A single-line input strips CR/LF even when read-only. Submit the exact native path.
function chosenPath(){
 const el=$('#path');return el.readOnly?(el.nativePath||''):el.value;
}
window.onPicked=path=>{
 if(!path||!$('#path')||!modal.open)return;
 if(!$('#name').value.trim()||$('#name').value===basename($('#path').value))$('#name').value=basename(path);
 $('#path').readOnly=true;$('#path').nativePath=path;$('#path').value=path.replace(/[\r\n]/g,'↵');$('#path').title=path;$('.err').textContent='';
};
window.onScanResult=text=>{
 if(!text||!$('#otherID')||!modal.open)return;
 try{
  $('#otherID').value=pairInput(text).value;
  $('#otherID').oninput();
 }catch(e){fail(e)}
};
function feedback(msg){
 if(modal.open&&$('.feedback'))$('.feedback').textContent=msg;else toast(msg);
}
async function copy(text,msg='已复制纯设备 ID，不含网络地址'){
 if(window.Android?.copy)window.Android.copy(text);
 else if(window.webkit?.messageHandlers?.copy)window.webkit.messageHandlers.copy.postMessage(text);
 else try{await navigator.clipboard.writeText(text)}catch{
  const el=document.createElement('textarea');el.value=text;(modal.open?modal:document.body).append(el);el.select();const ok=document.execCommand('copy');el.remove();if(!ok)throw Error('无法自动复制，请展开 ID 手动复制。');
 }
 feedback(msg);
}
function nav(i){tab=i;modal.close();window.scrollTo(0,0);if(state)render();refresh(true)}
// A notification brings the invitation into view. Only the dedicated
// confirmation button can send acceptDevice, never a scan or notification.
window.showInvites=async()=>{
 if(modal.open){
  if(!$('#modalInvites'))$('.body').insertAdjacentHTML('afterbegin',inviteSlot());
  modal.scrollTop=0;
 }else{
  tab=0;window.scrollTo(0,0);if(state)render();
 }
 await refresh(true);
};
async function connectionAction(action,id){
 if(action!=='retry'&&!pendingDevices().some(([key])=>key===id))throw Error('此邀请已失效，请刷新后重试');
 busy=true;
 try{
  await api(action,{id});
  if(action==='acceptDevice'&&modal.open&&($('.bigqr')||($('#around')&&!$('#otherID').value&&!$('#name').value)))modal.close();
  await refresh(true);
  feedback(action==='acceptDevice'?'已确认配对，连接状态见「我的设备」':action==='retry'?'已请求重连，请保持两端运行':'已忽略本次邀请');
 }catch(e){await refresh(true);throw e}
 finally{busy=false}
}
async function act(action,id){
 switch(action){
 case 'nav':return nav(Number(id));
 case 'refresh':await refresh(true);return toast(error||'已刷新');
 case 'close':return modal.close();
 case 'devices':return nav(1);
 case 'myid':return idView();
 case 'copy':return copy(id);
 case 'copyPair':
   if(error||!state.pairCode)throw Error('配对 ID 暂不可用，请刷新后重试。');
   return copy(state.pairCode,'已复制配对 ID，仅发给信任的人');
 case 'near':$('#otherID').value=id;$('#otherID').oninput();$('#name').focus();return;
 case 'pair':return pair();
 case 'scanCode':return window.Android.scan();
 case 'acceptDevice':return connectionAction('acceptDevice',id);
 case 'reject':return connectionAction('dismissDevice',id);
 case 'retry':return connectionAction('retry',id);
 case 'updateAddress':return pair(id);
 case 'offer':{
  const [fid,from]=JSON.parse(id);
  if(folder(fid))return share(fid,from);
  const name=state.offers[fid]?.offeredBy[from]?.label||fid;
  return folderDialog({id:fid,from,name});
 }
 case 'decline':{let [fid,from]=JSON.parse(id);return finish('dismissOffer',{id:fid,from},'已忽略本次邀请')}
 case 'all':document.querySelectorAll('input[name=peers]').forEach(i=>i.checked=true);updateLabel();return;
 case 'new':return folderDialog();
 case 'device':return deviceDialog(id);
 case 'share':return share(id);
 case 'pick':
   if(window.Android?.pick)return window.Android.pick();
   if(window.webkit?.messageHandlers?.pick)return window.webkit.messageHandlers.pick.postMessage('');
   try{return window.onPicked((await api('pick')).path)}catch(e){if($('#path')&&state.platform==='windows')$('#path').readOnly=false;throw e}
 case 'manage':return manage(id);
 case 'open':
   if(window.Android?.open)return window.Android.open(folder(id).path);
   return api('open',{id});
 case 'pause':{
  const paused=!folder(id).paused;
  return finish('pause',{id,paused},paused?'已暂停同步':'已恢复同步');
 }
 case 'scan':return finish('scan',{id},'已请求扫描');
 case 'remove':return dialog('停止同步此文件夹？',`<p>「${esc(folder(id).label)}」将从轻同步移除。本机和其他设备上已有的文件都会保留。</p>`,'移除文件夹',()=>finish('removeFolder',{id},'已移除，本机文件已保留'),'danger');
 case 'forget':return dialog('移除这台设备？',`<p>将停止与「${esc(deviceName(id))}」同步所有文件夹，已传输的文件会保留。重新连接时需再次配对。</p>`,'移除设备',()=>finish('removeDevice',{id},'已移除设备'),'danger');
 }
}
document.addEventListener('click',async e=>{
 const b=e.target.closest('button[data-act]');if(!b||busy)return;
 try{await act(b.dataset.act,b.dataset.id)}catch(ex){fail(ex)}
});
modal.addEventListener('submit',async e=>{
 e.preventDefault();if(busy||!submitTask)return;
 busy=true;const b=modal.querySelector('button[type=submit]');if(b)b.disabled=true;
 try{await submitTask()}catch(ex){fail(ex)}finally{busy=false;if(b)b.disabled=false}
});
modal.addEventListener('cancel',e=>{if(busy)e.preventDefault()});
modal.addEventListener('click',e=>{if(!busy&&e.target===modal)modal.close()});
document.addEventListener('visibilitychange',()=>{if(!document.hidden)refresh(true)});
setInterval(()=>{if(!document.hidden)refresh()},2800);
refresh();
