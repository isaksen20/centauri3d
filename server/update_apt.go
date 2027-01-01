package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	aptUpgradeSource = "/etc/apt/sources.list.d/centauri3d.sources"
	aptUpgradeKey    = "/etc/apt/keyrings/centauri3d-archive-keyring.gpg"
	aptUpgradeSuite  = "centauri3d-trixie"
)

func aptUpgradeConfigured() bool {
	for _, path := range []string{aptUpgradeSource, aptUpgradeKey} {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return false
		}
	}
	return true
}

func agentAPTUpgrade(ctx context.Context, dir string, reply *json.Encoder, host updateHost) error {
	if !aptUpgradeConfigured() {
		return errors.New("Legg til den signerte Centauri3D-kilden og arkivnøkkelen på serveren først")
	}
	current, err := host.current(ctx)
	if err != nil {
		return err
	}
	state := installStatus{Phase: "installing", Version: current}
	if err := saveInstallState(dir, state); err != nil {
		return err
	}
	_ = reply.Encode(agentReply{OK: true})
	target, path, cleanup, err := prepareAPTUpgrade(ctx, current)
	defer cleanup()
	if err != nil {
		log.Printf("Klargjør APT-oppgradering: %v", err)
		return saveInstallState(dir, installStatus{Phase: "failed", Version: current, Failure: "apt"})
	}
	if target == "" {
		return saveInstallState(dir, installStatus{Phase: "up_to_date", Version: current})
	}
	state.Version = target
	if retainedVersion.MatchString(current) &&
		verifyRetainedPackage(ctx, filepath.Join(dir, "packages", current), current) == nil {
		state.Previous = current
	}
	if err := host.plan(ctx, path, current, target); err != nil {
		log.Printf("Kontroller APT-oppgradering: %v", err)
		state.Phase, state.Failure = "failed", "plan"
		return saveInstallState(dir, state)
	}
	if err := host.backup(dir); err != nil {
		log.Printf("Sikkerhetskopi før APT-oppgradering: %v", err)
		state.Phase, state.Failure = "failed", "backup"
		return saveInstallState(dir, state)
	}
	if now, err := host.current(ctx); err != nil || now != current {
		state.Phase, state.Failure = "failed", "plan"
		return saveInstallState(dir, state)
	}
	if err := saveInstallState(dir, state); err != nil {
		return err
	}
	if err := host.install(ctx, path); err != nil {
		log.Printf("Installer APT-pakken: %v", err)
		state.Phase, state.Failure = "recovery", "install"
		return saveInstallState(dir, state)
	}
	if err := agentActivate(ctx, dir, nil, state, host); err != nil {
		log.Printf("Aktiver APT-pakken: %v", err)
		state.Phase, state.Failure = "recovery", "install"
		return saveInstallState(dir, state)
	}
	return nil
}

func prepareAPTUpgrade(ctx context.Context, current string) (target, path string, cleanup func(), err error) {
	// Use a fresh set of lists. Refreshing only this source must not erase the system's lists.
	work, err := os.MkdirTemp("", "centauri3d-apt-")
	if err != nil {
		return "", "", func() {}, err
	}
	cleanup = func() { _ = os.RemoveAll(work) }
	if err := os.Chmod(work, 0755); err != nil {
		return "", "", cleanup, err
	}
	lists := filepath.Join(work, "lists")
	if err := os.Mkdir(lists, 0755); err != nil {
		return "", "", cleanup, err
	}
	archives := filepath.Join(work, "archives")
	if err := os.Mkdir(archives, 0755); err != nil {
		return "", "", cleanup, err
	}
	run := func(args ...string) (string, error) {
		options := []string{
			"-o", "Dir::Etc::sourcelist=" + aptUpgradeSource,
			"-o", "Dir::Etc::sourceparts=-",
			"-o", "Dir::State::lists=" + lists,
			"-o", "Dir::Cache::archives=" + archives,
		}
		cmd := addonCommand(ctx, "/usr/bin/apt-get", append(options, args...)...)
		cmd.Dir = work
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("APT %s: %w: %s", args[0], err, out)
		}
		return string(out), nil
	}
	if _, err := run("update", "-o", "APT::Update::Error-Mode=any"); err != nil {
		return "", "", cleanup, err
	}
	plan, err := run("--simulate", "--no-remove", "--only-upgrade", "--no-install-recommends", "-t", aptUpgradeSuite, "install", "centauri3d")
	if err != nil {
		return "", "", cleanup, err
	}
	target, err = aptUpgradeTarget(plan, runtime.GOARCH)
	if err != nil || target == "" {
		return "", "", cleanup, err
	}
	if exec.CommandContext(ctx, "/usr/bin/dpkg", "--compare-versions", current, "lt", target).Run() != nil {
		return "", "", cleanup, errors.New("APT-pakken er ikke nyere enn den installerte")
	}
	if _, err := run("--download-only", "--no-remove", "--only-upgrade", "--no-install-recommends", "-y", "-t", aptUpgradeSuite, "install", "centauri3d="+target); err != nil {
		return "", "", cleanup, err
	}
	path = filepath.Join(archives, "centauri3d_"+target+"_"+runtime.GOARCH+".deb")
	return target, path, cleanup, nil
}

func aptUpgradeTarget(plan, architecture string) (string, error) {
	target := ""
	for _, line := range strings.Split(plan, "\n") {
		action, _, _ := strings.Cut(line, " ")
		switch action {
		case "Inst":
			_, update, ok := strings.Cut(line, "(")
			next, _, _ := strings.Cut(update, " ")
			if !ok || !retainedVersion.MatchString(next) {
				return "", errors.New("APT rapporterte en ugyldig Centauri3D-versjon")
			}
			target = next
		case "Remv", "Purg":
			return "", errors.New("APT foreslår å fjerne en pakke.")
		case "Conf":
			if target == "" {
				return "", errors.New("APT må fullføre en tidligere pakkeinstallasjon.")
			}
		}
	}
	if target != "" {
		return target, verifyUpdatePlan(plan, target, architecture)
	}
	return "", nil
}
