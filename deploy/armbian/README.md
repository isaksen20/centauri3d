# Centauri3D OS · testutgave

**Alle minnekortbildene er under testing.**
Centauri3D OS bruker Armbian med Debian 13 (ARM64), Centauri3D-server og nettleserpanelet.

| Kort | Velg bilde med dette suffikset | Armbian-grunnlag |
| --- | --- | --- |
| Raspberry Pi 3A+, 3B, 3B+ og 4B | `rpi4b.img.xz` | [Armbian Minimal, felles bildefil](https://oldwww.armbian.com/maker/rpi-foundation/) |
| Orange Pi 5 | `orangepi5.img.xz` | [Armbian Minimal](https://armbian.com/boards/orangepi5) |
| Orange Pi Zero 3 (H618) | `orangepizero3.img.xz` | [Armbian Community Minimal](https://armbian.com/boards/orangepizero3) |
| Orange Pi Zero 2W (H618) | `orangepizero2w.img.xz` | [Armbian Community Minimal](https://armbian.com/boards/orangepizero2w) |
| Orange Pi Zero 3W (A733) | `orangepizero3w.img.xz` | [Armbian Minimal](https://armbian.com/boards/orangepizero3w) |
| Orange Pi 4 Pro (A733) | `orangepi4pro.img.xz` | [Armbian Community Xfce](https://armbian.com/boards/orangepi4pro), konfigurert for oppstart til tekstkonsoll |

Bruk bildet for den nøyaktige Orange Pi-modellen. Kort med samme prosessor har egne oppstartsfiler og maskinvarebeskrivelser.

## Installer på minnekort

[Last ned de oppdaterte minnekortbildene fra GitHub](https://github.com/isaksen20/centauri3d-releases/releases/tag/v0.3.17-os-test).

1. Velg en `Centauri3D-OS-*.img.xz` for kortmodellen din i [balenaEtcher](https://etcher.balena.io/). Velg riktig microSD-kort som mål. Etcher overskriver alt på dette kortet. La Etcher fullføre skriving og verifisering.
2. Sett kortet i maskinen og koble om mulig til Ethernet, skjerm og tastatur før du slår på strømmen. Armbian utvider filsystemet, og Centauri3D installeres fra pakkene på kortet. Dette kan ta noen minutter og krever ingen nedlasting. Bruk Armbians førstegangsveiviser på konsollen for å velge Wi-Fi på kort som trenger trådløs tilkobling.
3. Oppsettskoden og sertifikatfingeravtrykket vises på den fysiske skjermen. Trykk **Ctrl+Alt+F2** hvis skjermen står ved Linux-innloggingen. Ved behov kan du bruke den lokale konsollen og kjøre `sudo cat /var/lib/centauri3d-setup/setup-code` etter [Armbians første innlogging](https://docs.armbian.com/User-Guide_Getting-Started/).
4. Åpne **https://centauri3d.local:8554/** på en telefon eller PC på samme nettverk. Bruk `https://KORTETS-IP:8554/` hvis det lokale navnet ikke virker. Sammenlign nettleserens sertifikatfingeravtrykk med det på skjermen. Skriv inn engangskoden og velg brukernavn og passord. Deretter kan du registrere skrivere og pare Android-appen fra kontrollpanelet.

Hvis Etcher melder om feil ved utpakking eller verifisering, pakk ut `.img.xz` til `.img` og prøv igjen. Du kan også velge den komprimerte filen direkte som et egendefinert bilde i [Armbian Imager](https://docs.armbian.com/getting-started/writing-the-image/).

### Førstegangsoppsett fra fil på Raspberry Pi

Testbildet fra `0.3.18~ota1-1` for Raspberry Pi 3 og 4 har `usrwificonfig.txt` på den lesbare oppstartspartisjonen. Etter flashing åpner du denne partisjonen på PC-en og fyller ut filen med et vanlig tekstprogram. Lagre den som UTF-8 med samme filnavn.

```ini
WIFI_SSID=
WIFI_PASSWORD=
WIFI_COUNTRY=NO
USERNAME=
PASSWORD=
API_PORT=8553
HTTPS_ADDRESS=
```

- Skriv nettverksnavnet og Wi-Fi-passordet rett etter `=` ved bruk av WPA2-Personal. Tegn som `#`, `=` og anførselstegn inne i feltet er en del av verdien. Bruk riktig landkode. Ved Ethernet lar du navn og Wi-Fi-passord stå tomme.
- Velg Centauri3D-brukernavn og passord på minst 12 tegn. Disse gjelder Centauri3D. Eventuell Linux-bruker opprettes via Armbians lokale konsoll.
- Sett `API_PORT` til porten appen skal bruke. Standard er 8553. Når flere servere skal nås utenfra, videresender du en egen TCP-port til hver server i ruteren. For eksempel kan du bruke 8553 til hovedserveren og 8653 til en annen server.
- Sett `HTTPS_ADDRESS=https://verksted.local:8554/` for å gi enheten en egen nettleseradresse. Feltet kan stå tomt for automatisk navn. Åpne adressen eller serverens lokale IP med port 8554 og logg inn. Under **Innstillinger → Server → Nettverk** kan du endre begge verdiene og sjekke fingeravtrykket for et egendefinert HTTPS-navn. Aktiver endringene med `sudo systemctl restart centauri3d` eller ved å starte enheten på nytt.
- Hvis Wi-Fi ikke får adresse, kan du slå av enheten og rette filen på PC-en, eller bruke Ethernet med tomme Wi-Fi-felt. Sjekk eventuelt `sudo journalctl -b -u centauri3d-image-setup` på konsollen. Mens administratoroppsettet venter, er Centauri3D bare tilgjengelig fra selve enheten.
- Etter vellykket import erstattes filen med en tom mal. Flash-lagring kan fortsatt inneholde rester av tidligere innhold. Oppbevar minnekortet forsvarlig.

Denne flyten gjelder nyere Raspberry Pi-testbilder. Eldre bilder og Orange Pi bruker konsollflyten beskrevet nedenfor.

### Test en signert serveroppdatering

Nye minnekortbilder fra dette byggeoppsettet har Centauri3Ds signerte Debian 13-kilde og offentlige arkivnøkkel inkludert. Når skriverne er ledige, kan du velge **Oppdateringer → Oppdater server via APT**. På eldre bilder legger du til kilden én gang. [APT-veiledning](https://isaksen20.github.io/centauri3d-releases/)

Pakk ut oppdateringstesten på Pi-en og kjør kommandoene fra mappen med den signerte listen og ARM64-pakken. Vent til skriverne er ledige. Debian oppgraderer serveren og restarter tjenesten.

```sh
centauri3d verify-update -manifest release-signed.json centauri3d_0.3.18-1_arm64.deb &&
  sudo apt install --no-remove ./centauri3d_0.3.18-1_arm64.deb
```

**Oppdateringer** i nettgrensesnittet bruker den signerte listen på GitHub når en signert utgivelse er publisert. Velg **Klargjør oppdatering** for å hente pakken i bakgrunnen. Når serveren har kontrollert pakken, kan du bruke **Last ned oppdatering** i nettgrensesnittet og installere .deb-filen med APT når skriverne er ledige. Android viser fremdriften under **Oppdateringer** når appen er paret med serveren.

En ferdig pakke kan hentes selv om serveren mister internett. Ved omstart under nedlasting markerer Centauri3D jobben som avbrutt og lar administratoren prøve på nytt.

På nyere Centauri3D OS-bilder kan administratoren installere og aktivere oppdateringen fra **Oppdateringer**. På en eksisterende installasjon som bruker den pakkede systemd-tjenesten, aktiver oppdateringsagenten én gang på Linux-verten:

```sh
sudo systemctl enable --now centauri3d-updater.socket
```

Velg **Last ned og installer oppdateringen**. Enheten laster ned og verifiserer pakken, venter på ledige skrivere og installerer den automatisk. Oppdateringsjobben ligger på enheten og fortsetter om nettleseren eller appen lukkes. Velg **Aktiver og start Centauri3D på nytt** når pakken er installert. Hvis enheten allerede er startet på nytt separat, bekrefter oppdateringsagenten versjonen når den nye tjenesten melder klar. Nye skriverhandlinger gjennom Centauri3D sperres mens pakken installeres og fram til oppstartskontrollen er fullført. I Android bekreftes handlingene med administratorpassordet til den parede serveren.

Fra 0.3.28 viser Android også **Skrivernoder** under **Oppdateringer**. Velg noden for å oppdatere den, starte hele enheten på nytt eller slå den av. Appen sender forespørselen gjennom den parede hovedserveren. Noden trenger vedlikeholdstilgang for klargjøring og omstart, og egne tillatelser for installasjon og avslutning. Gi tillatelsene til hovedserverens paring under **Serverrolle** på noden. Strømhandlinger krever at strømstyring er aktivert og at skriverne svarer med ledig status.

Centauri3D-bildet for Armbian aktiverer de to lokale systemd-soklene ved førstegangsoppsett. Bare root og Centauri3D-tjenesten har tilgang til soklene. Tillatelsene for installasjon og avslutning på en skrivernode tildeles etter at hovedserveren er paret.

### Linux-terminal i nettgrensesnittet

Åpne **Innstillinger → Terminal** i Centauri3D Control på lokalnettet. Bekreft Centauri3D-passordet, og logg deretter inn med Linux-kontoen i terminalen på siden. Bruk **Lukk terminaløkten** før du starter en utskrift. Terminalen er separat fra G-kode-styringen og holder nye skriverhandlinger og oppdateringer på vent mens økten er åpen. Velg **Deaktiver terminal** hvis du vil stenge funksjonen og avslutte en eventuell økt.

På en vanlig Debian-installasjon aktiverer vertens administrator terminalen én gang med `sudo /usr/lib/centauri3d/terminal/enable` fra lokal konsoll eller SSH. Installasjonen aktiverer Cockpit på loopback. Centauri3D eksponerer terminalen via sin lokale HTTPS-administrasjon. Dedikerte testbilder som inkluderer USB-oppsettet har Cockpit klargjort. Bruk **Oppdater med APT** på terminalsiden for å se kommandoene og fremgangsmåten.

Tannhjulet ved **Fullskjerm** på kameraet åpner innstillingssiden for CSI-kameraet på serveren eller skrivernoden. På en annen enhet kan du bli bedt om å logge inn. I Android åpnes den samme lokale nettlesersiden fra kameravisningen når appen er paret med serveren.

Fra 0.3.27 trenger installasjonsagenten en signert kopi av den kjørende versjonens Debian-pakke før den installerer en oppdatering. Første gang kan den hente den eksakte pakken fra den forrige GitHub-utgivelsen. Hvis den nye tjenesten ikke består oppstartskontrollen, installerer agenten forrige Centauri3D-pakke på nytt fra den lokale kopien. Avbrutt `dpkg` eller mislykket tilbakeføring vises under **Oppdateringer** og krever lokal oppfølging.

Hvis oppdateringen blir avbrutt, vises gjenopprettingsstatus. Sjekk `sudo journalctl -u 'centauri3d-updater@*'`. Sikkerhetskopien av sentrale innstillinger ligger i `/var/lib/centauri3d-updater/previous-config`. Når Debian igjen viser Centauri3D som ferdig installert og tjenesten svarer med den installerte versjonen, kan en lokal administrator oppheve sperren med `sudo centauri3d update-recover`. Selve pakke- eller konfigurasjonsreparasjonen gjøres manuelt.

### Førstegangsoppsett over seriekonsoll

Bruk seriekonsollen på Orange Pi Zero 3W, eller på Orange Pi 4 Pro hvis skjermbildet uteblir. Koble en 3,3 V USB–UART-adapter til kortets feilsøkingskontakt som vist i håndboken for [Zero 3W](https://cdn.promelec.ru/upload/items/2026/10/22/OrangePi_Zero3W_A733_User%20Manual_v1.0.pdf) eller [4 Pro](https://orangepi.net/wp-content/uploads/2026/01/OrangePi_4_Pro_A733_User-Manual_v1.4.pdf). Bruk 115200 baud, 8 databiter, ingen paritet, 1 stoppbit og ingen flytkontroll. Fullfør [Armbians første innlogging](https://docs.armbian.com/getting-started/first-boot-and-login/) og kjør `sudo cat /var/lib/centauri3d-setup/setup-code` for å lese koden. Åpne deretter veiviseren på `https://centauri3d.local:8554/` på en annen enhet på lokalnettet.

SSH er av i minnekortbildet. For tilgang fra mobilnett kan du videresende **TCP 8553** til kortets lokale IP. Administrasjonspanelet på **8554** brukes på lokalnettet. Finner du ikke oppsettskoden, kan du sjekke installasjonen på den lokale konsollen med `sudo journalctl -b -u centauri3d-image-setup.service -u centauri3d.service`.

Centauri3D kan oppgraderes på kortet med en nyere ARM64-pakke fra samme prosjekt. Kjør `sudo apt install ./centauri3d_<versjon>_arm64.deb` på kortet for å beholde oppsett og paringer. Armbian og Debian oppdateres via sine egne pakkekilder. Har du Debian, Raspberry Pi OS eller Armbian fra før, kan du [installere Centauri3D med Debian-pakken](../../README.md#server-på-debian-eller-raspberry-pi).

## Bygg bilder

Kjør fra roten av prosjektet. Bruk en Centauri3D-pakke for **arm64** i `dist/`. `scripts/build-deb.sh` bygger Debian-pakkene.

```sh
podman build -t localhost/centauri3d-image-builder:trixie \
  -f deploy/armbian/Containerfile deploy/armbian
podman run --rm -v "$PWD:/workspace" localhost/centauri3d-image-builder:trixie \
  python3 scripts/build-armbian.py all dist/centauri3d_0.3.17-1_arm64.deb
```

Bruk kortets bildesuffiks uten `.img.xz` i stedet for `all` for å bygge ett kort. Bygget krever nett og flere GB ledig plass. Det kjører uten privilegert container eller loop-enheter. På SELinux-systemer kan arbeidsområdet trenge volumflagget `:Z`.

[Prosjektets låste Armbian-utgaver](images.json) kontrolleres med SHA-256. Bygget legger inn Centauri3D og nødvendige Debian-avhengigheter i rotfilsystemet. Partisjonstabellen og det kortspesifikke oppstartsoppsettet fra Armbian beholdes. Raspberry Pi-bygg legger malen på den eksisterende FAT-partisjonen. Hver ny installasjon oppretter sitt eget sertifikat og sin egen oppsettskode ved første oppstart. Basen lagres i `dist/.armbian-cache/`. Ferdige `.img.xz` og tilhørende `.sha256` ligger i `dist/`.

```sh
cd dist
sha256sum -c Centauri3D-OS-0.3.17-1-rpi4b.img.xz.sha256
```

## Marlin over USB

[Se oppsett for et Pi-testbilde med Marlin USB og valgfri hovedserver](../usb/README.md).

## Centauri3D Control med berøringsskjerm

Control er et eget testbilde for Raspberry Pi 3 og 4. Velg filen som begynner med `Centauri3D-Control-` i testutgivelsen. Det installerer skjermøkten og Debian-pakkene for grafikk og inndata ved første oppstart. Server og nettleseroppsett fungerer også når kortet kjøres uten skjerm.

- **HDMI med USB-touch.** Koble til HDMI for bilde og USB-datakabelen for touch. Xorg og libinput bruker Linux-driverne i Armbian-kjernen for kompatible USB HID-enheter. Mange generiske printerskjermer bruker denne kombinasjonen.
- **Raspberry Pi Touch Display og Touch Display 2.** Disse bruker DSI. Bruk automatisk deteksjon der firmwaren støtter det. Ved manuell konfigurasjon velger du overlayet for skjermmodellen i Pi-ens firmwarekonfigurasjon. Originalskjermen bruker `vc4-kms-dsi-7inch`. Se også [Touch Display 2](https://www.raspberrypi.com/documentation/accessories/touch-display-2.html) for 5- og 7-tommersvariantene.
- **Tredjeparts DSI, DPI eller SPI.** Bruk produsentens Linux-overlay for riktig kort og panel. Pi-bildet inneholder blant annet DSI-overlays for Waveshare 800×480 og enkelte EDATec-paneler, samt egne touch-overlays for ADS7846, Goodix og EDT FT5406. Aktiver bare overlayet som passer maskinvaren. Ved separat touch-kontroller må både skjerm og touch konfigureres. Skjermer som bare snakker med skriverens hovedkort over en proprietær seriell protokoll krever en egen integrasjon.
- **Portrett og montering opp ned.** Still inn skjermens rotasjon og touchens koordinater samlet. Kontroller alle fire hjørner etterpå. Med fysisk tastatur kan du bytte til konsoll med Ctrl+Alt+F1. Nettgrensesnittet nås fra en annen maskin på port 8554.

Bygg Control-testbildet med en Centauri3D ARM64-pakke som inneholder Control:

```sh
podman run --rm -v "$PWD:/workspace" localhost/centauri3d-image-builder:trixie \
  python3 scripts/build-armbian.py rpi4b dist/centauri3d_0.3.17-1_arm64.deb --control
```

Åpne `/admin/control?view=touch` for berøringsvisningen eller `/admin/control` for nettvisningen. Veiviseren leder gjennom engangskode, konto og registrering av skriver.
