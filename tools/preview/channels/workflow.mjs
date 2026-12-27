import { execFileSync } from 'node:child_process'
import { appendFileSync } from 'node:fs'
import { join } from 'node:path'
import { isFeature, pack, plan, prepare } from './channels.mjs'

// Use the original run creation time for retries, including retries after midnight.
export function select(input, run, api) {
  const request = {...input, created: run.created_at}
  if (!plan(request)) return null
  const checks = api('workflows/checks.yml/runs?branch=main&event=push&per_page=1&head_sha='+input.sha)
  return prepare(request, checks.workflow_runs[0], name => {
    // Other workflows can use the same name. Only our own retained uploads count.
    const matches = api('artifacts?per_page=100&name='+name)
    if (matches.total_count > matches.artifacts.length) throw Error('Incomplete artifact lookup')
    return matches.artifacts.some(item => item.name === name && !item.expired &&
      api('runs/'+item.workflow_run.id).workflow_id === run.workflow_id)
  })
}

if (import.meta.main) {
  const env = process.env
  const api = path => JSON.parse(execFileSync('gh', ['api', 'repos/'+env.GITHUB_REPOSITORY+'/actions/'+path],
    {encoding:'utf8'}))
  const sha = env.CANDIDATE_SHA
  const event = env.GITHUB_EVENT_NAME
  const input = {sha, event, channel:env.CHANNEL, keyFeature:event === 'workflow_run' && isFeature(sha)}
  const name = select(input, api('runs/'+env.GITHUB_RUN_ID), api)
  if (name) {
    pack('.',join(env.RUNNER_TEMP,'candidate'),sha,name)
    appendFileSync(env.GITHUB_OUTPUT,'name='+name+'\n')
    console.log('Prepared source candidate', name)
  } else {
    console.log('No candidate due or already retained.')
  }
}
