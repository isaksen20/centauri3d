package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"centauri3d/internal/updates"
)

const (
	updateAgentSocket = "/run/centauri3d-updater.sock"
	updateAgentState  = "/var/lib/centauri3d-updater"
	serverReadyFile   = "/run/centauri3d/ready.json"
	updateHeaderLimit = 72 << 10
)

type installStatus = updates.InstallStatus

type agentRequest struct {
	Action   string `json:"action"`
	Version  string `json:"version"`
	Manifest []byte `json:"manifest,omitempty"`
	Size     int64  `json:"size,omitempty"`
}

type agentReply struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

type serverReady struct {
	Version string `json:"version"`
	PID     int    `json:"pid"`
}

func installState(dir string) installStatus {
	var state installStatus
	if err := readJSONFile(filepath.Join(dir, "job.json"), &state); err != nil {
		if !os.IsNotExist(err) {
			return installStatus{Phase: "recovery", Failure: "state"}
		}
	}
	busy := updateAgentBusy(dir)
	if (state.Phase == "installing" || state.Phase == "activating") && !busy {
		state.Phase, state.Failure = "recovery", "interrupted"
		return state
	}
	if busy && !state.BlocksWork() {
		return installStatus{Phase: "installing", Version: state.Version}
	}
	return state
}

func updateAgentBusy(dir string) bool {
	lock, err := os.Open(filepath.Join(dir, "lock"))
	if err != nil {
		return false
	}
	defer lock.Close()
	return errors.Is(syscall.Flock(int(lock.Fd()), syscall.LOCK_SH|syscall.LOCK_NB), syscall.EWOULDBLOCK)
}

func saveInstallState(dir string, state installStatus) error {
	return writeUpdateJSON(dir, "job.json", state, 0640, true)
}

func writeUpdateJSON(dir, name string, state any, mode os.FileMode, group bool) error {
	file, err := os.CreateTemp(dir, ".job-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if group {
		err = setUpdateFileGroup(file, dir)
	}
	if err == nil {
		err = json.NewEncoder(file).Encode(state)
	}
	if err == nil {
		err = file.Chmod(mode)
	}
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Rename(file.Name(), filepath.Join(dir, name)); err != nil {
		return err
	}
	return syncUpdateDirectory(dir)
}

func setUpdateFileGroup(file *os.File, dir string) error {
	if os.Geteuid() != 0 {
		return nil
	}
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	return file.Chown(-1, int(info.Sys().(*syscall.Stat_t).Gid))
}

func openUpdateLock(dir string) (*os.File, error) {
	file, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0640)
	if err != nil {
		return nil, err
	}
	if err := setUpdateFileGroup(file, dir); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

func syncUpdateDirectory(dir string) error {
	directory, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}

func updateAgent() error {
	if os.Geteuid() != 0 {
		return errors.New("Oppdateringsagenten må kjøres av systemd")
	}
	signal.Ignore(syscall.SIGPIPE)
	reply := json.NewEncoder(os.Stdout)
	if err := runUpdateAgent(os.Stdin, reply, updateAgentState, systemUpdateHost{}); err != nil {
		_ = reply.Encode(agentReply{Error: err.Error()})
		log.Printf("Oppdateringsagent: %v", err)
	}
	return nil
}

