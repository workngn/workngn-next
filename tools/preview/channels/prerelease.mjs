// Prepare a local proposal only. No tag creation, signing or upload.
import { createHash } from 'node:crypto'
import { mkdirSync, realpathSync, rmSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { git } from './channels.mjs'
import { reviewNotes } from './notes.mjs'
import { compare } from './verify.mjs'

const digest = data => createHash('sha256').update(data).digest('hex')

export function preparePrerelease({ repo, base, sha, channel, version, folder, notes, pin, root }) {
  if (!['canary', 'beta', 'test'].includes(channel)) throw Error('Unsupported prerelease channel')
  if (!/^[a-f0-9]{64}$/.test(pin)) throw Error('Supply the recorded source.tar SHA-256')
  if (realpathSync(root) === realpathSync(folder)) throw Error('Use a separate staging directory')

  // Recheck the entire handoff and regenerate the draft from local history.
  const { text, summary, source } = reviewNotes(repo, base, sha, channel, version, folder)
  const expected = Buffer.from(text + '\n')
  compare(notes, 'Local draft', expected)
  // Stage the verified reference bytes without reopening the input archive.
  if (digest(source) !== pin) throw Error('Source digest differs from the review record')
  if (git(repo, 'for-each-ref', '--format=%(refname)', 'refs/tags/' + version)) {
    throw Error('Proposed tag already exists locally')
  }

  // The original tip notes contain free-form commit text. Only the generated
  // aggregate summary belongs in the proposed release notes.
  const releaseNotes = [
    '# Workngn Next ' + version, '',
    'Source-only prerelease for evaluation. No application binaries are included.', '',
    'Commit `' + sha + '`', '', 'Baseline `' + base + '`', '',
    summary, '', 'Verify source.tar and RELEASE_NOTES.md against SHA256SUMS before use.', ''
  ].join('\n')
  const sums = digest(source) + '  source.tar\n' + digest(releaseNotes) + '  RELEASE_NOTES.md\n'
  const assets = { 'source.tar': source, 'RELEASE_NOTES.md': releaseNotes, 'SHA256SUMS': sums }
  const manifest = {
    tag: version, channel, commit: sha, baseline: base, prerelease: true,
    draftSHA256: digest(expected),
    assets: Object.fromEntries(Object.entries(assets).map(([name, data]) => [name, digest(data)]))
  }

  // Reserve the version exclusively. Write the local completion record last.
  const dest = join(root, version)
  try {
    mkdirSync(dest, { mode: 0o700 })
  } catch (error) {
    if (error.code === 'EEXIST') throw Error('Version already staged')
    throw error
  }
  try {
    mkdirSync(join(dest, 'assets'), { mode: 0o700 })
    const options = { flag: 'wx', mode: 0o600 }
    for (const [name, data] of Object.entries(assets)) {
      writeFileSync(join(dest, 'assets', name), data, options)
    }
    writeFileSync(join(dest, 'prerelease.json'), JSON.stringify(manifest, null, 2) + '\n', options)
    return manifest
  } catch (error) {
    rmSync(dest, { recursive: true, force: true })
    throw error
  }
}

if (import.meta.main) {
  const args = process.argv.slice(2)
  if (args.length !== 8 || args.some(arg => !arg)) {
    console.error('Usage: node tools/preview/channels/prerelease.mjs BASE_SHA FULL_SHA CHANNEL VERSION DIRECTORY DRAFT_MD SOURCE_SHA256 STAGING_ROOT')
    process.exitCode = 2
  } else {
    const [base, sha, channel, version, folder, notes, pin, root] = args
    try {
      const proposal = preparePrerelease({ repo: '.', base, sha, channel, version, folder, notes, pin, root })
      console.log(JSON.stringify(proposal, null, 2))
    } catch (error) {
      console.error('Local prerelease preparation failed:', error.message)
      process.exitCode = 1
    }
  }
}
