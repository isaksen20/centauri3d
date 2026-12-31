"use strict";

(() => {
    const message = get("octo-message");
    const settings = get("octo-settings");
    const autoconnect = get("octo-autoconnect");
    const restart = get("octo-restart");
    const plugins = get("octo-plugins");
    const history = get("octo-history");
    let busy = false;
    let shown = "";

    function element(tag, value) {
        const item = document.createElement(tag);
        item.textContent = value;
        return item;
    }

    function button(label, action, confirmMessage = "") {
        const item = element("button", label);
        item.type = "button";
        item.onclick = () => {
            if (!confirmMessage || window.confirm(confirmMessage)) load(action);
        };
        return item;
    }

    function pluginRow(plugin, report, available) {
        const item = document.createElement("article");
        item.className = "stack";
        item.append(element("strong", [plugin.name || plugin.key, plugin.version].filter(Boolean).join(" · ")));
        if (available) {
            if (plugin.description) item.append(element("p", plugin.description));
            if (report.can_install) item.append(button("Installer", {action: "install", plugin: plugin.key}, "Installere " + plugin.name + " på denne noden?"));
            return item;
        }
        const meta = [plugin.bundled ? "Medfølger OctoPrint" : "", plugin.enabled ? "Aktiv" : "Deaktivert"];
        if (plugin.pending) meta.push("Venter på omstart");
        item.append(element("p", meta.filter(Boolean).join(" · ")));
        const actions = document.createElement("div");
        actions.className = "printer-actions";
        if (report.can_install && plugin.can_toggle) {
            actions.append(button(plugin.enabled ? "Deaktiver" : "Aktiver",
                {action: plugin.enabled ? "disable" : "enable", plugin: plugin.key}));
        }
        if (report.can_install && plugin.can_uninstall) {
            actions.append(button("Avinstaller", {action: "uninstall", plugin: plugin.key}, "Avinstallere " + (plugin.name || plugin.key) + " fra denne noden?"));
        }
        if (actions.childElementCount) item.append(actions);
        return item;
    }

    function render(report) {
        settings.hidden = false;
        get("octo-status").textContent = ["OctoPrint " + report.version, report.port, report.baud ? report.baud + " baud" : "", report.safe_mode ? "Sikker modus" : ""].filter(Boolean).join(" · ");
        autoconnect.checked = report.auto_connect;
        autoconnect.disabled = !report.can_change;
        restart.hidden = !report.can_restart;
        const installed = report.plugins || [];
        const catalog = (report.catalog || []).filter(entry => !installed.some(plugin => plugin.key === entry.key));
        const external = installed.filter(plugin => !plugin.bundled);
        const bundled = installed.filter(plugin => plugin.bundled);
        const sections = [element("h3", "Installerte plugins"), ...external.map(plugin => pluginRow(plugin, report, false))];
        if (!external.length) sections.push(element("p", "Ingen eksterne plugins er installert på denne noden."));
        if (catalog.length) sections.push(element("h3", "Centauri3D-katalog"), ...catalog.map(plugin => pluginRow(plugin, report, true)));
        if (bundled.length) {
            const details = document.createElement("details");
            details.append(element("summary", "Medfølgende OctoPrint-plugins"), ...bundled.map(plugin => pluginRow(plugin, report, false)));
            sections.push(details);
        }
        plugins.replaceChildren(...sections);
        const outcomes = {completed: "Fullført", cancelled: "Avbrutt", failed: "Feilet"};
        const jobs = (report.jobs || []).map(job => element("p",
            [job.file, outcomes[job.outcome] || job.outcome, job.time ? new Date(job.time * 1000).toLocaleString() : "", job.duration ? Math.round(job.duration / 60) + " min" : ""].filter(Boolean).join(" · ")));
        history.replaceChildren(...(jobs.length ? [element("h3", "Jobbhistorikk"), ...jobs] : []));
        message.textContent = report.notice || (report.can_install ? "" : "Du trenger installasjonstilgang på noden for å administrere plugins.");
    }

    async function load(action) {
        if (!printer || tab !== "plugins") return;
        const id = printer.value;
        if (busy && id === shown) return;
        if (id !== shown || !action) {
            settings.hidden = true;
            plugins.replaceChildren();
            history.replaceChildren();
        }
        shown = id;
        busy = true;
        message.textContent = action ? "Utfører OctoPrint-handlingen …" : "Henter OctoPrint-status …";
        try {
            const reply = await request("octoprint", {}, action ? JSON.stringify(action) : undefined);
            if (tab !== "plugins" || printer.value !== id) return;
            if (action?.action === "restart") {
                message.textContent = reply.notice;
                setTimeout(() => { if (printer.value === id) load(); }, 2000);
                return;
            }
            render(reply);
        } catch (err) {
            if (tab === "plugins" && printer.value === id) {
                message.textContent = err.message || "Kunne ikke hente OctoPrint-status.";
                if (action?.action === "autoconnect") autoconnect.checked = !action.auto_connect;
            }
        } finally {
            if (shown === id) busy = false;
        }
    }

    document.addEventListener("centauri-octoprint", () => load());
    get("octo-refresh").onclick = () => load();
    autoconnect.onchange = () => {
        if (busy) autoconnect.checked = !autoconnect.checked;
        else load({action: "autoconnect", auto_connect: autoconnect.checked});
    };
    restart.onclick = () => {
        if (window.confirm("Starte OctoPrint på nytt på den valgte noden?")) load({action: "restart"});
    };
})();
