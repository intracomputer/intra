import type { Numbers } from "./days";

const HEADERS = {
  "content-type": "text/html; charset=utf-8",
  "cache-control": "no-store",
  "referrer-policy": "no-referrer",
  "x-content-type-options": "nosniff",
  "x-robots-tag": "noindex",
};

/** Only its own script and style run, and they reach nothing but this page. */
function html(status: number, title: string, style: string, body: string, script: string) {
  const nonce = crypto.randomUUID();
  return new Response(
    `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="color-scheme" content="light dark"><title>${title}</title><style nonce="${nonce}">${BASE}${style}</style>${body}<script nonce="${nonce}">${script}</script></html>`,
    {
      status,
      headers: {
        ...HEADERS,
        "content-security-policy": `default-src 'none'; script-src 'nonce-${nonce}'; style-src 'nonce-${nonce}'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'`,
      },
    },
  );
}

const BASE = `
:root{color-scheme:light dark;--ground:light-dark(#f6f6f7,#111112);--card:light-dark(#fff,#191919);--ink:light-dark(#191919,#efefef);--quiet:light-dark(#666,#9c9c9c);--line:light-dark(#e8e8ea,#2b2b2d);--browser:light-dark(#257de0,#338ced);--agents:light-dark(#f47230,#e76624);--both:light-dark(#00b894,#00a888)}
*{box-sizing:border-box}
body{margin:0;background:var(--ground);color:var(--ink);font:400 15px/22px system-ui,sans-serif;-webkit-font-smoothing:antialiased;-webkit-text-size-adjust:100%}
h1,h2,p{margin:0}h1{font-size:22px;line-height:28px;font-weight:600;letter-spacing:-.01em}`;

/** To anybody else. The key stands behind the # of the owner's link, which a browser sends to nobody: this page hands it over once. */
export const closed = () =>
  html(
    401,
    "Private",
    `body{display:grid;place-items:center;min-height:100dvh;padding:24px;text-align:center}p{color:var(--quiet);margin-top:4px}`,
    `<main><h1>This page is private</h1><p id="says">Open it with your own link.</p></main>`,
    `const key=location.hash.slice(1);if(key){history.replaceState(null,"","/");fetch("/in",{method:"POST",body:key}).then(r=>{if(r.ok)location.reload();else says.textContent="This link doesn't open it."},()=>{says.textContent="Couldn't connect. Open your link again."})}`,
  );

export const page = (n: Numbers) =>
  html(
    200,
    "Intra in use",
    STYLE,
    BODY,
    `const N=${JSON.stringify(n).replace(/</g, "\\u003c")};${SCRIPT}`,
  );

const STYLE = `
main{max-width:920px;margin:0 auto;padding:28px 16px 40px;display:grid;gap:12px}
header p{color:var(--quiet);margin-top:4px;max-width:62ch}
header{margin-bottom:8px}
.tiles{display:grid;grid-template-columns:repeat(4,1fr);gap:12px}
.card{background:var(--card);border-radius:14px;padding:16px;min-width:0}
.tile span{display:block;color:var(--quiet);font-size:13px;line-height:18px}
.tile b{display:block;font-size:30px;line-height:38px;font-weight:600;letter-spacing:-.02em;margin-top:2px}
h2{font-size:15px;line-height:22px;font-weight:600}
.top{display:flex;align-items:center;justify-content:space-between;gap:12px}
.range{display:flex;background:var(--ground);border-radius:9px;padding:2px}
.range button{font:inherit;font-size:13px;line-height:18px;color:var(--quiet);background:none;border:0;border-radius:7px;padding:7px 12px;cursor:pointer;transition:transform .12s ease-out}
.range button:active{transform:scale(.97)}
.range [aria-pressed=true]{background:var(--card);color:var(--ink);box-shadow:0 0 0 1px var(--line)}
:focus-visible{outline:2px solid var(--browser);outline-offset:2px}
.legend{display:flex;flex-wrap:wrap;gap:4px 16px;color:var(--quiet);font-size:13px;margin:8px 0 12px}
.legend i{display:inline-block;width:10px;height:10px;border-radius:3px;margin-right:6px}
.browser{background:var(--browser)}.agents{background:var(--agents)}.both{background:var(--both)}
.plot{position:relative;touch-action:pan-y}
.plot svg{display:block;width:100%;height:220px;overflow:visible}
.plot text{fill:var(--quiet);font-size:12px;font-variant-numeric:tabular-nums}
.plot line{stroke:var(--line)}
.plot svg .browser{fill:var(--browser)}.plot svg .agents{fill:var(--agents)}.plot svg .both{fill:var(--both)}
.plot .dim{opacity:.45}
.tip{position:absolute;top:0;pointer-events:none;background:var(--card);border-radius:10px;padding:8px 12px;box-shadow:0 0 0 1px var(--line),0 6px 20px #0002;font-size:13px;line-height:20px;white-space:nowrap}
.tip[hidden]{display:none}.tip div{color:var(--quiet)}.tip b{color:var(--ink);font-weight:600;margin-right:6px}.tip i{display:inline-block;width:10px;height:3px;border-radius:2px;margin-right:6px;vertical-align:middle}
.shares{display:grid;grid-template-columns:repeat(3,1fr);gap:12px}
.share{display:grid;grid-template-columns:auto 1fr auto;gap:8px 10px;align-items:center;margin-top:10px;font-size:14px;font-variant-numeric:tabular-nums}
.share svg{display:block;width:100%;height:10px}.share rect{fill:var(--browser)}
.share em{font-style:normal;color:var(--quiet)}
details summary{cursor:pointer;font-weight:600;padding:3px 0}
.scroll{overflow-x:auto}
table{width:100%;border-collapse:collapse;margin-top:8px;font-size:13px;font-variant-numeric:tabular-nums}
th,td{text-align:right;padding:7px 8px;border-top:1px solid var(--line);white-space:nowrap}
th{color:var(--quiet);font-weight:400;border:0}th:first-child,td:first-child{text-align:left;padding-left:0}
.none{color:var(--quiet);margin-top:8px}
@media(max-width:640px){.tiles{grid-template-columns:1fr 1fr}.shares{grid-template-columns:1fr}}
@media(prefers-reduced-motion:reduce){*{transition:none!important}}`;

