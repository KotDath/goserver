package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

type LocalLLMManager struct {
	mutex        sync.Mutex
	cmd          *exec.Cmd
	done         chan error
	currentModel string
}

func NewLocalLLMManager() *LocalLLMManager {
	return &LocalLLMManager{}
}

func (m *LocalLLMManager) EnsureRunning(ctx context.Context, spec LocalModelSpec) error {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	if m.cmd != nil && m.cmd.Process != nil && m.currentModel == spec.ID {
		return nil
	}
	if err := m.stopLocked(); err != nil {
		return err
	}

	serverPath, err := resolveLlamaServerPath()
	if err != nil {
		return err
	}
	modelPath, err := resolveLocalModelPath(spec)
	if err != nil {
		return err
	}

	cmd := exec.Command(serverPath,
		"--host", "127.0.0.1",
		"--port", localLLMPort,
		"-m", modelPath,
		"-c", "4096",
		"--threads", "4",
		"--parallel", "1",
		"--cache-ram", "0",
	)
	cmd.Stdout = log.Writer()
	cmd.Stderr = log.Writer()
	cmd.Env = append(os.Environ(), "LD_LIBRARY_PATH="+runtimeLibraryPath())

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start llama-server: %w", err)
	}
	m.cmd = cmd
	m.done = make(chan error, 1)
	done := m.done
	m.currentModel = spec.ID

	go func() {
		err := cmd.Wait()
		done <- err
		if err != nil {
			log.Println("llama-server exited:", err)
		}
		m.mutex.Lock()
		if m.cmd == cmd {
			m.cmd = nil
			m.currentModel = ""
		}
		m.mutex.Unlock()
	}()

	if err := waitForLocalServer(ctx); err != nil {
		_ = m.stopLocked()
		return err
	}
	return nil
}

func (m *LocalLLMManager) Stop() {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	if err := m.stopLocked(); err != nil {
		log.Println("stop llama-server:", err)
	}
}

func (m *LocalLLMManager) CurrentModel() string {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	return m.currentModel
}

func (m *LocalLLMManager) stopLocked() error {
	if m.cmd == nil || m.cmd.Process == nil {
		m.cmd = nil
		m.currentModel = ""
		return nil
	}
	err := m.cmd.Process.Signal(os.Interrupt)
	select {
	case <-time.After(3 * time.Second):
		err = m.cmd.Process.Kill()
	case <-m.done:
	}
	m.cmd = nil
	m.done = nil
	m.currentModel = ""
	return err
}

func resolveLlamaServerPath() (string, error) {
	candidates := []string{}
	if env := os.Getenv("LLAMA_SERVER_PATH"); env != "" {
		candidates = append(candidates, env)
	}
	candidates = append(candidates,
		"/usr/libexec/ru.kotdath.goserver/llama-server",
		filepath.Join(filepath.Dir(os.Args[0]), "llama-server"),
		filepath.Join(filepath.Dir(os.Args[0]), "../libexec/ru.kotdath.goserver/llama-server"),
	)
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("llama-server not found; checked %v", candidates)
}

func resolveLocalModelPath(spec LocalModelSpec) (string, error) {
	candidates := []string{}
	if env := os.Getenv("LOCAL_MODELS_DIR"); env != "" {
		candidates = append(candidates, filepath.Join(env, spec.Filename))
	}
	candidates = append(candidates,
		filepath.Join("/usr/share/ru.kotdath.goserver/models", spec.Filename),
		filepath.Join(filepath.Dir(os.Args[0]), "../share/ru.kotdath.goserver/models", spec.Filename),
		filepath.Join("models", spec.Filename),
	)
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("local model %s not found; checked %v", spec.ID, candidates)
}

func runtimeLibraryPath() string {
	if env := os.Getenv("LOCAL_LLM_LIBRARY_PATH"); env != "" {
		if current := os.Getenv("LD_LIBRARY_PATH"); current != "" {
			return env + string(os.PathListSeparator) + current
		}
		return env
	}
	if current := os.Getenv("LD_LIBRARY_PATH"); current != "" {
		return "/usr/share/ru.kotdath.goserver/lib" + string(os.PathListSeparator) + current
	}
	return "/usr/share/ru.kotdath.goserver/lib"
}

func waitForLocalServer(ctx context.Context) error {
	deadlineCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	url := "http://127.0.0.1:" + localLLMPort + "/health"
	for {
		select {
		case <-deadlineCtx.Done():
			return fmt.Errorf("llama-server startup timeout")
		case <-ticker.C:
			req, _ := http.NewRequestWithContext(deadlineCtx, http.MethodGet, url, nil)
			resp, err := http.DefaultClient.Do(req)
			if err == nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				if resp.StatusCode >= 200 && resp.StatusCode < 500 {
					return nil
				}
			}
		}
	}
}
