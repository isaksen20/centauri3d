# Centauri3D · Marlin USB-test

USB-skrivernoden i dette testbildet krever Raspberry Pi 3 eller 4 med Debian 13-bildet. Den installerer OctoPrint 2.0.3 med låste avhengigheter fra kortet. Linux-tjenesten kjører OctoPrint som en egen bruker med tilgang til serielle enheter. Centauri3D styrer printjobben over OctoPrints API. OctoPrint holder selve utskriften i gang på Pi-en dersom nettforbindelsen til hovedserveren brytes.

## Første oppstart

1. Flash testbildet. Fyll inn Wi-Fi og Centauri3D-bruker i `usrwificonfig.txt` på oppstartspartisjonen. Ethernet trenger bare bruker og passord. [Veiledning for kortet](../armbian/README.md#førstegangsoppsett-fra-fil-på-raspberry-pi)
2. Åpne `https://PI-IP:8554/` og logg inn. Finn Pi-ens IP i ruterens klientliste. Pi-en annonserer også `centauri3d-<åtte første tegn i TLS-fingeravtrykket>.local` for å unngå navnekonflikt med hovedserveren.
3. Veiviseren spør hvilken rolle Pi-en skal ha. Velg **USB-skrivernode · Marlin**, lagre og åpne **USB-oppsett**. Dette åpner OctoPrint på Pi-ens HTTPS-port 8555. Bruk samme IP eller vertsnavn som du logget inn med i Centauri3D.
4. Fullfør OctoPrints veiviser. Koble til skriveren med USB, velg den faktiske serielle porten under **Connection**, velg hastigheten skriveren bruker, og trykk **Connect**. Bruk automatisk gjenoppkobling bare etter at riktig port og hastighet er valgt. Opprett en nøkkel under OctoPrints **User Settings → Application Keys** og kopier den. Lagre nøkkelen på **Serverrolle** i Centauri3D på Pi-en. Da vises noden i nettverkssøk mens OctoPrint har en tilkoblet USB-skriver.

**USB-port ved gjentilkobling.** Bruk gjerne en fast port fra `/dev/serial/by-id` eller `/dev/serial/by-path` hvis den vises i OctoPrint. Når den valgte eller sist brukte porten mangler, viser Centauri3D en feilmelding. Ved bytte av skriver eller port kan du velge den nye porten eksplisitt i OctoPrints tilkoblingspanel.

## Velg hovedserver

1. Installer `centauri3d_0.3.19~marlin3-1_amd64.deb` på Debian-serveren du vil bruke som hovedserver. For Raspberry Pi som allerede kjører forrige Centauri3D-testbilde kan du installere både ARM64-serverpakken og `centauri3d-usb_0.3.19~marlin3-1_arm64.deb` fra lokal konsoll med APT og restarte Centauri3D-tjenesten. Gjør det mens skriverne er ledige.
2. Åpne **Skrivere → Søk på lokalnettet** i hovedserverens nettgrensesnitt. Velg **Marlin USB** blant treffene. Åpne **Serverrolle** på Pi-en og godkjenn forespørselen fra hovedserveren. Skriveren legges til automatisk etter godkjenning. Den samme metoden virker i Android-appen, både fra skriversøket og ved å oppgi nodens IP manuelt. Deretter fungerer filopplasting, utskriftsstyring og temperatur fra hovedserveren. Appen bruker den vanlige paringen mot hovedserveren.
3. Registrer CC1 på hovedserveren med skriverens eksisterende nettverksadresse. Port 8555 for USB og UDP 8556 for lokalt søk brukes innad på lokalnettet. Ved tilgang fra mobilnettet er det hovedserverens vanlige API-port 8553 som eventuelt videresendes.

Denne testen gjelder Marlin. Eksisterende Klipper-skrivere kan fortsatt registreres via Moonraker over nettverket. Lokal USB for Klipper bruker en separat, maskinspesifikk klippy-konfigurasjon. Hvis klippy og Moonraker allerede kjører på samme Pi, velger du **Klipper / Moonraker** på Centauri3D-serveren og angir `http://127.0.0.1:7125`. Centauri3D bruker den eksisterende Moonraker-tjenesten, slik at den kan lytte på loopback. Er Moonraker konfigurert med API-autentisering, angir du nøkkelen i serveroppsettet. Denne utgaven endrer ingen Klipper-konfigurasjon, installerer ingen ny klippy-instans og annonserer ikke Klipper som Marlin USB-node.

OctoPrint er et eget AGPL-3.0-or-later-prosjekt. Kildearkiver for OctoPrint og medfølgende Python-avhengigheter følger GitHub-testutgivelsen. [OctoPrint](https://github.com/OctoPrint/OctoPrint/tree/2.0.3)

## Åpne Linux-terminalen på Pi-en

1. Hvis du bruker et nytt kort, kan du opprette en egen Linux-konto ved å fylle inn `LINUX_USERNAME` og `LINUX_PASSWORD` i `usrwificonfig.txt` sammen med Centauri3D-brukeren. Linux-navnet kan for eksempel være `vedlikehold`. Bruk et eget passord på minst 12 tegn, uten kolon. Hvis du allerede har en Linux-bruker med sudo-tilgang, kan du bruke den.
2. Vent til skriverne er ledige. Åpne **Innstillinger → Linux-terminal og APT** i Centauri3D. Bekreft med Centauri3D-passordet og trykk **Åpne Linux-terminal**.
3. Når Cockpit ber om innlogging, bruk **Linux-brukernavnet og Linux-passordet**. Velg **Terminal** i Cockpit-menyen hvis terminalen ikke åpnes automatisk.
4. Lim inn én kommando av gangen i terminalen og trykk **Enter**. Når `sudo` ber om Linux-passordet, vises ingen tegn mens du skriver. Trykk Enter når passordet er skrevet.

### Oppdater Debian-pakkene

Oppdater listen over tilgjengelige versjoner. Kommandoen installerer ingenting.

```sh
sudo apt update
```

Vis hvilke pakker som kan oppdateres.

```sh
apt list --upgradable
```

Installer oppdateringene etter at du har lest listen. APT spør før den gjør endringer.

```sh
sudo apt upgrade
```

### Oppdater Centauri3D fra en Debian-pakke

Vanlige Debian-oppdateringer og Centauri3D-utgivelser har hver sin kilde. Når det kommer en Centauri3D-pakke, velger du ARM64 for Pi eller AMD64 for i5-serveren. Du kan kjøre `dpkg --print-architecture` i terminalen for å sjekke. Last ned pakken på maskinen som skal oppdateres. Bruk **Oppdateringer** i Centauri3D for signerte ordinære utgivelser, eller den separate GitHub-testutgivelsen for testpakker.

Stå i mappen der pakken ligger. Skriv `ls` og trykk Enter for å se filnavnet. Bytt ut `filnavn.deb` med navnet du ser.

Forhåndsvis hva APT vil gjøre:

```sh
sudo apt install --simulate --no-remove ./filnavn.deb
```

Start deretter installasjonen som en egen Linux-jobb. Da fortsetter APT hvis oppgraderingen av Centauri3D lukker nettleserterminalen.

```sh
sudo systemd-run --unit=centauri3d-apt --collect /usr/bin/apt-get -y --no-remove install "$(realpath ./filnavn.deb)"
```

Åpne Centauri3D på nytt når tjenesten er oppe. Du kan sjekke installasjonsloggen med denne kommandoen:

```sh
sudo journalctl -u centauri3d-apt -b -n 50 --no-pager
```

Til slutt kan du gå tilbake til **Linux-terminal og APT** og trykke **Lukk terminaløkten**.

### Slå på terminalintegrasjonen på en ordinær Debian-server

På Pi-testbildet er denne integrasjonen med fra start. På i5-serveren eller en annen Debian 13-vert krever den et eget, lokalt valg fra den som administrerer Linux-maskinen.

Installer Centauri3D-pakken først, vent til eventuelle utskrifter er ferdige, og pakk ut aktiveringspakken på serveren. Åpne en lokal terminal i mappen som inneholder `enable` og kjør `sudo sh enable`. Skriptet setter Cockpit til å lytte bare på selve maskinen, installerer de nødvendige Debian-pakkene og restarter Centauri3D. Etterpå vises **Linux-terminal og APT** under **Innstillinger**. En eksisterende Cockpit-installasjon med egen konfigurasjon krever manuell integrasjon.

## USB-kamera

Et kamera med UVC/V4L2-støtte kan deles mellom OctoPrint og Centauri3D. I Linux-terminalen på Pi-en installerer du Debian-pakkene med `sudo apt update` og deretter `sudo apt install ustreamer v4l-utils`. Koble til kameraet og kjør `v4l2-ctl --list-devices`. Velg kameraets stabile sti fra `ls -l /dev/v4l/by-id/` og legg den i `/etc/centauri3d/camera.conf`:

```ini
DEVICE=/dev/v4l/by-id/usb-KAMERA-video-index0
RESOLUTION=1280x720
FORMAT=JPEG
FPS=15
```

Sjekk at kameraet støtter formatet og oppløsningen med `v4l2-ctl --device KAMERASTI --list-formats-ext`. Start deretter tjenesten med `sudo systemctl enable --now centauri3d-camera`. Strømmen blir tilgjengelig i Centauri3D når kameraet leverer bilder. Begge Centauri3D-servere må ha kamerastøtten ved bruk av en hovedserver. Bruk siste APK ved direkte tilkobling fra Android.

For visning i OctoPrint kan Classic Webcam bruke `/webcam/?action=stream` og snapshot-adressen `http://127.0.0.1:8088/snapshot`. Strømmen bruker USB-nodens eksisterende innlogging eller en godkjent Centauri3D-klient.

## Raspberry Pi-kamera med flatkabel (CSI)

CSI-tjenesten bruker libcamera og GStreamer. På Raspberry Pi med Armbian og Debian 13 må `trixie-backports` være tilgjengelig i APT.

```sh
sudo apt update
sudo apt install --no-install-recommends gstreamer1.0-libcamera/trixie-backports libcamera-ipa/trixie-backports gstreamer1.0-tools gstreamer1.0-plugins-base gstreamer1.0-plugins-good
sudo systemctl enable --now centauri3d-camera-csi
```

Velg én kameratjeneste per node. CSI- og USB-tjenestene deler porten på selve Pi-en og bruker samme kamerastier i OctoPrint og Centauri3D.

På Raspberry Pi 3 B kan Armbians kamerakonfigurasjon bruke `brcm,bcm2835-unicam` selv om kjernen bare tilbyr `brcm,bcm2835-unicam-upstream`. Kontroller dette med `tr -d '\000' </sys/firmware/devicetree/base/soc/csi@7e801000/compatible` og `modinfo -F alias bcm2835_unicam`. Ved akkurat dette avviket kan du bruke `/usr/share/centauri3d/rpi3-unicam-upstream.dts`. Bygg den med `dtc -@ -I dts -O dtb`, lagre resultatet som `/boot/firmware/overlays/centauri3d-unicam-upstream.dtbo`, ta en kopi av `/boot/firmware/config.txt` og legg til `dtoverlay=centauri3d-unicam-upstream` under `[all]`. Vent til skriveren er ledig før du starter Pi-en på nytt.

Hvis libcamera finner OV5647 på den driveren, men melder `Failed to register camera`, kan CSI-tjenesten hente råbilder direkte fra driveren og gjøre dem om til JPEG. Installer `v4l-utils` og `gstreamer1.0-plugins-bad` med APT, legg `CSI_OV5647_RAW=1` i `/etc/centauri3d/camera-csi.conf` og start CSI-tjenesten på nytt.

Åpne **Innstillinger → Kamerainnstillinger** i Centauri3D på Pi-en for å justere lysstyrke, kontrast, fargemetning og gamma. OV5647 bruker automatisk eksponering, forsterkning og hvitbalanse som standard. Verdiene lagres på Pi-en, og samme bilde brukes i OctoPrint, på hovedserveren og i appen. Det kan ta noen sekunder før forhåndsvisningen viser de nye verdiene.

## Vedlikehold av skrivernoder

På noden åpner du **Serverrolle** og velger **Tillat klargjøring og omstart** for paringen til hovedserveren. Aktiver i tillegg **Tillat installasjon og aktivering** hvis hovedserveren skal kunne installere signerte pakker. På eksisterende noder aktiverer du oppdateringsagenten med `sudo systemctl enable --now centauri3d-updater.socket`.

På hovedserveren bruker du **Innstillinger → Oppdateringer → Skrivernoder**. Hver oppføring viser versjonen noden kjører og har egne knapper for klargjøring, installasjon, aktivering og omstart. Hovedserveren følger én nodeoppdatering om gangen. Både installasjon og aktivering krever hovedserverens administratorpassord og at nodens skriver er ledig. Hvis oppdateringsagenten er av, kan den klargjorte pakken fortsatt lastes ned fra nodens oppdateringsside og installeres med APT.

Omstart fra hovedserveren krever hovedserverens administratorpassord. Noden kontrollerer at skriveren er ledig før den planlegger omstart. Strømstyring er aktivert ved førstegangsoppsett av nye Centauri3D OS-bilder. På eksisterende installasjoner kan du aktivere den lokalt på hver vert:

```sh
sudo systemctl enable --now centauri3d-host-power.socket
```

## Plugins og USB-tilkobling fra Centauri3D Control

Velg en paret OctoPrint USB-node i utskriftsvisningen og åpne **Plugins** mellom Timelapse og Innstillinger. Android har samme nodevalg under **Snarveier** på skriveroversikten. OctoPrint-versjon, seriell port, baudrate og automatisk tilkobling vises for den valgte noden. Sentral administrasjon forutsetter vedlikeholdstilgang til noden. Installasjon, fjerning, endring av pluginstatus og omstart av OctoPrint forutsetter også installasjonstilgang.

Noden bruker sitt eget OctoPrint Plugin Manager-API. Engine-pakken, innebygde plugins og pakker i den skrivebeskyttede Python-installasjonen administreres gjennom pakkeoppdatering. Centauri3D-katalogen leverer gjennomgåtte enkeltfil-plugins. Første valg er **Centauri3D Job History**, som registrerer de siste 100 fullførte, mislykkede eller avbrutte utskriftene lokalt. Webpanelet viser historikken. Funksjonalitet som avhenger av OctoPrints egne webmaler, ekstra Python-pakker eller bredere nettverkstilgang trenger separat integrasjon.

**Koble fra** er tilgjengelig under Tilkobling når USB-skriveren er ledig. Velg **Koble til** for å koble til igjen.

## Strøm til USB-skriveren fra Home Assistant

Opprett to automatiseringer i Home Assistant. Hver får én [lokal webhook som tillater POST](https://www.home-assistant.io/triggers/webhook/) og en egen lang, tilfeldig ID. La den ene automatiseringen slå på skriverens eksisterende bryter, og den andre slå den av. Bruk separate på- og avhandlinger slik at gjentatte forespørsler gir samme resultat.

Åpne **Skrivere → Strøm via Home Assistant** for USB-skriveren på Centauri3D-hovedserveren. Oppgi Home Assistants private IPv4-adresse med port og begge webhook-ID-ene. Home Assistant må være tilgjengelig fra skriverens node. Deretter vises strømknappen i den parede Android-appen. Centauri3D avviser avslåing uten bekreftet ledig skriverstatus. Kvitteringen i appen viser at Home Assistant mottok forespørselen. Avlesning av bryterens faktiske strømstatus gjøres i Home Assistant.

## Koble OrcaSlicer på laptopen til noden

Åpne **Skrivere → OctoPrint API** ved den valgte noden på hovedserveren. Du finner også siden under **Serverrolle → OctoPrint API for slicer** på noden. Bruk **Opprett API-nøkkel** og kopier nøkkelen som vises. Last ned sertifikatet fra samme side.

I OrcaSlicer velger du vertstypen **OctoPrint**, limer inn vertsadressen og API-nøkkelen, velger den nedlastede PEM-filen i sertifikatfeltet og trykker **Test**. Sertifikatfilen brukes bare for den skriververten. Laptopen må kunne nå nodens lokale IP på TCP 8557.

Oppsettet gir sliceren tilgang til å teste forbindelsen og sende G-kode til nodens OctoPrint. For en paret node kreves begge serverpakker og vedlikeholdstilgang på noden. Bruk **Trekk tilbake tilgang** eller erstatt nøkkelen fra samme side.
