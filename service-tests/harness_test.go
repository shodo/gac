//go:build servicetest

// Package servicetests exercises the gac binary through its public endpoints, against a real
// PostgreSQL started by compose.yaml. Run them with `make service-test`.
package servicetests

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

const defaultAdminURL = "postgres://gac:gac@localhost:55432/gac?sslmode=disable"

// gacBinary is the path of the gac binary built once by TestMain.
var gacBinary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "gac-service-tests-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "creating build directory:", err)
		os.Exit(1)
	}
	gacBinary = filepath.Join(dir, "gac")
	build := exec.Command("go", "build", "-o", gacBinary, "github.com/shodo/gac/cmd/gac")
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "building gac:", err)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// adminURL is the connection string of a PostgreSQL role allowed to create databases.
func adminURL() string {
	if u := os.Getenv("GAC_SERVICE_TEST_DATABASE_URL"); u != "" {
		return u
	}
	return defaultAdminURL
}

// database is a PostgreSQL database dedicated to one test.
type database struct {
	name string
	url  string
}

// newDatabase creates an empty database and drops it when the test ends.
func newDatabase(t *testing.T) database {
	t.Helper()
	suffix := make([]byte, 6)
	if _, err := rand.Read(suffix); err != nil {
		t.Fatal(err)
	}
	name := "gac_test_" + hex.EncodeToString(suffix)
	adminExec(t, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize())
	t.Cleanup(func() { dropDatabase(t, name) })

	u, err := url.Parse(adminURL())
	if err != nil {
		t.Fatalf("parsing admin URL: %v", err)
	}
	u.Path = "/" + name
	return database{name: name, url: u.String()}
}

// dropDatabase drops a database, terminating the connections open on it.
func dropDatabase(t *testing.T, name string) {
	t.Helper()
	adminExec(t, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
}

func adminExec(t *testing.T, sql string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, adminURL())
	if err != nil {
		t.Fatalf("connecting to the test PostgreSQL (is `docker compose up` running?): %v", err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// query runs sql on db and returns the single integer it selects.
func queryInt(t *testing.T, db database, sql string, args ...any) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, db.url)
	if err != nil {
		t.Fatalf("connecting to %s: %v", db.name, err)
	}
	defer conn.Close(ctx)
	var n int
	if err := conn.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// execSQL runs sql on db.
func execSQL(t *testing.T, db database, sql string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, db.url)
	if err != nil {
		t.Fatalf("connecting to %s: %v", db.name, err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// freePort returns a TCP port that nothing listens on at the time of the call.
func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// syncBuffer is a bytes.Buffer safe for the concurrent writes of a running process.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// gacProcess is a running gac binary.
type gacProcess struct {
	cmd    *exec.Cmd
	port   int
	stdout syncBuffer
	stderr syncBuffer
	done   chan struct{}
	err    error // set when done is closed
}

// startGac starts gac with exactly the given environment, without waiting for it to be ready.
// The process is killed when the test ends if it is still running.
func startGac(t *testing.T, env map[string]string) *gacProcess {
	t.Helper()
	p := &gacProcess{done: make(chan struct{})}
	if port, err := strconv.Atoi(env["GAC_HTTP_PORT"]); err == nil {
		p.port = port
	}
	p.cmd = exec.Command(gacBinary)
	for k, v := range env {
		p.cmd.Env = append(p.cmd.Env, k+"="+v)
	}
	p.cmd.Stdout, p.cmd.Stderr = &p.stdout, &p.stderr
	if err := p.cmd.Start(); err != nil {
		t.Fatalf("starting gac: %v", err)
	}
	go func() {
		p.err = p.cmd.Wait()
		close(p.done)
	}()
	t.Cleanup(func() {
		select {
		case <-p.done:
		default:
			_ = p.cmd.Process.Kill()
			<-p.done
		}
		if t.Failed() {
			t.Logf("gac stderr:\n%s", p.stderr.String())
		}
	})
	return p
}

// startReadyGac starts gac on a free port against db and waits until /health/live answers.
func startReadyGac(t *testing.T, db database) *gacProcess {
	t.Helper()
	p := startGac(t, map[string]string{
		"GAC_HTTP_PORT":    strconv.Itoa(freePort(t)),
		"GAC_DATABASE_URL": db.url,
	})
	p.waitLive(t)
	return p
}

// waitLive waits up to 20 seconds for /health/live to answer 200.
func (p *gacProcess) waitLive(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-p.done:
			t.Fatalf("gac exited before becoming live: %v\nstderr:\n%s", p.err, p.stderr.String())
		default:
		}
		if status, _, err := p.tryGet("/health/live"); err == nil && status == http.StatusOK {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("gac did not become live within 20s\nstderr:\n%s", p.stderr.String())
}

// waitExit waits up to timeout for gac to exit and returns its exit code.
func (p *gacProcess) waitExit(t *testing.T, timeout time.Duration) int {
	t.Helper()
	select {
	case <-p.done:
		return p.cmd.ProcessState.ExitCode()
	case <-time.After(timeout):
		t.Fatalf("gac did not exit within %v", timeout)
		return -1
	}
}

// signal sends sig to gac.
func (p *gacProcess) signal(t *testing.T, sig syscall.Signal) {
	t.Helper()
	if err := p.cmd.Process.Signal(sig); err != nil {
		t.Fatalf("sending %v: %v", sig, err)
	}
}

// get sends GET path to gac and returns status and body.
func (p *gacProcess) get(t *testing.T, path string) (int, string) {
	t.Helper()
	status, body, err := p.tryGet(path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	return status, body
}

func (p *gacProcess) tryGet(path string) (int, string, error) {
	return getURL(fmt.Sprintf("http://127.0.0.1:%d%s", p.port, path))
}

func getURL(u string) (int, string, error) {
	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(u)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body), err
}

// accepting tells whether something accepts TCP connections on port.
func accepting(port int) bool {
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 200*time.Millisecond)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// assertNeverListensUntilExit polls port until gac exits, failing if it ever accepts a
// connection, and returns the exit code.
func (p *gacProcess) assertNeverListensUntilExit(t *testing.T, timeout time.Duration) int {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case <-p.done:
			return p.cmd.ProcessState.ExitCode()
		case <-deadline:
			t.Fatalf("gac did not exit within %v", timeout)
		default:
		}
		if p.port != 0 && accepting(p.port) {
			t.Fatalf("gac accepted connections on port %d", p.port)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
