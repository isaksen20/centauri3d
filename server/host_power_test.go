package main

import (
	"io"
	"net"
	"path/filepath"
	"testing"
	"time"
)

func TestMaintenanceGateExcludesPrinterWork(t *testing.T) {
	var gate maintenanceGate
	if !gate.enter() || gate.arm() {
		t.Fatal("power was allowed during a printer request")
	}
	gate.leave()
	if gate.arm() {
		t.Fatal("power was allowed just after printer work")
	}
	gate.last = time.Now().Add(-4 * time.Second)
	if !gate.arm() || gate.arm() || gate.enter() {
		t.Fatal("power did not exclude new requests and duplicate power actions")
	}
	if !allowSafetyAction([]byte(`{"command":"emergency"}`)) || allowSafetyAction([]byte(`{"command":"start"}`)) {
		t.Fatal("maintenance did not preserve the safety action exception")
	}
	if allowSafetyAction([]byte(`{"command":"start","COMMAND":"cancel"}`)) {
		t.Fatal("the maintenance gate must use the same command name as the printer adapter")
	}
	gate.disarm()
	if !gate.enter() {
		t.Fatal("printer work did not reopen after cancelling maintenance")
	}
	gate.leave()
}

func TestHostPowerSocketAcknowledgement(t *testing.T) {
	for _, test := range []struct {
		name, reply string
		keep, ok    bool
	}{
		{"accepted", "OK\n", true, true},
		{"denied", "DENIED\n", false, false},
		{"lost", "", true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "power.sock")
			listener, err := net.Listen("unix", path)
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			got := make(chan string, 1)
			go func() {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				defer conn.Close()
				data, _ := io.ReadAll(conn)
				got <- string(data)
				_, _ = io.WriteString(conn, test.reply)
			}()
			keep, err := queueHostPower(t.Context(), path, "shutdown")
			if keep != test.keep || (err == nil) != test.ok {
				t.Fatalf("unexpected acknowledgement: %t, %v", keep, err)
			}
			select {
			case op := <-got:
				if op != "shutdown\n" {
					t.Fatalf("unexpected power request %q", op)
				}
			case <-time.After(time.Second):
				t.Fatal("socket received no power request")
			}
		})
	}
}
