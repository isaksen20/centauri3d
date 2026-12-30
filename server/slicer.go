package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"centauri3d/internal/plate"
)

const maxSliceModel = 96 << 20
const maxSliceOutput = 256 << 20
const recommendedRAM = 3500 // MiB reported by Linux on a nominal 4 GB device.

type slicerConfig struct {
	Enabled  bool
	Printers map[string]bool
	Profiles map[string][]slicerProfile
}

type sliceJob struct {
	Created time.Time `json:"-"`
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Status  string    `json:"status"`
	Error   string    `json:"error,omitempty"`
	Plates  []string  `json:"plates,omitempty"`
}

type slicerStatus struct {
	Enabled   bool            `json:"enabled"`
	Installed bool            `json:"installed"`
	RAM       int             `json:"ram_mib"`
	LowRAM    bool            `json:"low_ram"`
	Profiles  []slicerProfile `json:"profiles"`
	Busy      bool            `json:"busy"`
	Job       sliceJob        `json:"job"`
}

type slicerState struct {
	mu             sync.Mutex
	ctx            context.Context
	settings       string
	config         slicerConfig
	jobs           map[string]sliceJob
	outputs        map[string]string
	cancel         context.CancelFunc
	runningPrinter string
	previewSlot    chan struct{}
	ram            int
	engine         string
}

func newSlicer(ctx context.Context, data string) *slicerState {
	s := &slicerState{ctx: ctx, settings: filepath.Join(data, "slicer.json"), ram: linuxRAM(), jobs: make(map[string]sliceJob), outputs: make(map[string]string), previewSlot: make(chan struct{}, 1)}
	if err := readJSONFile(s.settings, &s.config); err != nil {
		s.config = slicerConfig{}
	}
	return s
}

func linuxRAM() int {
	data, _ := os.ReadFile("/proc/meminfo")
	for _, line := range strings.Split(string(data), "\n") {
		if fields := strings.Fields(line); len(fields) >= 2 && fields[0] == "MemTotal:" {
			kib, _ := strconv.Atoi(fields[1])
			return kib / 1024
		}
	}
	return 0
}

func orcaEngine() string {
	for _, candidate := range []string{"/opt/centauri3d-orca/AppRun", "/usr/local/bin/orca-slicer", "/usr/bin/orca-slicer"} {
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
			return candidate
		}
	}
	return ""
}

func (s *slicerState) installedEngine() string {
	if _, err := os.Stat("/usr/bin/bwrap"); err != nil {
		return ""
	}
	if s.engine != "" {
		return s.engine
	}
	return orcaEngine()
}

func (s *slicerState) status(printer string) slicerStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	status := slicerStatus{Enabled: s.config.allows(printer), Installed: s.installedEngine() != "", RAM: s.ram,
		LowRAM: s.ram > 0 && s.ram < recommendedRAM, Profiles: []slicerProfile{}, Busy: s.config.allows(printer) && s.cancel != nil}
	for _, p := range s.config.Profiles[printer] {
		status.Profiles = append(status.Profiles, slicerProfile{Name: p.Name, Type: p.Type})
	}
	status.Job = s.jobs[printer]
	return status
}

func (s *slicerState) importProfiles(printer string, profiles []slicerProfile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.config.allows(printer) {
		return errors.New("Sliceren må aktiveres i serverpanelet")
	}
	next, err := mergeProfiles(s.config.Profiles[printer], profiles)
	if err != nil {
		return err
	}
	cfg := slicerConfig{Enabled: s.config.Enabled, Printers: s.config.Printers, Profiles: make(map[string][]slicerProfile, len(s.config.Profiles)+1)}
	for printerID, profiles := range s.config.Profiles {
		cfg.Profiles[printerID] = profiles
	}
	cfg.Profiles[printer] = next
	total := 0
	for _, profiles := range cfg.Profiles {
		for _, profile := range profiles {
			total += len(profile.Data) + len(profile.BedModel)
		}
	}
	if total > 2*profileLimit {
		return errors.New("Profillageret har nådd grensen")
	}
	if err := writeJSONFile(s.settings, cfg); err != nil {
		return err
	}
	s.config = cfg
	return nil
}

