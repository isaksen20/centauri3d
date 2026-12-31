package bridge

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"testing"
)

type testTransport func(*http.Request) (*http.Response, error)

func (t testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }
func fakeLAN(t *testing.T, handler func(*http.Request) (int, string)) {
	t.Helper()
	before := lanHTTP
	lanHTTP = &http.Client{Transport: testTransport(func(r *http.Request) (*http.Response, error) {
		code, result := handler(r)
		return &http.Response{StatusCode: code, Body: io.NopCloser(bytes.NewBufferString(result)), Header: make(http.Header)}, nil
	})}
	t.Cleanup(func() { lanHTTP = before })
}
func TestMoonrakerShowsOnlyDetectedHardware(t *testing.T) {
	fakeLAN(t, func(r *http.Request) (int, string) {
		switch r.URL.Path {
		case "/server/info":
			return 200, `{"result":{"klippy_state":"ready","components":["history"]}}`
		case "/printer/objects/list":
			return 200, `{"result":{"objects":["extruder","heater_bed","print_stats","virtual_sdcard"]}}`
		case "/printer/objects/query":
			return 200, `{"result":{"status":{"extruder":{"temperature":210,"target":215},"heater_bed":{"temperature":55,"target":60},"print_stats":{"state":"printing","filename":"test.gcode"},"virtual_sdcard":{"progress":0.5}}}}`
		}
		t.Errorf("unexpected URL: %s", r.URL.Path)
		return 404, ""
	})
	p := Printer{Device: Device{Kind: "moonraker", Address: "192.168.1.2:7125"}}
	s, err := p.snapshot()
	if err != nil {
		t.Fatal(err)
	}
	caps := obj(s["caps"])
	if caps["fan"] == true || caps["canvas"] == true || caps["motion"] == true || caps["camera"] == true {
		t.Errorf("unsupported features shown: %v", caps)
	}
	if caps["history"] != true || s["state"] != "printing" || s["progress"] != 50.0 || obj(s["temps"])["Dyse"] == nil {
		t.Errorf("incorrect status: %v", s)
	}
}
func TestOctoPrintResumeUsesExplicitAction(t *testing.T) {
	resumed := false
	fakeLAN(t, func(r *http.Request) (int, string) {
		if r.Header.Get("X-Api-Key") != "octo-key" {
			t.Error("missing API key")
		}
		switch r.URL.Path {
		case "/api/settings":
			return 200, `{}`
		case "/api/printer":
			return 200, `{"temperature":{"tool0":{"actual":200,"target":200}}}`
		case "/api/job":
			if r.Method == "GET" {
				return 200, `{"state":"Paused","job":{"file":{"name":"test.gcode"}},"progress":{"completion":25}}`
			}
			b, err := io.ReadAll(r.Body)
			if err != nil {
				t.Fatal(err)
			}
			resumed = string(b) == `{"action":"resume","command":"pause"}`
			return 204, ""
		}
		t.Errorf("unexpected URL: %s", r.URL.Path)
		return 404, ""
	})
	p := Printer{Device: Device{Kind: "octoprint", Address: "192.168.1.2:5000", Key: "octo-key"}}
	if err := p.action(Object{"command": "resume"}); err != nil {
		t.Fatal(err)
	}
	if !resumed {
		t.Fatal("OctoPrint did not receive the explicit resume action")
	}
}

func TestCC1PauseReasonComesFromCurrentTask(t *testing.T) {
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			var packet Object
			if conn.ReadJSON(&packet) != nil {
				return
			}
			envelope := obj(packet["Data"])
			reply := Object{"Ack": 0}
			switch num(envelope["Cmd"]) {
			case 321:
				reply["HistoryDetailList"] = []Object{{"TaskId": "older", "ErrorStatusReason": 6}, {"TaskId": "current", "ErrorStatusReason": 3}}
			}
			conn.WriteJSON(Object{"Topic": "sdcp/response/test", "Data": Object{"Data": reply, "RequestID": envelope["RequestID"]}})
			if num(envelope["Cmd"]) == 0 {
				conn.WriteJSON(Object{"Topic": "sdcp/status/test", "Status": Object{
					"CurrentStatus": []int{1}, "PrintInfo": Object{"Status": 6, "TaskId": "current", "Progress": 52},
				}})
			}
		}
	}))
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	p := Printer{Device: Device{Kind: "cc1", Address: "192.168.1.2"}, sdcp: &sdcpClient{ws: conn}}
	p.sdcp.identity.Data.MainboardID = "test"
	p.ccAttributes, p.ccAttributesAt = Object{}, time.Now()
	status, err := p.ccStatus()
	if err != nil {
		t.Fatal(err)
	}
	if status["state"] != "paused" || status["pause_reason"] != "filament_runout" || status["job_id"] != "current" {
		t.Fatalf("missing current job pause details: %v", status)
	}
}

