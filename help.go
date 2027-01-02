package dstask

import (
	"fmt"
	"os"
)

// Help prints help text to stderr. It does not exit the process;
// callers (the CLI main) decide when to terminate.
func Help(cmd string) {
	var helpStr string

	showKey := false

	switch cmd {
	case CMD_NEXT, CMD_SHOW_NEXT:
		helpStr = `Usage: dstask next [filter] [--]
Usage: dstask [filter] [--]
Example: dstask +work +bug --
Example: dstask next P0 P1

Display list of non-resolved tasks in the current context, most recent last,
optional filter. It is the default command, so "next" is unnecessary.

Bypass the current context with --.

Filters: +tag -tag (a trailing * matches a prefix: '+team:*', '-name:*'; '+*' any
tag, '-*' no tag), project:x -project:x, P0..P3 (several: any of them, e.g.
P0 P1), text, and due dates:
  due:<date> due.before:<date> due.after:<date> due.on:<date>
  due.after:<date> due.before:<date>  (range, both inclusive)
  due:overdue (includes today), due:none, due:any
  due:this-week due:next-week (Monday to Sunday), due:this-month due:next-month

Colour key:
`
		showKey = true
	case CMD_ADD:
		helpStr = `Usage: dstask add [template:<id>] [task summary] [--]
Example: dstask add Fix main web page 500 error +bug P1 project:website

Add a task, returning the git commit output which contains the task ID, used
later to reference the task.

Tags, project and priority can be added anywhere within the task summary.

Add -- to ignore the current context. / can be used when adding tasks to note
any words after.

Copy an existing task with "template:<id>" or "template:<uuid>".
See "dstask help template" for more information on templates.

`
	case CMD_TEMPLATE:
		helpStr = `Usage dstask template <id> [task summary] [--]
Example: dstask template Fix main web page 500 error +bug P1 project:website
Example: dstask template 34 project:

If valid task ID is supplied, a copy of the task is created as a template. If
no ID is given, a new task template is created.

Tags, project and priority can be added anywhere within the task summary.

Add -- to ignore the current context. / can be used when adding tasks to note
any words after

Template tasks are not displayed with "show-open" or "show-next" commands.
Their intent is to act as a readily available task template for commonly used
or repeated tasks.

To create a new task from a template use the command:
"dstask add template:<id> [task summary] [--]"
The template task <id> remains unchanged, but a new task is created as a copy
with any modifications made in the task summary.

For scripts that run on multiple machines, use "template:<uuid>" with the
full UUID from the JSON output of "dstask show-templates". Numeric IDs
are local to each machine.

Github-style task lists (checklists) are recommended for templates, useful for
performing procedures. Example:

- [ ] buy bananas
- [ ] eat bananas
- [ ] make coffee

`
	case CMD_RM, CMD_REMOVE:
		helpStr = `Usage: dstask remove <id...>
Example: dstask 15 remove

Remove a task.

The task is deleted from the filesystem, and the change is committed.

`

	case CMD_LOG:
		helpStr = `Usage: dstask log [task summary] [--]
Example: dstask log Fix main web page 500 error +bug P1 project:website

Add an immediately resolved task. Syntax identical to add command.

Tags, project and priority can be added anywhere within the task summary.

Add -- to ignore the current context.

`
	case CMD_START:
		helpStr = `Usage: dstask <id...> start
Usage: dstask start [task summary] [--]
Example: dstask 15 start
Example: dstask start Fix main web page 500 error +bug P1 project:website

Mark a task as active, meaning you're currently at work on the task.

Alternatively, "start" can add a task and start it immediately with the same
syntax is the "add" command.  Tags, project and priority can be added anywhere
within the task summary.

Add -- to ignore the current context.
`
	case CMD_NOTE:
		fallthrough
	case CMD_NOTES:
		helpStr = `Usage: dstask note <id>
Usage: dstask note <id> <text>
Example task 13 note problem is faulty hardware

Edit or append text to the markdown notes attached to a particular task.
`
	case CMD_STOP:
		helpStr = `Usage: dstask <id...> stop [text]
Example: dstask 15 stop
Example: dstask 15 stop replaced some hardware

Set a task as inactive, meaning you've stopped work on the task. Optional text
may be added, which will be appended to the note.
`
	case CMD_RESOLVE:
		fallthrough
	case CMD_DONE:
		helpStr = `Usage: dstask <id...> done [closing note]
Example: dstask 15 done
Example: dstask 15 done replaced some hardware

Resolve a task. Optional text may be added, which will be appended to the note.
`
	case CMD_CONTEXT:
		helpStr = `Usage: dstask context <filter>
Example: dstask context +work -bug
Example: dstask context none

A context is a global filter, such as a project or a set of tags, that
dstask applies automatically to most commands and new tasks.

With "dstask context +work -bug", "dstask next" shows only tasks tagged
"work". The antitag "-bug" excludes tasks also tagged "bug".
"dstask add fix the webserver" automatically adds the "work" tag.

To reset to no context, run: dstask context none

Context can also be set with the environment variable DSTASK_CONTEXT. If set, 
this context string will override the context stored on disk.

Relative dates like due:this-week are resolved when the context is set, use
DSTASK_CONTEXT for a context that moves with the current date. Filters
without a single value (several priorities like P0 P1, date ranges, due:none,
due:any, wildcard tags) are not set on new tasks.
`
	case CMD_MODIFY:
		helpStr = `Usage: dstask <id...> modify <filter>
Usage: dstask modify <filter>
Example: dstask 34 modify -work +home project:workbench -project:website

Modify the attributes of the given tasks, specified by ID. If no ID is given,
the operation will be performed to all tasks in the current context subject to
confirmation.

Modifiable attributes: tags, project, priority and due date. Use due:none to
remove the due date.
`
	case CMD_EDIT:
		helpStr = `Usage: dstask <id...> edit

Edit a task in your text editor.
`
	case CMD_UNDO:
		helpStr = `Usage: dstask undo
Usage: dstask undo <n>

Undo the last <n> commits on the repository. Default is 1. Use

	dstask git log

To see commit history. For more complicated history manipulation it may be best
to revert/rebase/merge on the dstask repository itself. The dstask repository
is at ~/.dstask by default.
`
	case CMD_MIGRATE:
		helpStr = `Usage: dstask migrate

Convert all YAML tasks, including resolved tasks and templates, to Markdown
with YAML front matter in one Git commit. Requires a clean repository.
Upgrade all machines first: older versions cannot see Markdown tasks.
If you use a remote, run dstask sync before and after migrating.

From 1 August 2027, the next task command or import migrates the repository,
even offline. Undo, Git passthrough and shell completion do not trigger
migration. Run dstask migrate to switch early.
`
	case CMD_SYNC:
		helpStr = `Usage: dstask sync

Synchronise with the remote git server. Runs git pull then git push.

From 1 August 2027, sync migrates YAML repositories to Markdown between
pull and push. If migration is blocked, sync warns and continues with YAML.
In a migrated repository, sync converts incoming YAML tasks and merges
duplicate YAML and Markdown copies before pushing.

Conflicting changes to tasks are merged field by field. Fields changed
differently on both machines keep the local value and record the other in the
notes. Other conflicts abort the merge, and must be resolved manually in
~/.dstask or with the "dstask git" command.
`
	case CMD_GIT:
		helpStr = `Usage: dstask git <args...>
Example: dstask git status

Run the given git command inside ~/.dstask
`
	case CMD_SHOW_RESOLVED:
		helpStr = `Usage: dstask resolved

Show a report of last 1000 resolved tasks.
`
	case CMD_SHOW_TEMPLATES:
		helpStr = `Usage: dtask show-templates [filter] [--]

Show a report of stored template tasks with an optional filter.

Bypass the current context with --`
	case CMD_OPEN:
		helpStr = `Usage: dstask <id...> open

Open all URLs found within the task summary and notes. If you commonly have
dozens of tabs open to later action, convert them into tasks to open later with
this command.
`
	case CMD_SHOW_PROJECTS:
		helpStr = `Usage: dstask show-projects

Show a breakdown of projects with progress information
`
	case CMD_SHOW_TAGS:
		helpStr = `Usage: dstask show-tags [filter] [--]

List tags in use by non-resolved tasks, with an optional filter.

Bypass the current context with --.
`
	case CMD_SHOW_ACTIVE:
		helpStr = `Usage: dstask show-active [filter] [--]

Show tasks that have been started, with an optional filter.

Bypass the current context with --.
`
	case CMD_SHOW_PAUSED:
		helpStr = `Usage: dstask show-paused [filter] [--]

Show tasks that have been started then stopped, with an optional filter.

Bypass the current context with --.
`
	case CMD_SHOW_OPEN:
		helpStr = `Usage: dstask show-open [filter] [--]

Show all non-resolved tasks without truncation, with an optional filter.

Bypass the current context with --.
`
	case CMD_SHOW_UNORGANISED:
		helpStr = `Usage: dstask show-unorganised

Show tasks with no tags and no project. Ignores the current context.
`
	case CMD_VERSION:
		helpStr = `Usage: dstask version

Show dstask version information.
`

	case CMD_PRINT_BASH_COMPLETION,
		CMD_PRINT_ZSH_COMPLETION,
		CMD_PRINT_FISH_COMPLETION,
		CMD_PRINT_NU_COMPLETION:
		helpStr = `Usage: dstask [bash|zsh|fish|nushell]-completion

Print a shell completion script to stdout. The script can be sourced from
a user's .bashrc, .zshrc, fish.config, or nushell config.nu like so:

    source <(dstask bash-completion)
    source <(dstask zsh-completion)
    dstask fish-completion | source
    dstask nushell-completion | save -f ~/.config/nushell/completions/dstask.nu
    # then add ` + "`source ~/.config/nushell/completions/dstask.nu`" + ` to your config.nu
`
	default:
		helpStr = `Usage: dstask [id...] <cmd> [task summary/filter]

Where [task summary] is text with tags/project/priority specified. Tags are
specified with + (or - for filtering) eg: +work. The project is specified with
a project:g prefix eg: project:dstask -- no quotes. Priorities run from P3
(low), P2 (default) to P1 (high) and P0 (critical). Text can also be specified
for a substring search of description and notes.

Cmd and IDs can be swapped, multiple IDs can be specified for batch
operations.

run "dstask help <cmd>" for command specific help.

Add -- to ignore the current context. / can be used when adding tasks to note
any words after.

Available commands:

next                : Show most important tasks (priority, creation date -- truncated and default)
add                 : Add a task
template            : Add a task template
log                 : Log a task (already resolved)
start               : Change task status to active
note                : Append to or edit note for a task
stop                : Change task status to pending
done                : Resolve a task
context             : Set global context for task list and new tasks (use "none" to set no context)
modify              : Change task attributes specified on command line
edit                : Edit task with text editor
undo                : Undo last n commits
sync                : Pull then push to git repository, automatic merge commit.
migrate             : Convert YAML tasks to Markdown.
open                : Open all URLs found in summary/annotations
git                 : Pass a command to git in the repository. Used for push/pull.
remove              : Remove a task (use to remove tasks added by mistake)
show-projects       : List projects with completion status
show-tags           : List tags in use
show-active         : Show tasks that have been started
show-paused         : Show tasks that have been started then stopped
show-open           : Show all non-resolved tasks (without truncation)
show-resolved       : Show resolved tasks
show-templates      : Show task templates
show-unorganised    : Show untagged tasks with no projects (global context)
bash-completion     : Print bash completion script to stdout
fish-completion     : Print fish completion script to stdout
zsh-completion      : Print zsh completion script to stdout
nushell-completion  : Print nushell completion script to stdout
help                : Get help on any command or show this message
version             : Show dstask version information

Colour Key:
`

		showKey = true
	}

	fmt.Fprint(os.Stderr, helpStr)

	if showKey {
		colourPrintln(0, FG_PRIORITY_CRITICAL, BG_DEFAULT_2, "Critical priority")
		colourPrintln(0, FG_PRIORITY_HIGH, BG_DEFAULT_2, "High priority")
		colourPrintln(0, FG_DEFAULT, BG_DEFAULT_1, "Normal priority")
		colourPrintln(0, FG_PRIORITY_LOW, BG_DEFAULT_2, "Low priority")
		colourPrintln(0, FG_ACTIVE, BG_ACTIVE, "Active")
		colourPrintln(0, FG_DEFAULT, BG_PAUSED, "Paused")
	}
}

func colourPrintln(mode, fg, bg int, line string) {
	line = FixStr(line, 25)
	fmt.Fprintf(os.Stderr, "\033[%d;38;5;%d;48;5;%dm%s\033[0m\n", mode, fg, bg, line)
}
