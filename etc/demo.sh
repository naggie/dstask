#!/bin/bash
# Scripted dstask demo, recorded with asciinema as etc/demo.cast.
#
# Regenerate the recording with:
#
#     make demo
#
# or play the committed recording with:
#
#     asciinema play etc/demo.cast
#
# The script runs against a throwaway DSTASK_GIT_REPO in a temp
# directory (removed on exit) and never touches ~/.dstask. Set
# DEMO_PAUSE=0 to run it as fast as possible (e.g. as a smoke test)
# and DSTASK_BIN to the dstask binary to use (default: ./dstask if
# present, otherwise dstask on PATH).
set -eu

pause() {
    sleep "${DEMO_PAUSE:-1.0}"
}

say() {
    printf '\033[1m# %s\033[0m\n' "$*"
    pause
}

# Print the command the way a user would type it, then run it.
run() {
    printf '\n$ dstask'
    if [ "$#" -gt 0 ]; then
        printf ' %q' "$@"
    fi
    printf '\n'
    "$DSTASK_BIN" "$@"
    pause
}

if [ -n "${DSTASK_BIN:-}" ]; then
    :
elif [ -x ./dstask ]; then
    DSTASK_BIN=./dstask
elif command -v dstask >/dev/null 2>&1; then
    DSTASK_BIN=dstask
else
    echo "demo.sh: no dstask binary found, build one first:" >&2
    echo "  go build -o dstask ./cmd/dstask" >&2
    exit 1
fi
export DSTASK_BIN

export TERM="${TERM:-xterm-256color}"
if [ "$TERM" = "dumb" ]; then
    TERM=xterm-256color
    export TERM
fi
# dstask passes "git log" through git, whose pager would block the demo.
export GIT_PAGER=cat
export PAGER=cat
unset DSTASK_CONTEXT

# Isolated demo repository (setup is not part of the demo).
DSTASK_GIT_REPO=$(mktemp -d "${TMPDIR:-/tmp}/dstask-demo.XXXXXX")
export DSTASK_GIT_REPO
trap 'rm -rf "$DSTASK_GIT_REPO"' EXIT
git -C "$DSTASK_GIT_REPO" init -q
git -C "$DSTASK_GIT_REPO" config user.email "you@example.com"
git -C "$DSTASK_GIT_REPO" config user.name "Demo User"

say "dstask: a single-binary, git-backed TODO manager"
say "This demo runs in a temporary repository, not ~/.dstask"

run add Fix website 500 error +bug P1 project:website
run add Write release notes +docs project:dstask
run add Buy oat milk +errand

say "next is the default command: prioritised, truncated list"
run

say "context filters the list and applies to new tasks"
run context +bug
run
run context none

run note 1 Investigated logs - likely a bad deploy
run 1 start
say "show-active lists the task you are working on"
run show-active
run 1 stop rolled back the deploy
run 1 done

say "resolved tasks are kept for review"
run show-resolved

say "every change is a git commit you can sync with dstask sync"
run git log --oneline

say "That is dstask: add, filter, start, stop, done - all in git."
