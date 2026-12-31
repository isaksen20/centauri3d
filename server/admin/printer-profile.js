"use strict";

const form = document.getElementById("printer-profile");
const preview = document.querySelector(".profile-preview");
const plate = preview.querySelector(".profile-plate");
const caption = preview.querySelector("figcaption");
const dimensions = new Intl.NumberFormat(document.documentElement.lang, {maximumFractionDigits: 2});

function showPlate() {
    const [x, y, z] = ["x", "y", "z"].map(key => form.elements[key].valueAsNumber);
    const round = form.elements.shape.value === "circle";
    form.elements.y.setCustomValidity(round && y !== x && Number.isFinite(y) && Number.isFinite(x)
        ? "En rund byggeplate må ha samme mål for X og Y." : "");
    preview.hidden = ![x, y, z].every(size => size >= 1 && size <= 3000) || (round && x !== y);
    if (preview.hidden) return;
    plate.style.width = 150 * x / Math.max(x, y) + "px";
    plate.style.height = 150 * y / Math.max(x, y) + "px";
    plate.classList.toggle("round", round);
    plate.classList.toggle("center", form.elements.origin.value === "center");
    caption.textContent = [x, y, z].map(value => dimensions.format(value)).join(" × ") + " mm (X × Y × Z)";
}

form.addEventListener("input", showPlate);
showPlate();

const fetchSuggestion = document.getElementById("profile-fetch");
const useSuggestion = document.getElementById("profile-use");
const sourceStatus = document.getElementById("profile-source");
const sourceLabels = {
    cc1: "CC1",
    elegoo_cc1_specs: "ELEGOO (modellspesifikasjon)",
    moonraker: "Moonraker (aksevandring)",
    octoprint: "Aktiv OctoPrint-profil",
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
    useSuggestion.hidden = true;
    showPlate();
});
