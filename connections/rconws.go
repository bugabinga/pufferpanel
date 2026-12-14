package connections

import (
	"errors"
	"io"
	"net/url"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pufferpanel/pufferpanel/v3/logging"
)

// rconwsURL builds the websocket URL for a console connection. The password is
// a path segment and must be escaped: raw interpolation truncates it at '?' or
// '#', and spaces or percent signs produce a URL the dialer cannot use.
func rconwsURL(ip, port, password string) string {
	return "ws://" + consoleHostPort(ip, port) + "/" + url.PathEscape(password)
}

type RCONWSConnection struct {
	io.WriteCloser
	IP        string
	Port      string
	Password  string
	Reconnect bool
	//Environment      pufferpanel.Environment
	connection       *websocket.Conn
	ready            bool
	identifier       int
	identifierLocker sync.Mutex
}

type rconwsMessage struct {
	Message    string `json:"Message"`
	Identifier int    `json:"Identifier"`
	Stacktrace string `json:"Stacktrace"`
}

func (tc *RCONWSConnection) Write(p []byte) (n int, err error) {
	if !tc.ready {
		time.Sleep(1 * time.Second)
		if !tc.ready {
			return 0, errors.New("rconws not available")
		}
	}
	if tc.connection != nil {
		tc.identifierLocker.Lock()
		defer tc.identifierLocker.Unlock()
		tc.identifier++
		return len(p), tc.connection.WriteJSON(&rconwsMessage{
			Message:    string(p),
			Identifier: tc.identifier,
		})
	}
	return 0, errors.New("rconws not available")
}

func (tc *RCONWSConnection) Start() {
	tc.Reconnect = true
	if tc.IP == "" {
		tc.IP = "127.0.0.1"
	}

	go tc.reconnector()
}

func (tc *RCONWSConnection) Close() error {
	tc.Reconnect = false
	if tc.connection == nil {
		return nil
	}
	return tc.connection.Close()
}

func (tc *RCONWSConnection) reconnector() {
	init := true
	for tc.Reconnect {
		tc.ready = false
		if !init {
			time.Sleep(5 * time.Second)
		} else {
			init = false
		}

		conn, _, err := websocket.DefaultDialer.Dial(rconwsURL(tc.IP, tc.Port, tc.Password), nil)
		if err != nil {
			logging.Debug.Printf("Error waiting for RCON WS socket: %s", err.Error())
			continue
		}

		tc.connection = conn
		tc.ready = true
		listening := true
		for listening {
			var data []byte
			//var msg rconwsMessage
			_, data, err = conn.ReadMessage()
			if err != nil {
				listening = false
			} else if len(data) > 0 {
				//err = json.Unmarshal(data, &msg)
				//if err == nil {
				//	tc.Environment.DisplayToConsole(false, "[RCON] %s", msg.Message)
				//}
			}
		}
	}
}