func (c slicerConfig) allows(printer string) bool {
	return c.Enabled && (printer == "" || c.Printers == nil || c.Printers[printer])
}

func (s *slicerState) migratePrinters(ids []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.config.Printers != nil {
		return nil
	}
	selected := make(map[string]bool)
	if s.config.Enabled {
		for _, id := range ids {
			selected[id] = true
		}
	}
	return s.saveSelectionLocked(s.config.Enabled, selected)
}

func (s *slicerState) setEnabled(enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveSelectionLocked(enabled, s.config.Printers)
}

func (s *slicerState) setSelection(enabled bool, printers map[string]bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveSelectionLocked(enabled, printers)
}

func (s *slicerState) saveSelectionLocked(enabled bool, printers map[string]bool) error {
	next := s.config
	next.Enabled, next.Printers = enabled, printers
	if err := writeJSONFile(s.settings, next); err != nil {
		return err
	}
	s.config = next
	if s.cancel != nil && !next.allows(s.runningPrinter) {
		s.cancel()
	}
	return nil
}

type sliceOptions struct {
	Machine, Process, Filament string
	Embedded, Arrange          bool
	Placement                  *plate.Placement
	Overrides                  printOverrides
}

func (s *slicerState) start(printer, name string, opts sliceOptions, input io.Reader) error {
	ext := strings.ToLower(filepath.Ext(name))
	if ext != ".stl" && ext != ".obj" && ext != ".3mf" {
		return errors.New("Velg en STL-, OBJ- eller 3MF-fil")
	}
	if opts.Placement != nil && (ext != ".stl" || !opts.Placement.Valid()) {
		return errors.New("Ugyldig plassering på byggeplaten")
	}
	if opts.Embedded && ext != ".3mf" {
		return errors.New("Innebygde profiler krever et Orca 3MF-prosjekt")
	}

	overrides, err := opts.Overrides.arguments()
	if err != nil {
		return err
	}
	s.mu.Lock()
	if !s.config.allows(printer) || s.cancel != nil {
		s.mu.Unlock()
		return errors.New("Sliceren er av, eller en jobb pågår allerede")
	}
	engine := s.installedEngine()
	if engine == "" || runtime.GOOS != "linux" {
		s.mu.Unlock()
		return errors.New("OrcaSlicer er ikke installert på serveren")
	}
	profiles := s.config.Profiles[printer]
	previous := s.outputs[printer]
	ctx, cancel := context.WithTimeout(s.ctx, 20*time.Minute)
	s.cancel = cancel
	s.runningPrinter = printer
	s.jobs[printer] = sliceJob{Created: time.Now(), ID: token(12), Name: filepath.Base(name), Status: "running"}
	delete(s.outputs, printer)
	s.mu.Unlock()
	if previous != "" {
		_ = os.RemoveAll(previous)
	}
	dir, err := os.MkdirTemp("", "centauri3d-slice-")
	if err != nil {
		s.finishSlice(printer, "", nil, err)
		return err
	}
	args := []string{"--datadir", "/work/config", "--outputdir", "/work", "--slice", "0", "--strict", "--export-3mf", "result.3mf"}
	if opts.Arrange && opts.Placement == nil {
		args = append(args, "--arrange", "1")
	}
	err = prepareSlice(dir, ext, opts, profiles, input, &args)
	if err != nil {
		s.finishSlice(printer, dir, nil, err)
		return err
	}
	args = append(args, overrides...)
	if opts.Placement == nil {
		args = append(args, "/work/model"+ext)
	}
	go func() {
		output, err := runOrca(ctx, engine, dir, args...)
		var plates []string
		switch {
		case ctx.Err() != nil:
			err = errors.New("Slicingen ble avbrutt eller nådde tidsgrensen")
		case err != nil:
			err = fmt.Errorf("OrcaSlicer kunne ikke fullføre: %s", output)
		default:
			plates, err = slicedPlates(filepath.Join(dir, "result.3mf"))
		}
		s.finishSlice(printer, dir, plates, err)
	}()
	return nil
}

