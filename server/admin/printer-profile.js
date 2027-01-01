"use strict";

const form = document.getElementById("printer-profile");
const limits = document.getElementById("profile-limits");
const limitFields = Array.from(limits.querySelectorAll("input"));
const preview = document.querySelector(".profile-preview");
const diagram = preview.querySelector(".profile-diagram");
const plate = preview.querySelector(".profile-plate");
const zero = preview.querySelector(".profile-zero");
const caption = preview.querySelector("figcaption");
const dimensions = new Intl.NumberFormat(document.documentElement.lang, {maximumFractionDigits: 2});

function showPlate() {
    const [x, y, z] = ["x", "y", "z"].map(key => form.elements[key].valueAsNumber);
    const round = form.elements.shape.value === "circle";
    form.elements.y.setCustomValidity(round && y !== x && Number.isFinite(y) && Number.isFinite(x)
        ? "En rund byggeplate må ha samme mål for X og Y." : "");
    const [offsetX, offsetY] = ["origin_x", "origin_y"].map(key => {
        const field = form.elements[key];
        return field.validity.valid && field.value === "" ? 0 : field.valueAsNumber;
    });
    preview.hidden = ![x, y, z].every(size => size >= 1 && size <= 3000) || (round && x !== y)
        || ![offsetX, offsetY].every(offset => Math.abs(offset) <= 3000);
    if (preview.hidden) return;
    const anchor = form.elements.origin.value === "center" ? 0.5 : 0;
    const zeroX = x * anchor + offsetX, zeroY = y * anchor + offsetY;
    const minX = Math.min(0, zeroX), minY = Math.min(0, zeroY);
    const width = Math.max(x, zeroX) - minX, height = Math.max(y, zeroY) - minY;
    const scale = 150 / Math.max(width, height);
    const px = value => value * scale + "px";
    diagram.style.width = px(width);
    diagram.style.height = px(height);
    plate.style.width = px(x);
    plate.style.height = px(y);
    plate.style.left = px(-minX);
    plate.style.bottom = px(-minY);
    plate.classList.toggle("round", round);
    zero.style.left = px(zeroX - minX);
    zero.style.bottom = px(zeroY - minY);
    caption.textContent = [x, y, z].map(value => dimensions.format(value)).join(" × ") + " mm (X × Y × Z)";
}

form.addEventListener("input", showPlate);
limits.addEventListener("invalid", () => { limits.open = true; }, true);
document.getElementById("profile-reset-offset").addEventListener("click", () => {
    form.elements.origin_x.value = "";
    form.elements.origin_y.value = "";
    showPlate();
});
showPlate();

const fetchSuggestion = document.getElementById("profile-fetch");
const useSuggestion = document.getElementById("profile-use");
const sourceStatus = document.getElementById("profile-source");
const sourceLabels = {
    cc1: "CC1",
    elegoo_cc1_specs: "ELEGOO (modellspesifikasjon)",
    moonraker: "Moonraker (aksevandring)",
    octoprint: "Aktiv OctoPrint-profil",
    reprap: "RepRapFirmware (aksegrenser)",
};
let suggestion;

fetchSuggestion.addEventListener("click", async () => {
    fetchSuggestion.disabled = true;
    useSuggestion.hidden = true;
    sourceStatus.hidden = false;
    sourceStatus.textContent = "Henter forslag …";
    try {
        const response = await fetch(form.dataset.suggest, {
            method: "POST",
            headers: {"X-Centauri3D-CSRF": form.elements.csrf.value},
        });
        const result = await response.json();
        if (!response.ok) throw new Error(result.error || "Kunne ikke hente forslag.");
        suggestion = result.fields;
        const {x, y, z} = suggestion;
        const volume = x && y && z ? " · " + [x, y, z].map(value => dimensions.format(value)).join(" × ") + " mm" : "";
        sourceStatus.textContent = sourceLabels[result.source] + volume + ". Kontroller alle verdier før du lagrer.";
        useSuggestion.hidden = false;
    } catch (error) {
        sourceStatus.textContent = error.message;
    } finally {
        fetchSuggestion.disabled = false;
    }
});

useSuggestion.addEventListener("click", () => {
    const keys = ["model", "x", "y", "z", "shape", "origin", "kinematics", "extruders", "nozzle", "heated_bed", "heated_chamber"];
    for (const key of keys) {
        if (!Object.hasOwn(suggestion, key)) continue;
        const field = form.elements[key];
        if (field.type === "checkbox") field.checked = suggestion[key];
        else field.value = suggestion[key];
    }
    for (const field of limitFields) {
        const key = field.name.slice("limit_".length);
        if (suggestion.limits && Object.hasOwn(suggestion.limits, key)) {
            field.value = suggestion.limits[key];
            limits.open = true;
        }
    }
    useSuggestion.hidden = true;
    showPlate();
});
