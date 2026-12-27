import { test } from 'node:test'
import assert from 'node:assert/strict'
import { execFileSync, spawnSync } from 'node:child_process'
import { appendFileSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { pack } from './channels.mjs'
import { draft } from './notes.mjs'

function history(t) {
  const dir = mkdtempSync(join(tmpdir(), 'private-notes-'))
  t.after(() => rmSync(dir, { recursive: true, force: true }))
  const git = (...args) => execFileSync('git', [
    '-c', 'user.name=Private Author', '-c', 'user.email=private@example.invalid',
    '-c', 'commit.gpgsign=false', ...args
  ], { cwd: dir, encoding: 'utf8' }).trim()
  const head = () => git('rev-parse', 'HEAD')
  function commit(file, data) {
    writeFileSync(join(dir, file), data)
    git('add', file)
    git('commit', '-qm', 'Private message ' + dir)
    return head()
  }
  git('init', '-q', '--template=', '-b', 'main')
  const base = commit('LICENSE', 'initial')
  git('switch', '-qc', 'private-topic')
  mkdirSync(join(dir, 'web'))
  const first = commit('web/private.js', 'private data')
  const second = commit('web/private.js', 'more private data')
  git('switch', '-q', 'main')
  const main = commit('README.md', 'private text')
  git('merge', '-q', '--no-ff', '-m', 'Private merge message', 'private-topic')
  const tip = head()
  const folder = join(dir, 'private handoff')
  const version = 'test-' + tip
  pack(dir, folder, tip, version)
  return { dir, git, base, first, second, main, tip, folder, version }
}

test('draft covers the whole DAG once, summarizes net changes and excludes private text', t => {
  const { dir, base, first, second, main, tip, version, folder } = history(t)
  const generate = () => draft(dir, base, tip, 'test', version, folder)
  const notes = generate()
  writeFileSync(join(dir, 'web/private.js'), 'dirty')
  assert.equal(generate(), notes)
  assert.match(notes, /4 commits including 1 merge/)
  assert.match(notes, /Web workspace \| 1 \| 0 \| 0/)
  assert.match(notes, /Documentation \| 1 \| 0 \| 0/)
  for (const id of [first, second, main, tip]) assert.equal(notes.split('## Revision list')[1].split(id).length - 1, 1)
  assert.ok(notes.includes(base))
  assert.doesNotMatch(notes, /private|example.invalid|\.js|README|LICENSE/i)
  const fromSide = draft(dir, second, tip, 'test', version, folder)
  assert.match(fromSide, /2 commits including 1 merge/)
  assert.ok(!fromSide.includes(first))
  assert.throws(() => draft(dir, first, second, 'test', 'test-' + second, folder))
})

test('refuses absent, abbreviated, same, divergent, noncommit and mismatched revisions', t => {
  const { dir, git, base, tip, version, folder } = history(t)
  const tree = git('rev-parse', base + '^{tree}')
  const other = git('commit-tree', tree, '-p', base, '-m', 'unmerged')
  for (const bad of ['HEAD', base.slice(0, 10), 'f'.repeat(40), tip, other, tree]) {
    assert.throws(() => draft(dir, bad, tip, 'test', version, folder))
  }
  assert.throws(() => draft(dir, tip, base, 'test', 'test-' + base, folder))
  assert.throws(() => draft(dir, base, tip, 'test', 'test-' + base, folder))
  appendFileSync(join(folder, 'NOTES.md'), 'changed')
  const result = spawnSync(process.execPath, [join(import.meta.dirname, 'notes.mjs'), base, tip, 'test', version, folder], { cwd: dir, encoding: 'utf8' })
  assert.equal(result.status, 1)
  assert.equal(result.stdout, '')
  assert.doesNotMatch(result.stderr, /private|example.invalid/i)
})

test('single commit gives a reproducible draft and shallow history fails closed', t => {
  const { dir, git, tip } = history(t)
  git('-c', 'user.name=Example', '-c', 'user.email=test@example.invalid',
    '-c', 'commit.gpgsign=false', 'commit', '-q', '--allow-empty', '-m', 'Private internal detail')
  const next = git('rev-parse', 'HEAD')
  const version = 'canary-2026-12-29-' + next
  const folder = join(dir, 'second')
  pack(dir, folder, next, version)
  const notes = () => draft(dir, tip, next, 'canary', version, folder)
  assert.match(notes(), /1 commit including 0 merges[.][\s\S]*trees are identical/)
  writeFileSync(join(dir, '.git', 'shallow'), tip + '\n')
  assert.throws(notes, /complete local history/)
})
