package main

import (
	"context"
	"errors"
	"log"
	"path/filepath"
	"sync"
	"time"

	"centauri3d/internal/updates"
)

type autoUpdateJob struct {
	updates.AutoInstallStatus
	Actor string
}

type autoUpdateQueue struct {
	mu   sync.Mutex
	file string
	job  autoUpdateJob
	wake chan struct{}
}

func (q *autoUpdateQueue) load(dir string) {
	q.file = filepath.Join(dir, "automatic-update.json")
	q.wake = make(chan struct{}, 1)
	_ = readJSONFile(q.file, &q.job)
}

func (q *autoUpdateQueue) current() autoUpdateJob {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.job
}

func (q *autoUpdateQueue) status() updates.AutoInstallStatus { return q.current().AutoInstallStatus }

func (q *autoUpdateQueue) store(job autoUpdateJob) error {
	if err := writeUpdateJSON(filepath.Dir(q.file), filepath.Base(q.file), job, 0600, false); err != nil {
		return err
	}
	q.job = job
	return nil
}

func (q *autoUpdateQueue) setPhase(job autoUpdateJob, phase, problem string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	job.Phase, job.Problem = phase, problem
	if job == q.job {
		return true
	}
	if err := q.store(job); err != nil {
		log.Printf("Automatisk oppdatering: %v", err)
		return false
	}
	return true
}

func (a *app) queueAutoUpdate(target, actor string) error {
	if !installerAvailable() || a.updateStage == nil || a.autoUpdate.wake == nil {
		return errors.New("Oppdateringsagenten er ikke aktivert på serveren")
	}
	if target == version || !retainedVersion.MatchString(target) {
		return errors.New("Velg en nyere versjon for oppdateringen")
	}
	if !a.maintenance.enter() {
		return errors.New("Vent til den pågående vedlikeholdshandlingen er ferdig")
	}
	defer a.maintenance.leave()
	q := &a.autoUpdate
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.job.Active() || installState(updateAgentState).BlocksWork() {
		return errors.New("Fullfør den pågående oppdateringen først")
	}
	if err := q.store(autoUpdateJob{AutoInstallStatus: updates.AutoInstallStatus{Phase: "queued", Version: target}, Actor: actor}); err != nil {
		return errors.New("Kunne ikke lagre oppdateringsjobben")
	}
	select {
	case q.wake <- struct{}{}:
	default:
	}
	return nil
}

func (a *app) runAutoUpdate(ctx context.Context) {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		a.advanceAutoUpdate(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-a.autoUpdate.wake:
		}
	}
}

func (a *app) advanceAutoUpdate(ctx context.Context) {
	q := &a.autoUpdate
	job := q.current()
	if !job.Active() {
		return
	}
	if job.Phase == "submitting" {
		// An interrupted handoff must not send a second request to dpkg.
		installed := installState(updateAgentState)
		if installed.Version == job.Version && installed.Phase != "" {
			q.setPhase(job, "submitted", "")
		} else {
			q.setPhase(job, "failed", "Installasjonsforespørselen ble avbrutt. Sjekk oppdateringsstatus før du prøver igjen.")
		}
		return
	}
	stage := a.stageStatus()
	if job.Phase == "queued" || (job.Phase == "preparing" && (stage.Phase == "idle" || stage.Failure == "interrupted")) {
		if stage.Phase != "ready" || stage.Version != job.Version {
			if err := a.updateStage.Start(); err != nil && !errors.Is(err, updates.ErrStageBusy) {
				q.setPhase(job, "failed", err.Error())
				return
			}
			q.setPhase(job, "preparing", "")
			return
		}
	}
	switch stage.Phase {
	case "checking", "downloading":
		return
	case "ready":
		if stage.Version == job.Version {
			a.submitAutoUpdate(ctx, job)
			return
		}
		q.setPhase(job, "failed", "Den signerte utgivelsen har endret seg. Sjekk etter oppdatering på nytt.")
	default:
		q.setPhase(job, "failed", "Serveren kunne ikke klargjøre den signerte pakken.")
	}
}

func (a *app) submitAutoUpdate(ctx context.Context, job autoUpdateJob) {
	q := &a.autoUpdate
	err := a.performUpdateOnHost(ctx, "install", job.Version, job.Actor, func() error {
		if !q.setPhase(job, "submitting", "") {
			return errors.New("Kunne ikke lagre installasjonsforespørselen")
		}
		return nil
	})
	var waiting updateWaiting
	switch {
	case err == nil:
		q.setPhase(job, "submitted", "")
	case errors.As(err, &waiting):
		q.setPhase(job, "waiting", waiting.Error())
	default:
		q.setPhase(job, "failed", err.Error())
	}
}
