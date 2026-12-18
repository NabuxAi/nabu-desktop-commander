const fs = require('node:fs'), path=require('node:path'), assert=require('node:assert/strict');
const html = fs.readFileSync(path.join(__dirname,'../src/dashboard.html'),'utf8');
for (const m of html.matchAll(/<script(?:\s[^>]*)?>([\s\S]*?)<\/script>/g)) new Function(m[1]);
const start=html.indexOf('function bcSitePlan('),end=html.indexOf("$('bcBatch').onclick",start);
assert.ok(start>=0&&end>start);
const plan=new Function(html.slice(start,end)+'; return bcSitePlan;')();
const result=plan('[{"url":"https://example.org","expect":"Example Domain"},{"url":"https://example.net"}]');
assert.equal(result.length,2);
assert.equal(result[0].steps.length,10);
assert.equal(result[0].steps.filter(x=>x.action==='expect_text').length,2);
assert.equal(result[1].steps.at(-1).action,'desktop');
for (const invalid of [
 '[]','[{"url":"file:///etc/passwd"}]','[{"url":"https://user:pass@example.org"}]',
 '[{"url":"https://example.org/?token=abc"}]','[{"url":"https://example.org#fragment"}]',
 '[{"url":"https://example.org:8080"}]','[{"url":"https://example.org","expect":""}]',
 '[{"url":"https://example.org","other":true}]',
]) assert.throws(()=>plan(invalid));
console.log('PASS dashboard JavaScript syntax and multi-site plan validation (not browser UI playback)');
const importStart=html.indexOf('function bcImportWorkflow('),importEnd=html.indexOf("$('bcImport').onchange",importStart);
assert.ok(importStart>=0&&importEnd>importStart);
const importWorkflow=new Function(html.slice(start,end)+'\n'+html.slice(importStart,importEnd)+'; return bcImportWorkflow;')();
const workflow={version:2,workflow_id:'fa682ca1-6d63-44d5-8367-9fbe3037b9a8',steps:[
 {step_id:'fa682ca1-6d63-44d5-8367-9fbe3037b9a9',action:'click',locator:{role:'button',name:'Continue'}},
 {step_id:'fa682ca1-6d63-44d5-8367-9fbe3037b9aa',action:'fill',locator:{role:'textbox',name:'Search'},needs_text:true}
]};
assert.equal(importWorkflow(JSON.stringify(workflow)).workflow_id,workflow.workflow_id);
for(const mutate of [
 w=>w.steps[0].uid='1_2',
 w=>w.steps[1].text='secret',
 w=>w.steps[1].step_id=w.steps[0].step_id,
 w=>w.steps[0].action='evaluate_script',
 w=>{w.steps[0].action='press_key';delete w.steps[0].locator;w.steps[0].key='Control+L'},
]){const w=structuredClone(workflow);mutate(w);assert.throws(()=>importWorkflow(JSON.stringify(w)));}
console.log('PASS versioned workflow import; duplicate IDs, UID-only, stored text and unsafe actions denied');
