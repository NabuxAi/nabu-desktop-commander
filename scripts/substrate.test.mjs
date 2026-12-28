import test from 'node:test'
import assert from 'node:assert/strict'
import { controller } from './substrate.mjs'

const env = { NABU_ATE_ENABLED:'1', NABU_ATE_CONTEXT:'lab', NABU_ATE_SPACE:'demo', NABU_ATE_PREFIX:'nabu' }
test('disabled by default, requires scope', () => {
  for (const key of Object.keys(env)) assert.throws(()=>controller({...env,[key]:''}))
})
test('reject invalid commands and names before invoking kubectl', async () => {
  const control = controller(env,()=>assert.fail())
  for (const args of [['delete','a'],['resume','--help'],['status','a/b'],['resume','x'.repeat(60)]])
    await assert.rejects(control(...args),/Expected/)
})
test('refuses unknown, crashed or transitional states', async () => {
  for (const state of ['invalid','ACTOR_STATE_CRASHED','ACTOR_STATE_RESUMING'])
    await assert.rejects(controller(env,()=>state)('suspend','a'),/Unexpected|Cannot/)
})
test('reject overlap and release lock after failure', async () => {
  const control = controller(env, async ()=>{throw Error('offline')})
  const first = control('resume','a')
  await assert.rejects(control('resume','a'),/busy/)
  await assert.rejects(first,/offline/)
  await assert.rejects(control('status','a'),/offline/)
})
test('ten simulated actors share two slots and preserve scope, sync and idempotence',async () => {
  const running = new Set()
  let peak=0
  const control = controller(env,async args=>{
    const [,verb,,name] = args
    assert.deepEqual(args,['ate',verb,'actor',name,'-a','demo','--context','lab',...(verb==='suspend'?['--mode=sync']:[])])
    if (verb==='resume') {
      assert(!running.has(name))
      running.add(name)
      peak=Math.max(peak,running.size)
    } else if (verb==='suspend') assert(running.delete(name))
    else assert.equal(verb,'get')
    return 'demo '+name+' counter ACTOR_STATE_'+(running.has(name)?'RUNNING':'SUSPENDED')
  })
  await Promise.all([0,1].map(async slot=>{
    for(let i=slot;i<10;i+=2){
      const id=String(i)
      assert.equal((await control('resume',id)).name,'nabu-'+id)
      assert.equal((await control('resume',id)).changed,false)
      assert.equal((await control('suspend',id)).state,'SUSPENDED')
    }
  }))
  assert.equal(peak,2)
  assert.equal(running.size,0)
})
