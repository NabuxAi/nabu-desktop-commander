"use strict";
const api=globalThis.browser ?? globalThis.chrome;
const $=id=>document.getElementById(id);
const labels={
  search:["Search title or website","جست‌وجوی عنوان یا سایت"],refresh:["Refresh","تازه‌سازی"],select:["Select results","انتخاب نتایج"],
  mute:["Mute","بی‌صدا"],sound:["Unmute","وصل صدا"],pin:["Pin","سنجاق"],unpin:["Unpin","برداشتن سنجاق"],
  reload:["Reload","بارگذاری مجدد"],duplicate:["Duplicate","تکثیر"],close:["Close","بستن"],run:["Apply","اعمال"],
  privacy:["Local only. Normal web tabs across windows. Private tabs are excluded.","فقط روی دستگاه. تب‌های وب همهٔ پنجره‌های عادی، به‌جز مرور خصوصی."],
  tabs:["tabs","تب"],windows:["windows","پنجره"],picked:["selected","انتخاب شده"],window:["Window","پنجره"],
  question:["Close selected tabs? Unsaved edits may be lost.","تب‌های انتخابی بسته شوند؟ ممکن است تغییرات ذخیره‌نشده از بین برود."],
  unavailable:["Action unavailable. Check browser permissions and refresh.","دسترسی مرورگر را بررسی کن و تازه‌سازی را بزن."],
  done:["Applied","انجام شد"],nothing:["No matching web tabs","تبی پیدا نشد"],focus:["Switch to","رفتن به"]
};
let lang=localStorage.getItem("nabu-lang")==="fa"?1:0, tabs=[], chosen=new Set(),busy=false,revision=0;
const t=key=>labels[key][lang];
const valid=tab=>Number.isInteger(tab?.id)&&tab.id>=0&&!tab.incognito&&!tab.pendingUrl&&/^https?:\/\//i.test(tab.url);
function translate(){
  document.documentElement.lang=lang?"fa":"en";
  document.documentElement.dir=lang?"rtl":"ltr";
  $("language").textContent=lang?"English":"فارسی";
  $("query").placeholder=t("search");
  $("query").setAttribute("aria-label",t("search"));
  $("action").setAttribute("aria-label",t("run"));
  for (const el of document.querySelectorAll("[data-t]"))el.textContent=t(el.dataset.t);
}
const text=(id,s)=>$(id).textContent=s;
const error=()=>text("status",t("unavailable"));
function filter(){
  const q=$("query").value.trim().toLocaleLowerCase();
  return tabs.filter(tab=>(tab.title+" "+new URL(tab.url).host).toLocaleLowerCase().includes(q));
}
function counts(){
  const visible=filter(), n=visible.filter(tab=>chosen.has(tab.id)).length;
  $("all").checked=!!visible.length && visible.length===n;
  $("all").indeterminate=!!n && visible.length!==n;
  $("all").disabled=busy||!visible.length;
  $("run").disabled=busy||!n;
  text("count",n+" "+t("picked"));
}
async function current(tab){
  const live=await api.tabs.get(tab.id);
  if(!valid(live)||live.windowId!==tab.windowId||live.url!==tab.url)throw Error("Tab changed");
  return live;
}
async function focus(tab){
  await current(tab);
  await api.tabs.update(tab.id,{active:true});
  if(api.windows?.update)await api.windows.update(tab.windowId,{focused:true});
}
function paint(){
  const visible=filter(), windows=[...new Set(tabs.map(tab=>tab.windowId))];
  text("total",tabs.length+" "+t("tabs")+" · "+windows.length+" "+t("windows"));
  $("results").replaceChildren();
  for(const tab of visible){
    const row=document.createElement("div"), box=document.createElement("input"), name=document.createElement("button"),
      detail=document.createElement("small"), title=document.createElement("b");
    const host=new URL(tab.url).host;
    row.className="tab"; box.type="checkbox";name.className="name";box.checked=chosen.has(tab.id);
    box.setAttribute("aria-label",t("select")+" · "+(tab.title||host));
    box.onchange=()=>{if(box.checked)chosen.add(tab.id);else chosen.delete(tab.id);counts()};
    title.dir="auto";title.textContent=(tab.mutedInfo?.muted?"🔇 ":tab.audible?"♫ ":"")+(tab.pinned?"● ":"")+(tab.title||host);
    detail.textContent=t("window")+" "+(windows.indexOf(tab.windowId)+1)+" · "+host;
    name.append(title,detail);name.setAttribute("aria-label",t("focus")+" "+title.textContent);
    name.onclick=()=>focus(tab).catch(error);
    row.append(box,name);$("results").append(row);
  }
  if(!visible.length)text("results",t("nothing"));
  counts();
}
async function refresh(){
  const seq=++revision;
  const list=await api.tabs.query({windowType:"normal"});
  if(seq!==revision)return;
  tabs=list.filter(valid).sort((a,b)=>a.windowId-b.windowId||a.index-b.index);
  chosen.clear();paint();
}
async function apply(){
  const pending=filter().filter(tab=>chosen.has(tab.id)),op=$("action").value;
  if(busy||!pending.length)return;
  if(op==="close"&&!confirm(t("question")+" ("+pending.length+")"))return;
  busy=true;counts();
  let n=0;
  try{
    for(const tab of pending){
      try{
        await current(tab);
        if(op==="close")await api.tabs.remove(tab.id);
        else if(op==="reload")await api.tabs.reload(tab.id);
        else if(op==="duplicate")await api.tabs.duplicate(tab.id);
        else {
          const mute=op==="mute"||op==="sound";
          if(!mute&&op!=="pin"&&op!=="unpin")continue;
          await api.tabs.update(tab.id,mute?{muted:op==="mute"}:{pinned:op==="pin"});
          const after=await api.tabs.get(tab.id);
          if(mute?after.mutedInfo?.muted!==(op==="mute"):after.pinned!==(op==="pin"))continue;
        }
        n++;
      }catch{}
    }
    await refresh();
    text("status",t("done")+" "+n+" / "+pending.length+(n===pending.length?"":" · "+t("unavailable")));
  }finally{busy=false;counts()}
}
$("language").onclick=()=>{lang=1-lang;localStorage.setItem("nabu-lang",lang?"fa":"en");text("status","");translate();paint()};
$("all").onchange=()=>{chosen=new Set($("all").checked?filter().map(t=>t.id):[]);paint()};
$("query").oninput=()=>{chosen.clear();text("status","");paint()};
$("query").onkeydown=event=>{if(event.key==="Enter"&&filter().length===1)focus(filter()[0]).catch(error)};
$("refresh").onclick=()=>{text("status","");return refresh().catch(error)};
$("run").onclick=()=>apply().catch(error);
translate();refresh().catch(error);