func recoverUpdate() error {
	if os.Geteuid() != 0 {
		return errors.New("Gjenoppretting krever lokal Linux-administrator")
	}
	if installState(updateAgentState).Phase != "recovery" {
		return errors.New("Det er ingen avbrutt oppdatering å bekrefte")
	}
	lock, err := openUpdateLock(updateAgentState)
	if err != nil {
		return err
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errors.New("Oppdateringsagenten arbeider fortsatt")
	}
	state := installStateLocked(updateAgentState)
	if state.Phase != "recovery" && state.Phase != "installing" && state.Phase != "activating" {
		return errors.New("Oppdateringstilstanden har endret seg")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	current, err := (systemUpdateHost{}).current(ctx)
	if err != nil {
		return err
	}
	if err := waitUpdateReady(ctx, current); err != nil {
		return errors.New("Installerte Centauri3D må kjøre og melde klar før sperren kan oppheves")
	}
	result := installStatus{Phase: "complete", Version: current}
	if current != state.Version {
		result = installStatus{Phase: "failed", Version: state.Version, Failure: "recovered"}
	}
	if err := saveInstallState(updateAgentState, result); err != nil {
		return err
	}
	fmt.Printf("Bekreftet Centauri3D %s. Vedlikeholdssperren er opphevet.\n", current)
	return nil
}

type updateHost interface {
	current(context.Context) (string, error)
	plan(context.Context, string, string, string) error
	retain(context.Context, string, string, string, string, []byte) error
	backup(string) error
	install(context.Context, string) error
	activate(context.Context, string) error
	ready(context.Context, string) error
	rollback(context.Context, string, string, string) error
}

func runUpdateAgent(input io.Reader, reply *json.Encoder, dir string, host updateHost) error {
	in := bufio.NewReaderSize(input, updateHeaderLimit)
	line, err := in.ReadSlice('\n')
	var request agentRequest
	if err != nil || json.Unmarshal(line, &request) != nil || request.Version == "" {
		return errors.New("Ugyldig oppdateringsforespørsel")
	}
	if request.Action == "refresh-addon-index" && request.Version == "apt" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if output, err := addonCommand(ctx, "/usr/bin/apt-get", "-o", "APT::Update::Error-Mode=any", "update").CombinedOutput(); err != nil {
			log.Printf("APT oppdatering av pakkelisten: %v\n%s", err, output)
			return errors.New("APT kunne ikke oppdatere pakkelisten")
		}
		return reply.Encode(agentReply{OK: true})
	}
	lock, err := openUpdateLock(dir)
	if err != nil {
		return errors.New("Kunne ikke åpne vedlikeholdslåsen")
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errors.New("En annen oppdateringshandling pågår")
	}
	// Read the persisted state again under the lock.
	state := installStateLocked(dir)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	switch request.Action {
	case "apt-upgrade":
		if request.Version != "apt" || state.BlocksWork() {
			return errors.New("Fullfør den pågående oppdateringen før du bruker APT")
		}
		return agentAPTUpgrade(ctx, dir, reply, host)
	case "restart-octoprint":
		if request.Version != "octoprint" || state.BlocksWork() {
			return errors.New("Fullfør Centauri3D-oppdateringen før omstart av OctoPrint")
		}
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		if err := restartOctoAddon(ctx); err != nil {
			return err
		}
		return reply.Encode(agentReply{OK: true})
	case "install-addon":
		if state.BlocksWork() {
			return errors.New("Fullfør Centauri3D-oppdateringen før du oppdaterer tillegg")
		}
		if err := installAddon(ctx, dir, request.Version, request.Manifest); err != nil {
			return err
		}
		return reply.Encode(agentReply{OK: true})
	case "install":
		if state.BlocksWork() {
			return errors.New("Avslutt den forrige oppdateringen før du starter en ny")
		}
		return agentInstall(ctx, dir, in, reply, request, host)
	case "activate":
		if state.Phase != "restart_required" || state.Version != request.Version {
			return errors.New("Ingen tilsvarende installert oppdatering venter på aktivering")
		}
		return agentActivate(ctx, dir, reply, state, host)
	case "confirm-running":
		if state.Phase != "restart_required" || state.Version != request.Version {
			return errors.New("Ingen installasjon venter på oppstartskontroll")
		}
		return confirmRunningUpdate(ctx, dir, reply, state, host)
	default:
		return errors.New("Ukjent oppdateringshandling")
	}
}

func confirmRunningUpdate(ctx context.Context, dir string, reply *json.Encoder, state installStatus, host updateHost) error {
	if current, err := host.current(ctx); err != nil || current != state.Version {
		return errors.New("Debian bekreftet ikke den nye versjonen")
	}
	if err := host.ready(ctx, state.Version); err != nil {
		return err
	}
	state.Phase = "complete"
	if err := saveInstallState(dir, state); err != nil {
		return err
	}
	return reply.Encode(agentReply{OK: true})
}

func installStateLocked(dir string) installStatus {
	var state installStatus
	if err := readJSONFile(filepath.Join(dir, "job.json"), &state); err != nil && !os.IsNotExist(err) {
		return installStatus{Phase: "recovery", Failure: "state"}
	}
	return state
}

