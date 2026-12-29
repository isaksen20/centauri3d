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
let history = [];
let selected = "";
let pending = false;
let polling = false;
let cameraSource = "";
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
    renderCamera();
    if (tab === "temperature") drawChart();
}

function renderCamera() {
    const card = get("camera-card");
    card.hidden = touch || tab !== "temperature" || !status.caps?.camera;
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
    const readings = history.flatMap(sample => heaters.map(name => sample.temps[name]?.actual || 0));
    const max = Math.max(100, Math.ceil(Math.max(0, ...readings) / 50) * 50);
    const end = Date.now();
    const start = end - Math.max(60000, end - (history[0]?.time || end));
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
        for (const sample of history) {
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
    get("state").textContent = names[status.state] || "Ukjent status";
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
    get("motion").hidden = !caps.motion;
    for (const button of document.querySelectorAll(".jog button")) {
        const axis = button.dataset.axis;
        const axes = status.motion_axes;
        button.disabled = pending || status.state !== "idle" || Boolean(axes && (axis ? !axes[axis] : !axes.x || !axes.y || !axes.z));
    }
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
            history.push({time: Date.now(), temps: result.temps});
            history = history.slice(-300);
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
    if (version !== fileVersion) return;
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

const command = args => request("action", {}, JSON.stringify(args));
for (const button of tabs) button.onclick = () => showTab(button.dataset.panel);
for (const button of document.querySelectorAll("[data-command], [data-axis]")) {
    button.onclick = () => {
        const {axis, sign, command: name} = button.dataset;
        if (name === "cancel" && !window.confirm("Avbryte utskriften?")) return;
        const args = axis ? {command: "move", axis, value: Number(sign) * Number(get("step").value)} : {command: name};
        perform(() => command(args));
    };
}
get("start").onclick = () => {
    if (selected && window.confirm("Starte " + selected + "?")) perform(() => command({command: "start", file: selected}));
};
get("upload").onchange = () => {
    const file = get("upload").files[0];
    get("upload").value = "";
    if (file) perform(async () => {
        await request("upload", {file: file.name}, file);
        await loadFiles();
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
    selected = "";
    status = {};
    history = [];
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
