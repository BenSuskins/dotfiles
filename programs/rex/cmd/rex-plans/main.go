// Command rex-plans is the hook that takes plans from Claude Code, and keeps
// them and their comments for the Plans blocks.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/planreview"
)

func main() {
	var request planreview.Request
	hook := flag.Bool("hook", false, "run as the hook of Claude Code for ExitPlanMode")
	install := flag.String("install-hook", "", "add the hook, run by this program, to the user's Claude Code settings")
	remove := flag.Bool("remove-hook", false, "take the hook out of the user's Claude Code settings")
	flag.StringVar(&request.Kind, "json", "list", "what to do: list, find, show, add, edit, delete, resolve, send, approve, session or brief")
	flag.StringVar(&request.Session, "session", "", "the Claude Code session that wrote the plan")
	flag.IntVar(&request.Version, "version", 0, "the version that the person looks at, for add, send and approve")
	flag.IntVar(&request.Line, "line", 0, "the line of the plan, for --json=add")
	flag.IntVar(&request.ID, "id", 0, "the comment, for edit, delete and resolve")
	flag.StringVar(&request.Text, "text", "", "the comment, or the message for --json=send")
	flag.StringVar(&request.Claude, "claude", "claude", "Claude Code program, for --json=session")
	flag.String("folder", "", "ignored. The blocks send it with every brief")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	var err error
	if *hook {
		err = planreview.Hook(ctx, os.Stdin, os.Stdout, os.Getenv("REX_BLOCK"))
	} else if *install != "" || *remove {
		var path string
		if path, err = planreview.SettingsPath(); err == nil {
			err = planreview.InstallHook(path, *install)
		}
	} else {
		err = planreview.WriteJSON(ctx, os.Stdout, request)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
