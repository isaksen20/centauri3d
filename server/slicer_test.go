package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"centauri3d/bridge"
	"centauri3d/internal/plate"
)

func TestSlicerProfilesAreScopedToPrinter(t *testing.T) {
	var buffer bytes.Buffer
	bundle := zip.NewWriter(&buffer)
	files := map[string]string{
		"bundle_structure.json": `{"bundle_id":"example","printer_asset":{"printer/Base.json":{"bed_custom_model":"bed/0/model.stl"}}}`,
		"bed/0/model.stl":       "imported bed",
		"printer/Base.json":     `{"type":"machine","from":"user","name":"Base","inherits":"System printer","nozzle_diameter":["0.4"],"max_print_height":"200","printable_area":["0x0","256x0","256x240","0x240"]}`,
		"printer/Custom.json":   `{"type":"machine","from":"user","name":"Custom","inherits":"Base","max_print_height":"250"}`,
	}
	for name, content := range files {
		entry, err := bundle.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = entry.Write([]byte(content))
	}
	if err := bundle.Close(); err != nil {
		t.Fatal(err)
	}
	profiles, err := readSlicerProfiles("export.orca_printer", &buffer)
	if err != nil || len(profiles) != 2 {
		t.Fatalf("expected two profiles: %v", err)
	}

	dir := t.TempDir()
	s := newSlicer(context.Background(), dir)
	if s.status("printer-a").Enabled || s.importProfiles("printer-a", profiles) == nil {
		t.Fatal("slicer must start disabled")
	}
	if err := s.setEnabled(true); err != nil {
		t.Fatal(err)
	}
	if err := s.importProfiles("printer-a", profiles); err != nil {
		t.Fatal(err)
	}
	s = newSlicer(context.Background(), dir)
	if !s.status("printer-a").Enabled || len(s.status("printer-a").Profiles) != 2 ||
		len(s.status("printer-b").Profiles) != 0 {
		t.Fatal("profiles were not isolated and persisted")
	}
	bed, err := s.bed("printer-a", "Custom")
	if err != nil || len(bed.Outline) != 4 || bed.Outline[2] != [2]float64{256, 240} || string(bed.Model) != "imported bed" {
		t.Fatalf("inherited build plate = %+v, %v", bed, err)
	}
	resolved, err := resolvedProfile(s.config.Profiles["printer-a"], "machine", "Custom")
	if err != nil || !strings.Contains(string(resolved), `"inherits":"System printer"`) ||
		!strings.Contains(string(resolved), `"max_print_height":"250"`) ||
		!strings.Contains(string(resolved), `"nozzle_diameter":["0.4"]`) {
		t.Fatalf("unexpected Orca profile: %s (%v)", resolved, err)
	}
}