const BODY = `<main>
<header><h1>Intra in use</h1><p>An estimate. Anybody can send a false number here, and Macs that share no usage data are not in it. Days are in UTC.</p></header>
<section class="tiles" id="tiles"></section>
<section class="card"><div class="top"><h2>Active each day</h2><div class="range" id="range"></div></div>
<div class="legend"><span><i class="browser"></i>Browser only</span><span><i class="agents"></i>Agents only</span><span><i class="both"></i>Both</span></div>
<div class="plot" id="plot"></div></section>
<section class="shares" id="shares"></section>
<details class="card"><summary>Every day as a table</summary><div class="scroll"><table id="table"></table></div></details>
</main>`;

const SCRIPT = `
const $=id=>document.getElementById(id),el=(tag,cls,text)=>{const e=document.createElement(tag);if(cls)e.className=cls;if(text!==undefined)e.textContent=text;return e};
const svg=(tag,at,text)=>{const e=document.createElementNS("http://www.w3.org/2000/svg",tag);for(const k in at)e.setAttribute(k,at[k]);if(text!==undefined)e.textContent=text;return e};
const num=n=>n.toLocaleString("en-US"),date=(d,o)=>new Date(d*864e5).toLocaleDateString("en-US",{timeZone:"UTC",...o}),short=d=>date(d,{month:"short",day:"numeric"});
const KINDS=[["both","Both"],["agents","Agents only"],["browser","Browser only"]],none={browser:0,agents:0,both:0,week:0,month:0};
const by=new Map(N.days.map(d=>[d.day,d])),at=d=>by.get(d)||{day:d,...none},all=d=>d.browser+d.agents+d.both,now=at(N.today);
for(const[name,value]of[["Active today, so far",num(all(now))],["Last 7 days",num(now.week)],["Last 30 days",num(now.month)],["Back after a week",N.came.of?Math.round(N.came.back/N.came.of*100)+"%":"–"]]){
const t=el("div","card tile");t.append(el("span","",name),el("b","",value));
if(name.startsWith("Back"))t.append(el("span","",N.came.of?num(N.came.back)+" of "+num(N.came.of)+" new Macs":"Known in a week"));$("tiles").append(t)}
let days=30,seen=null;
function draw(){
const box=$("plot"),W=box.clientWidth,H=220,L=36,B=24,T=8,list=Array.from({length:days},(_,i)=>at(N.today-days+1+i));
const most=Math.max(4,...list.map(all)),raw=most/4,p=10**Math.floor(Math.log10(raw)),step=Math.max(1,[1,2,5,10].map(m=>m*p).find(s=>s>=raw)),top=Math.ceil(most/step)*step;
const y=v=>T+(H-T-B)*(1-v/top),slot=(W-L)/days,w=Math.min(24,Math.max(2,slot-2)),s=svg("svg",{viewBox:"0 0 "+W+" "+H,role:"img","aria-label":"Active Macs each day, last "+days+" days. The table below has every number."});
for(let v=0;v<=top;v+=step){s.append(svg("line",{x1:L,x2:W,y1:y(v)+.5,y2:y(v)+.5}),svg("text",{x:L-8,y:y(v)+4,"text-anchor":"end"},num(v)))}
list.forEach((d,i)=>{const x=L+slot*i+(slot-w)/2,g=svg("g",{});let sum=0;const parts=KINDS.filter(([k])=>d[k]);
parts.forEach(([k],j)=>{const last=j===parts.length-1,y0=y(sum)-(j?1:0);sum+=d[k];const y1=y(sum)+(last?0:1),h=Math.max(1,y0-y1),r=last?Math.min(4,w/2,h):0;
g.append(svg("path",{class:k,d:"M"+x+" "+y0+"V"+(y0-h+r)+(r?"q0 "+-r+" "+r+" "+-r:"")+"h"+(w-2*r)+(r?"q"+r+" 0 "+r+" "+r:"")+"V"+y0+"z"}))});s.append(g)});
for(const i of[0,Math.floor((days-1)/2),days-1])s.append(svg("text",{x:i?i===days-1?W:L+slot*(i+.5):L,y:H-4,"text-anchor":i?i===days-1?"end":"middle":"start"},i===days-1?"Today":short(list[i].day)));
const tip=el("div","tip");tip.hidden=true;box.replaceChildren(s,tip);const bars=[...s.querySelectorAll("g")];
const show=i=>{seen=i;tip.hidden=i===null;bars.forEach((g,j)=>g.classList.toggle("dim",i!==null&&i!==j));if(i===null)return;const d=list[i];tip.replaceChildren(el("div","",date(d.day,{weekday:"short",month:"short",day:"numeric"})));
for(const[k,name]of[["","Active"],...[...KINDS].reverse()]){const r=el("div");if(k)r.append(el("i",k));r.append(el("b","",num(k?d[k]:all(d))),name);tip.append(r)}
const x=L+slot*(i+.5),t=tip.offsetWidth;tip.style.left=Math.max(0,x+12+t>W?x-12-t:x+12)+"px"};
const find=e=>{const i=Math.floor((e.clientX-box.getBoundingClientRect().left-L)/slot);show(i>=0&&i<days?i:null)};
box.onpointermove=find;box.onpointerdown=find;box.onpointerleave=e=>{if(e.pointerType==="mouse")show(null)};
box.tabIndex=0;box.onblur=()=>show(null);box.onkeydown=e=>{const by={ArrowLeft:-1,ArrowRight:1}[e.key];if(by){e.preventDefault();show(Math.min(days-1,Math.max(0,(seen===null?days:seen)+by)))}else if(e.key==="Escape")show(null)}}
for(const d of[30,90]){const b=el("button","",d+" days");b.onclick=()=>{days=d;pick()};$("range").append(b)}
function pick(){[...$("range").children].forEach((b,i)=>b.setAttribute("aria-pressed",String([30,90][i]===days)));draw()}
pick();addEventListener("resize",draw);
for(const[name,list]of[["Versions",N.versions],["macOS",N.macos],["Chips",N.chips]]){const c=el("div","card"),of=list.reduce((n,s)=>n+s.count,0),g=el("div","share");c.append(el("h2","",name+", last 7 days"));
for(const s of list){const bar=svg("svg",{viewBox:"0 0 100 10",preserveAspectRatio:"none","aria-hidden":"true"});bar.append(svg("rect",{width:s.count/list[0].count*100,height:10}));const n=el("span","",num(s.count)+" ");n.append(el("em","",Math.round(s.count/of*100)+"%"));g.append(el("span","",s.name==="other"?"Other":s.name),bar,n)}
c.append(list.length?g:el("p","none","Nothing yet"));$("shares").append(c)}
const head=el("tr");for(const h of["Day","Active","Browser only","Agents only","Both","7 days","30 days"])head.append(el("th","",h));$("table").append(head);
for(const d of N.days){const r=el("tr");for(const c of[date(d.day,{year:"numeric",month:"short",day:"numeric"}),num(all(d)),num(d.browser),num(d.agents),num(d.both),num(d.week),num(d.month)])r.append(el("td","",c));$("table").append(r)}`;
