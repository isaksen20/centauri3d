"use strict";

const get = id => document.getElementById(id);
const printer = get("printer");
const touch = document.body.dataset.view === "touch";
const csrf = document.querySelector(".control-shell").dataset.csrf;
const message = get("control-message");
const panels = document.querySelectorAll("[data-content]");
const tabs = document.querySelectorAll("[data-panel]");
const sidebar = document.querySelector(".control-sidebar");
const names = {idle: "Klar", printing: "Skriver ut", paused: "På pause", error: "Feil", busy: "Opptatt", offline: "Frakoblet"};
const colors = ["#48ff12", "#75adff", "#ffba76", "#e5b3f8"];
let tab = touch ? "overview" : "temperature";
let status = {};
let temperatureHistory = [];
let selected = "";
let pending = false;
let polling = false;
let cameraSource = "";
let jogCameraSource = "";
let jogZoom = 0;
let jogStep = 1;
let modelSource = "";
let fileVersion = 0;

function address(route, params = {}) {
    return "/admin/control/" + route + "?" + new URLSearchParams({id: printer.value, ...params});
}

async function request(route, params, body) {
    const options = body === undefined ? {} : {
        method: "POST",
        headers: {"X-Centauri3D-CSRF": csrf},
        body
    };
    const response = await fetch(address(route, params), options);
    const result = await response.json();
    if (!response.ok) throw new Error(result.error || "Kunne ikke fullføre forespørselen.");
    return result;
}

function showMessage(text = "") {
    message.textContent = text;
    message.hidden = !text;
}

function updateImage(image, placeholder, source) {
    image.hidden = true;
    placeholder.hidden = !source;
    if (!source) {
        image.removeAttribute("src");
        return;
    }
    image.onload = () => {
        image.hidden = false;
        placeholder.hidden = true;
    };
    image.onerror = () => {
        image.hidden = true;
        placeholder.hidden = false;
    };
    image.src = source;
}

function showTab(next) {
    tab = next;
    for (const panel of panels) panel.hidden = panel.dataset.content !== tab;
    for (const button of tabs) button.setAttribute("aria-pressed", String(button.dataset.panel === tab));
    if (touch) {
        get("job").hidden = tab !== "overview";
        get("files-panel").hidden = tab !== "file-preview";
    }
    if (tab === "timelapses" && printer) loadVideos().catch(error => showMessage(error.message));
    if (tab === "plugins" && printer) document.dispatchEvent(new Event("centauri-octoprint"));
    renderCamera();
    renderJogCamera();
    if (tab === "temperature") drawChart();
}

function renderCamera() {
    const card = get("camera-card");
    card.hidden = touch || tab !== "temperature" || !status.caps?.camera;
    if (card.hidden && card.classList.contains("camera-expanded")) closeCameraFullscreen();
    get("camera-printer").textContent = printer ? "· " + printer.selectedOptions[0].textContent : "";
    const settings = get("camera-settings-shortcut");
    settings.hidden = !status.camera_settings;
    if (status.camera_settings && printer) settings.href = "/admin/camera?" + new URLSearchParams({id: printer.value});
    else settings.removeAttribute("href");
    const next = card.hidden ? "" : address("data/camera", {preview: "1"});
    if (cameraSource === next) return;
    cameraSource = next;
    const camera = get("camera");
    if (next) {
        get("camera-retry").hidden = true;
        camera.hidden = false;
        camera.src = next;
    } else {
        camera.removeAttribute("src");
    }
}

function updateJogCameraCrop(camera) {
    const {naturalWidth: width, naturalHeight: height} = camera;
    if (!width || !height) return;
    const longer = Math.max(width, height);
    const cover = longer / Math.min(width, height);
    // Fit the frame's full diagonal inside the circular camera window.
    const fit = longer / Math.hypot(width, height);
    const scale = jogZoom >= 0 ? cover * (1 + jogZoom * .5) : cover + (fit - cover) * (-jogZoom * .5);
    camera.style.transform = "scale(" + scale + ")";
}

