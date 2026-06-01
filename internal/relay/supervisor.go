package relay

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

type Supervisor struct {
	processes []*exec.Cmd
	mu        sync.Mutex
	stopping  bool
	errCh     chan error
}

func StartSupervisor(ctx context.Context, cfg Config, enabled bool) (*Supervisor, error) {
	supervisor := &Supervisor{errCh: make(chan error, 1)}
	if !enabled {
		return supervisor, nil
	}
	for _, profile := range cfg.Profiles {
		if !profile.IsEnabled() || len(profile.Command) == 0 {
			continue
		}
		cmd := exec.CommandContext(ctx, profile.Command[0], profile.Command[1:]...)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.Env = os.Environ()
		if err := cmd.Start(); err != nil {
			_ = supervisor.Stop()
			return nil, fmt.Errorf("start profile %q command %q: %w", profile.Name, strings.Join(profile.Command, " "), err)
		}
		supervisor.processes = append(supervisor.processes, cmd)
		go supervisor.wait(profile.Name, cmd)
	}
	return supervisor, nil
}

func (s *Supervisor) wait(profileName string, cmd *exec.Cmd) {
	err := cmd.Wait()
	s.mu.Lock()
	stopping := s.stopping
	s.mu.Unlock()
	if stopping {
		return
	}
	if err == nil {
		err = fmt.Errorf("profile %q command exited unexpectedly", profileName)
	} else {
		err = fmt.Errorf("profile %q command exited unexpectedly: %w", profileName, err)
	}
	select {
	case s.errCh <- err:
	default:
	}
}

func (s *Supervisor) Done() <-chan error {
	if s == nil || s.errCh == nil {
		return nil
	}
	return s.errCh
}

func (s *Supervisor) Stop() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	s.stopping = true
	processes := append([]*exec.Cmd(nil), s.processes...)
	s.processes = nil
	s.mu.Unlock()

	var errs []error
	for _, cmd := range processes {
		if cmd.Process == nil {
			continue
		}
		if err := cmd.Process.Signal(os.Interrupt); err != nil && !errors.Is(err, os.ErrProcessDone) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func DefaultPIDFile() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".hermes", "profile-relay.pid"), nil
}

func WritePIDFile(path string, pid int) error {
	if path == "" {
		var err error
		path, err = DefaultPIDFile()
		if err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(strconv.Itoa(pid)+"\n"), 0o600)
}

func ReadPIDFile(path string) (int, error) {
	if path == "" {
		var err error
		path, err = DefaultPIDFile()
		if err != nil {
			return 0, err
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return 0, fmt.Errorf("invalid pid file %s: %w", path, err)
	}
	return pid, nil
}

func RemovePIDFile(path string) error {
	if path == "" {
		var err error
		path, err = DefaultPIDFile()
		if err != nil {
			return err
		}
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func StopPID(path string) error {
	pid, err := ReadPIDFile(path)
	if err != nil {
		return err
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	if err := process.Signal(os.Interrupt); err != nil {
		return err
	}
	return RemovePIDFile(path)
}
