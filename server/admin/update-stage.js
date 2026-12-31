"use strict";

const progress = document.getElementById("update-stage-progress");
const status = document.getElementById("update-stage-status");
const installStatus = document.getElementById("update-install-status");
const autoStatus = document.getElementById("update-auto-status");

async function checkStage() {
    try {
        const response = await fetch("/admin/updates/stage", {cache: "no-store"});
        if (response.status === 401) {
            status.textContent = "Logg inn på nytt for å vise status.";
            return;
        }
        if (!response.ok) throw new Error();
        const job = await response.json();
        if (job.phase !== "checking" && job.phase !== "downloading") {
            location.reload();
            return;
        }
        if (job.size > 0) {
            progress.max = job.size;
            progress.value = job.received || 0;
            const percent = Math.floor(100 * progress.value / progress.max);
            status.textContent = percent === 100 ? "Verifiserer pakken på serveren." : "Laster ned pakken på serveren (" + percent + " %).";
        }
    } catch {
        status.textContent = "Kunne ikke hente status. Prøver igjen.";
    }
    setTimeout(checkStage, 1500);
}

if (progress) checkStage();

async function checkInstall() {
    try {
        const response = await fetch("/admin/updates/stage", {cache: "no-store"});
        if (response.status === 401) {
            location.reload();
            return;
        }
        if (response.ok) {
            const install = (await response.json()).install || {};
            if (install.phase !== installStatus.dataset.phase || (install.failure || "") !== installStatus.dataset.failure) {
                location.reload();
                return;
            }
        }
    } catch {
        // Omstart av tjenesten kan bryte forbindelsen midlertidig.
    }
    setTimeout(checkInstall, 2000);
}

if (installStatus) checkInstall();

async function checkAutomatic() {
    try {
        const response = await fetch("/admin/updates/stage", {cache: "no-store"});
        if (response.status === 401 || (response.ok && (await response.json()).auto?.phase !== autoStatus.dataset.phase)) {
            location.reload();
            return;
        }
    } catch {
        // The active job stays on the server during a connection interruption.
    }
    setTimeout(checkAutomatic, 2000);
}

if (autoStatus && !progress) checkAutomatic();