function renderJogCamera() {
    if (!printer) return;
    const camera = get("jog-camera");
    const fallback = get("jog-camera-status");
    const retry = get("jog-camera-retry");
    const next = !touch && tab === "movement" && status.caps?.motion && status.caps.camera
        ? address("data/camera", {preview: "1"}) : "";
    get("jog-zoom-in").disabled = !next || jogZoom >= 4;
    get("jog-zoom-out").disabled = !next || jogZoom <= -2;
    updateJogCameraCrop(camera);
    if (jogCameraSource === next) return;
    jogCameraSource = next;
    camera.hidden = true;
    fallback.hidden = false;
    fallback.textContent = touch ? "" : next ? "Henter kamerabilde …" : "Ingen kamera";
    retry.hidden = true;
    if (!next) {
        camera.removeAttribute("src");
        return;
    }
    camera.onload = () => {
        if (jogCameraSource !== next) return;
        updateJogCameraCrop(camera);
        camera.hidden = false;
        fallback.hidden = true;
        retry.hidden = true;
    };
    camera.onerror = () => {
        if (jogCameraSource !== next) return;
        camera.hidden = true;
        fallback.hidden = true;
        retry.hidden = false;
    };
    camera.src = next;
}

function setCameraFullscreen(expanded) {
    get("camera-card").classList.toggle("camera-expanded", expanded);
    get("camera-printer").hidden = !expanded;
    const button = get("camera-fullscreen");
    button.textContent = expanded ? "Avslutt fullskjerm" : "Fullskjerm";
    button.setAttribute("aria-pressed", String(expanded));
    if (!get("camera-card").hidden) button.focus();
}

async function openCameraFullscreen() {
    const card = get("camera-card");
    if (card.hidden || card.classList.contains("camera-expanded")) return;
    setCameraFullscreen(true);
    if (typeof card.requestFullscreen === "function") {
        try {
            await card.requestFullscreen();
            if (!card.classList.contains("camera-expanded") && document.fullscreenElement === card) {
                await document.exitFullscreen();
            }
            return;
        } catch {
            // The overlay remains available on browsers that reject native fullscreen.
        }
    }
    if (card.classList.contains("camera-expanded")) {
        history.pushState({...history.state, centauriCamera: true}, "");
    }
}

function closeCameraFullscreen() {
    setCameraFullscreen(false);
    if (document.fullscreenElement === get("camera-card")) {
        document.exitFullscreen().catch(() => {});
    } else if (history.state?.centauriCamera) {
        history.back();
    }
}

get("camera-fullscreen").onclick = () => {
    if (get("camera-card").classList.contains("camera-expanded")) closeCameraFullscreen();
    else openCameraFullscreen();
};
document.addEventListener("fullscreenchange", () => {
    if (!document.fullscreenElement && !history.state?.centauriCamera) setCameraFullscreen(false);
});
window.addEventListener("popstate", () => {
    if (!history.state?.centauriCamera && get("camera-card").classList.contains("camera-expanded")) {
        setCameraFullscreen(false);
    }
});
document.addEventListener("keydown", event => {
    if (event.key === "Escape" && !document.fullscreenElement &&
        get("camera-card").classList.contains("camera-expanded")) closeCameraFullscreen();
});

