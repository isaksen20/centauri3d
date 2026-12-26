const commands = document.getElementById("slicer-install-commands");
const copyButton = document.getElementById("slicer-copy");
const copyStatus = document.getElementById("slicer-copy-status");

copyButton.hidden = false;
copyButton.addEventListener("click", async () => {
    try {
        await navigator.clipboard.writeText(commands.value);
        copyStatus.textContent = "Installasjonskommandoen er kopiert.";
    } catch {
        commands.focus();
        commands.select();
        copyStatus.textContent = "Teksten er markert. Kopier den med Ctrl+C eller kopieringsmenyen.";
    }
});
