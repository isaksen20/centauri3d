"use strict";

const progress = document.getElementById("update-stage-progress");
const status = document.getElementById("update-stage-status");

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
