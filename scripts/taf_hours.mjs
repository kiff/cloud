// Writes api/internal/words/taf_hours.json: when a taf works, in the sentences tafs cloud says it in, taken apart into what
// KIFF puts together again (taf_hours.go). Both draw the same card, so both say one thing. Each language is put together here
// in every combination of days and at every hour, and the script stops at the first that isn't tafs cloud's own sentence.
// From the repository root, with the words of a built kiff/tafs:
//   node scripts/taf_hours.mjs <tafs>/runtime/dist/cloud/words/index.js
import { writeFileSync } from "node:fs";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

const { LANGUAGES, wordsIn, everyWords } = await import(pathToFileURL(resolve(process.argv[2])));
// KIFF's Chinese is the traditional one, and its Serbian is in Latin letters.
const ours = { "zh-Hant": "zh", "sr-Latn": "sr" };
const DAYS=["sun","mon","tue","wed","thu","fri","sat"], T="09:00";
const subsets=[];for(let m=1;m<128;m++){const s=DAYS.filter((_,i)=>m>>i&1);subsets.push(s)}
const times=[];for(let h=0;h<24;h++)for(const m of["00","05","30"])times.push(String(h).padStart(2,"0")+":"+m);
const EVERY=[5,10,15,20,30,60,120,180,240,360,480,720];
const fill=(t,o)=>t.replace(/\{(\w+)\}/g,(m,k)=>k in o?o[k]:m);
const listParts=(l,A="A",B="B",C="C",D="D")=>{const f=new Intl.ListFormat(l,{type:"conjunction"});const lit=(xs)=>f.formatToParts(xs).filter(p=>p.type==="literal").map(p=>p.value);const [two]=lit([A,B]);const four=lit([A,B,C,D]);return{two,sep:four[0],last:four.at(-1),f}};
const join=(xs,p)=>xs.length===1?xs[0]:xs.length===2?xs[0]+p.two+xs[1]:xs.slice(0,-1).join(p.sep)+p.last+xs.at(-1);
const out={},bad=[];
for(const l of LANGUAGES){const w=wordsIn(l);const fail=(what,...x)=>bad.push([l,what,...x].join(" ¦ "));
 const tpl=(f,name)=>{ // a template in {t}, and another for the hours it's said otherwise with
  const base=f("15:00").replace("15:00","{t}");const alt=new Map();
  for(const t of times){const s=f(t);if(s!==fill(base,{t}))alt.set(t.slice(0,2),s.replace(t,"{t}"))}
  const vals=[...new Set(alt.values())];if(vals.length>1||vals.some(v=>!v.includes("{t}")))fail(name,"times",JSON.stringify([...alt]));
  if(vals.length)fail(name,"an hour of its own",...vals);return base};
 const long=d=>new Intl.DateTimeFormat(l,{weekday:"long",timeZone:"UTC"}).format(new Date(Date.UTC(2023,0,1+DAYS.indexOf(d))));const lp=listParts(l,long("sun"),long("mon"),long("tue"),long("wed")),lt=listParts(l,"09:00","10:00","11:00","12:00"),o={};
 o.daily=tpl(t=>w.dial_daily(t),"daily");o.weekdays=tpl(t=>w.dial_weekdays_at(t),"weekdays");
 const X="\uE000";o.monthly=tpl(t=>w.dial_monthly_at("17",t).replace("17","{d}"),"monthly");
 for(let d=1;d<=31;d++)if(w.dial_monthly_at(String(d),"15:00")!==fill(o.monthly,{d,t:"15:00"}))fail("monthly",d,w.dial_monthly_at(String(d),"15:00"));
 o.once=tpl(t=>w.dial_once_on("{day}",t),"once");o.at_setup=w.dial_at_setup("{on}");
 const tw=w.dial_weekly_at(["mon"],"15:00");
 // each day as it stands first, and further on, read off pairs
 const head=tw.toLocaleLowerCase().indexOf(long("mon").toLocaleLowerCase());
 let ok=head>=0,first,rest;
 if(ok){const pre=tw.slice(0,head),n=long("mon").length;o.weekly=tpl(t=>{const s=w.dial_weekly_at(["mon"],t);return s.slice(0,head)+"{days}"+s.slice(head+n)},"weekly");
  first=DAYS.map(d=>{const s=w.dial_weekly_at([d],"15:00");return s.slice(pre.length,s.length-fill(o.weekly,{days:"",t:"15:00"}).length+pre.length)});
  rest=DAYS.map(d=>{const a=d==="mon"?"tue":"mon",s=w.dial_weekly_at([a,d],"15:00"),b=pre+first[DAYS.indexOf(a)]+lp.two;const post=fill(o.weekly,{days:"",t:"15:00"}).slice(pre.length);return s.startsWith(b)?s.slice(b.length,s.length-post.length):"?"});
  o.day=rest;if(first.some((x,i)=>x!==rest[i]))o.first=first;
  for(const s of subsets){const ds=s.map((d,i)=>(i?rest:first)[DAYS.indexOf(d)]);const want=w.dial_weekly_at(s,"15:00"),got=fill(o.weekly,{days:join(ds,lp),t:"15:00"});if(want!==got){fail("weekly",s,want,got);break}}
 } else fail("weekly",tw,long("mon"));
 o.list=[lp.two,lp.sep,lp.last];if([lt.two,lt.sep,lt.last].join("|")!==o.list.join("|"))o.list_times=[lt.two,lt.sep,lt.last];
 for(const xs of[["09:00","15:00"],["09:00","12:00","15:00"],["01:00","09:00","12:00","15:00"]]){const want=lt.f.format(xs),got=join(xs,lt);if(want!==got)fail("list",want,got)}
 const td=xs=>w.dial_times_a_day(xs);const two=td(["15:00","16:00"]),i1=two.indexOf("15:00"),i2=two.indexOf("16:00");
 o.times=[two.slice(0,i1)+"{times}"+two.slice(i2+5),two.slice(i1+5,i2)];
 for(const xs of[["09:00","15:00"],["09:00","12:00","15:00"],["01:00","13:00"],["00:30","12:30"],["08:15","10:15","12:15","14:15"]]){const got=fill(o.times[0],{times:xs.join(o.times[1])});if(td(xs)!==got)fail("times",td(xs),got)}
 o.every=Object.fromEntries(EVERY.map(n=>[n,everyWords(l,n)]));
 const ev="\uE001",bt={from:"08:00",to:"18:00"};
 const on=(b,c)=>w.dial_every_on(ev,b,c);
 const g=s=>s.replace(ev,"{every}").replace("08:00","{from}").replace("18:00","{to}");
 o.between=g(on(bt,[]));
 const dayIn=DAYS.map(d=>on(undefined,[d]));
 const inD=DAYS.map((d,i)=>[rest?.[i],long(d),first?.[i]].find(n=>n&&dayIn[i].includes(n)));
 if(inD.some(x=>!x))fail("every day",dayIn.join("/"));else{
  o.every_days=g(on(undefined,["mon"])).replace(inD[1],"{days}");o.between_days=g(on(bt,["mon"])).replace(inD[1],"{days}");
  if(inD.some((x,i)=>x!==rest[i]))o.every_day=inD;
  for(const s of subsets)for(const b of[undefined,bt]){const want=on(b,s),got=fill(b?o.between_days:o.every_days,{every:ev,from:"08:00",to:"18:00",days:join(s.map(d=>inD[DAYS.indexOf(d)]),lp)});if(want!==got){fail("every",s,want,got);break}}
 }
 // a date, each month with its place for the day, and the same with a year
 const df=y=>new Intl.DateTimeFormat(l==="en"?"en-GB":l,{timeZone:"UTC",day:"numeric",month:"long",...(y?{year:"numeric"}:{})});
 const num=new Intl.NumberFormat(l,{useGrouping:false});const sample=df(false).format(new Date(Date.UTC(2027,0,17)));
 const own=s=>String(s).replace(/\d/g,d=>num.format(Number(d)));const native=!sample.includes("17");
 if(native){if(!sample.includes(own(17)))fail("digits",sample);o.digits=own("0123456789")}
 const N=x=>native?own(x):String(x);const yy=df(true).formatToParts(new Date(Date.UTC(2027,0,17))).find(p=>p.type==="year").value;
 const shift=yy===N(2027)?0:yy===N(2570)?543:(fail("year",yy),0);if(shift)o.year_from=shift;
 for(const y of[false,true]){const k=y?"date_year":"date";const f=df(y);o[k]=[...Array(12)].map((_,m)=>f.format(new Date(Date.UTC(2027,m,17))).replace(N(17),"{d}").replace(N(2027+shift),"{y}"));
  for(let m=0;m<12;m++)for(let d=1;d<=28;d++)for(const Y of y?[2026,2027,2031]:[2027]){const want=f.format(new Date(Date.UTC(Y,m,d))),got=fill(o[k][m],{d:N(d),y:N(Y+shift)});if(want!==got){fail(k,m,d,want,got);break}}}
 out[ours[l]??l]=o}
if (bad.length) {
  console.error(bad.join("\n"));
  process.exit(1);
}
writeFileSync("api/internal/words/taf_hours.json", "{\n" + Object.entries(out).sort(([a], [b]) => (a < b ? -1 : 1)).map(([l, o]) => `${JSON.stringify(l)}: ${JSON.stringify(o)}`).join(",\n") + "\n}\n");
