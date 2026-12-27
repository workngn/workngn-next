# Run two offline Git jobs on Mac

Use a trusted Mac and a [regular Git checkout](../README.md#try-a-local-review) with at least one commit. Start the Git review server in Terminal. The Mac app’s personal workspace is separate.

## Set the limit

The default is one job. To allow two for this session, start in the Workngn source checkout with Go 1.27 and Git installed.

```sh
go run . -repo "$PWD" -local-jobs 2 -listen 127.0.0.1:0
```

Paste the printed local address into your browser. For a built copy, use the path to `workngn-next` in place of `go run .` and set `-repo` to an absolute checkout path. To return to one job, stop the server and omit `-local-jobs`. The browser cannot raise the limit.

The workers named `local-1` and `local-2` are copies of the built-in brief writer. They use Git to format ticket text into Markdown. They never call a model, start a coding CLI or charge an account. This limit does not enable parallel Codex runs. Local processes on the same Mac can read and control demo tickets. Keep sensitive content out of them.

## Run and review

1. Create two demo tickets with different titles. Choose **Run demo** on each ticket separately. Use the **Running** filter to see active jobs. Brief jobs often finish quickly. If all slots are occupied, nothing is queued. Start the next ticket yourself when a slot is free.
2. Check the ticket ID, worker, run ID and base commit. Each run uses its own temporary working directory and Git index. Both may start from the same commit. The original checkout, staged edits and untracked files stay in place.
3. To stop a job, open that ticket and choose **Stop this job**. Reloading the page leaves jobs running. Once Git starts installing the final branch reference, let the job finish and review its result. Stopping one job leaves the other running.
4. Review each diff separately. The only new file should be `docs/tasks/<ticket ID>.md`. **Accept result** records your decision for that commit without merging or pushing. Keep its branch for review and recovery.

## Recover after interruption

Stop with Control-C. Restart with the same checkout and data directory. Unfinished jobs appear as failed and retain the last worker, run ID and pinned base. No task resumes automatically. **Retry demo** starts a new attempt with a fresh run ID and resolves the current checkout again.

A crash can leave a branch even if its result was never saved. Before retrying, list matching branches and inspect any candidate. For example, for WNG-1 use

```sh
git branch --list 'workngn/WNG-1-*'
```

Use `git show` with the full branch name and compare the parent commit with the recorded base. Keep any work you want to recover. If the data folder or checkout changed unexpectedly, stop and back up both before further changes. Restore a matching pair of Git history and private data together.

## Prepare briefs from Goals

Open the checkout’s project workspace and create two **Local demo** profiles in Agents. Assign each a different subtask in the same goal. Use **Goals → Prepare local briefs…** to see eligible tasks and the number of free workers. Review the title and description of each ticket, check the approvals you want, then choose **Start selected briefs**.

- Choose at most one task per assignee and one per free slot. Subtasks must be in Backlog or In progress, with an open parent and all direct dependencies done. A changed plan, assignment, profile, linked ticket or insufficient capacity blocks the selection before any job starts.
- Each worker copies the approved text into a linked Git ticket or reuses a matching idle ticket. The result is a Markdown brief on a local branch. The profile labels the assignment. The writer does not execute instructions or edit source files. Keep private information out of the brief.
- Watch each worker on Goals. **Stop this job** affects only that attempt. Check for a leftover branch before retrying a stopped job.
- Choose **Review brief…** on a ready subtask to inspect the full diff, base and commit without leaving Goals. **Back to goal** keeps the result pending. **Accept this commit** records only that local decision. Repeat for other briefs. Project status, conversations and the checkout stay unchanged.
- If the goal changes while you review, return to Goals, refresh and inspect the result again. Workngn checks the exact run, branch, commit and diff before accepting. Use the Git link for the full ticket or an older result. Choose **Stay here** if you need to keep an unsent draft.
- In a personal workspace, **Prepare checklist…** opens message selection for an eligible subtask with a source thread. Review the chosen text before approving. The fixed checklist tool uses no Git, model or network service. A checkout has its own separate workspace.
