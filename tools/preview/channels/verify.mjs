// Reproduce the trusted handoff. Never extract an incoming tar or follow paths
// from the candidate's checksum list.
import { createHash } from 'node:crypto'
import { closeSync, constants, fstatSync, lstatSync, mkdtempSync, openSync,
  readFileSync, readdirSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { pack, plan } from './channels.mjs'

const assets = ['source.tar', 'NOTES.md', 'SHA256SUMS']

function expectedVersion(sha, channel, version) {
  if (!/^[a-f0-9]{40}$/.test(sha)) throw Error('Expected a full lowercase commit SHA')
  if (channel === 'test') return version === 'test-' + sha
  const match = /^(canary|beta)-(\d{4}-\d{2}-\d{2})-/.exec(version)
  if (!match || match[1] !== channel) return false
  const created = match[2] + 'T04:30:00Z'
  return Number.isFinite(Date.parse(created)) &&
    plan({ event: 'schedule', channel, sha, created }) === version
}

export function compare(path, file, expected) {
  const info = lstatSync(path)
  if (!info.isFile() || info.nlink !== 1) throw Error('Expected a regular, unlinked file for ' + file)
  const fd = openSync(path, constants.O_RDONLY | constants.O_NOFOLLOW | constants.O_NONBLOCK)
  try {
    const opened = fstatSync(fd)
    if (!opened.isFile() || opened.size !== expected.length || !expected.equals(readFileSync(fd))) {
      throw Error(file + ' differs from the committed candidate')
    }
  } finally {
    closeSync(fd)
  }
}

export function verify(repo, sha, channel, version, folder) {
  return verifyCandidate(repo, sha, channel, version, folder).report
}

export function verifyCandidate(repo, sha, channel, version, folder) {
  if (!expectedVersion(sha, channel, version)) throw Error('Unexpected channel or version for this commit')
  const dir = resolve(folder)
  if (!lstatSync(dir).isDirectory()) throw Error('Expected a candidate directory without a link')
  const files = readdirSync(dir)
  if (files.length !== assets.length || !assets.every(file => files.includes(file))) {
    throw Error('Unexpected candidate inventory. Require only source.tar, NOTES.md and SHA256SUMS')
  }
  const scratch = mkdtempSync(join(tmpdir(), 'workngn-source-'))
  try {
    const reference = join(scratch, 'reference')
    pack(repo, reference, sha, version)
    const report = ['Source-only handoff verified', version, 'Commit ' + sha]
    let source
    for (const file of assets) {
      const expected = readFileSync(join(reference, file))
      compare(join(dir, file), file, expected)
      if (file === 'source.tar') source = expected
      report.push(createHash('sha256').update(expected).digest('hex') + '  ' + file)
    }
    report.push('CI status, publisher identity and release approval require separate evidence.')
    return { report: report.join('\n'), source }
  } finally {
    rmSync(scratch, { recursive: true, force: true })
  }
}

if (import.meta.main) {
  const args = process.argv.slice(2)
  if (args.length !== 4 || args.some(arg => !arg)) {
    console.error('Usage: node tools/preview/channels/verify.mjs FULL_SHA CHANNEL VERSION DIRECTORY')
    process.exitCode = 2
  } else {
    try {
      console.log(verify('.', ...args))
    } catch (error) {
      console.error('Source verification failed:', error.message)
      process.exitCode = 1
    }
  }
}
