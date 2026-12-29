package botmanager

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	mu      sync.Mutex
	cmd     *exec.Cmd
	doneCh  chan struct{}
	running bool
	stopped bool // true when Stop() was called — suppresses termination error
	lastErr string
)

// tailBuffer captures the last N bytes written (thread-safe) and forwards lines to log.
type tailBuffer struct {
	mu  sync.Mutex
	max int
	buf bytes.Buffer
}

func (tb *tailBuffer) Write(p []byte) (int, error) {
	tb.mu.Lock()
	defer tb.mu.Unlock()

	if tb.max > 0 {
		if len(p) >= tb.max {
			tb.buf.Reset()
			tb.buf.Write(p[len(p)-tb.max:])
		} else {
			if tb.buf.Len()+len(p) > tb.max {
				excess := tb.buf.Len() + len(p) - tb.max
				tb.buf.Next(excess)
			}
			tb.buf.Write(p)
		}
	}

	for _, line := range strings.Split(strings.TrimRight(string(p), "\r\n"), "\n") {
		if line != "" {
			log.Printf("[bot] %s", line)
		}
	}
	return len(p), nil
}

func (tb *tailBuffer) LastLine() string {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	lines := strings.Split(strings.TrimSpace(tb.buf.String()), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return ""
}

func pythonBin(botDir string) string {
	if custom := strings.TrimSpace(os.Getenv("BOT_PYTHON")); custom != "" {
		return custom
	}
	var venvPy string
	if runtime.GOOS == "windows" {
		venvPy = filepath.Join(botDir, ".venv", "Scripts", "python.exe")
	} else {
		venvPy = filepath.Join(botDir, ".venv", "bin", "python")
	}
	if _, err := os.Stat(venvPy); err == nil {
		return venvPy
	}
	if runtime.GOOS == "windows" {
		return "python"
	}
	return "python3"
}

// Start launches the aiogram bot as a subprocess.
func Start(botDir, botToken, adminIDs, panelURL, secretKey string) error {
	mu.Lock()
	defer mu.Unlock()

	if running {
		return fmt.Errorf("bot is already running")
	}
	if strings.TrimSpace(botToken) == "" {
		return fmt.Errorf("bot token is not configured")
	}

	mainPy := filepath.Join(botDir, "main.py")
	if _, err := os.Stat(mainPy); err != nil {
		lastErr = fmt.Sprintf("bot entrypoint not found: %s", mainPy)
		return fmt.Errorf("failed to start bot: %s", lastErr)
	}

	proc := exec.Command(pythonBin(botDir), mainPy)
	proc.Dir = botDir
	proc.Env = append(os.Environ(),
		"PYTHONUNBUFFERED=1",
		"BOT_BOT_TOKEN="+botToken,
		"BOT_PANEL_URL="+panelURL,
		"BOT_PANEL_SECRET="+secretKey,
		"BOT_ADMIN_IDS="+adminIDs,
	)

	stderrBuf := &tailBuffer{max: 4096}
	proc.Stdout = &tailBuffer{max: 1024}
	proc.Stderr = stderrBuf

	if err := proc.Start(); err != nil {
		lastErr = err.Error()
		return fmt.Errorf("failed to start bot: %w", err)
	}

	ch := make(chan struct{})
	cmd = proc
	doneCh = ch
	running = true
	stopped = false
	lastErr = ""
	log.Printf("Telegram bot started (PID %d)", proc.Process.Pid)

	go func(p *exec.Cmd, done chan struct{}, stderr *tailBuffer) {
		defer close(done)
		err := p.Wait()

		mu.Lock()
		defer mu.Unlock()
		// Guard against a stale goroutine overwriting state of a newer process.
		if cmd != p {
			return
		}
		running = false
		cmd = nil
		doneCh = nil
		if err != nil && !stopped {
			detail := stderr.LastLine()
			if detail != "" {
				lastErr = fmt.Sprintf("%v: %s", err, detail)
			} else {
				lastErr = err.Error()
			}
			log.Printf("Telegram bot exited unexpectedly: %s", lastErr)
		} else if !stopped {
			log.Printf("Telegram bot exited normally")
		}
	}(proc, ch, stderrBuf)

	return nil
}

func Stop() error {
	mu.Lock()
	if !running || cmd == nil || cmd.Process == nil {
		running = false
		cmd = nil
		doneCh = nil
		mu.Unlock()
		return nil
	}

	proc := cmd
	ch := doneCh
	stopped = true
	mu.Unlock()

	// Try graceful SIGTERM first on Unix; fall back to SIGKILL after 3s.
	if runtime.GOOS != "windows" {
		_ = proc.Process.Signal(syscall.SIGTERM)
		select {
		case <-ch:
		case <-time.After(3 * time.Second):
			_ = proc.Process.Kill()
			<-ch
		}
	} else {
		_ = proc.Process.Kill()
		<-ch
	}

	mu.Lock()
	if cmd == proc {
		running = false
		cmd = nil
		doneCh = nil
	}
	lastErr = ""
	mu.Unlock()

	log.Printf("Telegram bot stopped")
	return nil
}

func Status() (bool, string) {
	mu.Lock()
	defer mu.Unlock()
	return running, lastErr
}