func TestImportOrcaArchiveWithoutPresetTypes(t *testing.T) {
	var archive bytes.Buffer
	bundle := zip.NewWriter(&archive)
	files := map[string]string{
		"Backup/printer/Printer.json":  `{"name":"Printer","from":"User","inherits":"System printer","nozzle_diameter":["0.4"]}`,
		"Backup/filament/PLA.json":     `{"name":"PLA","from":"User","inherits":"Generic PLA @System","filament_colour":["#123456"]}`,
		"Backup/process/Standard.json": `{"name":"Standard","from":"User","layer_height":"0.2"}`,
		"Backup/bundle_structure.json": `{"bundle_id":"backup"}`,
	}
	for filename, content := range files {
		entry, err := bundle.Create(filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := bundle.Close(); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"Printer": "machine", "PLA": "filament", "Standard": "process"}
	for _, filename := range []string{"Backup.zip", "Backup.orca_printer"} {
		t.Run(filename, func(t *testing.T) {
			profiles, err := readSlicerProfiles(filename, bytes.NewReader(archive.Bytes()))
			if err != nil || len(profiles) != len(want) {
				t.Fatalf("expected %d profiles, got %d: %v", len(want), len(profiles), err)
			}
			for _, profile := range profiles {
				var config struct{ Type string }
				if err := json.Unmarshal(profile.Data, &config); err != nil {
					t.Fatal(err)
				}
				if profile.Type != want[profile.Name] || config.Type != profile.Type {
					t.Errorf("profile %q has type %q in the list and %q in the Orca JSON",
						profile.Name, profile.Type, config.Type)
				}
			}
		})
	}
}

func TestOrcaEngineIntegration(t *testing.T) {
	fixtures := os.Getenv("CENTAURI3D_ORCA_TEST_FIXTURES")
	if fixtures == "" {
		t.Skip("set fixture directory with squashfs-root, Orca presets and cube.stl")
	}
	s := newSlicer(context.Background(), t.TempDir())
	s.engine = filepath.Join(fixtures, "squashfs-root", "AppRun")
	if err := s.setEnabled(true); err != nil {
		t.Fatal(err)
	}
	selections := make(map[string]string)
	var profiles []slicerProfile
	for _, kind := range []string{"machine", "process", "filament"} {
		name := kind + ".json"
		data, err := os.ReadFile(filepath.Join(fixtures, name))
		if err != nil {
			t.Fatal(err)
		}
		entries, err := readSlicerProfiles(name, bytes.NewReader(data))
		if err != nil || len(entries) != 1 {
			t.Fatalf("read %s: %v", kind, err)
		}
		// Orca GUI exports overrides as user presets so the CLI resolves
		// their system parent from Orca's installed vendor bundles.
		var values map[string]json.RawMessage
		if err := json.Unmarshal(entries[0].Data, &values); err != nil {
			t.Fatal(err)
		}
		parent := entries[0].Name
		entries[0].Name = "Centauri3D test " + kind
		values["name"], _ = json.Marshal(entries[0].Name)
		values["inherits"], _ = json.Marshal(parent)
		values["from"] = json.RawMessage(`"User"`)
		values["version"] = json.RawMessage(`"2.5.4"`)
		entries[0].Data, err = json.Marshal(values)
		if err != nil {
			t.Fatal(err)
		}
		selections[kind] = entries[0].Name
		profiles = append(profiles, entries[0])
	}
	if err := s.importProfiles("cc1", profiles); err != nil {
		t.Fatal(err)
	}
	model, err := os.Open(filepath.Join(fixtures, "cube.stl"))
	if err != nil {
		t.Fatal(err)
	}
	defer model.Close()
	if err := s.start("cc1", "cube.stl", sliceOptions{Machine: selections["machine"],
		Process: selections["process"], Filament: selections["filament"], Arrange: true}, model); err != nil {
		t.Fatal(err)
	}
	waitForSlice := func() sliceJob {
		t.Helper()
		for until := time.Now().Add(30 * time.Second); time.Now().Before(until); time.Sleep(100 * time.Millisecond) {
			job := s.status("cc1").Job
			if job.Status == "done" {
				return job
			}
			if job.Status == "failed" {
				t.Fatal(job.Error)
			}
		}
		t.Fatal("Orca timed out")
		return sliceJob{}
	}
	if job := waitForSlice(); len(job.Plates) != 1 {
		t.Fatalf("expected one sliced plate, got %v", job.Plates)
	}
	// Stretch the cube so the exported placement also verifies the selected axis.
	raw, err := os.ReadFile(filepath.Join(fixtures, "cube.stl"))
	if err != nil {
		t.Fatal(err)
	}
	asymmetric := strings.NewReplacer("vertex 10 ", "vertex 16 ", " 10\n", " 6\n").Replace(string(raw))
	if err := s.start("cc1", "placed.stl", sliceOptions{Machine: selections["machine"],
		Process: selections["process"], Filament: selections["filament"],
		Placement: &plate.Placement{X: 45, Y: 56, Rotation: plate.Point{0, 90, 0}}},
		strings.NewReader(asymmetric)); err != nil {
		t.Fatal(err)
	}
	placed := waitForSlice()
	checkPlacedGCode(t, filepath.Join(s.outputs["cc1"], "result.3mf"), placed.Plates[0])
	archive, err := os.Open(filepath.Join(s.outputs["cc1"], "result.3mf"))
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	if err := s.start("cc1", "cube.3mf", sliceOptions{Machine: selections["machine"], Embedded: true}, archive); err != nil {
		t.Fatal(err)
	}
	job := waitForSlice()
	if len(job.Plates) != 1 {
		t.Fatalf("expected one sliced 3MF plate, got %v", job.Plates)
	}
	defer os.RemoveAll(s.outputs["cc1"])
	printerFile := filepath.Join(t.TempDir(), "printers.json")
	if err := writeJSONFile(printerFile, []bridge.Device{
		{ID: "cc1", Address: "192.168.1.110", Kind: "cc1"},
		{ID: "other", Address: "192.168.1.111", Kind: "cc1"},
	}); err != nil {
		t.Fatal(err)
	}
	hub, err := bridge.NewHub(printerFile)
	if err != nil {
		t.Fatal(err)
	}
	pair := token(32)
	api := (&app{slicer: s, hub: hub, sessions: map[string]session{
		digest(pair): {Expires: time.Now().Add(time.Hour)},
	}}).routes()
	download := func(printer, authorization string) *httptest.ResponseRecorder {
		params := url.Values{"id": {printer}, "job": {job.ID}, "file": {job.Plates[0]}}
		r := httptest.NewRequest(http.MethodGet, "/v1/slicer/result?"+params.Encode(), nil)
		r.Header.Set("Authorization", authorization)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w
	}
	if got := download("cc1", ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous download returned %d", got.Code)
	}
	if got := download("other", "Bearer "+pair); got.Code != http.StatusNotFound {
		t.Fatalf("download from wrong printer returned %d", got.Code)
	}
	if got := download("cc1", "Bearer "+pair); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), "G1") {
		t.Fatalf("sliced G-code download returned %d", got.Code)
	}
}

