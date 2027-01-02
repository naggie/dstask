# Dstask database format

The database is a Git repository, by default `~/.dstask/`. Set
`DSTASK_GIT_REPO` to use another directory. A task's directory is its status
and its filename is its UUID4. The numeric ID used at the command line is
local and can be reused when a task is resolved. Most commands skip the
`resolved/` directory so a long task history does not slow them down.

## Switching to Markdown

When dstask creates a repository, it commits `.dstask-version` with the
value `2` and stores tasks as `<uuid>.md`. Cloning an existing repository
keeps its format. A repository without the marker uses `<uuid>.yml` for
new tasks until it migrates or pulls a migration from another machine.

**Upgrade dstask and dstask-import on every machine before migrating.**
Older versions cannot see Markdown tasks. If you delete a task on an older
client while another machine migrates it, the task may reappear after sync.
If you still want to delete it, remove it again on an upgraded client.

Move important YAML comments into the notes first: rewriting YAML does not
preserve comments, quoting or key order.

From **1 August 2027** (local time), the next task command or import migrates
the repository, even if you only list tasks. `dstask undo`, `dstask git` and
shell completion do not trigger migration.

Migration works offline whether or not you have a remote. If `dstask sync` is
the first command, it migrates after pulling and before pushing. Otherwise,
share the migration commit the next time you sync or push.

Migration converts all tasks, including resolved tasks and templates, and
records the format marker in one Git commit. Support for `.yml` task files
is scheduled to end in **February 2028**. Markdown files will still use YAML
front matter.

### Migrating early

1. Commit or stash outstanding edits. If you use a remote, run `dstask sync`
   on each machine to share the latest changes.
2. Run `dstask migrate` on one machine. The repository must be clean.
3. If you use a remote, run `dstask sync` there, then on the other machines.

## Editing a Markdown task

A version 2 task such as `pending/7b1db70c-7282-4e49-94f2-8514ba02d318.md`
has YAML metadata between two `---` lines, followed immediately by the note:

```markdown
---
summary: Fix the thing
tags: [infra]
priority: P2
created: 2026-01-02T10:00:00Z
---
# Thing to fix

- [ ] First step
- [ ] Second step
```

In `dstask edit`, the summary cannot be blank. Removing `created` keeps
the original creation date. To clear an optional field such as `project`
or `due`, remove its line.

Markdown tasks with unrecognised front matter keys remain visible, but
dstask won't rewrite them.

## If migration is blocked

If you have uncommitted changes or a task contains unrecognised YAML fields,
automatic migration warns and continues with YAML. An explicit `dstask migrate`
reports an error instead. No tasks are converted until the whole migration
succeeds.

Check `dstask git status`. Commit or stash outstanding edits and move any
information from unrecognised fields into the notes before removing those
fields. Ordinary YAML edits can discard them. Commit your fixes, then retry
`dstask migrate` or let the next automatic migration run.

## Incoming YAML and recovery

If `.dstask-version` was deleted by mistake, restore it from Git or run
`dstask migrate` from a clean checkout. Until the marker is restored, dstask
warns when it finds Markdown tasks and continues reading both formats.

In a **migrated repository**, `dstask sync` converts incoming YAML tasks in
a separate commit before pushing. If this fails, sync stops before the push.
Fix any reported files, commit or stash outstanding changes and retry the sync.

If an older client pushes a YAML copy of a migrated task, dstask shows the
Markdown copy and refuses edits to that task until you run `dstask sync`.
Sync merges both copies and keeps the Markdown file. Check the notes for
conflicting edits. `dstask migrate` only removes identical copies.
