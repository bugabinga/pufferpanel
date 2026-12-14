package connections

import (
	"net"
	"strings"
)

// consoleHostPort renders a console host and port as a dial address, mirroring
// nodeHostPort in services: net.JoinHostPort brackets IPv6 literals, and hosts
// stored already bracketed pass through instead of being wrapped twice.
func consoleHostPort(host, port string) string {
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		return host + ":" + port
	}
	return net.JoinHostPort(host, port)
}

// resolveConsoleTCPAddr resolves a configured console host and port for
// dialing. It deliberately does not build the address from net.ParseIP, which
// maps any hostname or bracketed literal to a nil IP, so DialTCP would target
// the unspecified address (localhost) instead of the configured host.
func resolveConsoleTCPAddr(ip, port string) (*net.TCPAddr, error) {
	return net.ResolveTCPAddr("tcp", consoleHostPort(ip, port))
}