func prepareSlice(dir, ext string, opts sliceOptions, profiles []slicerProfile, input io.Reader, args *[]string) error {
	selections := []struct{ kind, name string }{{"machine", opts.Machine}}
	if !opts.Embedded {
		selections = append(selections, struct{ kind, name string }{"process", opts.Process},
			struct{ kind, name string }{"filament", opts.Filament})
	}
	for _, selection := range selections {
		data, err := resolvedProfile(profiles, selection.kind, selection.name)
		if err != nil {
			return err
		}
		if err = stagePreset(dir, selection.kind, data); err != nil {
			return err
		}
	}
	if opts.Embedded {
		*args = append(*args, "--load-settings", "/work/machine.json")
	} else {
		*args = append(*args, "--load-settings", "/work/process.json;/work/machine.json", "--load-filaments", "/work/filament.json")
	}
	modelPath := filepath.Join(dir, "model"+ext)
	model, err := os.OpenFile(modelPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	n, err := io.Copy(model, io.LimitReader(input, maxSliceModel+1))
	if err = errors.Join(err, model.Close()); err != nil {
		return err
	}
	if n == 0 || n > maxSliceModel {
		return errors.New("Modellen må være mellom 1 byte og 96 MiB")
	}
	if opts.Embedded {
		return checkOrcaProject(modelPath)
	}
	if opts.Placement != nil {
		return preparePlacement(dir, modelPath, *opts.Placement, args)
	}
	return nil
}

// Orca 2.5 resolves inherited user presets by loaded file identity.
func stagePreset(dir, kind string, data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	var name, origin, inherits string
	_ = json.Unmarshal(fields["name"], &name)
	_ = json.Unmarshal(fields["from"], &origin)
	_ = json.Unmarshal(fields["inherits"], &inherits)
	if name == "" || filepath.Base(name) != name || strings.ContainsAny(name, "\\\x00\r\n") {
		return errors.New("Orca-profilen har et ugyldig filnavn")
	}
	if origin == "system" && inherits != "" {
		fields["inherits"], _ = json.Marshal(name)
		name += " @ Centauri3D"
		fields["name"], _ = json.Marshal(name)
		fields["from"] = json.RawMessage(`"User"`)
		if len(fields["version"]) == 0 {
			fields["version"] = json.RawMessage(`"2.5.4"`)
		}
		data, _ = json.Marshal(fields)
	}
	presetDir := filepath.Join(dir, "config", "user", "default", kind)
	if err := os.MkdirAll(presetDir, 0700); err != nil {
		return err
	}
	filename := filepath.Join(presetDir, name+".json")
	if err := os.WriteFile(filename, data, 0600); err != nil {
		return err
	}
	return os.Link(filename, filepath.Join(dir, kind+".json"))
}

func checkOrcaProject(file string) error {
	archive, err := zip.OpenReader(file)
	if err != nil {
		return errors.New("Ugyldig Orca 3MF-prosjekt")
	}
	defer archive.Close()
	var total uint64
	hasConfig := false
	for _, entry := range archive.File {
		if entry.UncompressedSize64 > maxSliceOutput || total+entry.UncompressedSize64 > maxSliceOutput {
			return errors.New("3MF-prosjektet er for stort etter utpakking")
		}
		total += entry.UncompressedSize64
		hasConfig = hasConfig || entry.Name == "Metadata/project_settings.config"
	}
	if !hasConfig || len(archive.File) > 4096 {
		return errors.New("3MF-filen mangler Orca-prosjektinnstillinger eller har for mange oppføringer")
	}
	return nil
}

func (s *slicerState) finishSlice(printer, dir string, plates []string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancel()
	s.cancel = nil
	s.runningPrinter = ""
	job := s.jobs[printer]
	if err != nil {
		job.Status, job.Error = "failed", err.Error()
		if dir != "" {
			_ = os.RemoveAll(dir)
		}
	} else {
		job.Status, job.Plates = "done", plates
		s.outputs[printer] = dir
		files, _ := os.ReadDir(dir)
		for _, file := range files {
			if file.Name() != "result.3mf" {
				_ = os.RemoveAll(filepath.Join(dir, file.Name()))
			}
		}
	}
	s.jobs[printer] = job
	if len(s.jobs) > 6 {
		var oldest string
		for id, previous := range s.jobs {
			if id != printer && (oldest == "" || previous.Created.Before(s.jobs[oldest].Created)) {
				oldest = id
			}
		}
		if output := s.outputs[oldest]; output != "" {
			_ = os.RemoveAll(output)
			delete(s.outputs, oldest)
		}
		delete(s.jobs, oldest)
	}

}

func slicerSandboxBase() []string {
	return []string{"--unshare-all", "--die-with-parent", "--new-session",
		"--ro-bind", "/usr", "/usr", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64",
		"--symlink", "usr/bin", "/bin", "--dev", "/dev", "--proc", "/proc", "--tmpfs", "/tmp",
		"--ro-bind-try", "/etc/ld.so.cache", "/etc/ld.so.cache", "--ro-bind-try", "/etc/fonts", "/etc/fonts",
		"--ro-bind-try", "/etc/alternatives", "/etc/alternatives"}
}

func runOrca(ctx context.Context, engine, work string, args ...string) (string, error) {
	sandbox := append(slicerSandboxBase(),
		"--bind", work, "/work", "--chdir", "/work", "--clearenv",
		"--setenv", "HOME", "/work", "--setenv", "PATH", "/usr/bin:/bin", "--setenv", "LC_ALL", "C.UTF-8")
	if err := os.MkdirAll(filepath.Join(work, "config", "system"), 0700); err != nil {
		return "", err
	}
	for _, catalog := range []string{filepath.Join(filepath.Dir(engine), "resources", "profiles"),
		"/usr/share/orca-slicer/profiles", "/usr/share/OrcaSlicer/profiles"} {
		if info, err := os.Stat(catalog); err == nil && info.IsDir() {
			sandbox = append(sandbox, "--ro-bind", catalog, "/work/config/system")
			break
		}
	}
	if !strings.HasPrefix(engine, "/usr/") {
		sandbox = append(sandbox, "--ro-bind", filepath.Dir(engine), "/orca")
		engine = "/orca/" + filepath.Base(engine)
	}
	sandbox = append(sandbox, "--", "/usr/bin/nice", "-n", "10", "/usr/bin/prlimit",
		"--fsize="+strconv.Itoa(maxSliceOutput), "--", engine)
	cmd := exec.CommandContext(ctx, "/usr/bin/bwrap", append(sandbox, args...)...)
	cmd.WaitDelay = 3 * time.Second
	var output sliceLog
	cmd.Stdout, cmd.Stderr = &output, &output
	err := cmd.Run()
	message := strings.TrimSpace(output.String())
	if message == "" && err != nil {
		message = err.Error()
	}
	if len(message) > 3500 {
		message = message[len(message)-3500:]
	}
	return message, err
}

type sliceLog struct{ bytes.Buffer }

func (b *sliceLog) Write(data []byte) (int, error) {
	const maxLog = 8192
	if len(data) > maxLog {
		b.Reset()
		_, _ = b.Buffer.Write(data[len(data)-maxLog:])
	} else {
		if excess := b.Len() + len(data) - maxLog; excess > 0 {
			b.Next(excess)
		}
		_, _ = b.Buffer.Write(data)
	}
	return len(data), nil
}

var slicePlate = regexp.MustCompile(`^Metadata/(plate_[1-9][0-9]*\.gcode)$`)

func slicedPlates(file string) ([]string, error) {
	archive, err := zip.OpenReader(file)
	if err != nil {
		return nil, errors.New("OrcaSlicer leverte ingen gyldig 3MF-fil")
	}
	defer archive.Close()
	var plates []string
	for _, entry := range archive.File {
		match := slicePlate.FindStringSubmatch(entry.Name)
		if len(match) == 2 && entry.UncompressedSize64 > 0 && entry.UncompressedSize64 <= maxSliceOutput {
			plates = append(plates, match[1])
		}
	}
	if len(plates) == 0 {
		return nil, errors.New("OrcaSlicer leverte ingen ferdig G-kode")
	}
	sort.Strings(plates)
	return plates, nil
}
