const form = document.getElementById("usb-connect-status");
const status = document.getElementById("usb-connect-message");
let checking = false;
let finished = false;

async function checkConnection() {
    if (checking || finished) return;
    checking = true;
    try {
        const res = await fetch(form.action, {
            method: "POST",
            body: new URLSearchParams(new FormData(form)),
            headers: { "Accept": "application/json" },
        });
        if (!res.ok) {
            const result = await res.json();
            status.textContent = result.error || "Kunne ikke sjekke tilkoblingen.";
            finished = true;
        } else {
            const result = await res.json();
            if (result.state === "approved") {
                finished = true;
                window.location.assign("/admin#printers");
            } else if (result.state === "denied") {
                finished = true;
                status.textContent = "Tilkoblingen ble avvist på USB-skrivernoden.";
            }
        }
    } catch {
        status.textContent = "Fikk ikke kontakt med hovedserveren. Prøver igjen.";
    } finally {
        checking = false;
        if (!finished) window.setTimeout(checkConnection, 2000);
    }
}

form.addEventListener("submit", event => {
    event.preventDefault();
    checkConnection();
});
checkConnection();
