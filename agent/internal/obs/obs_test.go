package obs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// fakeOBS implements just enough of obs-websocket v5 for the client.
type fakeOBS struct {
	password string
	mu       sync.Mutex
	active   bool
	settings map[string]any
	scene    string
	world    *sceneWorld // scene requests, when set
}

func (f *fakeOBS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"obswebsocket.json"}})
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx := r.Context()
	const salt, challenge = "salt", "challenge"
	hello := map[string]any{"rpcVersion": 1}
	if f.password != "" {
		hello["authentication"] = map[string]string{"salt": salt, "challenge": challenge}
	}
	_ = wsjson.Write(ctx, c, message{Op: opHello, D: mustJSON(hello)})

	var m message
	if wsjson.Read(ctx, c, &m) != nil || m.Op != opIdentify {
		return
	}
	var id struct {
		Authentication string `json:"authentication"`
	}
	_ = json.Unmarshal(m.D, &id)
	if f.password != "" && id.Authentication != AuthString(f.password, salt, challenge) {
		c.Close(4009, "Authentication failed")
		return
	}
	_ = wsjson.Write(ctx, c, message{Op: opIdentified, D: mustJSON(map[string]int{"negotiatedRpcVersion": 1})})

	for {
		if wsjson.Read(ctx, c, &m) != nil {
			return
		}
		var req struct {
			RequestType string         `json:"requestType"`
			RequestID   string         `json:"requestId"`
			RequestData map[string]any `json:"requestData"`
		}
		_ = json.Unmarshal(m.D, &req)
		ok, data := true, map[string]any{}
		f.mu.Lock()
		switch req.RequestType {
		case "GetVersion":
			data = map[string]any{"obsVersion": "31.0.0", "obsWebSocketVersion": "5.5.0"}
		case "GetStreamStatus":
			data = map[string]any{"outputActive": f.active}
		case "StartStream":
			f.active = true
		case "StopStream":
			f.active = false
		case "SetStreamServiceSettings":
			f.settings = req.RequestData
		case "SetCurrentProgramScene":
			f.scene, _ = req.RequestData["sceneName"].(string)
		default:
			ok = false
		}
		code := map[bool]int{true: 100, false: 204}[ok]
		if !ok && f.world != nil {
			data, code = f.world.handle(req.RequestType, req.RequestData)
			ok = code == 100
		}
		f.mu.Unlock()
		resp := map[string]any{
			"requestType": req.RequestType, "requestId": req.RequestID,
			"requestStatus": map[string]any{"result": ok, "code": code},
			"responseData":  data,
		}
		_ = wsjson.Write(ctx, c, message{Op: opRequestResponse, D: mustJSON(resp)})
	}
}

func start(t *testing.T, f *fakeOBS) string {
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

func TestClientFlow(t *testing.T) {
	f := &fakeOBS{password: "hunter2"}
	c := New(start(t, f), "hunter2")
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	st, err := c.Status(ctx)
	if err != nil || st.OBSVersion != "31.0.0" || st.Streaming {
		t.Fatalf("status %+v, %v", st, err)
	}
	if err := c.ConfigureWHIP(ctx, "http://mtx:8889/p/whip", ""); err != nil {
		t.Fatal(err)
	}
	if err := c.SetScene(ctx, "Spectateur"); err != nil {
		t.Fatal(err)
	}
	if err := c.StartStream(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.WaitStreaming(ctx, true); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.settings["streamServiceType"] != "whip_custom" || f.scene != "Spectateur" {
		t.Fatalf("settings %v scene %q", f.settings, f.scene)
	}
	ss := f.settings["streamServiceSettings"].(map[string]any)
	if ss["server"] != "http://mtx:8889/p/whip" {
		t.Fatalf("server %v", ss["server"])
	}
}

func TestBadPassword(t *testing.T) {
	c := New(start(t, &fakeOBS{password: "right"}), "wrong")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.Status(ctx); err == nil || !strings.Contains(err.Error(), "refusé") {
		t.Fatalf("got %v", err)
	}
}

func TestUnknownRequest(t *testing.T) {
	c := New(start(t, &fakeOBS{}), "")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Request(ctx, "Nope", nil, nil); err == nil {
		t.Fatal("expected error")
	}
}