function drawChart() {
    const canvas = get("chart");
    const width = canvas.clientWidth;
    const height = canvas.clientHeight;
    if (width === 0 || height === 0) return;
    const pixelRatio = Math.min(window.devicePixelRatio || 1, 2);
    const backingWidth = Math.round(width * pixelRatio);
    const backingHeight = Math.round(height * pixelRatio);
    if (canvas.width !== backingWidth || canvas.height !== backingHeight) {
        canvas.width = backingWidth;
        canvas.height = backingHeight;
    }
    const ctx = canvas.getContext("2d");
    ctx.setTransform(backingWidth / width, 0, 0, backingHeight / height, 0, 0);
    const left = 50, top = 16, bottom = height - 34, right = width - 20;
    const heaters = Object.keys(status.temps || {}).slice(0, colors.length);
    const readings = temperatureHistory.flatMap(sample => heaters.map(name => sample.temps[name]?.actual || 0));
    const max = Math.max(100, Math.ceil(Math.max(0, ...readings) / 50) * 50);
    const end = Date.now();
    const start = end - Math.max(60000, end - (temperatureHistory[0]?.time || end));
    ctx.clearRect(0, 0, width, height);
    ctx.font = "12px system-ui";
    ctx.fillStyle = "#aeb8b3";
    ctx.strokeStyle = "#313735";
    const ticks = height < 145 ? 3 : 5;
    for (let i = 0; i <= ticks; i++) {
        const y = bottom - (bottom - top) * i / ticks;
        ctx.beginPath();
        ctx.moveTo(left, y);
        ctx.lineTo(right, y);
        ctx.stroke();
        ctx.fillText(String(Math.round(max * i / ticks)) + "°", 8, y + 4);
    }
    ctx.fillText(Math.ceil((end - start) / 60000) + " min siden", left, height - 10);
    ctx.fillText("Nå", right - 20, height - 10);
    heaters.forEach((name, index) => {
        ctx.beginPath();
        ctx.strokeStyle = colors[index];
        ctx.lineWidth = 2;
        let connected = false;
        for (const sample of temperatureHistory) {
            const value = sample.temps[name]?.actual;
            if (!Number.isFinite(value)) {
                connected = false;
                continue;
            }
            const x = left + (right - left) * (sample.time - start) / (end - start);
            const y = bottom - (bottom - top) * value / max;
            if (connected) ctx.lineTo(x, y);
            else ctx.moveTo(x, y);
            connected = true;
        }
        ctx.stroke();
    });
    ctx.lineWidth = 1;
    get("chart-legend").textContent = heaters.join(" · ") || "Ingen temperaturmålinger ennå";
}

function renderTemperatures(container) {
    const heaters = status.heaters || {};
    const temps = status.temps || {};
    const signature = JSON.stringify([heaters, Object.keys(temps)]);
    if (container.dataset.heaters !== signature) {
        container.dataset.heaters = signature;
        const rows = [];
        for (const name of new Set([...Object.values(heaters), ...Object.keys(temps)])) {
            const heater = Object.keys(heaters).find(key => heaters[key] === name);
            const row = document.createElement(heater ? "form" : "div");
            row.className = "heater";
            const text = document.createElement("p");
            const output = document.createElement("output");
            output.dataset.temperature = name;
            text.append(name, output);
            row.append(text);
            if (heater) {
                const label = document.createElement("label");
                const target = document.createElement("input");
                target.type = "number";
                target.min = "0";
                target.required = true;
                target.value = Number.isFinite(temps[name]?.target) ? temps[name].target : "";
                label.append("Mål °C", target);
                const submit = document.createElement("button");
                submit.textContent = "Sett";
                row.append(label, submit);
                row.onsubmit = event => {
                    event.preventDefault();
                    perform(() => command({command: "temperature", heater, value: target.valueAsNumber}));
                };
            }
            rows.push(row);
        }
        container.replaceChildren(...rows);
    }
    for (const output of container.querySelectorAll("output")) {
        const temperature = temps[output.dataset.temperature]?.actual;
        output.textContent = Number.isFinite(temperature) ? temperature.toFixed(1) + " °C" : "—";
    }
}

