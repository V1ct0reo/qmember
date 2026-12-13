package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The test binary doubles as the qmember binary: started with
// QMEMBER_TEST_MAIN=1 it runs main's run(). That gives the tests real,
// separate qmember processes (split planes, cold start, fail-closed exits)
// without building anything else.
func TestMain(m *testing.M) {
	if os.Getenv("QMEMBER_TEST_MAIN") == "1" {
		os.Exit(run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}

// runCLI runs a subcommand in-process, with empty standard input.
func runCLI(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	return runCLIStdin(t, "", args...)
}

// runCLIStdin runs a subcommand in-process with the given standard input.
func runCLIStdin(t *testing.T, stdin string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var o, e bytes.Buffer
	code = run(context.Background(), args, strings.NewReader(stdin), &o, &e)
	return o.String(), e.String(), code
}

type proc struct {
	t      *testing.T
	cmd    *exec.Cmd
	mu     sync.Mutex
	stderr bytes.Buffer
	addrs  map[string]string // plane → first bound address
	ready  chan struct{}
	done   chan struct{}
	exit   int
}

var listeningRe = regexp.MustCompile(`msg=listening plane=(\w+) addr=(\S+)`)

// startQmember starts `qmember <args>` as a child process.
func startQmember(t *testing.T, wantPlanes []string, args ...string) *proc {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "QMEMBER_TEST_MAIN=1")
	pipe, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	p := &proc{t: t, cmd: cmd, addrs: map[string]string{}, ready: make(chan struct{}), done: make(chan struct{})}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		sc := bufio.NewScanner(pipe)
		signalled := false
		for sc.Scan() {
			line := sc.Text()
			p.mu.Lock()
			p.stderr.WriteString(line + "\n")
			if m := listeningRe.FindStringSubmatch(line); m != nil {
				if _, ok := p.addrs[m[1]]; !ok {
					p.addrs[m[1]] = m[2]
				}
			}
			all := true
			for _, pl := range wantPlanes {
				if _, ok := p.addrs[pl]; !ok {
					all = false
				}
			}
			p.mu.Unlock()
			if all && !signalled && len(wantPlanes) > 0 {
				close(p.ready)
				signalled = true
			}
		}
		io.Copy(io.Discard, pipe)
		err := cmd.Wait()
		p.exit = 0
		if ee, ok := err.(*exec.ExitError); ok {
			p.exit = ee.ExitCode()
		} else if err != nil {
			p.exit = -1
		}
		close(p.done)
	}()
	t.Cleanup(func() { p.stop() })
	return p
}

func (p *proc) waitReady() {
	p.t.Helper()
	select {
	case <-p.ready:
	case <-p.done:
		p.t.Fatalf("qmember exited (%d) before listening:\n%s", p.exit, p.log())
	case <-time.After(30 * time.Second):
		p.t.Fatalf("qmember did not start listening:\n%s", p.log())
	}
}

func (p *proc) waitExit() int {
	p.t.Helper()
	select {
	case <-p.done:
		return p.exit
	case <-time.After(30 * time.Second):
		p.t.Fatalf("qmember did not exit:\n%s", p.log())
		return -1
	}
}

func (p *proc) addr(plane string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.addrs[plane]
}

func (p *proc) log() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stderr.String()
}

// stop sends SIGTERM and waits; a process that won't stop is killed.
func (p *proc) stop() {
	select {
	case <-p.done:
		return
	default:
	}
	p.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-p.done:
	case <-time.After(15 * time.Second):
		p.cmd.Process.Kill()
		<-p.done
	}
}

func httpGet(t *testing.T, url string, hdr ...string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, b
}

var createdRe = regexp.MustCompile(`(?m)^(created|exists \(same SHA-256\)) (\d{8}-[0-9A-Z]{13})$`)

// noReserve gives a data root a config with min_free_gb = 0, unless it has a
// config already, so the import tests don't depend on how much disk the
// machine (or a CI runner) has free. The guard itself is tested in
// internal/dataroot and internal/ingest.
func noReserve(t *testing.T, data string) {
	t.Helper()
	cfg := filepath.Join(data, "config", "config.toml")
	if _, err := os.Stat(cfg); err == nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(cfg), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("min_free_gb = 0\n"), 0o640); err != nil {
		t.Fatal(err)
	}
}

// importClip runs `qmember import` in-process and returns the new slug.
func importClip(t *testing.T, data, clip string, extra ...string) string {
	t.Helper()
	noReserve(t, data)
	args := append([]string{"import", clip, "--data", data}, extra...)
	out, errOut, code := runCLI(t, args...)
	if code != 0 {
		t.Fatalf("import exited %d:\n%s%s", code, out, errOut)
	}
	m := createdRe.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("import output has no slug:\n%s", out)
	}
	return m[2]
}

func mustContain(t *testing.T, haystack, needle string) {
	t.Helper()
	if !strings.Contains(haystack, needle) {
		t.Fatalf("missing %q in:\n%s", needle, haystack)
	}
}

func url(addr, path string) string { return fmt.Sprintf("http://%s%s", addr, path) }
