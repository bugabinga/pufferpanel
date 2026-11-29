package daemon

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/pufferpanel/pufferpanel/v3"
	"github.com/pufferpanel/pufferpanel/v3/servers"
)

// fixedStateEnvironment reports a fixed running state: the query handlers only
// ask whether the process runs, so nothing ever executes here.
type fixedStateEnvironment struct {
	running bool
}

func (f *fixedStateEnvironment) ExecuteAsyncImpl(*pufferpanel.Environment, pufferpanel.ExecutionData) error {
	return pufferpanel.ErrProcessRunning
}

func (f *fixedStateEnvironment) KillImpl(*pufferpanel.Environment) error { return nil }

func (f *fixedStateEnvironment) GetStatsImpl(*pufferpanel.Environment) (*pufferpanel.ServerStats, error) {
	return nil, nil
}

func (f *fixedStateEnvironment) SendCodeImpl(*pufferpanel.Environment, int) error { return nil }

func (f *fixedStateEnvironment) GetUidImpl(*pufferpanel.Environment) int { return -1 }

func (f *fixedStateEnvironment) GetGidImpl(*pufferpanel.Environment) int { return -1 }

func (f *fixedStateEnvironment) IsRunningImpl(*pufferpanel.Environment) (bool, error) {
	return f.running, nil
}

// newQueryContractServer builds a server the query handlers can serve without
// a database, node, or live process; variables land in DataToMap the way
// template data does.
func newQueryContractServer(t *testing.T, queryType string, running bool, variables map[string]interface{}) *servers.Server {
	t.Helper()
	server := servers.CreateProgram()
	server.Identifier = "query-contract-test"
	server.Query = pufferpanel.MetadataType{Type: queryType}
	for k, v := range variables {
		server.Variables[k] = pufferpanel.Variable{Value: v}
	}
	server.RunningEnvironment = &pufferpanel.Environment{
		Type:           "fake",
		Wait:           &sync.Mutex{},
		ConsoleBuffer:  pufferpanel.CreateCache(),
		ConsoleTracker: pufferpanel.CreateTracker(),
		StatusTracker:  pufferpanel.CreateTracker(),
		Implementation: &fixedStateEnvironment{running: running},
	}
	return server
}

// serveQueryHandler runs one daemon query handler the way ResolveServerNode
// would hand it over: the server sits in the "program" context key, and the
// status is flushed to the recorder the way the engine does after a request,
// because a bare handler only records it in the gin writer.
func serveQueryHandler(t *testing.T, handler gin.HandlerFunc, server *servers.Server) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/servers/query-contract-test/query", nil)
	c.Set("program", server)
	handler(c)
	c.Writer.WriteHeaderNow()
	return recorder
}

// TestCanQueryServerStatusCodes pins the HEAD half of the query contract:
// 202 means the server speaks a query protocol, 204 means it does not. The
// frontend gates polling on exactly status 202 (ServerApi.canQuery), so a
// drift to 200 would silently remove player counts from every server page.
func TestCanQueryServerStatusCodes(t *testing.T) {
	tests := map[string]struct {
		queryType string
		want      int
	}{
		"minecraft": {queryType: "minecraft", want: http.StatusAccepted},
		"generic":   {queryType: "generic", want: http.StatusNoContent},
		"unset":     {queryType: "", want: http.StatusNoContent},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			server := newQueryContractServer(t, tt.queryType, true, nil)
			recorder := serveQueryHandler(t, canQueryServer, server)
			if recorder.Code != tt.want {
				t.Fatalf("canQueryServer() status = %d, want %d", recorder.Code, tt.want)
			}
		})
	}
}

// TestQueryServerNoContentPaths pins the GET half: 204 with no body when the
// process is down or the address is missing, which keeps the frontend poller
// quiet instead of erroring while a server page is open.
func TestQueryServerNoContentPaths(t *testing.T) {
	tests := map[string]struct {
		running   bool
		variables map[string]interface{}
	}{
		"process not running":     {running: false},
		"running without ip":      {running: true},
		"running with ip no port": {running: true, variables: map[string]interface{}{"ip": "127.0.0.1"}},
		"running with zero port":  {running: true, variables: map[string]interface{}{"ip": "127.0.0.1", "port": 0}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			server := newQueryContractServer(t, "minecraft", tt.running, tt.variables)
			recorder := serveQueryHandler(t, queryServer, server)
			if recorder.Code != http.StatusNoContent {
				t.Fatalf("queryServer() status = %d, want %d", recorder.Code, http.StatusNoContent)
			}
			if recorder.Body.Len() != 0 {
				t.Fatalf("queryServer() wrote a body: %q", recorder.Body.String())
			}
		})
	}
}
