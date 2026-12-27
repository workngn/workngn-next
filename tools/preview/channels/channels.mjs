import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'

const dubai = new Intl.DateTimeFormat('sv-SE', {timeZone:'Asia/Dubai'})
const anchor = Date.parse('2026-12-28')

export function plan({event, channel, sha, created, keyFeature}) {
  if (!/^[a-f0-9]{40}$/.test(sha)) throw Error('Expected full Git SHA')
  if (event === 'workflow_run') return channel === 'test' && keyFeature ? 'test-'+sha : null
  if (!created) throw Error('Missing workflow creation date')
  const day = dubai.format(new Date(created))
  const days = (Date.parse(day) - anchor) / 86400000
  const scheduled = event === 'schedule' && (
    channel === 'canary' ||
    (channel === 'beta' && days >= 0 && days % 2 === 0) ||
    (channel === 'stable' && new Date(day).getUTCDay() === 1))
  if (!scheduled && !(event === 'workflow_dispatch' && channel === 'stable')) return null
  return [channel,day,sha].join('-')
}

export function prepare(input, checks, exists) {
  const name = plan(input)
  if (!name) return null
  if (checks?.head_sha !== input.sha || checks.event !== 'push' || checks.head_branch !== 'main' ||
      checks.status !== 'completed' || checks.conclusion !== 'success') {
    throw Error('Missing successful main push Checks for the exact revision')
  }
  // Local ad hoc previews cannot establish production provenance or owner approval.
  if (input.channel === 'stable') return name
  return exists(name) ? null : name
}

export function git(dir, ...args) {
  return execFileSync('git', ['--no-replace-objects', ...args], {
    cwd: dir, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'],
    env: { ...process.env, GIT_NO_LAZY_FETCH: '1', GIT_ALLOW_PROTOCOL: '', GIT_TERMINAL_PROMPT: '0' }
  }).trimEnd()
}

export function isFeature(sha, dir = '.', previous) {
  const trailer = git(dir, 'log', '-1', '--format=%(trailers:key=Key-Feature,valueonly)', sha)
  if (trailer === 'true') return true
  // A missing baseline must not silently skip a feature. Include the whole push,
  // even when its final commit changes only the documentation.
  if (!previous) return true
  if (!/^[a-f0-9]{40}$/.test(previous)) throw Error('Invalid previous push revision')
  const paths = git(dir, 'diff', '--no-renames', '--name-only', '-z', previous, sha, '--')
  return paths.split('\0').some(path => path &&
    !/^(docs\/|site\/|\.github\/|LICENSE$)|\.md$/i.test(path))
}

export function verifySource(dir, sha) {
  if (git(dir,'rev-parse','HEAD') !== sha) throw Error('HEAD differs from the checked revision')
  const tree = git(dir,'ls-tree','-rz',sha).split('\0').filter(Boolean)
  for (const entry of tree) {
    const path = entry.slice(entry.indexOf('\t')+1)
    const source = path === 'LICENSE' || path === '.gitignore' ||
      /\.(cjs|css|go|html|js|json|md|mjs|mod|plist|sh|sql|sum|svg|swift|yml)$/.test(path) ||
      /^site\/images\/[a-z-]+\.png$/.test(path)
    if (!/^100(644|755) blob /.test(entry) || !source || /\.app\//i.test(path)) {
      throw Error('Source tree contains an unsupported path or file type: '+JSON.stringify(path))
    }
  }
}

export function pack(dir, out, sha, name) {
  verifySource(dir, sha)
  if (name !== 'test-'+sha && !new RegExp('^(canary|beta)-[0-9]{4}-[0-9]{2}-[0-9]{2}-'+sha+'$').test(name)) {
    throw Error('Unexpected candidate name')
  }
  mkdirSync(out,{mode:0o700})
  const archive = join(out,'source.tar')
  git(dir,'-c','tar.umask=0022','archive','--format=tar','--prefix=workngn-next-'+name+'/', '--output='+archive,sha)
  const title = git(dir,'log','-1','--format=%s',sha).replace(/[\r\n]/g,' ')
  const notes = [
    '# Workngn Next '+name, '', 'Source candidate for local review only.', '',
    'Revision `'+sha+'` passed main Checks.', '', '    '+title, '',
    'Verify SHA256SUMS before extracting source.tar. No Mac app or release approval is included.', ''
  ].join('\n')
  writeFileSync(join(out,'NOTES.md'),notes)
  const sums = ['source.tar','NOTES.md'].map(file =>
    createHash('sha256').update(readFileSync(join(out,file))).digest('hex')+'  '+file+'\n')
  writeFileSync(join(out,'SHA256SUMS'),sums.join(''))
}