function renderState() {
    const event = status.failure_detection;
    get("failure-warning").hidden = !event;
    if (event) {
        const action = event.pause === "failed" ? " · Pause mislyktes" :
            event.pause === "requested" ? " · Pause sendt til skriveren" : "";
        get("failure-detail").textContent = event.file + action;
        get("failure-image").href = address("data/failure-image", {event: event.id});
    }
    const caps = status.caps || {};
    const connected = ["idle", "printing", "paused", "busy"].includes(status.state);
    const active = ["printing", "paused", "busy"].includes(status.state) && status.filename;
    const filename = active ? status.filename : "";
    const progress = Number.isFinite(status.progress) && active ? Math.max(0, Math.min(100, status.progress)) : null;
    const serial = status.usb_connection;
    get("state").textContent = serial?.active ? "Kobler til …" : (names[status.state] || "Ukjent status");
    get("connect-serial").hidden = !status.usb_reconnect || status.state !== "offline" || Boolean(serial?.active);
    get("connect-serial").disabled = pending;
    get("disconnect-serial").hidden = !status.usb_reconnect || status.state !== "idle";
    get("disconnect-serial").disabled = pending;
    get("show-octoprint").hidden = !status.octoprint_management;
    get("serial-error").hidden = status.state !== "offline" || !serial?.error;
    get("serial-error").textContent = serial?.error || "";
    get("filename").textContent = filename || "Ingen aktiv utskrift";
    get("percent").textContent = progress === null ? "—" : Math.round(progress) + " %";
    get("progress").value = progress ?? 0;
    get("remaining").textContent = active && Number.isFinite(status.remaining) ? Math.ceil(status.remaining / 60) + " min igjen" : "";
    const source = filename ? address("data/preview", {file: filename}) : "";
    if (modelSource !== source) {
        modelSource = source;
        updateImage(get("model-image"), get("model-placeholder"), source);
        get("model-placeholder").hidden = false;
    }
    const paused = status.state === "paused";
    const pause = get("pause");
    pause.textContent = paused ? "Fortsett" : "Pause";
    pause.dataset.command = paused ? "resume" : "pause";
    pause.disabled = pending || !caps.printControl || !["printing", "paused"].includes(status.state);
    get("cancel").disabled = pending || !caps.printControl || !["printing", "paused", "busy"].includes(status.state);
    get("upload").disabled = pending || !caps.upload || status.state !== "idle";
    get("start").disabled = pending || !selected || !caps.printControl || status.state !== "idle";
    pause.hidden = caps.readOnly === true;
    get("cancel").hidden = caps.readOnly === true;
    get("upload").closest("label").hidden = caps.readOnly === true;
    get("start").hidden = caps.readOnly === true;
    get("motion").hidden = !caps.motion;
    for (const button of document.querySelectorAll("#motion [data-axis]")) {
        const axis = button.dataset.axis;
        const axes = status.motion_axes;
        button.disabled = pending || status.state !== "idle" || Boolean(axes && (axis === "xyz" ? !axes.x || !axes.y || !axes.z : !axes[axis]));
    }
    const cc1 = printer?.selectedOptions[0]?.dataset.kind === "cc1";
    get("jog-z-up").textContent = cc1 ? "Z ↑" : "Z+";
    get("jog-z-down").textContent = cc1 ? "Z ↓" : "Z−";
    get("speed-panel").hidden = !caps.speed;
    for (const field of get("speed-form").elements) field.disabled = pending || !connected || caps.speed_enabled === false;
    if (!touch) document.querySelector('[data-panel="timelapses"]').hidden = !caps.timelapse;
    if (!caps.timelapse && tab === "timelapses") showTab("temperature");
    const summary = get("overview-temperatures");
    summary.textContent = Object.entries(status.temps || {})
        .filter(([, reading]) => Number.isFinite(reading.actual))
        .map(([name, reading]) => name + " " + Math.round(reading.actual) + " °C")
        .join(" · ");
    renderTemperatures(get("temperatures"));
    renderTemperatures(get("motion-temperatures"));
    renderCamera();
    renderJogCamera();
    if (tab === "temperature") drawChart();
}

