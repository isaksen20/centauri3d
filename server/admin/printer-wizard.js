"use strict";

const printerForm = document.getElementById("manual-printer");
const probeButton = document.getElementById("printer-test");
const result = document.getElementById("printer-test-result");
const drivers = {cc1: "Centauri Carbon", moonraker: "Klipper / Moonraker", octoprint: "OctoPrint", marlin: "Marlin USB"};
const states = {idle: "Klar", offline: "Frakoblet", busy: "Opptatt", printing: "Skriver ut", paused: "På pause", error: "Feil"};
printerForm.addEventListener("input", () => { result.hidden = true; });
probeButton.onclick = async () => {
    if (!printerForm.reportValidity()) return;
    probeButton.disabled = true;
    result.hidden = false;
    result.textContent = "Tester tilkoblingen …";
    try {
        const fields = new URLSearchParams(new FormData(printerForm));
        const response = await fetch("/admin/control/printer-test", {
            method: "POST",
            headers: {"X-Centauri3D-CSRF": fields.get("csrf")},
            body: fields,
        });
        const report = await response.json();
        if (!response.ok) throw new Error(report.error || "Kunne ikke teste tilkoblingen.");
        result.textContent = report.pairing_required
            ? "Velg Legg til skriver for å be om godkjenning på USB-noden."
            : [drivers[report.kind], report.address, states[report.state] || "Ukjent skriverstatus"].filter(Boolean).join(" · ");
    } catch (error) {
        result.textContent = error.message;
    } finally {
        probeButton.disabled = false;
    }
};