func TestCC1SpeedsAndMotionMatchTheWebPanel(t *testing.T) {
	packets := make(chan Object, 8)
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			var packet Object
			if conn.ReadJSON(&packet) != nil {
				return
			}
			envelope := obj(packet["Data"])
			packets <- envelope
			conn.WriteJSON(Object{"Topic": "sdcp/response/test", "Data": Object{"Data": Object{"Ack": 0}, "RequestID": envelope["RequestID"]}})
		}
	}))
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	p := Printer{Device: Device{Kind: "cc1", Address: "192.168.1.2"}, sdcp: &sdcpClient{ws: conn}}
	p.sdcp.identity.Data.MainboardID = "test"
	status := Object{"state": "printing", "caps": Object{"speed": true, "fan": true, "light": true}, "motion_axes": Object{"x": true, "y": true, "z": true},
		"fans": Object{"ModelFan": 50.0, "BoxFan": 68.0, "AuxiliaryFan": 0.0}, "light": Object{"SecondLight": 1.0, "RgbLight": []any{0.0, 0.0, 0.0}}}
	if err := p.ccAction("speed", "", status, Object{"value": 120.0}); err == nil {
		t.Fatal("intermediate speed accepted")
	}
	for _, test := range []struct {
		command    string
		code       float64
		args, want Object
	}{
		{"speed", 403, Object{"value": 160.0}, Object{"PrintSpeedPct": 160.0}},
		{"fan", 403, Object{"fan": "BoxFan", "value": 40.0}, Object{"TargetFanSpeed": Object{"ModelFan": 50.0, "BoxFan": 40.0, "AuxiliaryFan": 0.0}}},
		{"light", 403, Object{"on": false}, Object{"LightStatus": Object{"SecondLight": false, "RgbLight": []any{0.0, 0.0, 0.0}}}},
		{"move", 401, Object{"axis": "x", "value": -100.0}, Object{"Axis": "X", "Step": -100.0}},
		{"move", 401, Object{"axis": "y", "value": 0.5}, Object{"Axis": "Y", "Step": 0.5}},
		{"home", 402, Object{"axis": "z"}, Object{"Axis": "Z"}},
		{"home", 402, Object{"axis": "xyz"}, Object{"Axis": "XYZ"}},
	} {
		if err := p.ccAction(test.command, "", status, test.args); err != nil {
			t.Fatal(err)
		}
		packet := <-packets
		if packet["Cmd"] != test.code || !reflect.DeepEqual(packet["Data"], test.want) {
			t.Fatalf("%s: got %v", test.command, packet)
		}
	}
}

func TestSliceUploadRequiresIdleAndReusesExistingPlate(t *testing.T) {
	active := true
	fakeLAN(t, func(r *http.Request) (int, string) {
		switch r.URL.Path {
		case "/server/info":
			return 200, `{"result":{"klippy_state":"ready"}}`
		case "/printer/objects/list":
			return 200, `{"result":{"objects":["print_stats"]}}`
		case "/printer/objects/query":
			if active {
				return 200, `{"result":{"status":{"print_stats":{"state":"printing"}}}}`
			}
			return 200, `{"result":{"status":{"print_stats":{"state":"standby"}}}}`
		case "/server/files/list":
			if !active && r.Method == http.MethodGet {
				return 200, `{"result":[{"path":"slicer-job-plate_1.gcode","size":"3"}]}`
			}
		}
		t.Errorf("unexpected printer request %s %s", r.Method, r.URL.Path)
		return 404, ""
	})
	p := &Printer{Device: Device{Kind: "moonraker", Address: "192.168.1.2:7125"}}
	h := &Hub{printers: map[string]*Printer{"test": p}}
	const name = "slicer-job-plate_1.gcode"
	if _, err := h.UploadWhenIdle("test", name, strings.NewReader("G28")); err == nil {
		t.Fatal("upload was accepted during printing")
	}
	active = false
	if _, err := h.UploadWhenIdle("test", name, strings.NewReader("G28")); err != nil {
		t.Fatalf("existing result could not be reused: %v", err)
	}
	if _, err := h.UploadFromControl(context.Background(), "test", name, strings.NewReader("G28")); err == nil ||
		!strings.Contains(err.Error(), "finnes allerede") {
		t.Fatalf("Control accepted a duplicate with the same length: %v", err)
	}
}

func TestCC1CanvasSlotSelectionAtStart(t *testing.T) {
	starts := make(chan Object, 1)
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			var packet Object
			if conn.ReadJSON(&packet) != nil {
				return
			}
			envelope := obj(packet["Data"])
			command := num(envelope["Cmd"])
			reply := Object{"Ack": 0}
			switch command {
			case 260:
				reply["FileInfo"] = Object{"ColorMapping": []Object{{"color": "#111111"}}}
			case 324:
				reply["canvas_list"] = []Object{{"canvas_id": 0, "connected": 1,
					"tray_list": []Object{{"tray_id": 0, "status": 0}, {"tray_id": 1, "status": 1}}}}
			case 128:
				starts <- obj(envelope["Data"])
			}
			if conn.WriteJSON(Object{"Topic": "sdcp/response/test",
				"Data": Object{"Data": reply, "RequestID": envelope["RequestID"]}}) != nil {
				return
			}
			if command == 0 && conn.WriteJSON(Object{"Topic": "sdcp/status/test",
				"Status": Object{"CurrentStatus": []int{0}, "AmsConnectStatus": 1}}) != nil {
				return
			}
		}
	}))
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	printer := Printer{Device: Device{Kind: "cc1", Address: "192.168.1.2"},
		sdcp: &sdcpClient{ws: conn}}
	printer.sdcp.identity.Data.MainboardID = "test"
	printer.ccAttributes, printer.ccAttributesAt = Object{}, time.Now()
	status := Object{"state": "idle", "caps": Object{"canvas": true}, "platform": 0.0}
	selection := func(tray float64) Object { return Object{"slots": []any{[]any{0.0, tray}}} }
	if err := printer.ccAction("start", "test.gcode", status, selection(0)); err == nil {
		t.Fatal("empty CANVAS slot was accepted")
	}
	if len(starts) != 0 {
		t.Fatal("invalid slot selection sent a print command")
	}
	if err := printer.ccAction("start", "test.gcode", status, selection(1)); err != nil {
		t.Fatal(err)
	}
	data := <-starts
	mapping := arr(data["slot_map"])
	want := Object{"t": 0.0, "canvas_id": 0.0, "tray_id": 1.0}
	if len(mapping) != 1 || !reflect.DeepEqual(mapping[0], want) {
		t.Fatalf("slot map = %#v, want physical slot 2 for tool 0", mapping)
	}
}