func agentInstall(ctx context.Context, dir string, in io.Reader, reply *json.Encoder, request agentRequest, host updateHost) error {
	if request.Size < 1 || request.Size > updates.MaxPackage || len(request.Manifest) == 0 {
		return errors.New("Pakken har ugyldig størrelse eller mangler signert manifest")
	}
	work, err := os.MkdirTemp(dir, "incoming-")
	if err != nil {
		return errors.New("Kunne ikke opprette oppdateringslager")
	}
	defer os.RemoveAll(work)
	path := filepath.Join(work, "centauri3d.deb")
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("Kunne ikke lagre pakken")
	}
	defer file.Close()
	if _, err = io.CopyN(file, in, request.Size); err != nil {
		return errors.New("Pakkeoverføringen ble avbrutt")
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return errors.New("Kunne ikke lese den mottatte pakken")
	}
	current, err := host.current(ctx)
	if err != nil {
		return err
	}
	release, err := updates.VerifyServerPackage(bytes.NewReader(request.Manifest), file, "server_"+runtime.GOARCH, current)
	if err != nil || !release.Available || release.Latest.Version != request.Version {
		return errors.New("Pakken samsvarer ikke med en nyere, signert Centauri3D-utgivelse")
	}
	state := installStatus{Phase: "installing", Version: request.Version, Previous: current}
	if err := saveInstallState(dir, state); err != nil {
		return errors.New("Kunne ikke lagre installasjonsstatus")
	}
	// The socket client can go away now. The service owns the transaction.
	_ = reply.Encode(agentReply{OK: true})
	if err := host.plan(ctx, path, current, request.Version); err != nil {
		log.Printf("Oppdateringskontroll: %v", err)
		return saveInstallState(dir, installStatus{Phase: "failed", Version: request.Version, Failure: "plan"})
	}
	if err := host.retain(ctx, dir, current, request.Version, path, request.Manifest); err != nil {
		log.Printf("Pakke for tilbakeføring: %v", err)
		state.Phase, state.Failure = "failed", "previous_package"
		return saveInstallState(dir, state)
	}
	if err := host.backup(dir); err != nil {
		log.Printf("Oppdateringsbackup: %v", err)
		return saveInstallState(dir, installStatus{Phase: "failed", Version: request.Version, Failure: "backup"})
	}
	// Check again after backup. dpkg must not downgrade a manually updated installation.
	now, err := host.current(ctx)
	if err != nil || now != current {
		return saveInstallState(dir, installStatus{Phase: "failed", Version: request.Version, Failure: "plan"})
	}
	if err := host.install(ctx, path); err != nil {
		log.Printf("Installasjonen kunne ikke fullføres: %v", err)
		return saveInstallState(dir, installStatus{Phase: "recovery", Version: request.Version, Failure: "install"})
	}
	if installed, err := host.current(ctx); err != nil || installed != request.Version {
		return saveInstallState(dir, installStatus{Phase: "recovery", Version: request.Version, Failure: "install"})
	}
	state.Phase = "restart_required"
	return saveInstallState(dir, state)
}

func agentActivate(ctx context.Context, dir string, reply *json.Encoder, state installStatus, host updateHost) error {
	target := state.Version
	current, err := host.current(ctx)
	if err != nil || current != target {
		return errors.New("Den installerte pakken samsvarer ikke med oppdateringen")
	}
	state.Phase = "activating"
	if err := saveInstallState(dir, state); err != nil {
		return errors.New("Kunne ikke lagre aktiveringsstatus")
	}
	if reply != nil {
		_ = reply.Encode(agentReply{OK: true})
	}
	activation, cancel := context.WithTimeout(ctx, 75*time.Second)
	err = host.activate(activation, target)
	cancel()
	if err != nil {
		log.Printf("Oppdateringens oppstartskontroll: %v", err)
		if state.Previous == "" {
			state.Phase, state.Failure = "recovery", "health"
			return saveInstallState(dir, state)
		}
		// Keep the activation phase so the old binary still respects the lock during a downgrade.
		state.Failure = "rolling_back"
		if err := saveInstallState(dir, state); err != nil {
			return err
		}
		if err := host.rollback(ctx, dir, target, state.Previous); err != nil {
			log.Printf("Automatisk tilbakeføring: %v", err)
			state.Phase, state.Failure = "recovery", "rollback"
		} else {
			state.Phase, state.Failure = "failed", "rolled_back"
		}
		return saveInstallState(dir, state)
	}
	state.Phase = "complete"
	return saveInstallState(dir, state)
}

type systemUpdateHost struct{}

func (systemUpdateHost) current(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "/usr/bin/dpkg-query", "-W", "-f=${db:Status-Status} ${Version}", "centauri3d").Output()
	fields := strings.Fields(string(out))
	if err != nil || len(fields) != 2 || fields[0] != "installed" {
		return "", errors.New("Debian rapporterer ingen ferdig installert Centauri3D-pakke")
	}
	return fields[1], nil
}

