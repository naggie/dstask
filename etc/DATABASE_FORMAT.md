# Dstask database format

The database is a Git repository, by default `~/.dstask/`. Set
`DSTASK_GIT_REPO` to use another directory. A task's directory is its status
and its filename is its UUID4. The numeric ID used at the command line is
local and can be reused when a task is resolved. Most commands skip the
`resolved/` directory so a long task history does not slow them down.

## Switching to Markdown

New tasks use YAML (`<uuid>.yml`) until you run `dstask migrate` or pull a
migration from another machine. **Older versions cannot see Markdown tasks.**
Upgrade every machine, including any scheduled imports, before migrating.

Migration rejects unrecognised YAML fields instead of dropping them. Ordinary
YAML edits still ignore those fields. Comments, quoting and key order are not
preserved when rewriting YAML. Move important comments into the notes first.

Markdown tasks with unrecognised front matter keys remain visible, but dstask
won't rewrite them. If migration reports incompatible files, fix all listed
files, commit the changes and run `dstask migrate` again. No tasks are
converted until the entire migration succeeds.

1. Run `dstask sync` on each machine if you use a remote. Commit or stash any
   outstanding manual edits. Check `dstask git status` on the machine that
   will perform the migration.
2. Run `dstask migrate` there. This converts all tasks, including resolved
   tasks and templates, and records `2` in `.dstask-version` in a single Git
   commit. Running it again on an already converted repository does nothing.
3. Run `dstask sync` there, then on your other machines. Do not independently
   migrate the other copies.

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

## Incoming YAML and recovery

If dstask finds Markdown tasks without `.dstask-version`, it warns and
continues reading both formats. New tasks use YAML. Restore the marker from
Git if it was deleted by mistake, or run `dstask migrate` from a clean
checkout to convert any remaining YAML tasks and restore the marker.

After a repository has migrated, `dstask sync` converts incoming YAML tasks
to Markdown in a separate commit after pulling and before pushing. Reading,
editing or moving a task doesn't convert it. Without `.dstask-version`,
sync leaves YAML tasks in their original format.

If conversion fails, sync stops before pushing. Fix any reported files,
commit or stash outstanding changes, then run `dstask sync` again.

If an older client pushes a YAML copy of a migrated task, dstask shows the
Markdown copy and refuses edits to that task until you run `dstask sync`.
Sync merges both copies and keeps the Markdown file. Check the notes for
conflicting edits. `dstask migrate` only removes identical copies.
