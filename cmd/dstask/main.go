package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/naggie/dstask"
	"github.com/naggie/dstask/completions"
)

// exitFail reports err to stderr in red and exits with status 1. It is the
// CLI entry point's counterpart to the error returns used throughout the
// dstask library package, which must never exit the process itself (so the
// package can be embedded, e.g. in a web interface).
func exitFail(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "\033[31m"+format+"\033[0m\n", a...)
	os.Exit(1)
}

func main() {
	query, err := dstask.ParseQuery(os.Args[1:]...)
	if err != nil {
		exitFail(err.Error())
	}

	// It will remain true if we handle a command that doesn't require
	// initialisation
	noInitCommand := true

	// Handle commands that don't require initialisation
	switch query.Cmd {
	case dstask.CMD_HELP:
		dstask.CommandHelp(os.Args)

	case dstask.CMD_VERSION:
		dstask.CommandVersion()

	case dstask.CMD_PRINT_BASH_COMPLETION:
		fmt.Print(completions.Bash)

	case dstask.CMD_PRINT_ZSH_COMPLETION:
		fmt.Print(completions.Zsh)

	case dstask.CMD_PRINT_FISH_COMPLETION:
		fmt.Print(completions.Fish)

	case dstask.CMD_PRINT_NU_COMPLETION:
		fmt.Print(completions.Nushell)

	default:
		noInitCommand = false
	}

	if noInitCommand {
		return
	}

	conf := dstask.NewConfig()
	if err := dstask.EnsureRepoExists(conf.Repo); err != nil {
		exitFail(err.Error())
	}
	switch query.Cmd {
	case dstask.CMD_SYNC, dstask.CMD_MIGRATE:
		// Sync migrates after pulling; explicit migration reports errors itself.
	case dstask.CMD_UNDO, dstask.CMD_GIT, dstask.CMD_COMPLETIONS:
		// Don't change HEAD before undo or Git, or on tab completion.
	default:
		dstask.MigrateLocal(conf.Repo)
	}

	// Load state for getting and setting ctx
	state, err := dstask.LoadState(conf.StateFile)
	if err != nil {
		exitFail(err.Error())
	}
	ctx := state.Context

	// Check if we have a context override.
	if conf.CtxFromEnvVar != "" {
		if query.Cmd == dstask.CMD_CONTEXT && len(os.Args) >= 3 {
			exitFail("setting context not allowed while DSTASK_CONTEXT is set")
		}

		splitted := strings.Fields(conf.CtxFromEnvVar)
		ctx, err = dstask.ParseQuery(splitted...)
		if err != nil {
			exitFail(err.Error())
		}
	}

	// Check if we ignore context with the "--" token
	if query.IgnoreContext {
		ctx = dstask.Query{}
	}

	switch query.Cmd {
	// The default command
	case "", dstask.CMD_NEXT, dstask.CMD_SHOW_NEXT:
		if err := dstask.CommandNext(conf, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_SHOW_OPEN:
		if err := dstask.CommandShowOpen(conf, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_ADD:
		if err := dstask.CommandAdd(conf, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_RM, dstask.CMD_REMOVE:
		if err := dstask.CommandRemove(conf, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_TEMPLATE:
		if err := dstask.CommandTemplate(conf, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_LOG:
		if err := dstask.CommandLog(conf, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_START:
		if err := dstask.CommandStart(conf, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_STOP:
		if err := dstask.CommandStop(conf, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_DONE, dstask.CMD_RESOLVE:
		if err := dstask.CommandDone(conf, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_CONTEXT:
		if err := dstask.CommandContext(conf, state, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_MODIFY:
		if err := dstask.CommandModify(conf, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_EDIT:
		if err := dstask.CommandEdit(conf, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_NOTE, dstask.CMD_NOTES:
		if err := dstask.CommandNote(conf, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_UNDO:
		if err := dstask.CommandUndo(conf, os.Args, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_SYNC:
		if err := dstask.CommandSync(conf.Repo); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_MIGRATE:
		if len(os.Args) != 2 {
			exitFail("usage: dstask migrate")
		}
		if err := dstask.CommandMigrate(conf.Repo); err != nil {
			exitFail("%v", err)
		}

	case dstask.CMD_GIT:
		if err := dstask.RunGitCmd(conf.Repo, os.Args[2:]...); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_SHOW_ACTIVE:
		if err := dstask.CommandShowActive(conf, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_SHOW_PAUSED:
		if err := dstask.CommandShowPaused(conf, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_OPEN:
		if err := dstask.CommandOpen(conf, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_SHOW_PROJECTS:
		if err := dstask.CommandShowProjects(conf, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_SHOW_TAGS:
		if err := dstask.CommandShowTags(conf, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_SHOW_TEMPLATES:
		if err := dstask.CommandShowTemplates(conf, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_SHOW_RESOLVED:
		if err := dstask.CommandShowResolved(conf, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_SHOW_UNORGANISED:
		if err := dstask.CommandShowUnorganised(conf, ctx, query); err != nil {
			exitFail(err.Error())
		}

	case dstask.CMD_COMPLETIONS:
		completions.Completions(conf, os.Args, ctx)

	default:
		panic("this should never happen?")
	}
}
