//go:build servicetest

// Package servicetests exercises gac from outside, as a Docker image: each test starts its own gac
// containers against the PostgreSQL run by compose.yaml, talks to them over HTTP, and reads their
// exit code, logs and signal handling through the docker CLI. Run them with `make service-test`.
package servicetests

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	defaultImage    = "gac:service-test"
	defaultAdminURL = "postgres://gac:gac@localhost:55432/gac?sslmode=disable"

	// network is the compose network gac containers join; PostgreSQL is "postgres" on it.
	network = "gac-service-tests"
	// postgresInNetwork is how gac containers reach PostgreSQL.
	postgresInNetwork = "postgres:5432"
	// testLabel marks the containers started by the tests, so leftovers can be removed.
	testLabel = "gac-service-test=true"
)

// image is the gac image under test.
var image string

func TestMain(m *testing.M) {
	image = os.Getenv("GAC_SERVICE_TEST_IMAGE")
	if image == "" {
		image = defaultImage
	}
	if out, err := exec.Command("docker", "image", "inspect", "--format", "{{.Id}}", image).CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "image %s not found (%v: %s); run the service tests with `make service-test`, which builds it\n",
			image, err, strings.TrimSpace(string(out)))
		os.Exit(1)
	}
	os.Exit(m.Run())
}

