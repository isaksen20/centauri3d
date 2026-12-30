"use strict";

(() => {
    const panel = document.getElementById("node-updates");
    if (!panel) return;
    const rows = [...panel.querySelectorAll("[data-node]")];
    const dialog = document.getElementById("node-reboot");
    const rebootForm = document.getElementById("node-reboot-form");
    const rebootStatus = document.getElementById("node-reboot-status");
    let selected = null;

    async function nodeRequest(row, action, password = "") {
        const url = "/admin/updates/node";
        const response = action ? await fetch(url, {
            method: "POST",
            headers: {"X-Centauri3D-CSRF": panel.dataset.csrf},
            body: new URLSearchParams({id: row.dataset.node, action, password}),
        }) : await fetch(url + "?" + new URLSearchParams({id: row.dataset.node}), {cache: "no-store"});
        const report = await response.json();
        if (!response.ok) throw new Error(report.error || "Fikk ikke kontakt med noden.");
        return report;
    }

    async function refresh(row, stage = false) {
        if (row.loading) return;
        row.loading = true;
        const stageButton = row.querySelector("[data-node-stage]");
        const rebootButton = row.querySelector("[data-node-reboot]");
        const status = row.querySelector("[data-node-status]");
        const progress = row.querySelector("[data-node-progress]");
        stageButton.disabled = true;
        try {
            const report = await nodeRequest(row, stage ? "stage" : null);
            const job = report.stage || {};
            row.preparing = ["checking", "downloading"].includes(job.phase);
            const ready = job.phase === "ready";
            stageButton.disabled = row.preparing || (!report.update && !stage) || (ready && report.update === job.version);
            rebootButton.disabled = !report.reboot || row.preparing;
            const note = row.preparing ? "Klargjør oppdateringen …"
                : ready ? "Pakke " + job.version + " er verifisert og klar på noden."
                : job.phase === "failed" ? "Klargjøringen mislyktes. Sjekk Oppdateringer på noden."
                : report.update ? "Oppdatering " + report.update + " er tilgjengelig." : report.problem || "Ingen nyere pakke funnet.";
            status.textContent = "Kjører " + report.installed + ". " + note;
            progress.hidden = !row.preparing;
            if (row.preparing && job.size > 0) {
                progress.max = job.size;
                progress.value = job.received || 0;
            } else {
                progress.removeAttribute("value");
            }
        } catch (err) {
            status.textContent = err.message;
            if (!stage) rebootButton.disabled = true;
            progress.hidden = true;
        } finally {
            row.loading = false;
        }
    }

    for (const row of rows) {
        row.querySelector("[data-node-stage]").onclick = () => refresh(row, true);
        row.querySelector("[data-node-reboot]").onclick = () => {
            selected = row;
            document.getElementById("node-reboot-title").textContent = "Start " + row.querySelector("h4").textContent + " på nytt";
            rebootStatus.textContent = "";
            rebootForm.hidden = false;
            dialog.showModal();
        };
    }
    rebootForm.onsubmit = async event => {
        event.preventDefault();
        const row = selected;
        const submit = rebootForm.querySelector("button");
        submit.disabled = true;
        rebootStatus.textContent = "Kontrollerer noden …";
        try {
            const password = rebootForm.elements.password.value;
            rebootForm.elements.password.value = "";
            await nodeRequest(row, "reboot", password);
            rebootStatus.textContent = "Noden starter på nytt om noen sekunder.";
            rebootForm.hidden = true;
            row.querySelector("[data-node-status]").textContent = rebootStatus.textContent;
        } catch (err) {
            rebootStatus.textContent = err.message;
        } finally {
            submit.disabled = false;
        }
    };
    dialog.onclose = () => { rebootForm.elements.password.value = ""; };
    const poll = async () => {
        if (!document.hidden) {
            // Query serially to avoid loading several small nodes at once.
            for (const row of rows) await refresh(row);
        }
        setTimeout(poll, rows.some(row => row.preparing) ? 2000 : 12000);
    };
    poll();
})();
