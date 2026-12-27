import { test } from 'node:test'
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { appendFileSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { pack } from './channels.mjs'
import { draft } from './notes.mjs'
import { preparePrerelease } from './prerelease.mjs'

const digest = data => createHash('sha256').update(data).digest('hex')

function fixture(t) {
  const repo = mkdtempSync(join(tmpdir(), 'private candidate-'))
  t.after(() => rmSync(repo, { recursive: true, force: true }))
  const git = (...args) => execFileSync('git', [
    '-c', 'user.name=Example', '-c', 'user.email=example@example.invalid',
    '-c', 'commit.gpgsign=false', ...args
  ], { cwd: repo, encoding: 'utf8' }).trim()
  git('init', '-q', '--template=')
  function commit(file) {
    writeFileSync(join(repo, file), 'example')
    git('add', file)
    git('commit', '-qm', 'Private commit text ' + repo)
    return git('rev-parse', 'HEAD')
  }
  const base = commit('LICENSE')
  const sha = commit('app.go')
  const root = join(repo, 'staging')
  mkdirSync(root)
  function candidate(channel) {
    const version = channel + (channel === 'test' ? '-' : '-2026-12-28-') + sha
    const folder = join(repo, version)
    pack(repo, folder, sha, version)
    const notes = join(repo, channel + '.md')
    writeFileSync(notes, draft(repo, base, sha, channel, version, folder) + '\n')
    const pin = digest(readFileSync(join(folder, 'source.tar')))
    return { repo, base, sha, channel, version, folder, notes, pin, root }
  }
  return { candidate, git }
}

test('only reviewed source assets are staged once per tag for each prerelease channel', t => {
  const { candidate, git } = fixture(t)
  for (const channel of ['canary', 'beta', 'test']) {
    const input = candidate(channel)
    const manifest = preparePrerelease(input)
    const dir = join(input.root, input.version)
    assert.deepEqual(JSON.parse(readFileSync(join(dir, 'prerelease.json'))), manifest)
    assert.equal(manifest.tag, input.version)
    assert.equal(manifest.channel, channel)
    assert.equal(manifest.commit, input.sha)
    assert.equal(manifest.baseline, input.base)
    assert.equal(manifest.prerelease, true)
    assert.equal(manifest.assets['source.tar'], input.pin)
    const assets = join(dir, 'assets')
    const names = ['RELEASE_NOTES.md', 'SHA256SUMS', 'source.tar']
    assert.deepEqual(readdirSync(assets).sort(), names)
    assert.deepEqual(Object.keys(manifest.assets).sort(), names)
    for (const name of names) {
      assert.equal(manifest.assets[name], digest(readFileSync(join(assets, name))))
    }
    const text = readFileSync(join(assets, 'RELEASE_NOTES.md'), 'utf8')
    assert.ok(text.includes(input.version) && text.includes('Application and shared code'))
    assert.doesNotMatch(text + JSON.stringify(manifest), /private|operator review|revision list/i)
    assert.throws(() => preparePrerelease(input), /already/)
  }
  assert.equal(git('tag', '--list'), '')
})

test('rejects substitutes, binaries, stable, duplicate tags and bad notes before staging', t => {
  const { candidate, git } = fixture(t)
  const input = candidate('test')
  for (const change of [{ sha: input.base }, { channel: 'stable' }, { version: 'stable-' + input.sha },
    { pin: 'a'.repeat(64) }, { pin: '' }, { root: input.folder }]) {
    assert.throws(() => preparePrerelease({ ...input, ...change }))
  }
  const binary = join(input.folder, 'Workngn.app.zip')
  writeFileSync(binary, 'ad hoc')
  assert.throws(() => preparePrerelease(input))
  rmSync(binary)
  const original = readFileSync(input.notes)
  appendFileSync(input.notes, 'extra text')
  assert.throws(() => preparePrerelease(input))
  writeFileSync(input.notes, original)
  git('update-ref', 'refs/tags/' + input.version, input.base)
  assert.throws(() => preparePrerelease(input), /tag/)
  const second = candidate('beta')
  appendFileSync(join(second.folder, 'source.tar'), 'changed')
  second.pin = digest(readFileSync(join(second.folder, 'source.tar')))
  assert.throws(() => preparePrerelease(second))
  assert.deepEqual(readdirSync(input.root), [])
})