func (systemUpdateHost) plan(ctx context.Context, path, current, target string) error {
	unit, err := exec.CommandContext(ctx, "/usr/bin/systemctl", "show", "--value", "--property=FragmentPath", "centauri3d.service").Output()
	actual, actualErr := filepath.EvalSymlinks(strings.TrimSpace(string(unit)))
	packaged, packagedErr := filepath.EvalSymlinks("/usr/lib/systemd/system/centauri3d.service")
	if err != nil || actualErr != nil || packagedErr != nil || actual != packaged {
		return errors.New("Oppdatereren krever Centauri3Ds pakkede systemd-tjeneste")
	}
	if err := verifyUpdatePackageFields(ctx, path, target); err != nil {
		return err
	}
	if exec.CommandContext(ctx, "/usr/bin/dpkg", "--compare-versions", current, "lt", target).Run() != nil {
		return errors.New("Den verifiserte pakken er ikke nyere enn den installerte")
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/apt-get", "--simulate", "--no-remove", "--no-install-recommends", "install", path)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	plan, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("APT avviste planen: %w: %s", err, plan)
	}
	return verifyUpdatePlan(string(plan), target, runtime.GOARCH)
}

func (systemUpdateHost) install(ctx context.Context, path string) error {
	// dpkg installs this one verified package and cannot resolve other packages.
	return installUpdatePackage(ctx, "--refuse-downgrade", path)
}

func installUpdatePackage(ctx context.Context, downgrade, path string) error {
	cmd := exec.CommandContext(ctx, "/usr/bin/dpkg", downgrade, "--install", path)
	cmd.Env = append(os.Environ(), "CENTAURI_IMAGE_DEFER_START=true", "DEBIAN_FRONTEND=noninteractive")
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	return cmd.Run()
}

func (systemUpdateHost) backup(dir string) error {
	return backupUpdateSettings("/var/lib/centauri3d", dir)
}

func backupUpdateSettings(source, state string) error {
	dir, err := os.MkdirTemp(state, "backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for _, name := range []string{"credentials.json", "server-settings.json", "printers.json", "sessions.json", "tls.crt", "tls.key", "usb-node.json", "serial-connection.json", "printer-power.json", "room-cameras.json", "failure-settings.json", "slicer.json"} {
		in, err := os.OpenFile(filepath.Join(source, name), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		info, err := in.Stat()
		const maxConfig = 16 << 20
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxConfig {
			in.Close()
			return errors.New("En konfigurasjonsfil kunne ikke sikkerhetskopieres")
		}
		data, err := io.ReadAll(io.LimitReader(in, maxConfig+1))
		in.Close()
		if err != nil || len(data) > maxConfig {
			return errors.New("En konfigurasjonsfil kunne ikke leses")
		}
		out, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		if _, err = out.Write(data); err == nil {
			err = out.Sync()
		}
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
	}
	if err := syncUpdateDirectory(dir); err != nil {
		return err
	}
	target := filepath.Join(state, "previous-config")
	old := target + ".old"
	if _, err := os.Stat(target); os.IsNotExist(err) {
		if err := os.Rename(old, target); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if err := os.RemoveAll(old); err != nil {
		return err
	}
	if err := os.Rename(target, old); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(dir, target); err != nil {
		_ = os.Rename(old, target)
		return err
	}
	if err := syncUpdateDirectory(state); err != nil {
		return err
	}
	return os.RemoveAll(old)
}

func (systemUpdateHost) activate(ctx context.Context, target string) error {
	for _, args := range [][]string{{"daemon-reload"}, {"restart", "centauri3d.service"}} {
		if out, err := exec.CommandContext(ctx, "/usr/bin/systemctl", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("systemctl: %w: %s", err, out)
		}
	}
	return waitUpdateReady(ctx, target)
}

func (systemUpdateHost) ready(ctx context.Context, target string) error {
	return waitUpdateReady(ctx, target)
}

func waitUpdateReady(ctx context.Context, target string) error {
	check, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	for check.Err() == nil {
		out, err := exec.CommandContext(check, "/usr/bin/systemctl", "show", "--value", "--property=MainPID", "centauri3d.service").Output()
		pid, _ := strconv.Atoi(strings.TrimSpace(string(out)))
		var ready serverReady
		if err == nil && pid > 1 && readJSONFile(serverReadyFile, &ready) == nil && ready.PID == pid && ready.Version == target {
			return nil
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-check.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
	return errors.New("Tjenesten meldte ikke klar med forventet versjon")
}
