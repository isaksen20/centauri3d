"use strict";

(() => {
    const get = id => document.getElementById(id);
    const csrf = document.querySelector(".control-shell").dataset.csrf;
    const bell = get("server-alerts-button");
    const counter = get("server-alert-count");
    const alertDialog = get("server-alerts");
    const powerForm = get("host-power-form");
    const powerDialog = get("host-power");
    const powerStatus = get("host-power-status");
    let last = {};
    let pending = false;
    let timer = null;

    function showAlerts({update, stage = {}, install = {}, auto = {}, can_start: canStart, problems = [], addons = [], power, offline = false}) {
        const visibleAddons = addons.filter(addon => addon.available || ["waiting","installing","failed"].includes(addon.phase));
        const count = Number(Boolean(update)) + problems.length + visibleAddons.length;
        document.dispatchEvent(new CustomEvent("centauri-addons", {detail: offline ? [] : visibleAddons}));
        bell.setAttribute("aria-label", count ? "Servervarsler: " + count + " aktive" : "Servervarsler");
        counter.hidden = !count;
        counter.textContent = count;
        get("server-alert-empty").hidden = Boolean(count);
        get("server-alert-empty").textContent = "Ingen aktive servervarsler.";
        const error = get("server-alert-error");
        error.hidden = !problems.length;
        error.textContent = problems.join(" ");
        get("server-alert-update").hidden = !update;
        if (update) {
            get("server-update-title").textContent = "Serveroppdatering " + update + " er tilgjengelig";
            const busy = stage.phase === "checking" || stage.phase === "downloading";
            const ready = stage.phase === "ready" && stage.version === update;
            const autoBusy = ["queued", "preparing", "waiting", "submitting"].includes(auto.phase);
            const installing = ["installing", "activating", "restart_required", "recovery"].includes(install.phase);
            const progress = get("server-update-progress");
            progress.hidden = !busy;
            if (busy && stage.size > 0) {
                progress.max = stage.size;
                progress.value = stage.received || 0;
            } else {
                progress.removeAttribute("value");
            }
            get("server-update-status").textContent = install.failure === "rolling_back"
                ? "Gjenoppretter forrige versjon."
                : install.failure === "rolled_back" ? "Forrige versjon er gjenopprettet. Se Oppdateringer."
                : install.phase === "restart_required"
                ? "Pakken er installert. Aktiver den nye versjonen under Oppdateringer."
                : install.phase === "installing" ? "Serveren installerer den signerte pakken."
                : install.phase === "activating" ? "Kontrollerer den nye versjonen etter omstart."
                : install.phase === "recovery" ? "Se Oppdateringer for gjenopprettingsstatus."
                : auto.phase === "waiting" ? "Venter på ledige skrivere før automatisk installasjon."
                : autoBusy ? "Klargjør for automatisk installasjon."
                : ready ? "Pakken er verifisert. Fortsett under Oppdateringer."
                : busy ? "Serveren laster ned og verifiserer pakken."
                : "Du kan starte klargjøringen her. Varselet blir stående til den nye versjonen kjører.";
            get("server-update-start").hidden = canStart || busy || ready || installing || autoBusy;
            const automatic = get("server-update-auto");
            automatic.hidden = !canStart || busy || installing || autoBusy || offline;
            automatic.elements.version.value = update;
        }
        powerForm.hidden = !power;
        get("host-power-enable").hidden = power || offline;
        get("host-power-note").textContent = offline ? "Kunne ikke sjekke strømstyring." : power
            ? "Endringen gjelder hele Linux-serveren. Skriverne må være ledige."
            : "Strømstyring må aktiveres lokalt på serveren.";
    }

    async function poll() {
        clearTimeout(timer);
        if (pending || document.hidden) return;
        pending = true;
        try {
            const response = await fetch("/admin/control/alerts", {cache: "no-store"});
            if (!response.ok) throw new Error(response.status === 401 ? "Logg inn på nytt." : "Mistet kontakt med serveren.");
            last = await response.json();
            showAlerts(last);
        } catch (err) {
            const message = err.message === "Logg inn på nytt." ? err.message : "Mistet kontakt med serveren.";
            showAlerts({...last, problems: [message], power: false, offline: true});
        } finally {
            pending = false;
            const busy = ["checking", "downloading"].includes(last.stage?.phase) || last.addons?.some(addon => addon.phase === "waiting" || addon.phase === "installing");
            timer = setTimeout(poll, busy ? 2000 : 15000);
        }
    }

    bell.onclick = () => {
        alertDialog.showModal();
        poll();
    };
    alertDialog.onclose = () => { get("server-update-auto").elements.password.value = ""; };
    get("host-power-button").onclick = () => {
        powerStatus.hidden = true;
        powerDialog.showModal();
        poll();
    };
    powerForm.onsubmit = async event => {
        event.preventDefault();
        const action = event.submitter?.value;
        if (action !== "reboot" && action !== "shutdown") return;
        const password = powerForm.elements.password;
        const buttons = powerForm.querySelectorAll("button");
        buttons.forEach(button => { button.disabled = true; });
        powerStatus.hidden = false;
        powerStatus.classList.remove("error");
        powerStatus.textContent = "Kontrollerer at serveren kan utføre handlingen …";
        const data = new URLSearchParams({action, password: password.value});
        password.value = "";
        try {
            const response = await fetch("/admin/control/power", {
                method: "POST",
                headers: {"X-Centauri3D-CSRF": csrf},
                body: data,
            });
            const result = await response.json();
            if (!response.ok) throw new Error(result.error || "Kunne ikke utføre strømhandlingen.");
            powerStatus.textContent = action === "reboot" ? "Serveren starter på nytt om noen sekunder." : "Serveren slår seg av om noen sekunder.";
            powerForm.hidden = true;
        } catch (err) {
            powerStatus.classList.add("error");
            powerStatus.textContent = err.message;
        } finally {
            buttons.forEach(button => { button.disabled = false; });
        }
    };
    powerDialog.onclose = () => { powerForm.elements.password.value = ""; };
    document.addEventListener("visibilitychange", poll);
    poll();
})();
