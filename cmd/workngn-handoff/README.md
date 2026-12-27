# Carry one source file to your own editor or CLI

This local command prepares a file-only workspace. It never starts a provider, signs you in, submits a prompt or changes billing. The ticket ID is a local reference. This first version does not update a Workngn ticket.

Use a trusted checkout. Choose a new folder outside it, with an existing parent on a private local disk. The selected file must be a tracked, regular, non-executable Go, JavaScript, TypeScript, TSX or CSS file. The task and file each allow up to 32 KiB of UTF-8 text with LF line endings. Workngn screens for common sensitive names and content. Review both files yourself before sharing them.

## Prepare

Build in the Workngn Next source tree and set the flags for your project. For example, to work on the local page from this repository, run these commands in a shell.

```sh
go build -o /path/to/workngn-handoff ./cmd/workngn-handoff
repo="$(pwd -P)"
dir="$HOME/workngn-review-1"
handoff() {
  action="$1"
  shift
  /path/to/workngn-handoff "$action" -repo "$repo" -ticket WNG-1 \
    -file web/app.css -dir "$dir" "$@"
}
printf '%s\n' 'Make keyboard focus easier to see on ticket links.' | handoff prepare
```

The command copies the selected **committed** file and exactly the task text from standard input. Staged and uncommitted changes stay in your checkout. Open only `$dir/files` in your own editor or terminal. Read `TASK.txt` and the copied source file. If you use an external service, choose its account, permissions and spending limits yourself. This folder does not sandbox your tool. It can still have access to your computer.

Change only the selected file. Keep `TASK.txt` intact. Move any extra files you need elsewhere before review. Workngn rejects extra entries, links and executable output.

## Review and accept

```sh
handoff review
```

Review imports the proposed text to a separate local Git branch with manual attribution. It shows the exact diff and commit. To revise, edit the copy and review again. Reviewing unchanged text reuses the same branch. Prior branches remain available.

Only after checking the entire diff, replace the placeholder below with its full commit SHA.

```sh
handoff accept -commit REVIEWED_SHA
```

Acceptance rechecks the checkout revision, selected file, task, proposed bytes and branch tip. It writes the commit SHA to `$dir/accepted`. There is no merge or push.

## Recovery and cleanup

Keep the same paths and flags after interruption. If preparation stopped halfway, keep the incomplete folder and choose another new folder. If review stopped, inspect `git branch --list 'workngn/WNG-1-*'` before retrying. A branch can exist before the review reference is saved. A moved checkout or missing branch needs a new handoff. Keep any edits you need.

Nothing removes the folder, old review branches or accepted work automatically. Back up the files and decisions you want to keep before removing a handoff folder yourself.
