"use strict";

const copyStatus = document.getElementById("octo-slicer-copy-status");
for (const button of document.querySelectorAll("[data-copy]")) {
    button.onclick = async () => {
        const field = document.getElementById(button.dataset.copy);
        try {
            await navigator.clipboard.writeText(field.value);
            copyStatus.textContent = "Kopiert.";
        } catch {
            field.focus();
            field.select();
            copyStatus.textContent = "Teksten er valgt. Kopier den med Ctrl+C.";
        }
    };
}
for (const button of document.querySelectorAll("[data-confirm]")) {
    button.onclick = () => window.confirm(button.dataset.confirm);
}
