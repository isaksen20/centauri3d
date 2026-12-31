package bridge

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestCC1ReleasesSessionForPrinterWebAndSlicer(t *testing.T) {
	var sockets atomic.Int32
	disconnected := make(chan error, 3)
	upgrader := websocket.Upgrader{}
	firmware := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n := sockets.Add(1); n > 2 {
			sockets.Add(-1)
			http.Error(w, "Too many clients", http.StatusServiceUnavailable)
			return
		}
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			sockets.Add(-1)
			return
		}
		defer ws.Close()
		defer func() {
			sockets.Add(-1)
			disconnected <- err
		}()
		for {
			var packet Object
			if err = ws.ReadJSON(&packet); err != nil {
				return
			}
			data := obj(packet["Data"])
			if err = ws.WriteJSON(Object{
				"Topic": "sdcp/response/test",
				"Data":  Object{"Data": Object{"Ack": 0}, "RequestID": data["RequestID"]},
			}); err != nil {
				return
			}
			if err = ws.WriteJSON(Object{
				"Topic": "sdcp/status/test", "Status": Object{"CurrentStatus": []int{0}},
			}); err != nil {
				return
			}
		}
	}))
	defer firmware.Close()
	address := "ws" + strings.TrimPrefix(firmware.URL, "http")
	connect := func() *websocket.Conn {
		t.Helper()
		conn, response, err := websocket.DefaultDialer.Dial(address, nil)
		if err != nil {
			if response != nil {
				response.Body.Close()
			}
			t.Fatalf("printer could not accept its next client: %v", err)
		}
		return conn
	}
	nativeWeb := connect()
	defer nativeWeb.Close()

	hub, _ := NewHub("")
	cc1 := &Printer{
		Device:       Device{ID: "cc1", Kind: "cc1", Address: "192.168.1.2"},
		sdcp:         &sdcpClient{ws: connect()},
		ccAttributes: Object{}, ccAttributesAt: time.Now(),
	}
	cc1.sdcp.identity.Data.MainboardID = "test"
	hub.printers[cc1.ID] = cc1
	defer cc1.close()
	state, err := hub.Call("status", cc1.ID, nil)
	if err != nil || state.(Object)["state"] != "idle" || cc1.sdcp != nil {
		t.Fatalf("status should report idle and release the socket: %v, %v", state, err)
	}
	select {
	case err := <-disconnected:
		if !websocket.IsCloseError(err, websocket.CloseNormalClosure) {
			t.Fatalf("connection was not closed gracefully: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Centauri3D still held the firmware's remaining session")
	}
	slicer := connect()
	defer slicer.Close()
}
