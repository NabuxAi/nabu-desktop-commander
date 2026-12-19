// Run from any directory with node --test tests/connected-accounts.mjs
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';

const source = readFileSync(new URL('../src/dashboard.html',import.meta.url),'utf8');
const script = source.split('<script>')[1].split('</script>')[0];
new vm.Script(script);
class Element {
  constructor(tag) {
    this.tag = tag;
    this.children = [];
    this.classList = {toggle(){},add(){},remove(){}};
  }
  replaceChildren(){this.children=[]}
  append(...children){this.children.push(...children)}
  setAttribute(name,value){this[name]=value}
  querySelectorAll(tag){
    return this.children.flatMap(c=>[...(c.tag===tag?[c]:[]),...c.querySelectorAll(tag)]);
  }
}
function fixture(){
  const dom={}, ctx={
    $: id => dom[id]??=new Element(id),
    document:{createElement:tag=>new Element(tag)},
    safe: fn=>fn(), AbortSignal,
    sessionStorage:{getItem:()=>null}, verificationKey:'verify',
    location:{reload(){ctx.reloaded=true}},
    resetSession(){ctx.reset=true}
  };
  vm.createContext(ctx);
  const fn=(start,end)=>script.slice(script.indexOf(start),script.indexOf(end,script.indexOf(start)));
  vm.runInContext('let activeAccount="";'+fn('function el(', 'async function api(')
    +fn('function btn(', 'async function safe(')+fn('function showAccounts(', "\n\n'use strict'")
    +fn("async function switchAccount(", "$('refresh').onclick"),ctx);
  ctx.showAccounts({active_account:'b',accounts:[{id:'a',label:'<b>Personal</b>'},{id:'b',label:'حساب کاری'}]});
  return {dom,ctx};
}
test('sign-in and add-account paths are distinct',()=>{
  assert.match(source,/id="ssoBox"[^>]+href="\/auth\/nabu\/login"/);
  assert.match(source,/id="alternateSignIn"[^>]+href="\/auth\/nabu\/login\?add=1"/);
  assert.match(source,/class="account-add" href="\/auth\/nabu\/login\?add=1"/);
});
test('active account first, safe labels, one switch, correct selected account',async()=>{
  const {dom,ctx}=fixture();
  assert.equal(dom.accountPicker.value,'b');
  assert.equal(dom.accountList.children[0].children[2].textContent,'Active');
  assert.equal(dom.accountList.children[1].children[1].textContent,'<b>Personal</b>');
  assert.equal(dom.accountList.querySelectorAll('button').length,1);
  let calls=0;
  ctx.fetch=async(path,opts)=>{
    calls++;
    assert.equal(path,'/auth/nabu/switch');
    assert.equal(opts.method,'POST');
    assert.deepEqual(JSON.parse(opts.body),{account:'a'});
    return {ok:true};
  };
  const button=dom.accountList.querySelectorAll('button')[0];
  await Promise.all([button.onclick(),button.onclick()]);
  assert.equal(calls,1);
  assert.ok(ctx.reset && ctx.reloaded);
});
test('failed switch retains active selection and lets user retry',async()=>{
  const {dom,ctx}=fixture();
  ctx.fetch=async()=>({ok:false});
  await assert.rejects(ctx.switchAccount('a'),/failed/);
  assert.equal(dom.accountPicker.value,'b');
  assert.equal(dom.accountPicker.disabled,false);
  assert.equal(dom.accountFeedback.hidden,false);
  assert.ok(!ctx.reset && !ctx.reloaded);
  ctx.showAccounts({active_account:'a',accounts:[{id:'a',label:'Personal'}]});
  assert.equal(dom.accountList.children.length,1);
  assert.equal(dom.accountList.querySelectorAll('button').length,0);
});
