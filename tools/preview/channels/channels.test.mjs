import { test } from 'node:test'
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { createHash } from 'node:crypto'
import { select, generate, previousPush } from './workflow.mjs'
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
  assert.throws(() => prepare({...input, channel:'stable'}, undefined, () => false), /Checks/)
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
  assert.ok(isFeature(rev, dir, rev))
  const name = plan({...input,sha:rev})
  writeFileSync(join(dir,'LICENSE'),'dirty')
  writeFileSync(join(dir,'local.zip'),'private preview')
  mkdirSync(join(dir,'site'))
  writeFileSync(join(dir,'site','index.html'),'untracked local website edit')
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
  const stable = prepare({...input,sha:rev,channel:'stable'}, {...checks,head_sha:rev}, () => false)
  const summary = generate(dir, join(dir,'held'), rev, stable)
  assert.match(summary, /HOLD/)
  assert.match(summary, /Developer ID/)
  assert.match(summary, /notarization/)
  assert.match(summary, /rollback/)
  assert.ok(summary.includes(rev) && summary.length < 1500)
  assert.ok(!readdirSync(dir).includes('held'))
  assert.throws(() => pack(dir, join(dir,'held'),rev,stable), /Unexpected/)
  const commit = message => {
    git('-c','user.name=Example','-c','user.email=test@example.invalid','-c','commit.gpgsign=false','commit','-qm',message)
    return git('rev-parse','HEAD')
  }
  git('add','site/index.html')
  const site = commit('Track original site')
  writeFileSync(join(dir,'site','index.html'),'private change')
  pack(dir,join(dir,'site-copy'),site,plan({...input,sha:site}))
  const body = execFileSync('tar',['-xOf',join(dir,'site-copy','source.tar')],{encoding:'utf8'})
  assert.ok(body.includes('untracked local website edit') && !body.includes('private change'))
  assert.equal(isFeature(site,dir,rev),false)
  writeFileSync(join(dir,'app.go'),'package main')
  git('add','app.go')
  const app = commit('Application change without trailer')
  assert.ok(isFeature(app,dir,site))
  writeFileSync(join(dir,'README.md'),'docs')
  git('add','README.md')
  const docs = commit('Docs after feature')
  assert.equal(isFeature(docs,dir,app),false)
  assert.ok(isFeature(docs,dir,site))
  assert.ok(isFeature(rev,dir,null))
  git('add','local.zip')
  git('-c','user.name=Example','-c','user.email=test@example.invalid','-c','commit.gpgsign=false','commit','-qm','Unwanted binary')
  const bad = git('rev-parse','HEAD')
  assert.throws(() => generate(dir,join(dir,'held'),bad,plan({...input,channel:'stable',sha:bad})),/unsupported/)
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

test('baseline follows the previous main push and ignores later runs', () => {
  const api = () => ({workflow_runs:[9,8,2,6].map(run_number => ({run_number,head_sha:String(run_number)}))})
  assert.equal(previousPush(api,8),'6')
  assert.equal(previousPush(api,2),undefined)
})
