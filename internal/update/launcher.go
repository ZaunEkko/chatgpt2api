package update

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const RestartCode = 42

// The parent owns the active version pointer. A staged binary becomes active
// only after it has opened the database and successfully bound the HTTP port.
func (m *Manager) Supervise(ctx context.Context) error {
	base, err := os.Executable()
	if err != nil {
		return err
	}
	active := Release{Version: m.Current}
	if saved, err := m.read("active"); err == nil && m.IsNewer(saved.Version) && m.verify(saved) == nil {
		active = saved
	}
	next := active
	for {
		path := base
		if next.Digest != "" {
			path = m.binary(next)
		}
		ready, err := launch(ctx, path, next.Version, func() error {
			if next == active {
				return nil
			}
			if err := m.save("active", next); err != nil {
				return err
			}
			active = next
			os.Remove(filepath.Join(m.Dir, "pending.json"))
			return nil
		})
		if ctx.Err() != nil {
			return nil
		}
		if !ready && next != active {
			log.Printf("更新启动失败，恢复 %s: %v", active.Version, err)
			// A failed candidate should not be offered for restart again.
			if err := os.Remove(filepath.Join(m.Dir, "pending.json")); err != nil && !os.IsNotExist(err) {
				log.Printf("移除失败的更新记录: %v", err)
			}
			next = active
			continue
		}
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != RestartCode {
			return err
		}
		pending, err := m.read("pending")
		m.Current = active.Version
		if err != nil || !m.IsNewer(pending.Version) || m.verify(pending) != nil {
			log.Print("待更新文件不可用，重新启动当前版本")
			next = active
			continue
		}
		next = pending
	}
}

func launch(ctx context.Context, path, version string, activate func() error) (bool, error) {
	dir, err := os.MkdirTemp("", "chatgpt2api-ready-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir)
	ready := filepath.Join(dir, "ready")
	cmd := exec.Command(path, "serve")
	cmd.Env = append(os.Environ(), "CHATGPT2API_READY_FILE="+ready, "CHATGPT2API_EXPECTED_VERSION="+version)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return false, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	deadline := time.NewTimer(60 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	started := false
	for {
		select {
		case err := <-done:
			if !started && err == nil {
				err = errors.New("服务未就绪即退出")
			}
			return started, err
		case <-ctx.Done():
			if err := cmd.Process.Signal(os.Interrupt); err != nil {
				cmd.Process.Kill()
			}
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				cmd.Process.Kill()
				<-done
			}
			return started, nil
		case <-deadline.C:
			cmd.Process.Kill()
			<-done
			return false, errors.New("等待新版启动超时")
		case <-tick.C:
			data, err := os.ReadFile(ready)
			if err != nil || len(data) == 0 {
				continue
			}
			if string(data) != version {
				err = fmt.Errorf("发布版本和程序版本不一致")
			} else {
				err = activate()
			}
			if err != nil {
				cmd.Process.Kill()
				<-done
				return false, err
			}
			started = true
			tick.Stop()
			deadline.Stop()
		}
	}
}
