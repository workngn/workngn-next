import { test } from 'node:test'
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { createHash } from 'node:crypto'
import { select } from './workflow.mjs'
import { isFeature, plan, prepare, pack } from './channels.mjs'

const sha = 'a'.repeat(40)
const input = { sha, channel: 'canary', event: 'schedule', created: '2026-12-28T04:30:00Z' }
const checks = { head_sha: sha, event: 'push', head_branch: 'main', status: 'completed', conclusion: 'success' }

test('Dubai calendar days across midnight, month and year boundaries', () => {
  for (const [created, expected] of [
    ['2026-12-27T19:59Z', ['canary']],
    ['2026-12-27T20:00Z', ['canary', 'beta', 'stable']],
    ['2026-12-29T04:30Z', ['canary']],
    ['2026-12-30T04:30Z', ['canary', 'beta']],
    ['2027-01-01T04:30Z', ['canary', 'beta']],
    ['2027-01-04T04:30Z', ['canary', 'stable']],
  ]) {
    const due = ['canary','beta','stable','test'].filter(channel => plan({...input, created, channel}))
    assert.deepEqual(due, expected)
  }
})

test('one test per marked main SHA and manual stable only', () => {
  const feature = {...input, event:'workflow_run', channel:'test', keyFeature:true}
  assert.equal(plan(feature), plan({...feature, created:'2027-01-05T04:30Z'}))
  assert.ok(plan(feature))
  assert.equal(plan({...feature, keyFeature:false}), null)
  assert.equal(plan({...feature, channel:'stable'}), null)
  assert.ok(plan({...input, event:'workflow_dispatch', channel:'stable', created:'2026-12-29T04:30Z'}))
  assert.equal(plan({...input, event:'workflow_dispatch'}), null)
  assert.throws(() => plan({...input, sha:'main'}))
})

test('only exact successful main pushes can produce a candidate and stable stays blocked', () => {
  for (const wrong of [{head_sha:'b'.repeat(40)}, {status:'in_progress'}, {conclusion:'failure'},
    {event:'pull_request'}, {head_branch:'other'}]) {
    assert.throws(() => prepare(input, {...checks,...wrong}, () => false), /Checks/)
  }
  assert.throws(() => prepare(input, undefined, () => false), /Checks/)
  assert.throws(() => prepare({...input, channel:'stable'}, checks, () => false), /evidence/)
  assert.equal(prepare(input, checks, () => true), null)
  assert.equal(prepare(input, checks, () => false), 'canary-2026-12-28-'+sha)
  assert.throws(() => prepare(input, checks, () => {throw Error('API unavailable')}), /unavailable/)
})

test('source candidate is reproducible, pinned, and includes exactly the listed assets', t => {
  const dir = mkdtempSync(join(tmpdir(), 'channel-test-'))
  t.after(() => rmSync(dir, {recursive:true}))
  const git = (...args) => execFileSync('git', args, {cwd:dir, encoding:'utf8'}).trim()
  git('init','-q','--template=')
  writeFileSync(join(dir,'LICENSE'),'committed')
  git('add','LICENSE')
  git('-c','user.name=Example','-c','user.email=test@example.invalid','-c','commit.gpgsign=false','commit','-qm','First change','-m','Key-Feature: true')
  const rev = git('rev-parse','HEAD')
  assert.ok(isFeature(rev, dir))
  const name = plan({...input,sha:rev})
  writeFileSync(join(dir,'LICENSE'),'dirty')
  writeFileSync(join(dir,'local.zip'),'private preview')
  const one = join(dir,'one'), two = join(dir,'two')
  pack(dir, one, rev, name)
  pack(dir, two, rev, name)
  assert.deepEqual(readdirSync(one).sort(), ['NOTES.md','SHA256SUMS','source.tar'])
  for (const file of readdirSync(one)) assert.deepEqual(readFileSync(join(one,file)),readFileSync(join(two,file)))
  for (const file of ['NOTES.md','source.tar']) {
    const hash = createHash('sha256').update(readFileSync(join(one,file))).digest('hex')
    assert.ok(readFileSync(join(one,'SHA256SUMS'),'utf8').includes(hash+'  '+file+'\n'))
  }
  assert.ok(readFileSync(join(one,'NOTES.md'),'utf8').includes(rev))
  assert.equal(execFileSync('tar',['-xOf',join(one,'source.tar')],{encoding:'utf8'}),'committed')
  assert.throws(() => pack(dir, one, rev, name), /EEXIST/)
  assert.throws(() => pack(dir, join(dir,'wrong'),sha,plan(input)), /HEAD/)
  git('add','local.zip')
  git('-c','user.name=Example','-c','user.email=test@example.invalid','-c','commit.gpgsign=false','commit','-qm','Unwanted binary')
  const bad = git('rev-parse','HEAD')
  assert.equal(isFeature(bad, dir),false)
  assert.throws(() => pack(dir, join(dir,'bad'),bad,plan({...input,sha:bad})), /unsupported/)
})

test('workflow uses the original day and ignores expired and unrelated uploads', () => {
  const run = {created_at:input.created, workflow_id:5}
  const name = plan(input)
  const artifact = {name,expired:false,workflow_run:{id:42}}
  function api(items) {
    return path => {
      if (path.startsWith('workflows/checks.yml/runs?')) {
        assert.ok(path.endsWith('head_sha='+sha))
        return {workflow_runs:[checks]}
      }
      if (path.endsWith('name='+name)) return {total_count:items.length,artifacts:items}
      if (path === 'runs/42') return {workflow_id:5}
      if (path === 'runs/43') return {workflow_id:6}
      throw Error('Unexpected lookup')
    }
  }
  assert.equal(select({...input,created:'2027-01-01T00:00Z'},run,api([])),name)
  assert.equal(select(input,run,api([artifact])),null)
  assert.equal(select(input,run,api([{...artifact,expired:true},{...artifact,workflow_run:{id:43}}])),name)
  assert.throws(() => select(input,run,() => ({workflow_runs:[]})),/Checks/)
})