func checkPlacedGCode(t *testing.T, result, plateFile string) {
	t.Helper()
	archive, err := zip.OpenReader(result)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	data, err := fs.ReadFile(archive, "Metadata/"+plateFile)
	if err != nil {
		t.Fatal(err)
	}
	var minX, maxX, minY, maxY, maxZ float64
	minX, minY = 1000, 1000
	model := false
	for _, line := range strings.Split(string(data), "\n") {
		if height, ok := strings.CutPrefix(line, ";Z:"); ok {
			z, _ := strconv.ParseFloat(height, 64)
			maxZ = max(maxZ, z)
		}
		if strings.HasPrefix(line, ";TYPE:") {
			model = strings.Contains(line, "Outer wall")
		}
		if !model || !strings.HasPrefix(line, "G1 ") || !strings.Contains(line, " E") {
			continue
		}
		for _, field := range strings.Fields(line) {
			if len(field) < 2 {
				continue
			}
			value, _ := strconv.ParseFloat(field[1:], 64)
			switch field[0] {
			case 'X':
				minX = min(minX, value)
				maxX = max(maxX, value)
			case 'Y':
				minY = min(minY, value)
				maxY = max(maxY, value)
			}
		}
	}
	if math.Abs((minX+maxX)/2-45) > 0.5 || math.Abs((minY+maxY)/2-56) > 0.5 ||
		math.Abs(maxX-minX-6) > 0.85 || math.Abs(maxY-minY-10) > 0.85 || math.Abs(maxZ-16) > 0.05 {
		t.Fatalf("unexpected placed G-code: X %.2f..%.2f, Y %.2f..%.2f, layer Z %.2f", minX, maxX, minY, maxY, maxZ)
	}
}
