"use strict";

(() => {
    const get = id => document.getElementById(id);
    const section = get("addon-updates");
    if (!section) return;
    const inBell = Boolean(section.closest("#server-alerts"));
    const list = get("addon-update-list");
    const message = get("addon-update-message");
    const confirm = get("addon-update-confirm");
    const form = get("addon-update-form");
    let fingerprint = "";
    let selected = null;
    let sending = false;

    function setMessage(text) {
        message.textContent = text;
        message.hidden = !text;
    }

    function reset() {
        selected = null;
        form.reset();
        form.hidden = true;
    }

    function render(rows) {
        const visible = rows.filter(row => row.available || ["waiting", "installing", "failed"].includes(row.phase));
        const next = JSON.stringify(visible);
        if (fingerprint === next) return;
        fingerprint = next;
        if (selected && !visible.some(row => row.id === selected.id && row.node === selected.node)) reset();
        section.hidden = visible.length === 0;
        list.replaceChildren(...visible.map(row => {
            const card = document.createElement("article");
            card.className = "stack";
            const name = document.createElement("strong");
            name.textContent = row.host ? row.name + " · " + row.host : row.name;
            const status = document.createElement("p");
            status.textContent = row.phase === "waiting" ? "Venter på at skriverne skal bli ledige." :
                row.phase === "installing" ? "Installerer oppdateringen." :
                    [row.available ? row.installed + " → " + row.available : row.installed, row.message].filter(Boolean).join(" · ");
            card.append(name, status);
            if (row.available && row.can_update) {
                const button = document.createElement("button");
                button.type = "button";
                button.textContent = "Oppdater";
                button.onclick = () => {
                    if (sending) return;
                    selected = row;
                    setMessage("");
                    confirm.textContent = name.textContent + " " + row.available;
                    form.hidden = false;
                    form.elements.password.focus();
                };
                card.append(button);
            }
            return card;
        }));
    }

    async function poll() {
        if (inBell || document.hidden) return;
        try {
            const response = await fetch("/admin/updates/addons", {cache: "no-store"});
            if (!response.ok) throw new Error("Kunne ikke sjekke oppdateringer for tillegg.");
            render(await response.json());
        } catch (err) {
            section.hidden = false;
            setMessage(err.message);
        }
    }

    get("addon-update-cancel").onclick = reset;
    if (inBell) section.closest("dialog").addEventListener("close", reset);
    form.onsubmit = async event => {
        event.preventDefault();
        if (!selected || sending) return;
        const password = form.elements.password.value;
        const row = selected;
        form.elements.password.value = "";
        sending = true;
        form.querySelector("button").disabled = true;
        try {
            const response = await fetch("/admin/updates/addons", {
                method: "POST",
                headers: {"Content-Type": "application/json", "X-Centauri3D-CSRF": section.dataset.csrf},
                body: JSON.stringify({addon: row.id, node: row.node || "", password}),
            });
            const result = await response.json();
            if (!response.ok) throw new Error(result.error || "Kunne ikke starte oppdateringen.");
            reset();
            setMessage("Oppdateringen er lagt i kø.");
            poll();
        } catch (err) {
            setMessage(err.message);
        } finally {
            sending = false;
            form.querySelector("button").disabled = false;
        }
    };
    if (inBell) document.addEventListener("centauri-addons", event => render(event.detail));
    else {
        poll();
        setInterval(poll, 5000);
    }
})();
