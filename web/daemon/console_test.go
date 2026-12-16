package daemon

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/pufferpanel/pufferpanel/v3"
	"github.com/pufferpanel/pufferpanel/v3/servers"
	"github.com/pufferpanel/pufferpanel/v3/utils"
)

// consoleCapEnvironment reports a running process without starting one, so
// postConsole can be exercised without a real game process.
type consoleCapEnvironment struct{}

func (f *consoleCapEnvironment) ExecuteAsyncImpl(environment *pufferpanel.Environment, steps pufferpanel.ExecutionData) error {
	return nil
}

func (f *consoleCapEnvironment) KillImpl(*pufferpanel.Environment) error { return nil }

func (f *consoleCapEnvironment) GetStatsImpl(*pufferpanel.Environment) (*pufferpanel.ServerStats, error) {
	return nil, nil
}

func (f *consoleCapEnvironment) SendCodeImpl(*pufferpanel.Environment, int) error { return nil }

func (f *consoleCapEnvironment) GetUidImpl(*pufferpanel.Environment) int { return -1 }

func (f *consoleCapEnvironment) GetGidImpl(*pufferpanel.Environment) int { return -1 }

func (f *consoleCapEnvironment) IsRunningImpl(*pufferpanel.Environment) (bool, error) {
	return true, nil
}

// recordingConsole captures everything ExecuteInMainProcess writes.
type recordingConsole struct {
	mu       sync.Mutex
	commands []string
}

func (c *recordingConsole) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.commands = append(c.commands, string(p))
	return len(p), nil
}

func (c *recordingConsole) Close() error { return nil }

func (c *recordingConsole) Start() {}

func (c *recordingConsole) written() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.commands
}

func runPostConsole(t *testing.T, body []byte) (*httptest.ResponseRecorder, *recordingConsole) {
	t.Helper()

	console := &recordingConsole{}
	server := servers.CreateProgram()
	server.Identifier = "console-cap-test"
	server.RunningEnvironment = &pufferpanel.Environment{
		Type:           "fake",
		Wait:           &sync.Mutex{},
		ConsoleBuffer:  pufferpanel.CreateCache(),
		ConsoleTracker: pufferpanel.CreateTracker(),
		StatusTracker:  pufferpanel.CreateTracker(),
		Implementation: &consoleCapEnvironment{},
		Console:        console,
	}

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/servers/console-cap-test/console", bytes.NewReader(body))
	c.Set("program", server)

	postConsole(c)
	//the engine flushes deferred status writes after handlers, so do the same here
	c.Writer.WriteHeaderNow()
	return recorder, console
}

func TestPostConsoleRejectsOversizedBody(t *testing.T) {
	oversized := bytes.Repeat([]byte("a"), utils.Data1MB+1)

	recorder, console := runPostConsole(t, oversized)

	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d, body = %s", recorder.Code, http.StatusRequestEntityTooLarge, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), pufferpanel.ErrConsoleCommandTooLarge.Code) {
		t.Fatalf("response body = %s, want error code %s", recorder.Body.String(), pufferpanel.ErrConsoleCommandTooLarge.Code)
	}
	if written := console.written(); len(written) != 0 {
		t.Fatalf("oversized command reached the server console: %d write(s)", len(written))
	}
}

func TestPostConsoleAcceptsBodyAtCap(t *testing.T) {
	command := strings.Repeat("a", utils.Data1MB)

	recorder, console := runPostConsole(t, []byte(command))

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d, body = %s", recorder.Code, http.StatusNoContent, recorder.Body.String())
	}
	written := console.written()
	if len(written) != 1 {
		t.Fatalf("console writes = %d, want 1", len(written))
	}
	//the full command plus its newline must survive the cap without truncation
	if len(written[0]) != utils.Data1MB+1 {
		t.Fatalf("command length = %d, want %d", len(written[0]), utils.Data1MB+1)
	}
}