// docker runs the docker CLI and returns its trimmed stdout.
func docker(ctx context.Context, args ...string) (string, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("docker %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// adminURL is the connection string, from the test process, of a role allowed to create databases.
func adminURL() string {
	if u := os.Getenv("GAC_SERVICE_TEST_DATABASE_URL"); u != "" {
		return u
	}
	return defaultAdminURL
}

// database is a PostgreSQL database dedicated to one test.
type database struct {
	name string
	// url reaches the database from the test process.
	url string
	// containerURL reaches the database from a gac container on the compose network.
	containerURL string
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
	local := u.String()
	u.Host = postgresInNetwork
	return database{name: name, url: local, containerURL: u.String()}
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

// queryInt runs sql on db and returns the single integer it selects. Use it only for effects that
// no business endpoint exposes.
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

// execSQL runs sql with bound arguments on db, to set up state outside the business endpoints.
func execSQL(t *testing.T, db database, sql string, args ...any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, db.url)
	if err != nil {
		t.Fatalf("connecting to %s: %v", db.name, err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// insertResource stores a resource directly in db, since no business endpoint creates resources.
func insertResource(t *testing.T, db database, tenant, resourceType, id string) {
	t.Helper()
	execSQL(t, db,
		"INSERT INTO resources (urn_tenant, urn_type, urn_id) VALUES ($1, $2, $3)",
		tenant, resourceType, id)
}

// createResource creates a resource through the create endpoint and fails the test unless gac
// answers 201.
func createResource(t *testing.T, c *gacContainer, tenant, resourceType, id string) {
	t.Helper()
	body := fmt.Sprintf(`{"tenant":%q,"type":%q,"id":%q}`, tenant, resourceType, id)
	status, _, responseBody := c.send(t, http.MethodPost, "/api/v1/resources", body)
	if status != http.StatusCreated {
		t.Fatalf("creating resource %s/%s/%s: status = %d, want 201 (body %s)",
			tenant, resourceType, id, status, responseBody)
	}
}

// gacContainer is a gac container started from the image under test.
type gacContainer struct {
	id string
	// containerPort is the port gac is expected to listen on inside the container.
	containerPort int
	// exited is closed when the container stops; exitCode is set before.
	exited   chan struct{}
	exitCode int
	waitErr  error
}

// env is the environment of a gac container. A key with an empty value is passed as set but
// empty; a missing key is not passed at all.
type env map[string]string

// startGac starts a gac container with exactly the given environment, publishing containerPort on
// a random loopback port, without waiting for gac to be ready. The container is removed when the
// test ends; if the test failed, its logs are reported first.
func startGac(t *testing.T, vars env, containerPort int) *gacContainer {
	t.Helper()
	c, err := runGac(vars, containerPort)
	if err != nil {
		t.Fatal(err)
	}
	cleanupGac(t, c)
	return c
}

// runGac starts a gac container. It does not touch t, so it can run in any goroutine; the caller
// must pass the container to cleanupGac.
func runGac(vars env, containerPort int) (*gacContainer, error) {
	args := []string{
		"run", "-d",
		"--network", network,
		"--label", testLabel,
		"-p", fmt.Sprintf("127.0.0.1::%d", containerPort),
	}
	for k, v := range vars {
		args = append(args, "-e", k+"="+v)
	}
	args = append(args, image)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	id, err := docker(ctx, args...)
	if err != nil {
		return nil, fmt.Errorf("starting gac: %w", err)
	}
	c := &gacContainer{id: id, containerPort: containerPort, exited: make(chan struct{})}
	go c.wait()
	return c, nil
}

// cleanupGac removes the container when the test ends, reporting its logs if the test failed.
func cleanupGac(t *testing.T, c *gacContainer) {
	t.Helper()
	t.Cleanup(func() {
		if t.Failed() {
			stdout, stderr := c.logs(t)
			t.Logf("gac container %.12s stdout:\n%s\nstderr:\n%s", c.id, stdout, stderr)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := docker(ctx, "rm", "-f", c.id); err != nil {
			t.Logf("removing gac container: %v", err)
		}
	})
}

// wait records the container's exit code once it stops.
func (c *gacContainer) wait() {
	defer close(c.exited)
	out, err := docker(context.Background(), "wait", c.id)
	if err != nil {
		c.waitErr = err
		c.exitCode = -1
		return
	}
	c.exitCode, c.waitErr = strconv.Atoi(out)
}

// startReadyGac starts gac against db on the default container port and waits until
// /health/live answers.
func startReadyGac(t *testing.T, db database) *gacContainer {
	t.Helper()
	c := startGac(t, env{"GAC_DATABASE_URL": db.containerURL}, 8080)
	c.waitLive(t)
	return c
}

// hostPort returns the loopback port the container's port is published on. It fails while the
// container is not running, when Docker has no mapping for it.
func (c *gacContainer) hostPort() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := docker(ctx, "port", c.id, fmt.Sprintf("%d/tcp", c.containerPort))
	if err != nil {
		return "", err
	}
	first, _, _ := strings.Cut(out, "\n")
	i := strings.LastIndex(first, ":")
	if i < 0 {
		return "", fmt.Errorf("unexpected docker port output %q", out)
	}
	return first[i+1:], nil
}

// running tells whether the container has not exited yet.
func (c *gacContainer) running() bool {
	select {
	case <-c.exited:
		return false
	default:
		return true
	}
}

// waitLive waits up to 20 seconds for /health/live to answer 200.
func (c *gacContainer) waitLive(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if !c.running() {
			_, stderr := c.logs(t)
			t.Fatalf("gac exited with code %d before becoming live\nstderr:\n%s", c.exitCode, stderr)
		}
		if status, _, err := c.tryGet("/health/live"); err == nil && status == http.StatusOK {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("gac did not become live within 20s")
}

// waitExit waits up to timeout for the container to exit and returns its exit code.
func (c *gacContainer) waitExit(t *testing.T, timeout time.Duration) int {
	t.Helper()
	select {
	case <-c.exited:
		if c.waitErr != nil {
			t.Fatalf("waiting for gac: %v", c.waitErr)
		}
		return c.exitCode
	case <-time.After(timeout):
		t.Fatalf("gac did not exit within %v", timeout)
		return -1
	}
}

// assertNoHTTPUntilExit polls the published port until the container exits, failing if gac ever
// answers an HTTP request, and returns the exit code. It checks HTTP rather than TCP because
// Docker's port proxy accepts connections even when nothing listens in the container.
func (c *gacContainer) assertNoHTTPUntilExit(t *testing.T, timeout time.Duration) int {
	t.Helper()
	deadline := time.After(timeout)
	for c.running() {
		select {
		case <-deadline:
			t.Fatalf("gac did not exit within %v", timeout)
		default:
		}
		if status, _, err := c.tryGet("/health/live"); err == nil {
			t.Fatalf("gac answered HTTP %d although its startup must fail", status)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if c.waitErr != nil {
		t.Fatalf("waiting for gac: %v", c.waitErr)
	}
	return c.exitCode
}

// stop sends SIGTERM through `docker stop` (SIGKILL after 15s) and returns how long it took.
func (c *gacContainer) stop(t *testing.T) time.Duration {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	start := time.Now()
	if _, err := docker(ctx, "stop", "--time", "15", c.id); err != nil {
		t.Fatalf("stopping gac: %v", err)
	}
	return time.Since(start)
}

// logs returns what gac wrote to stdout and stderr.
func (c *gacContainer) logs(t *testing.T) (stdout, stderr string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var out, errOut bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", "logs", c.id)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		t.Errorf("docker logs: %v", err)
	}
	return out.String(), errOut.String()
}

// get sends GET path to gac and returns status and body.
func (c *gacContainer) get(t *testing.T, path string) (int, string) {
	t.Helper()
	status, body, err := c.tryGet(path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	return status, body
}

// do sends a request with method and path to gac and returns status, headers and body.
func (c *gacContainer) do(t *testing.T, method, path string) (int, http.Header, string) {
	t.Helper()
	return c.send(t, method, path, "")
}

// send sends a request with method, path and body to gac and returns status, headers and body.
func (c *gacContainer) send(t *testing.T, method, path, body string) (int, http.Header, string) {
	t.Helper()
	port, err := c.hostPort()
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	req, err := http.NewRequest(method, "http://127.0.0.1:"+port+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading %s %s response: %v", method, path, err)
	}
	return resp.StatusCode, resp.Header, string(responseBody)
}

func (c *gacContainer) tryGet(path string) (int, string, error) {
	port, err := c.hostPort()
	if err != nil {
		return 0, "", err
	}
	return getURL("http://127.0.0.1:" + port + path)
}

func getURL(u string) (int, string, error) {
	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(u)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, "", err
	}
	return resp.StatusCode, string(body), nil
}
