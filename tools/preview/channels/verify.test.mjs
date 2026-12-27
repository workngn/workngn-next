import { test } from 'node:test'
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { appendFileSync, mkdtempSync, readFileSync, renameSync, rmSync, symlinkSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { tmpdir } from 'node:os'
import { pack } from './channels.mjs'
import { verify } from './verify.mjs'

function fixture(t) {
  const dir = mkdtempSync(join(tmpdir(), 'source review-'))
  t.after(() => rmSync(dir, { recursive: true, force: true }))
  const git = (...args) => execFileSync('git', args, { cwd: dir, encoding: 'utf8' }).trim()
  git('init', '-q', '--template=')
  writeFileSync(join(dir, 'LICENSE'), 'original')
  git('add', 'LICENSE')
  git('-c', 'user.name=Example', '-c', 'user.email=test@example.invalid',
    '-c', 'commit.gpgsign=false', 'commit', '-qm', 'Review this change')
  const sha = git('rev-parse', 'HEAD')
  const version = 'beta-2026-12-28-' + sha
  const out = join(dir, 'candidate')
  pack(dir, out, sha, version)
  writeFileSync(join(dir, 'LICENSE'), 'local edits')
  return { dir, out, sha, version }
}

test('validates all source channels from committed data without changing the handoff', t => {
  const { dir, out, sha, version } = fixture(t)
  for (const [channel, name] of [['beta', version], ['canary', 'canary-2026-12-29-' + sha], ['test', 'test-' + sha]]) {
    const folder = channel === 'beta' ? out : join(dir, channel)
    if (folder !== out) pack(dir, folder, sha, name)
    const sums = readFileSync(join(folder, 'SHA256SUMS'), 'utf8')
    const report = verify(dir, sha, channel, name, folder)
    assert.ok(report.includes(name) && report.includes(sums.slice(0, 64)))
    assert.ok(!report.includes(dir))
    assert.equal(readFileSync(join(folder, 'SHA256SUMS'), 'utf8'), sums)
  }
})

test('rejects invalid metadata, calendar slots, stable and wrong HEAD', t => {
  const { dir, out, sha, version } = fixture(t)
  for (const [channel, name] of [['stable',version], ['canary',version], ['beta','beta-2026-02-30-'+sha],
    ['beta','beta-2026-12-29-'+sha], ['test','test-'+sha.slice(0,12)]]) {
    assert.throws(() => verify(dir, sha, channel, name, out), /version/)
  }
  const wrong = '0'.repeat(40)
  assert.throws(() => verify(dir, wrong, 'test', 'test-'+wrong, out), /HEAD/)
  assert.throws(() => verify(dir, 'HEAD', 'test', 'test-HEAD', out), /SHA/)
})

test('rejects changed notes and tar even with matching replacement checksums', t => {
  const { dir, out, sha, version } = fixture(t)
  const files = ['source.tar', 'NOTES.md']
  for (const file of files) {
    const path = join(out, file)
    const original = readFileSync(path)
    const changed = Buffer.from(original)
    changed[100] ^= 1
    writeFileSync(path, changed)
    const sums = files.map(f => createHash('sha256').update(readFileSync(join(out, f))).digest('hex') + '  ' + f + '\n')
    writeFileSync(join(out, 'SHA256SUMS'), sums.join(''))
    assert.throws(() => verify(dir, sha, 'beta', version, out), new RegExp(file))
    writeFileSync(path, original)
  }
})

test('rejects incomplete or extra assets, links and noncanonical checksums', t => {
  const { dir, out, sha, version } = fixture(t)
  const check = () => verify(dir, sha, 'beta', version, out)
  const extra = join(out, 'app.zip')
  writeFileSync(extra, 'extra')
  assert.throws(check, /inventory/)
  rmSync(extra)
  const sums = join(out, 'SHA256SUMS')
  appendFileSync(sums, '../outside\n')
  assert.throws(check, /SHA256SUMS/)
  const other = join(dir, 'other')
  renameSync(sums, other)
  assert.throws(check, /inventory/)
  symlinkSync(other, sums)
  assert.throws(check, /regular/)
})