async function refresh(force = false) {
    if (!printer || (polling && !force) || (!force && document.hidden)) return;
    const id = printer.value;
    polling = true;
    try {
        const result = await request("data/status");
        if (printer.value !== id) return;
        status = result;
        if (result.temps) {
            temperatureHistory.push({time: Date.now(), temps: result.temps});
            temperatureHistory = temperatureHistory.slice(-300);
        }
    } catch (error) {
        if (printer.value !== id) return;
        status = {state: "offline"};
        showMessage(error.message);
    } finally {
        if (printer.value === id) {
            polling = false;
            renderState();
        }
    }
}

function chooseFile(file) {
    selected = file;
    get("selected-file").textContent = file;
    for (const button of get("files").querySelectorAll("button")) {
        button.setAttribute("aria-current", String(button.textContent === file));
    }
    updateImage(get("file-image"), get("file-placeholder"), address("data/preview", {file}));
    showTab("file-preview");
    renderState();
}

async function loadFiles() {
    const version = ++fileVersion;
    const files = await request("data/files");
    if (version !== fileVersion) return [];
    const items = (files || []).map(file => {
        const item = document.createElement("li");
        const button = document.createElement("button");
        button.textContent = file.name;
        button.setAttribute("aria-current", String(selected === file.name));
        button.onclick = () => chooseFile(file.name);
        item.append(button);
        return item;
    });
    get("files").replaceChildren(...items);
    return files || [];
}

async function loadVideos() {
    const id = printer.value;
    const videos = await request("data/timelapses");
    if (printer.value !== id) return;
    const items = (videos || []).map(video => {
        const item = document.createElement("li");
        const link = document.createElement("a");
        link.href = address("data/timelapse", {name: video.name});
        link.download = video.name;
        link.textContent = video.name;
        item.append(link);
        return item;
    });
    get("videos").replaceChildren(...items);
}

async function perform(action) {
    if (pending || !printer) return;
    pending = true;
    printer.disabled = true;
    showMessage();
    renderState();
    try {
        await action();
    } catch (error) {
        showMessage(error.message);
    } finally {
        pending = false;
        printer.disabled = false;
        await refresh(true);
    }
}

get("connect-serial").onclick = () => perform(() => request("connect-serial", {}, ""));
get("disconnect-serial").onclick = () => perform(() => request("disconnect-serial", {}, ""));
const command = args => request("action", {}, JSON.stringify(args));
for (const button of tabs) button.onclick = () => showTab(button.dataset.panel);
const jogSteps = document.querySelectorAll("#jog-steps button");
for (const button of jogSteps) button.onclick = () => {
    jogStep = Number(button.dataset.step);
    for (const step of jogSteps) step.setAttribute("aria-pressed", String(step === button));
};
get("jog-camera-retry").onclick = () => {
    jogCameraSource = "";
    renderJogCamera();
};
get("jog-zoom-in").onclick = () => { jogZoom = Math.min(4, jogZoom + 1); renderJogCamera(); };
get("jog-zoom-out").onclick = () => { jogZoom = Math.max(-2, jogZoom - 1); renderJogCamera(); };
for (const button of document.querySelectorAll("[data-command], [data-axis]")) {
    button.onclick = () => {
        const {axis, sign, command: name} = button.dataset;
        if (name === "cancel" && !window.confirm("Avbryte utskriften?")) return;
        if (name === "home" && !window.confirm("Kontroller at byggeplaten er fri før du kjører aksen hjem.")) return;
        if (sign && jogStep === 100 && !window.confirm("Kontroller at aksen har fri bane før du flytter 100 mm.")) return;
        const opposite = axis === "z" && printer?.selectedOptions[0]?.dataset.kind === "cc1";
        const args = sign ? {command: "move", axis, value: Number(sign) * jogStep * (opposite ? -1 : 1)}
            : axis ? {command: name, axis} : {command: name};
        perform(() => command(args));
    };
}
get("start").onclick = () => {
    if (selected && window.confirm("Starte " + selected + "?")) perform(() => command({command: "start", file: selected}));
};
let fileTransfer;
function uploadFile(file) {
    const xhr = new XMLHttpRequest();
    const progress = get("upload-progress");
    const message = get("upload-message");
    const canceller = get("upload-cancel");
    get("upload-status").hidden = false;
    const title = file.name + " · " + new Intl.NumberFormat("nb", {
        style: "unit", unit: file.size >= 1024 * 1024 ? "megabyte" : "kilobyte", maximumFractionDigits: 1
    }).format(file.size / (file.size >= 1024 * 1024 ? 1024 * 1024 : 1024));
    message.textContent = title;
    progress.value = 0;
    progress.hidden = false;
    canceller.hidden = false;
    fileTransfer = xhr;
    return new Promise((resolve, reject) => {
        xhr.open("POST", address("upload", {file: file.name}));
        xhr.setRequestHeader("X-Centauri3D-CSRF", csrf);
        xhr.responseType = "json";
        xhr.upload.onprogress = event => {
            if (event.lengthComputable) progress.value = event.loaded * 100 / event.total;
        };
        xhr.upload.onload = () => {
            progress.removeAttribute("value");
            message.textContent = title + " · Overfører til skriveren …";
        };
        xhr.onload = () => {
            if (xhr.status >= 200 && xhr.status < 300 && xhr.response?.name) resolve(xhr.response.name);
            else reject(new Error(xhr.response?.error || "Opplastingen mislyktes."));
        };
        xhr.onerror = () => reject(new Error("Tilkoblingen ble brutt under opplastingen."));
        xhr.onabort = () => reject(new Error("Opplastingen ble avbrutt. Fillisten oppdateres fra skriveren."));
        xhr.send(file);
    }).finally(() => {
        fileTransfer = null;
        progress.hidden = true;
        canceller.hidden = true;
    });
}

