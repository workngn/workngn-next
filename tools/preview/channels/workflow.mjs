import { execFileSync } from 'node:child_process'
import { appendFileSync } from 'node:fs'
import { join } from 'node:path'
import { isFeature, pack, plan, prepare, verifySource } from './channels.mjs'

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

export function previousPush(api, number) {
  const runs = api('workflows/checks.yml/runs?branch=main&event=push&per_page=100').workflow_runs
  return runs.filter(run => run.run_number < number)
    .sort((a,b) => b.run_number - a.run_number)[0]?.head_sha
}

// A hold is a completed review of the available evidence. It has no upload name.
export function generate(dir, out, sha, name) {
  if (!name.startsWith('stable-')) {
    pack(dir, out, sha, name)
    return null
  }
  verifySource(dir, sha)
  return [
    '## Stable readiness — HOLD',
    '',
    'Verified successful main Checks and the committed source inventory for `'+sha+'`.',
    'No verified production evidence is available to this workflow.',
    '',
    '- Missing production artifact digest and Developer ID signing evidence.',
    '- Missing Apple notarization and ticket verification.',
    '- Missing owner-confirmed live account checks.',
    '- Missing manual installation, upgrade, restore and rollback evidence.',
    '- Missing owner approval bound to the exact production artifact.',
    '',
    'Publication remains disabled. Keep ad hoc Mac builds local.', ''
  ].join('\n')
}

if (import.meta.main) {
  const env = process.env
  const api = path => JSON.parse(execFileSync('gh', ['api', 'repos/'+env.GITHUB_REPOSITORY+'/actions/'+path],
    {encoding:'utf8'}))
  const sha = env.CANDIDATE_SHA
  const event = env.GITHUB_EVENT_NAME
  const keyFeature = event === 'workflow_run' && isFeature(sha, '.', previousPush(api, Number(env.CHECKS_NUMBER)))
  const input = {sha, event, channel:env.CHANNEL, keyFeature}
  const name = select(input, api('runs/'+env.GITHUB_RUN_ID), api)
  if (name) {
    const report = generate('.', join(env.RUNNER_TEMP,'candidate'), sha, name)
    if (report) {
      appendFileSync(env.GITHUB_STEP_SUMMARY, report)
      console.log(report)
    } else {
      appendFileSync(env.GITHUB_OUTPUT,'name='+name+'\n')
      console.log('Prepared source candidate', name)
    }
  } else {
    console.log('No candidate due or already retained.')
  }
}
