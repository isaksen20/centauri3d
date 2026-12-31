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
