// theirs.mjs <out> <component,…> <fonts> <arene>: every demo of a docs page, at rest and in its states, dark and light, cut to
// what it draws. <out>/theirs/<demo>@<state>-<mode>.png, and <out>/jobs-<component>.tsv: component demo state mode x y w h avail.
import {spawn} from "node:child_process"; import fs from "node:fs"; import os from "node:os"; import path from "node:path"
const [out, list, fonts, arene] = process.argv.slice(2)
const bin = os.homedir()+"/Library/Caches/ms-playwright/chromium_headless_shell-1248/chrome-headless-shell-mac-arm64/chrome-headless-shell"
const dir = path.join(out,".profile"); fs.mkdirSync(dir,{recursive:true})
const p = spawn(bin,["--headless","--remote-debugging-port=0",`--user-data-dir=${dir}`,"--use-mock-keychain","--password-store=basic","--mute-audio","--no-first-run","about:blank"],{stdio:["ignore","ignore","pipe"]})
const ws = await new Promise((ok,no)=>{let t="";p.stderr.on("data",d=>{t+=d;const m=t.match(/ws:\/\/\S+/);if(m)ok(m[0])});setTimeout(()=>no(new Error(t)),15000)})
const s = new WebSocket(ws); await new Promise(r=>s.onopen=r)
let id=0; const wait=new Map(); s.onmessage=e=>{const m=JSON.parse(e.data);if(wait.has(m.id)){wait.get(m.id)(m);wait.delete(m.id)}}
const call=(method,params={},sessionId)=>new Promise(r=>{wait.set(++id,r);s.send(JSON.stringify({id,method,params,sessionId}))})
fs.mkdirSync(`${out}/theirs`,{recursive:true})
const b64=f=>fs.readFileSync(`${fonts}/${f}`).toString("base64")
const FACE=[["HG","HostGrotesk.ttf","300 800"],["CM","CommitMono-400.ttf","400"],["CM","CommitMono-500.ttf","500"]].map(([n,f,w])=>`@font-face{font-family:${n};src:url(data:font/ttf;base64,${b64(f)});font-weight:${w};${n=="HG"?"ascent-override:96.875%;descent-override:24.14%;line-gap-override:0%":""}}`).join("")
const CSS=FACE+`:root,body{--font-sans:HG!important;--font-mono:CM!important}*,*::before,*::after{transition-duration:0s!important;transition-delay:0s!important;animation-duration:1ms!important;animation-delay:0s!important;caret-color:transparent!important}[data-align]{justify-content:flex-start!important;align-items:flex-start!important}header{visibility:hidden}`
const Q=`button,a[href],input,textarea,select,[role=button],[role=checkbox],[role=switch],[role=radio],[role=tab],[role=combobox],[tabindex="0"]`
const POP=`[data-slot$="-content"][data-open],[data-slot$="-popup"][data-open],[role=dialog],[role=alertdialog],[role=menu],[role=listbox],[role=tooltip]`
const PAGE=`window.__s=[...document.querySelectorAll('main [data-align]')].filter(e=>!e.parentElement.closest('[data-align]'));
window.__box=(i,pop)=>{const own=(pop?[...document.querySelectorAll(${JSON.stringify(POP)})]:[...__s[i].children]).filter(e=>{const r=e.getBoundingClientRect();return r.width>8&&r.height>0});if(!own.length)return null;
const q=own.map(e=>e.getBoundingClientRect());const x=Math.min(...q.map(r=>r.left)),y=Math.min(...q.map(r=>r.top)),X=Math.max(...q.map(r=>r.right)),Y=Math.max(...q.map(r=>r.bottom));return {x,y,w:X-x,h:Y-y}};1`
const M=12, sleep=ms=>new Promise(r=>setTimeout(r,ms))
async function one(name,mode){
  const rows=[]
  const names=[...fs.readFileSync(`${arene}/apps/web/content/docs/components/${name}.mdx`,"utf8").matchAll(/<ComponentPreview[^>]*?name="([^"]+)"/gs)].map(m=>m[1])
  const {result:{targetId}}=await call("Target.createTarget",{url:"about:blank",newWindow:true})
  const {result:{sessionId:t}}=await call("Target.attachToTarget",{targetId,flatten:true})
  const js=async e=>{const r=(await call("Runtime.evaluate",{expression:e,awaitPromise:true,returnByValue:true},t)).result;if(r?.exceptionDetails)console.log(name,r.exceptionDetails.exception?.description?.slice(0,300));return r?.result?.value}
  const mouse=(type,x,y,b)=>call("Input.dispatchMouseEvent",{type,x,y,button:b?"left":"none",buttons:type=="mousePressed"?1:0,clickCount:b?1:0},t)
  const esc=async()=>{for(const type of ["keyDown","keyUp"])await call("Input.dispatchKeyEvent",{type,key:"Escape",code:"Escape",windowsVirtualKeyCode:27},t)}
  const beat=()=>js("new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(()=>setTimeout(r,20))))")
  await call("Emulation.setDeviceMetricsOverride",{width:1200,height:1100,deviceScaleFactor:2,mobile:false},t)
  await call("Emulation.setFocusEmulationEnabled",{enabled:true},t)
  await call("Emulation.setEmulatedMedia",{features:[{name:"prefers-color-scheme",value:mode}]},t)
  const load=async()=>{
    await call("Page.navigate",{url:`https://www.arene.style/docs/components/${name}`},t)
    for(let i=0;i<80;i++){await sleep(150); if(await js("document.readyState=='complete' && !!document.querySelector('main [data-align]')"))break}
    await js(`(()=>{const s=document.createElement('style');s.textContent=${JSON.stringify(CSS)};document.head.append(s);return 1})()`)
    await js("Promise.all(['14px HG','500 14px HG','600 14px HG','13px CM'].map(f=>document.fonts.load(f))).then(()=>document.fonts.ready).then(()=>1)")
    await sleep(700); await js(PAGE); await beat()
  }
  await load()
  const n=await js("__s.length")||0; if(n===names.length+1)names.unshift(name+"--playground"); if(n!==names.length)console.log(name,`page has ${n} previews, the text ${names.length}`)
  const shoot=async(i,demo,state,px,py,pop)=>{
    const b=await js(`__box(${i},${!!pop})`); if(!b)return
    const r=await call("Page.captureScreenshot",{format:"png",captureBeyondViewport:false,clip:{x:b.x-M+await js("scrollX"),y:b.y-M+await js("scrollY"),width:b.w+2*M,height:b.h+2*M,scale:1}},t)
    if(!r.result){console.log(demo,state,JSON.stringify(r.error));return}
    fs.writeFileSync(`${out}/theirs/${demo}@${state}-${mode}.png`,Buffer.from(r.result.data,"base64"))
    rows.push([name,demo,state,mode,px==null?-1:(px-b.x).toFixed(2),py==null?-1:(py-b.y).toFixed(2),b.w.toFixed(2),b.h.toFixed(2),await js(`__s[${i}].clientWidth-64`)].join("\t"))
  }
  const seen=new Set()
  for(let i=0;i<Math.min(n,names.length);i++){
    const demo=names[i]
    await js(`__s[${i}].scrollIntoView({block:'center'})`); await mouse("mouseMoved",2,2); await beat()
    await shoot(i,demo,"rest")
    const at=await js(`[...__s[${i}].querySelectorAll(${JSON.stringify(Q)})].map((e,k)=>{const r=e.getBoundingClientRect();return {k,x:r.x+r.width/2,y:r.y+r.height/2,w:r.width,h:r.height,c:(e.dataset.slot||e.tagName)+'|'+e.className+'|'+(e.ariaChecked||'')+(e.ariaPressed||'')+(e.ariaSelected||'')+(e.disabled||''),off:!!e.disabled||e.ariaDisabled=='true'}}).filter(e=>e.w>1&&e.h>1)`)||[]
    let m=0
    for(const e of at){
      if(seen.has(e.c)||m>=9)continue; seen.add(e.c); m++
      await mouse("mouseMoved",e.x,e.y); await beat(); await shoot(i,demo,`hover${e.k}`,e.x,e.y)
      if(e.off)continue
      await mouse("mouseMoved",2,2)
      await js(`[...__s[${i}].querySelectorAll(${JSON.stringify(Q)})][${e.k}].focus({focusVisible:true,preventScroll:true})`)
      await beat(); await shoot(i,demo,`focus${e.k}`,e.x,e.y); await js("document.activeElement?.blur()"); await beat()
    }
  }
  // What a demo opens: its first trigger pressed (or rested on, for a hover card), the panel alone.
  const rests=name==='hover-card'
  for(let i=0;i<Math.min(n,names.length);i++){
    const at=await js(`(()=>{const e=__s[${i}].querySelector('${rests?'[data-slot="hover-card-trigger"],button,a':'[aria-haspopup]:not([disabled])'}');if(!e)return null;__s[${i}].scrollIntoView({block:'center'});const r=e.getBoundingClientRect();return {x:r.x+r.width/2,y:r.y+r.height/2}})()`)
    if(!at)continue
    await beat(); await mouse("mouseMoved",at.x,at.y)
    if(rests){await sleep(900);await beat();await shoot(i,names[i]+"--open","rest",null,null,true);await mouse("mouseMoved",2,2);await sleep(500);await beat();continue}
    await mouse("mousePressed",at.x,at.y,1); await mouse("mouseReleased",at.x,at.y,1); await mouse("mouseMoved",2,2); await sleep(120)
    await js("document.activeElement?.blur?.()"); await beat()
    await shoot(i,names[i]+"--open","rest",null,null,true)
    const it=await js(`[...document.querySelectorAll(${JSON.stringify(POP)})].flatMap(e=>[...e.querySelectorAll('[role^=menuitem],[role=option],button')]).filter(e=>e.getBoundingClientRect().width>1).slice(0,3).map((e,k)=>{const r=e.getBoundingClientRect();return {k,x:r.x+r.width/2,y:r.y+r.height/2}})`)||[]
    for(const e of it){await mouse("mouseMoved",e.x,e.y); await beat(); await shoot(i,names[i]+"--open",`hover${e.k}`,e.x,e.y,true)}
    for(let k=0;k<3&&await js(`!!__box(${i},true)`);k++){await esc();await sleep(60);await beat()}
    if(await js(`!!__box(${i},true)`))await load()
  }
  await call("Target.closeTarget",{targetId})
  return rows
}
const q=list.split(",").flatMap(c=>["dark","light"].map(m=>[c,m])); const t0=Date.now(); const all={}
await Promise.all([1,2,3,4].map(async()=>{while(q.length){const [c,m]=q.shift();(all[c]??=[]).push(...await one(c,m))}}))
for(const c in all)fs.writeFileSync(`${out}/jobs-${c}.tsv`,all[c].sort().join("\n")+"\n")
console.log(Object.values(all).flat().length,"pictures",((Date.now()-t0)/1000).toFixed(1)+" s")
p.kill(); process.exit(0)
