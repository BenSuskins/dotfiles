package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"github.com/BenSuskins/dotfiles/programs/rex/internal/factory"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

const usage = `Usage: rex-factory [dashboard | serve | list | show RUN | start REPO IDEA |
                    interview RUN | approve RUN brief|plan REVISION | retry RUN]`

func run(ctx context.Context, arguments []string) error {
	if len(arguments) == 4 && arguments[0] == "agent-tool" {
		return factory.AgentTool(ctx, arguments[1], arguments[2], arguments[3], os.Stdin, os.Stdout)
	}
	root, err := factory.DefaultRoot()
	if err != nil {
		return err
	}
	command := "dashboard"
	if len(arguments) != 0 {
		command, arguments = arguments[0], arguments[1:]
	}
	client := factory.NewClient(root)
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	switch {
	case command == "dashboard" && len(arguments) == 0:
		_, err := tea.NewProgram(newDashboard(ctx, client), tea.WithContext(ctx)).Run()
		return err
	case command == "serve" && len(arguments) == 0:
		return factory.Serve(ctx, root)
	case command == "list" && len(arguments) == 0:
		runs, err := client.List(ctx)
		if err != nil {
			return err
		}
		return encoder.Encode(runs)
	case command == "show" && len(arguments) == 1:
		run, err := client.Get(ctx, arguments[0])
		if err != nil {
			return err
		}
		return encoder.Encode(run)
	case command == "start" && len(arguments) >= 2:
		run, err := client.Start(ctx, arguments[0], strings.Join(arguments[1:], " "))
		if err != nil {
			return err
		}
		fmt.Println(run.ID)
		return nil
	case command == "approve" && len(arguments) == 3:
		revision, err := strconv.Atoi(arguments[2])
		if err != nil || revision <= 0 {
			return errors.New("approval requires a positive document revision")
		}
		var kind factory.DocumentKind
		switch arguments[1] {
		case "brief":
			kind = factory.Brief
		case "plan":
			kind = factory.Plan
		default:
			return errors.New("approve a brief or a plan")
		}
		return client.Approve(ctx, arguments[0], kind, revision)
	case command == "interview" && len(arguments) == 1:
		process, err := client.Interview(ctx, arguments[0])
		if err != nil {
			return err
		}
		process.Stdin, process.Stdout, process.Stderr = os.Stdin, os.Stdout, os.Stderr
		return process.Run()
	case command == "retry" && len(arguments) == 1:
		return client.Retry(ctx, arguments[0])
	case command == "--help" || command == "-h":
		fmt.Println(usage)
		return nil
	default:
		return errors.New(usage)
	}
}
