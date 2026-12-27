# Carry selected source files to your own editor or CLI

This local command prepares a file-only workspace. It never starts a provider, signs you in, submits a prompt or changes billing. The ticket ID is a local reference. The command does not update a Workngn ticket or publish changes.

Use a trusted checkout. Choose a new folder outside it, with an existing parent on a private local disk. Select one to eight files. Each must be a tracked, regular, non-executable Go, JavaScript, TypeScript, TSX or CSS file. The task and each file allow up to 32 KiB of UTF-8 text with LF line endings. Workngn screens for common sensitive names and content. Review all files yourself before sharing them.

## Prepare

Build in the Workngn Next source tree and set the flags for your project. For example, to work on this command and its test from this repository, run these commands in a shell.

```sh
go build -o /path/to/workngn-handoff ./cmd/workngn-handoff
repo="$(pwd -P)"
dir="$HOME/workngn-review-1"
handoff() {
  action="$1"
  shift
  /path/to/workngn-handoff "$action" -repo "$repo" -ticket WNG-1 \
    -file cmd/workngn-handoff/main.go -file cmd/workngn-handoff/main_test.go \
    -dir "$dir" "$@"
}
printf '%s\n' 'Clarify the usage message and check it in a test.' | handoff prepare
```

Repeat `-file` once per path. Use the **same paths in the same order** for preparation, review and acceptance. Existing one-file handoffs keep their original flags. Choose a different private folder for each task.

The command copies the selected **committed** files from a single revision and exactly the task text from standard input. The private copy excludes Git metadata and other files. Staged and unstaged changes stay in your checkout. Open only `$dir/files` in your own editor or terminal. Read `TASK.txt` and every copied source file. If you use an external service, choose its account, permissions and spending limits yourself. This folder does not sandbox your tool. It can still have access to your computer.

Change one or more of the selected files. Keep `TASK.txt` intact. Move any extra files you need elsewhere before review. Workngn rejects extra entries, links and executable output.

## Review and accept

```sh
handoff review
```

Review imports the proposed text to a separate local Git branch with manual attribution. It shows the exact diff for all changed files and one commit. Unchanged files stay available as context. To revise, edit the copy and review again. Reviewing unchanged text reuses the same branch. Prior branches remain available.

Only after checking the entire diff, replace the placeholder below with its full commit SHA.

```sh
handoff accept -commit REVIEWED_SHA
```

Acceptance rechecks the checkout revision, selected files, task, proposed bytes and branch tip. It writes the commit SHA to `$dir/accepted`. There is no merge or push.

## Recovery and cleanup

If output stops early, check your terminal or output destination. A completed preparation still leaves a usable folder. Review again and read the entire diff before accepting. If acceptance output was cut short, check `$dir/accepted` against the full reviewed commit SHA. You can repeat acceptance with that same SHA and unchanged inputs.

Keep the same paths and flags after interruption. If preparation stopped halfway, keep the incomplete folder and choose another new folder. If review stopped, inspect `git branch --list 'workngn/WNG-1-*'` before retrying. A branch can exist before the review reference is saved. A moved checkout or missing branch needs a new handoff. Keep any edits you need.

Nothing removes the folder, old review branches or accepted work automatically. Back up the files and decisions you want to keep before removing a handoff folder yourself.