get("upload-cancel").onclick = () => fileTransfer?.abort();
get("upload").onchange = () => {
    const file = get("upload").files[0];
    get("upload").value = "";
    if (file) perform(async () => {
        const message = get("upload-message");
        try {
            const name = await uploadFile(file);
            for (const delay of [0, 600, 1500, 3000]) {
                if (delay) await new Promise(resolve => setTimeout(resolve, delay));
                const files = await loadFiles();
                if (files.some(entry => entry.name === name)) {
                    message.textContent = name + " er lagt til.";
                    return;
                }
                message.textContent = "Skriveren tok imot " + name + ". Venter på fillisten …";
            }
            message.textContent = "Skriveren tok imot " + name + ", men filen er ennå ikke i listen.";
        } catch (error) {
            message.textContent = error.message;
            await loadFiles().catch(() => {});
        }
    });
};
get("speed-range").oninput = event => { get("speed-value").value = event.target.value; };
get("speed-value").oninput = event => { get("speed-range").value = event.target.value; };
get("speed-form").onsubmit = event => {
    event.preventDefault();
    perform(() => command({command: "speed", value: get("speed-value").valueAsNumber}));
};
get("camera").onerror = () => {
    get("camera").hidden = true;
    get("camera-retry").hidden = false;
};
get("camera-retry").onclick = () => {
    cameraSource = "";
    renderCamera();
};

function selectPrinter() {
    jogZoom = 0;
    get("upload-status").hidden = true;
    selected = "";
    status = {};
    if (tab === "plugins") showTab(touch ? "overview" : "temperature");
    temperatureHistory = [];
    modelSource = "";
    get("files").replaceChildren();
    get("selected-file").textContent = "Velg en G-kodefil";
    updateImage(get("model-image"), get("model-placeholder"), "");
    updateImage(get("file-image"), get("file-placeholder"), "");
    get("model-placeholder").hidden = false;
    showMessage();
    renderState();
    refresh(true);
    loadFiles().catch(error => showMessage(error.message));
}

if (printer) {
    printer.onchange = selectPrinter;
    selectPrinter();
    setInterval(refresh, 4000);
}
showTab(tab);
window.addEventListener("resize", () => {
    if (tab === "temperature") drawChart();
});
