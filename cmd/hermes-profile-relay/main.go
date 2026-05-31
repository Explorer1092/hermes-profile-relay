package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/Explorer1092/hermes-profile-relay/internal/relay"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	flags := flag.NewFlagSet("hermes-profile-relay", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	configPath := flags.String("config", relay.DefaultConfigPath, "path to profile relay YAML config")
	pidFile := flags.String("pid-file", "", "path to pid file")
	supervise := flags.Bool("supervise", false, "start profile commands before serving")
	if err := flags.Parse(args); err != nil {
		return err
	}

	command := "start"
	if flags.NArg() > 0 {
		command = flags.Arg(0)
	}

	switch command {
	case "start":
		return runStart(*configPath, *pidFile, *supervise)
	case "status":
		return runStatus(*configPath)
	case "stop":
		return relay.StopPID(*pidFile)
	case "help", "-h", "--help":
		flags.Usage()
		return nil
	default:
		return fmt.Errorf("unknown command %q", command)
	}
}

func runStart(configPath, pidFile string, supervise bool) error {
	cfg, err := relay.LoadConfig(configPath)
	if err != nil {
		return err
	}
	if err := relay.WritePIDFile(pidFile, os.Getpid()); err != nil {
		return err
	}
	defer relay.RemovePIDFile(pidFile)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	supervisor, err := relay.StartSupervisor(ctx, cfg, supervise)
	if err != nil {
		return err
	}
	return relay.ListenAndServe(ctx, cfg, supervisor)
}

func runStatus(configPath string) error {
	cfg, err := relay.LoadConfig(configPath)
	if err != nil {
		return err
	}
	return relay.WriteStatusJSON(cfg, os.Stdout)
}
