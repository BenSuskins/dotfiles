# Personal Mac agent factory

## Summary

Build the complete factory as a standalone module in the dotfiles repo. One
orchestrator agent accepts work in a Herdr console and delegates to Codex
workers. A persistent coordinator owns runs, approvals, questions, and evidence.
Herdr shows live output and hosts the inbox. You steer through the orchestrator
and merge in GitHub.

The workflow is **Scope → scope approval → Plan, Design, and Architecture →
plan approval → Implement → Review → Verify → Ready for you**. Build the full
workflow before running the first live end-to-end test.

## Architecture and interfaces

- **Coordinator.** Build a Go service backed by SQLite. Run it as a personal
  `launchd` service with a local Unix socket. Expose task submission, run
  status, steering, question answers, document comments, revision approval,
  and cancellation to the console and CLI. Persist stage transitions and
  pending actions before dispatching work. On restart, reconcile worker
  sessions, worktrees, and published PRs before retrying.
- **Agent and terminal adapters.** Use Codex App Server to start, resume, and
  observe worker threads. Define a runtime interface for starting work,
  receiving structured results and questions, continuing, and cancelling.
  Use a separate Herdr adapter to open the console and display worker output.
  Closing a pane leaves the run intact. Herdr is the first terminal integration,
  with other multiplexers able to use the same interface later.
  [Codex App Server](https://learn.chatgpt.com/docs/app-server) ·
  [Herdr socket API](https://github.com/herdrdev/herdr/blob/master/docs/versions/0.9.4/website/src/content/docs/socket-api.mdx)
- **Intake and project profiles.** Accept explicit Workboard, Jira Cloud, and
  Linear references, plus free text. Normalize inputs into a task with its
  source, repository, goal, and constraints. Map each task to a configured
  project with an approved repository, tracker connection, agent account, and
  verification policy. Block dispatch if the mapping is missing or ambiguous.
  Publish milestone updates and PR links while leaving ticket status with the
  tracker's users. Keep tracker and publishing credentials with the coordinator.
  [Jira issue API](https://developer.atlassian.com/cloud/jira/platform/rest/v3/api-group-issues/)
- **Herdr inbox.** Show unanswered questions, approvals, blockers, and ready
  handoffs in one place. Send a local desktop notification when an item first
  needs your attention. Resolve worker questions from recorded decisions when
  the answer is clear. Otherwise, save the question, pause the affected slice,
  and free its worker slot. Save your reply before resuming the session or
  rebuilding its context in a fresh worker.

## Workflow and delivery

- **Approve scope and plan separately.** The scope brief records the goal,
  acceptance criteria, and boundaries. The plan records design and architecture
  choices, slice dependencies, and verification. In Herdr, comment on plan
  headings and approve or request changes on a specific revision. Preserve
  comments with their original revision. A material scope change requires fresh
  scope and plan approval. A plan-only change requires fresh plan approval.
- **Run up to two worker jobs at once.** Give each implementation slice its
  own branch, worktree, and PR. Run independent slices in parallel. For
  dependent work, use standard GitHub PRs with explicit base branches. The
  plan must give each dependent slice one Git base. Where several branches
  must come together, sequence them in the approved stack. After an upstream
  merge, retarget affected PRs, update their branches, and rerun checks.
  Surface conflicts or unexpected branch changes in Herdr.
- **Require evidence for handoff.** A fresh reviewer session checks the diff
  against the approved scope and plan. The verifier runs the project's checks.
  Open or update a draft PR and wait for configured required CI. Bind the review
  and verification results to the PR head and recheck when the head or base
  changes. Allow two automatic repair rounds for findings within scope, then
  escalate. Move the PR to **Ready for you** once its gates pass and show any
  merge-order dependency. You merge in GitHub. The coordinator observes the
  result and completes the parent run after all expected slices merge.

## Rollout and acceptance

- Add Herdr **0.9.5** from the locked Nix package set to the personal profile.
  Package the coordinator and console through Nix. Build the personal
  configuration, activate it, and verify the Herdr version and service startup.
- After the complete build, run the first live workflow in a disposable GitHub
  repository. Exercise independent and stacked slices. Block one on a question,
  restart the coordinator, and submit the answer twice. Confirm one continuation,
  intact worktrees, and no duplicate PR or tracker update.
- Verify that a stale approval cannot release a revised plan, a changed PR head
  returns to verification, failed CI holds the handoff, and manual merges in
  GitHub advance the stack. Exercise all four intake paths and confirm that
  each uses its configured project account.
- The first release uses Codex, Herdr, and GitHub on the personal Mac. Runs
  pause while the Mac is asleep or offline. Recovery resumes from persisted
  state when it returns. Inline text selection for plan comments is a follow-up.
