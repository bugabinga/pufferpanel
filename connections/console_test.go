package connections

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConsoleHostPort(t *testing.T) {
	tests := []struct {
		name string
		host string
		port string
		want string
	}{
		{"ipv4", "127.0.0.1", "25575", "127.0.0.1:25575"},
		{"hostname", "gameserver.internal", "25575", "gameserver.internal:25575"},
		{"ipv6 literal", "::1", "25575", "[::1]:25575"},
		{"already bracketed host", "[::1]", "25575", "[::1]:25575"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, consoleHostPort(tt.host, tt.port))
		})
	}
}

// Regression: telnet and rconws used to build their dial target from
// net.ParseIP, which returns a nil IP for hostnames and bracketed literals,
// so DialTCP targeted the unspecified address (localhost) instead of the
// configured host.
func TestResolveConsoleTCPAddrResolvesConfiguredHost(t *testing.T) {
	for _, host := range []string{"localhost", "127.0.0.1", "::1", "[::1]"} {
		t.Run(host, func(t *testing.T) {
			addr, err := resolveConsoleTCPAddr(host, "25575")
			require.NoError(t, err)
			assert.NotNil(t, addr.IP, "host %q resolved to a nil IP, so DialTCP would dial the unspecified address instead", host)
			assert.Equal(t, 25575, addr.Port)
		})
	}
}

// Regression: rconws used to interpolate the password raw into the URL, so a
// password containing '?' or '#' was cut at that byte, spaces and percent
// signs broke the URL, and a hostname IP produced ws://:port.
func TestRconwsURL(t *testing.T) {
	tests := []struct {
		name     string
		ip       string
		port     string
		password string
		want     string
	}{
		// byte-identical to the pre-fix output for an IPv4 host and a plain
		// password, so working setups keep dialing the same URL
		{"ipv4 plain password", "127.0.0.1", "25575", "hunter2", "ws://127.0.0.1:25575/hunter2"},
		{"hostname", "localhost", "25575", "hunter2", "ws://localhost:25575/hunter2"},
		{"ipv6 literal", "::1", "25575", "hunter2", "ws://[::1]:25575/hunter2"},
		{"already bracketed host", "[::1]", "25575", "hunter2", "ws://[::1]:25575/hunter2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, rconwsURL(tt.ip, tt.port, tt.password))
		})
	}
}

func TestRconwsURLPasswordSurvivesParse(t *testing.T) {
	for _, password := range []string{"hunter2", "pass?word", "pass#word", "pass word", "50%off", "with/slash"} {
		t.Run(password, func(t *testing.T) {
			u, err := url.Parse(rconwsURL("127.0.0.1", "25575", password))
			require.NoError(t, err)
			assert.Equal(t, "127.0.0.1:25575", u.Host)
			assert.Equal(t, "/"+password, u.Path, "decoded path must carry the whole password")
			assert.Empty(t, u.RawQuery, "raw Sprintf would move everything after '?' into the query")
			assert.Empty(t, u.Fragment)
		})
	}
}
