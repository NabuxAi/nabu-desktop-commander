// Operator-only control of pre-provisioned actors. Never accept configuration from an agent.
import { execFile } from 'node:child_process'
import { promisify } from 'node:util'
import { pathToFileURL } from 'node:url'
import { setTimeout as sleep } from 'node:timers/promises'

const exec = promisify(execFile)
const label = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/
const run = async args => (await exec('kubectl', args, {
  timeout: 30000, maxBuffer: 256 * 1024, windowsHide: true, shell: false
})).stdout

export function controller(env = process.env, invoke = run) {
  const { NABU_ATE_CONTEXT: context, NABU_ATE_SPACE: space, NABU_ATE_PREFIX: prefix } = env
  if (env.NABU_ATE_ENABLED !== '1' || !context || context.startsWith('-') ||
      !space || !label.test(space) || !prefix || !label.test(prefix))
    throw Error('Set NABU_ATE_ENABLED=1 and explicit NABU_ATE_CONTEXT, NABU_ATE_SPACE and NABU_ATE_PREFIX')
  const busy = new Set()
  return async function control(action, id) {
    const name = prefix + '-' + id
    if (!['status','resume','suspend'].includes(action) || typeof id !== 'string' ||
        !label.test(id) || !label.test(name)) throw Error('Expected status|resume|suspend and a short DNS label')
    if (busy.has(name)) throw Error('Actor busy')
    busy.add(name)
    try {
      const call = verb => invoke(['ate',verb,'actor',name,'-a',space,'--context',context,
        ...(verb === 'suspend' ? ['--mode=sync'] : [])])
      async function status() {
        const matches = (await call('get')).match(/\bACTOR_STATE_[A-Z_]+\b/g)
        if (matches?.length !== 1) throw Error('Unexpected actor status')
        return matches[0].slice(12)
      }
      let state = await status()
      const goal = action === 'resume' ? 'RUNNING' : 'SUSPENDED'
      if (action === 'status' || state === goal) return {name,state,changed:false}
      if (!['RUNNING','SUSPENDED'].includes(state)) throw Error('Cannot change actor in ' + state)
      const start = performance.now()
      await call(action)
      do {
        state = await status()
        if (state === goal) return {name,state,changed:true,observedMs:Math.round(performance.now()-start)}
        if (['CRASHED','DELETING','REVERTING'].includes(state)) break
        await sleep(250)
      } while (performance.now()-start < 60000)
      throw Error('Transition unconfirmed, check status. Last observed ' + state)
    } finally { busy.delete(name) }
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  try {
    if (process.argv.length !== 4) throw Error('Usage: node scripts/substrate.mjs status|resume|suspend ID')
    console.log(JSON.stringify(await controller()(process.argv[2],process.argv[3])))
  } catch (error) {
    console.error(error.cmd ? 'kubectl failed, check context, access and actor status before retrying' : error.message)
    process.exitCode = 1
  }
}
