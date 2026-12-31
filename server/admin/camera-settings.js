"use strict";

for (const slider of document.querySelectorAll("input[data-output]")) {
    slider.oninput = () => {
        document.getElementById(slider.dataset.output).value = slider.value + " %";
    };
}

const preview = document.getElementById("picture-preview");
const reload = () => {
    preview.src = "/admin/camera/preview?t=" + Date.now();
};
const reloadButton = document.getElementById("reload-picture");
if (reloadButton) reloadButton.onclick = reload;
if (preview && new URLSearchParams(location.search).has("saved")) {
    setTimeout(reload, 1800);
}
