// User-initiated diagnostics run in the popup only. No access to tabs,
// native messaging, history, cookies or persistent storage.
const base='https://dnsleak.dev';
const options={credentials:'omit',redirect:'error',referrerPolicy:'no-referrer',cache:'no-store'};
function ip(input){
  if(typeof input!=='string'||input.length>45)return '';
  if(/^\d{1,3}(\.\d{1,3}){3}$/.test(input)&&input.split('.').every(n=>Number(n)<=255))return input;
  if(/^[0-9a-f:]+$/i.test(input)&&input.includes(':')){
    try{return new URL('https://['+input+']/').hostname.slice(1,-1)}catch{}
  }
  return '';
}
export function compareRoutes(web,rtc){
  const address=ip(web), observed=rtc.map(ip).filter(Boolean);
  if(!address||!observed.length)return 'unknown';
  const sameFamily=observed.filter(v=>v.includes(':')===address.includes(':'));
  if(sameFamily.some(v=>v!==address))return 'different';
  if(sameFamily.length!==observed.length)return 'incomplete';
  return 'match';
}
export function dnsTargets({testId,hostnames}){
  if(typeof testId!=='string'||!/^[a-z0-9-]{4,54}$/i.test(testId)||
    !Array.isArray(hostnames)||!hostnames.length||hostnames.length>24||
    new Set(hostnames).size!==hostnames.length||
    !hostnames.every(h=>typeof h==='string'&&h.startsWith(testId)&&/^-[aq]\d{2}\.t\.dnsleak\.dev$/.test(h.slice(testId.length))))throw Error('invalid');
  return hostnames.map(host=>'https://'+host+'/');
}
export function dnsSummary(report,total){
  const labels=[];
  if(Array.isArray(report.groups))for(const group of report.groups.slice(0,6)){
    if(typeof group?.label==='string')labels.push(group.label.replace(/[\p{Cc}\p{Cf}]/gu,'').slice(0,55));
  }
  const count=Number.isInteger(report.lookups)&&report.lookups>=0&&report.lookups<=total?report.lookups:0;
  const verdict=report.verdict?.status;
  return {web:ip(report.client?.ip),labels,count,total,
    status:count!==total||!labels.length?'incomplete':verdict==='split'?'split':verdict==='no_leak'?'observed':'unknown'};
}

async function query(url,signal){
  const res=await fetch(url,{...options,headers:{Accept:'application/json'},signal});
  if(!res.ok)throw Error('service');
  const reader=res.body.getReader(),decoder=new TextDecoder();
  let size=0,body='';
  try{
    for(;;){
      const {done,value}=await reader.read();
      if(done)return JSON.parse(body+decoder.decode());
      size+=value.length;
      if(size>131072)throw Error('size');
      body+=decoder.decode(value,{stream:true});
    }
  }finally{await reader.cancel().catch(()=>{})}
}
async function dns(signal){
  const batch=await query(base+'/api/new',signal);
  const targets=dnsTargets(batch);
  // Hosts are for DNS resolution only. A TLS failure is expected.
  await Promise.allSettled(targets.map(url=>fetch(url,{...options,method:'HEAD',mode:'no-cors',
    signal:AbortSignal.any([signal,AbortSignal.timeout(2500)])})));
  let result;
  for(let i=0;i<2;i++){
    if(signal.aborted)throw Error('cancel');
    await new Promise(resolve=>setTimeout(resolve,900));
    result=dnsSummary(await query(base+'/api/result/'+batch.testId,signal),targets.length);
    if(result.count===targets.length)break;
  }
  return result;
}
async function webRTC(signal){
  const peer=new RTCPeerConnection({iceServers:[{urls:'stun:stun.l.google.com:19302'}]});
  const found=new Set();
  let finish;
  const done=new Promise(resolve=>{finish=resolve});
  const timeout=setTimeout(finish,5000);
  signal.addEventListener('abort',finish,{once:true});
  try{
    peer.onicecandidate=({candidate:c})=>{
      if(!c)return finish();
      if(c.type==='srflx'&&ip(c.address))found.add(ip(c.address));
    };
    peer.createDataChannel('check');
    await peer.setLocalDescription(await peer.createOffer());
    await done;
    return [...found];
  }finally{
    clearTimeout(timeout);signal.removeEventListener('abort',finish);peer.close();
  }
}
export async function runConnectionCheck(stop){
  const signal=AbortSignal.any([stop,AbortSignal.timeout(11000)]);
  const [report,rtc]=await Promise.all([dns(signal).catch(()=>null),webRTC(signal).catch(()=>[])]);
  return {report,rtc,comparison:compareRoutes(report?.web,rtc)};
}
