// Package obs is a minimal obs-websocket v5 client (only the requests the agent needs).
package obs

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const (
	opHello           = 0
	opIdentify        = 1
	opIdentified      = 2
	opRequest         = 6
	opRequestResponse = 7
)

type message struct {
	Op int             `json:"op"`
	D  json.RawMessage `json:"d"`
}

type hello struct {
	RPCVersion     int `json:"rpcVersion"`
	Authentication *struct {
		Challenge string `json:"challenge"`
		Salt      string `json:"salt"`
	} `json:"authentication"`
}

type requestResponse struct {
	RequestType   string `json:"requestType"`
	RequestID     string `json:"requestId"`
	RequestStatus struct {
		Result  bool   `json:"result"`
		Code    int    `json:"code"`
		Comment string `json:"comment"`
	} `json:"requestStatus"`
	ResponseData json.RawMessage `json:"responseData"`
}

// AuthString computes the obs-websocket v5 authentication string.
func AuthString(password, salt, challenge string) string {
	h := sha256.Sum256([]byte(password + salt))
	secret := base64.StdEncoding.EncodeToString(h[:])
	h = sha256.Sum256([]byte(secret + challenge))
	return base64.StdEncoding.EncodeToString(h[:])
}

// Client keeps one connection, re-dialled on demand after any error.
// Requests are serialized (the agent issues few of them).
type Client struct {
	URL      string
	Password string

	mu   sync.Mutex
	conn *websocket.Conn
	seq  int
}

func New(url, password string) *Client { return &Client{URL: url, Password: password} }

func (c *Client) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closeLocked()
}

func (c *Client) closeLocked() {
	if c.conn != nil {
		c.conn.Close(websocket.StatusNormalClosure, "")
		c.conn = nil
	}
}

func (c *Client) dialLocked(ctx context.Context) error {
	conn, _, err := websocket.Dial(ctx, c.URL, &websocket.DialOptions{Subprotocols: []string{"obswebsocket.json"}})
	if err != nil {
		return fmt.Errorf("OBS injoignable (%s): %w", c.URL, err)
	}
	conn.SetReadLimit(1 << 20)

	var m message
	if err := wsjson.Read(ctx, conn, &m); err != nil || m.Op != opHello {
		conn.Close(websocket.StatusProtocolError, "")
		return fmt.Errorf("OBS: Hello attendu: %v", err)
	}
	var h hello
	_ = json.Unmarshal(m.D, &h)

	ident := map[string]any{"rpcVersion": 1, "eventSubscriptions": 0}
	if h.Authentication != nil {
		if c.Password == "" {
			conn.Close(websocket.StatusNormalClosure, "")
			return errors.New("OBS demande un mot de passe WebSocket (obs_password)")
		}
		ident["authentication"] = AuthString(c.Password, h.Authentication.Salt, h.Authentication.Challenge)
	}
	if err := wsjson.Write(ctx, conn, message{Op: opIdentify, D: mustJSON(ident)}); err != nil {
		conn.Close(websocket.StatusInternalError, "")
		return err
	}
	if err := wsjson.Read(ctx, conn, &m); err != nil || m.Op != opIdentified {
		// OBS closes with 4009 on bad auth.
		conn.Close(websocket.StatusNormalClosure, "")
		if websocket.CloseStatus(err) == 4009 {
			return errors.New("OBS: mot de passe WebSocket refusé")
		}
		return fmt.Errorf("OBS: identification échouée: %v", err)
	}
	c.conn = conn
	return nil
}

// Request sends one request and decodes responseData into out (may be nil).
func (c *Client) Request(ctx context.Context, reqType string, data any, out any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		if err := c.dialLocked(ctx); err != nil {
			return err
		}
	}
	c.seq++
	id := strconv.Itoa(c.seq)
	if data == nil {
		data = struct{}{}
	}
	req := map[string]any{"requestType": reqType, "requestId": id, "requestData": data}
	if err := wsjson.Write(ctx, c.conn, message{Op: opRequest, D: mustJSON(req)}); err != nil {
		c.closeLocked()
		return fmt.Errorf("OBS: %w", err)
	}
	for {
		var m message
		if err := wsjson.Read(ctx, c.conn, &m); err != nil {
			c.closeLocked()
			return fmt.Errorf("OBS: %w", err)
		}
		if m.Op != opRequestResponse {
			continue // events, if any
		}
		var r requestResponse
		if err := json.Unmarshal(m.D, &r); err != nil {
			return err
		}
		if r.RequestID != id {
			continue
		}
		if !r.RequestStatus.Result {
			return &RequestError{Type: reqType, Code: r.RequestStatus.Code, Comment: r.RequestStatus.Comment}
		}
		if out != nil && len(r.ResponseData) > 0 {
			return json.Unmarshal(r.ResponseData, out)
		}
		return nil
	}
}

type Status struct {
	OBSVersion       string `json:"obs_version"`
	WebSocketVersion string `json:"websocket_version"`
	Streaming        bool   `json:"streaming"`
	Reconnecting     bool   `json:"reconnecting"`
	Timecode         string `json:"timecode,omitempty"`
}

func (c *Client) Status(ctx context.Context) (Status, error) {
	var v struct {
		OBSVersion          string `json:"obsVersion"`
		OBSWebSocketVersion string `json:"obsWebSocketVersion"`
	}
	if err := c.Request(ctx, "GetVersion", nil, &v); err != nil {
		return Status{}, err
	}
	var s struct {
		OutputActive       bool   `json:"outputActive"`
		OutputReconnecting bool   `json:"outputReconnecting"`
		OutputTimecode     string `json:"outputTimecode"`
	}
	if err := c.Request(ctx, "GetStreamStatus", nil, &s); err != nil {
		return Status{}, err
	}
	return Status{
		OBSVersion: v.OBSVersion, WebSocketVersion: v.OBSWebSocketVersion,
		Streaming: s.OutputActive, Reconnecting: s.OutputReconnecting, Timecode: s.OutputTimecode,
	}, nil
}

// ConfigureWHIP points OBS's stream output at a WHIP endpoint (OBS ≥ 30).
func (c *Client) ConfigureWHIP(ctx context.Context, server, bearer string) error {
	return c.Request(ctx, "SetStreamServiceSettings", map[string]any{
		"streamServiceType":     "whip_custom",
		"streamServiceSettings": map[string]any{"server": server, "bearer_token": bearer},
	}, nil)
}

func (c *Client) SetScene(ctx context.Context, name string) error {
	return c.Request(ctx, "SetCurrentProgramScene", map[string]any{"sceneName": name}, nil)
}

func (c *Client) StartStream(ctx context.Context) error {
	return c.Request(ctx, "StartStream", nil, nil)
}
func (c *Client) StopStream(ctx context.Context) error { return c.Request(ctx, "StopStream", nil, nil) }

// WaitStreaming polls until the output is active or ctx expires.
func (c *Client) WaitStreaming(ctx context.Context, want bool) error {
	for {
		st, err := c.Status(ctx)
		if err == nil && st.Streaming == want {
			return nil
		}
		select {
		case <-ctx.Done():
			if err != nil {
				return err
			}
			return fmt.Errorf("OBS: le stream n'est pas passé à %v", want)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
