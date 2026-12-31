"use strict";

(() => {
    const panel = document.getElementById("node-updates");
    if (!panel) return;
    const rows = [...panel.querySelectorAll("[data-node]")];
    const dialog = document.getElementById("node-reboot");
    const rebootForm = document.getElementById("node-reboot-form");
    const rebootStatus = document.getElementById("node-reboot-status");
    let selected = null;
    let operation = "";
    const accessDialog = document.getElementById("node-access");
    const accessForm = document.getElementById("node-access-form");
    const accessStatus = document.getElementById("node-access-status");
    let accessRow = null;

    function nodeAccessURL(row) {
        return "/admin/updates/node-access?" + new URLSearchParams({id: row.dataset.node});
    }

    function updateAccessOptions() {
        for (const name of ["install", "shutdown"]) {
            accessForm.elements[name].disabled = !accessForm.elements.maintenance.checked;
            if (accessForm.elements[name].disabled) accessForm.elements[name].checked = false;
        }
    }

    async function showNodeAccess(row) {
        accessRow = row;
        accessForm.reset();
        accessForm.hidden = true;
        accessStatus.textContent = "Henter nodens tillatelser …";
        document.getElementById("node-access-title").textContent = "Nodetilganger · " + row.querySelector("h4").textContent;
        accessDialog.showModal();
        try {
            const response = await fetch(nodeAccessURL(row), {cache: "no-store"});
            const result = await response.json();
            if (row !== accessRow) return;
            if (!response.ok) throw new Error(result.error || "Kunne ikke hente nodetilganger.");
            for (const name of ["maintenance", "install", "shutdown"]) accessForm.elements[name].checked = !!result[name];
            updateAccessOptions();
            accessForm.hidden = false;
            accessStatus.textContent = "";
        } catch (err) {
            if (row === accessRow) accessStatus.textContent = err.message;
        }
    }

    accessForm.elements.maintenance.onchange = updateAccessOptions;
    accessDialog.onclose = () => { accessRow = null; accessForm.reset(); };
    accessForm.onsubmit = async event => {
        event.preventDefault();
        const row = accessRow;
        if (!row) return;
        const submit = accessForm.querySelector("button");
        const payload = Object.fromEntries(["maintenance", "install", "shutdown"].map(name => [name, accessForm.elements[name].checked]));
        payload.node_password = accessForm.elements.node_password.value;
        accessForm.elements.node_password.value = "";
        submit.disabled = true;
        try {
            const response = await fetch(nodeAccessURL(row), {method: "POST", headers: {
                "Content-Type": "application/json", "X-Centauri3D-CSRF": panel.dataset.csrf,
            }, body: JSON.stringify(payload)});
            const result = await response.json();
            if (!response.ok) throw new Error(result.error || "Kunne ikke lagre nodetilganger.");
            if (row === accessRow) {
                accessForm.hidden = true;
                accessStatus.textContent = "Nodetilgangene er lagret.";
            }
            refresh(row);
        } catch (err) {
            if (row === accessRow) accessStatus.textContent = err.message;
        } finally {
            submit.disabled = false;
        }
    };

    async function nodeRequest(row, action, password = "", version = "") {
        const url = "/admin/updates/node";
        const response = action ? await fetch(url, {
            method: "POST",
            headers: {"X-Centauri3D-CSRF": panel.dataset.csrf},
            body: new URLSearchParams({id: row.dataset.node, action, password, version}),
        }) : await fetch(url + "?" + new URLSearchParams({id: row.dataset.node}), {cache: "no-store"});
        const report = await response.json();
        if (!response.ok) throw new Error(report.error || "Fikk ikke kontakt med noden.");
        return report;
    }

    async function refresh(row, stage = false) {
        if (row.loading) return;
        row.loading = true;
        const stageButton = row.querySelector("[data-node-stage]");
        const startButton = row.querySelector("[data-node-start]");
        const rebootButton = row.querySelector("[data-node-reboot]");
        const shutdownButton = row.querySelector("[data-node-shutdown]");
        const installButton = row.querySelector("[data-node-install]");
        const activateButton = row.querySelector("[data-node-activate]");
        const status = row.querySelector("[data-node-status]");
        const progress = row.querySelector("[data-node-progress]");
        stageButton.disabled = true;
        try {
            const report = await nodeRequest(row, stage ? "stage" : null);
            const job = report.stage || {};
            const installation = report.install || {};
            const automatic = report.auto || {};
            const autoBusy = ["queued", "preparing", "waiting", "submitting"].includes(automatic.phase);
            row.preparing = ["checking", "downloading"].includes(job.phase) || ["installing", "activating"].includes(installation.phase);
            const ready = job.phase === "ready";
            const blocked = ["restart_required", "recovery", "installing", "activating"].includes(installation.phase);
            stageButton.disabled = row.preparing || blocked || (!report.update && !stage) || (ready && report.update === job.version);
            startButton.hidden = !report.can_start;
            row.startVersion = report.update || (ready ? job.version : "");
            startButton.disabled = !row.startVersion || autoBusy || row.preparing || blocked;
            stageButton.hidden = installButton.hidden = !!report.can_start || autoBusy;
            rebootButton.disabled = !report.reboot || row.preparing || blocked;
            shutdownButton.disabled = !report.shutdown || row.preparing || blocked;
            installButton.disabled = !(report.can_install && ready) || blocked || row.preparing;
            activateButton.disabled = !report.can_install || installation.phase !== "restart_required";
            row.installVersion = job.version;
            row.activateVersion = installation.version;
            const note = installation.failure === "rolling_back" ? "Gjenoppretter forrige versjon …"
                : installation.failure === "rolled_back" ? "Oppdateringen feilet ved oppstart. Noden har gjenopprettet versjon " + installation.previous + "."
                : installation.failure === "previous_package" ? "Noden kunne ikke verifisere en kopi av den installerte pakken."
                : installation.phase === "installing" ? "Installerer den signerte pakken …"
                : installation.phase === "activating" ? "Kontrollerer noden etter omstart …"
                : installation.phase === "restart_required" ? "Versjon " + installation.version + " er installert og venter på aktivering."
                : installation.phase === "recovery" ? "Oppdateringen trenger oppfølging på noden."
                : installation.phase === "failed" ? "Installasjonen stoppet under forberedelsen."
                : automatic.phase === "waiting" ? "Venter på ledige skrivere før automatisk installasjon."
                : automatic.phase === "failed" ? automatic.problem || "Den automatiske installasjonen mislyktes."
                : autoBusy ? "Klargjør for automatisk installasjon på noden …"
                : row.preparing ? "Noden laster ned og verifiserer pakken fra GitHub …"
                : ready ? "Pakke " + job.version + " er verifisert og klar på noden." +
                    (report.can_install ? "" : " Aktiver oppdateringsagenten og gi hovedserveren installasjonstilgang på noden.")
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
            shutdownButton.disabled = rebootButton.disabled = true;
            installButton.disabled = activateButton.disabled = true;
            progress.hidden = true;
            startButton.disabled = true;
        } finally {
            row.loading = false;
        }
    }

    const labels = {
        reboot: ["Start noden på nytt", "Hele Linux-noden starter på nytt."],
        shutdown: ["Slå av noden", "Hele Linux-noden slås av. Du må starte den igjen ved noden."],
        start: ["Last ned og installer", "Noden klargjør og installerer oppdateringen når skriverne er ledige. Aktivering gjøres etterpå."],
        install: ["Installer oppdateringen", "Den signerte pakken installeres på denne noden."],
        activate: ["Aktiver ny versjon", "Centauri3D-tjenesten på noden starter på nytt."],
    };
    function ask(row, action) {
        selected = row;
        operation = action;
        const [title, explanation] = labels[action];
        document.getElementById("node-reboot-title").textContent = title + " · " + row.querySelector("h4").textContent;
        document.getElementById("node-action-explanation").textContent = action === "start" ? explanation : explanation + " Skriveren må være ledig.";
        document.getElementById("node-action-submit").textContent = title;
        rebootStatus.textContent = "";
        const power = action === "reboot" || action === "shutdown";
        const password = rebootForm.elements.password;
        document.getElementById("node-power-password").hidden = !power;
        password.required = power;
        password.disabled = !power;
        rebootForm.hidden = false;
        dialog.showModal();
    }
    for (const row of rows) {
        row.querySelector("[data-node-access]").onclick = () => showNodeAccess(row);
        row.querySelector("[data-node-stage]").onclick = () => refresh(row, true);
        for (const action of Object.keys(labels)) {
            row.querySelector("[data-node-" + action + "]").onclick = () => ask(row, action);
        }
    }
    rebootForm.onsubmit = async event => {
        event.preventDefault();
        const row = selected;
        const action = operation;
        const submit = rebootForm.querySelector("button");
        submit.disabled = true;
        rebootStatus.textContent = "Kontrollerer noden …";
        try {
            const password = rebootForm.elements.password.value;
            rebootForm.elements.password.value = "";
            const target = action === "start" ? row.startVersion : action === "install" ? row.installVersion : action === "activate" ? row.activateVersion : "";
            await nodeRequest(row, action, password, target);
            rebootStatus.textContent = action === "reboot" ? "Noden starter på nytt om noen sekunder."
                : action === "shutdown" ? "Noden slår seg av om noen sekunder." : "Noden har startet handlingen.";
            rebootForm.hidden = true;
            row.querySelector("[data-node-status]").textContent = rebootStatus.textContent;
            if (action !== "reboot" && action !== "shutdown") refresh(row);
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
