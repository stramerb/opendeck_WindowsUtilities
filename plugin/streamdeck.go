//go:build windows

package main

import (
	"encoding/base64"
	"encoding/json"
	"log"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Stream Deck SDK v2 protocol (as implemented by OpenDeck).

type inMsg struct {
	Event   string          `json:"event"`
	Action  string          `json:"action"`
	Context string          `json:"context"`
	Device  string          `json:"device"`
	Payload json.RawMessage `json:"payload"`
}

type sdConn struct {
	mu sync.Mutex
	ws *websocket.Conn
}

func dial(port, uuid, register string) (*sdConn, error) {
	var ws *websocket.Conn
	var err error
	for i := 0; i < 20; i++ {
		ws, _, err = websocket.DefaultDialer.Dial("ws://127.0.0.1:"+port, nil)
		if err == nil {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if err != nil {
		return nil, err
	}
	c := &sdConn{ws: ws}
	return c, c.send(map[string]any{"event": register, "uuid": uuid})
}

func (c *sdConn) send(v any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	err := c.ws.WriteJSON(v)
	if err != nil {
		log.Printf("send: %v", err)
	}
	return err
}

func (c *sdConn) read(out chan<- inMsg) {
	defer close(out)
	for {
		var m inMsg
		if err := c.ws.ReadJSON(&m); err != nil {
			log.Printf("connection closed: %v", err)
			return
		}
		out <- m
	}
}

func (c *sdConn) setImage(ctx string, png []byte) {
	c.send(map[string]any{"event": "setImage", "context": ctx,
		"payload": map[string]any{"image": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png), "target": 0}})
}

func (c *sdConn) setTitle(ctx, title string) {
	c.send(map[string]any{"event": "setTitle", "context": ctx, "payload": map[string]any{"title": title, "target": 0}})
}

func (c *sdConn) showOk(ctx string)    { c.send(map[string]any{"event": "showOk", "context": ctx}) }
func (c *sdConn) showAlert(ctx string) { c.send(map[string]any{"event": "showAlert", "context": ctx}) }

func (c *sdConn) setSettings(ctx string, s map[string]any) {
	c.send(map[string]any{"event": "setSettings", "context": ctx, "payload": s})
}

func (c *sdConn) toPI(action, ctx string, payload any) {
	c.send(map[string]any{"event": "sendToPropertyInspector", "action": action, "context": ctx, "payload": payload})
}
