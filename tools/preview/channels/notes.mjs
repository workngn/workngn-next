// Draft only from a verified source handoff. Keep free-form Git text out of Markdown.
import { git } from './channels.mjs'
import { verifyCandidate } from './verify.mjs'

const fullID = /^[a-f0-9]{40}$/
const areas = [
  [/^(docs\/|.*\.md$)/, 'Documentation'],
  [/^web\//, 'Web workspace'],
  [/^desktop\//, 'Mac app'],
  [/^hosted\//, 'Hosted service'],
  [/^site\//, 'Website'],
  [/^(tools\/|\.github\/)/, 'Build and verification'],
  [/^cmd\//, 'Companion commands'],
  [/^(internal\/|[^/]+\.go$)/, 'Application and shared code'],
  [/.*/, 'Other project files']
]

function revisions(repo, base, tip) {
  if (!fullID.test(base) || !fullID.test(tip) || base === tip) {
    throw Error('Supply two distinct full lowercase commit IDs.')
  }
  try {
    if (git(repo, 'rev-parse', '--is-shallow-repository') !== 'false' ||
        git(repo, 'cat-file', '-t', base) !== 'commit' ||
        git(repo, 'cat-file', '-t', tip) !== 'commit') throw Error()
    git(repo, 'merge-base', '--is-ancestor', base, tip)
    const rows = git(repo, 'rev-list', '--reverse', '--topo-order', '--parents', base + '..' + tip)
    return rows.split('\n').map(row => {
      const [id, ...parents] = row.split(' ')
      if (!fullID.test(id)) throw Error()
      return { id, merge: parents.length > 1 }
    })
  } catch {
    throw Error('Require complete local history and a baseline that is an ancestor of the candidate.')
  }
}

function changes(repo, base, tip) {
  const counts = areas.map(() => [0, 0, 0])
  const fields = git(repo, 'diff', '--no-ext-diff', '--no-textconv', '--no-renames',
    '--name-status', '-z', base, tip, '--').split('\0')
  for (let i = 0; i < fields.length - 1; i += 2) {
    const column = 'AMD'.indexOf(fields[i])
    if (column < 0 || !fields[i + 1]) throw Error('Unsupported change type')
    const index = areas.findIndex(([pattern]) => pattern.test(fields[i + 1]))
    counts[index][column]++
  }
  return counts.flatMap((values, i) => values.some(Boolean)
    ? ['| ' + areas[i][1] + ' | ' + values.join(' | ') + ' |'] : [])
}

export function reviewNotes(repo, base, tip, channel, version, folder) {
  const commits = revisions(repo, base, tip)
  let rows, source
  try {
    source = verifyCandidate(repo, tip, channel, version, folder).source
    rows = changes(repo, base, tip)
  } catch {
    throw Error('Cannot verify the source range. Check local HEAD and run the offline candidate verifier.')
  }
  const merges = commits.filter(commit => commit.merge).length
  const summary = [
    '## Changes since the baseline', '',
    commits.length + ' commit' + (commits.length === 1 ? '' : 's') + ' including ' +
      merges + ' merge' + (merges === 1 ? '' : 's') + '.', '',
    ...(rows.length ? ['| Area | Added | Modified | Removed |', '| --- | ---: | ---: | ---: |', ...rows]
      : ['The two source trees are identical.'])
  ].join('\n')
  const text = [
    '# Workngn Next release notes — local draft', '',
    'Source candidate `' + version + '`',
    '', 'Reviewed baseline `' + base + '`', '',
    summary, '',
    '## Operator review', '',
    '- Describe user-visible changes after reviewing the full diff.',
    '- Check compatibility, upgrade steps and known issues.',
    '- Confirm test evidence and obtain release approval separately.', '',
    '## Revision list', '',
    ...commits.map(({ id, merge }) => '- `' + id + '`' + (merge ? ' (merge)' : ''))
  ].join('\n')
  return { text, summary, source }
}

export function draft(repo, base, tip, channel, version, folder) {
  return reviewNotes(repo, base, tip, channel, version, folder).text
}

if (import.meta.main) {
  const args = process.argv.slice(2)
  if (args.length !== 5 || args.some(arg => !arg)) {
    console.error('Usage: node tools/preview/channels/notes.mjs BASE_SHA FULL_SHA CHANNEL VERSION DIRECTORY')
    process.exitCode = 2
  } else {
    try {
      console.log(draft('.', ...args))
    } catch (error) {
      console.error(error.message)
      process.exitCode = 1
    }
  }
}
