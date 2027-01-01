# Centauri3D

Android-app for Centauri Carbon 1 med CANVAS, Klipper/Moonraker og OctoPrint. Appen har et svart og grønt grensesnitt med kompakt oversikt på nesten kvadratiske skjermer og stablede kort på høye skjermer.

[Nyeste utgave på GitHub](https://github.com/isaksen20/centauri3d-releases/releases/latest)

## Bruk på lokalnettet

Installer [Centauri3D-0.3.17.apk](https://github.com/isaksen20/centauri3d-releases/releases/download/v0.3.17/Centauri3D-0.3.17.apk) på Android 7.0 eller nyere. APK-en er bygget for arm64 og x86_64.

1. Koble telefonen til samme Wi-Fi som skriveren.
2. Åpne **Lokalt nettverk** og velg **Søk på nettverket** eller **Oppgi IP**. Bruk skriverens lokale IP-adresse.
3. Velg skriveren. For Klipper og OctoPrint kan du angi port og eventuell API-nøkkel. Eksempler er `192.168.1.123:7125` for Moonraker og `192.168.1.124:5000` for OctoPrint. Søk finner tjenester som svarer på det lokale subnettet. Bruk manuell adresse og API-nøkkel for skrivere som krever autentisering allerede ved oppdagelse.

**RepRapFirmware 3.5 eller nyere** kan prøves som nettverksskriver. Oppgi skriverens lokale adresse, velg **RepRapFirmware 3.5+ · nettverk (test)**, og fyll inn eventuelt skriverpassord. Bruk **Test tilkobling** før du legger til skriveren. Denne testdriveren viser status, tilgjengelig fremdrift, temperaturer og filer i standardmappen `0:/gcodes`. Du bruker Duet Web Control til utskriftsstyring og opplasting. Direkte USB for RepRapFirmware gjenstår. [Duet3D om HTTP-grensesnittet](https://github.com/Duet3D/RepRapFirmware/wiki/HTTP-requests)

Skriverlisten viser status for hver skriver med fremdrift og gjenstående tid under utskrift. **Flytt fliser** på oversikten lar deg dra en flis eller flytte den med pilknappene. Oppsettet lagres for hver skriver.

### Språk i Android-appen

Velg språk ved første oppstart, eller åpne **Innstillinger → Språk**. Appen har samme språkvalg som Nødkontakter. Du kan velge systemspråk, norsk bokmål, engelsk, tysk, spansk, svensk, dansk, finsk, islandsk, portugisisk, forenklet kinesisk, japansk eller fransk. Norsk nynorsk følger bokmål, og engelsk brukes hvis systemspråket ikke er tilgjengelig. Språkvalget virker uten nett og bevarer skrivere og paringer.

Oversettelsene ligger i `android/res/values*/strings.xml`. Behold ressursnøklene og de nummererte formatargumentene når du endrer en oversettelse.

### Utskriftsvarsler

Velg skriveren og tillat varsler når Android spør. Under aktiv utskrift kan du åpne det vedvarende varselet for å se fremdrift og kamerabilde. Ved pause, stopp, feil eller fullføring erstattes fremdriftsvarselet med et eget varsel med lyd og vibrering i henhold til Androids varselinnstillinger. Varslet viser årsaken hvis skriveren oppgir den, og får et nytt kamerabilde hvis kameraet svarer. Når du fortsetter en utskrift fra skriveren mens appen er i bakgrunnen, må du åpne Centauri3D igjen for å gjenoppta overvåkingen.

Lokalmodus kobler telefonen direkte til skriveren. CC1s SDCP bruker lokalnettets tilgangskontroll og sender skriverdata ukryptert. Bruk et Wi-Fi du stoler på.

### Feiloppdagelse med PrintSheriff

Feiloppdagelse kjører på Debian-serveren og er av som standard. Installer analysemotoren én gang på serveren:

```sh
sudo /usr/lib/centauri3d/install-failure-detection
```

Åpne **Innstillinger → Feiloppdagelse** i serverpanelet etter installasjonen. Hvis skjermbildet allerede er åpent, velg **Sjekk installasjonen på nytt**. Aktiver funksjonen per skriver med kamera. Velg et bildeutsnitt og et intervall mellom **1 og 60 sekunder**. Standard er 60. Serveren analyserer bildene lokalt under aktiv utskrift og gjør én analyse om gangen. På tregere maskinvare kan en runde ta lengre tid enn intervallet.

Du kan også åpne **Innstillinger → Feiloppdagelse** i den parede Android-appen og velge skriver. Appen og nettleseren bruker de samme innstillingene på serveren.

Velg **Bare varsle** eller **Varsle og sett utskriften på pause**. Varslingsmodus bruker 80 % modellscore. I pausemodus kan du velge terskel fra 1 til 100 %. Når et bilde når terskelen, analyserer serveren nye bilder fortløpende i 15 sekunder. Minst to nye bilder, og minst to tredeler av de nye analyserte bildene, må nå terskelen. I pausemodus kan du også velge terskel for umiddelbar pause. Standard er 97 %. Den må være minst like høy som den vanlige pausetærskelen. Serveren sjekker utskriften på nytt før et varsel sendes eller skriveren pauses. Bruk varslingsmodus til du har prøvd kameraet på vanlige utskrifter med støtte og fargeskift.

Se varselet med kamerabilde i nettvisningen. Android-appen varsler med lyd og bilde når den er paret med serveren og overvåker den aktuelle utskriften. Kameraopptakene sendes ikke til PrintSheriff. Installasjonen laster modellen fra [PrintSheriff](https://printsheriff.com/technical) og verifiserer kontrollsummen. Det åpne [PrintSheriff-programtillegget](https://github.com/xeonqq/octoprint_printsheriff) er prosjektet bak modellen.

## Slicer på serveren

Sliceren er av som standard. Vanlig utskriftsstyring og forhåndsvisning i **Filer** fungerer uten OrcaSlicer. Fillisten viser modellbildet fra skriveren eller G-kodefilen når det er tilgjengelig.

1. Last ned OrcaSlicer 2.5.4 eller en kompatibel nyere versjon fra [OrcaSlicers GitHub-utgivelser](https://github.com/OrcaSlicer/OrcaSlicer/releases). På ARM64 bruker du AppImage-filen med `aarch64` i navnet, og på amd64 bruker du x86-64-filen.
2. Installer Bubblewrap og bibliotekene OrcaSlicer trenger. Dette eksempelet er for Debian 13. Bruk filnavnet du lastet ned i kommandoen.

   ```sh
   sudo apt install bubblewrap libgl1 libglu1-mesa libegl1 libgtk-3-0t64 libwebkit2gtk-4.1-0
   chmod +x ./OrcaSlicer_Linux_*.AppImage
   ./OrcaSlicer_Linux_*.AppImage --appimage-extract
   sudo install -d -m 0755 /opt/centauri3d-orca
   sudo cp -a squashfs-root/. /opt/centauri3d-orca/
   sudo chmod -R a+rX /opt/centauri3d-orca
   ```

3. Åpne **Slicer** i det lokale serverpanelet på `https://centauri3d.local:8554/` og aktiver funksjonen. Huk av for hver skriver som skal kunne bruke sliceren. På parede telefoner åpner du skriveren og velger **Slicer**. Profilene lagres per skriver.
4. Velg **File → Export → Export Preset Bundle** i OrcaSlicer. Importer skriverpakken (`.orca_printer`) eller de separate skriver-, prosess- og filamentprofilene i appen. Centauri3D kan også lese `.zip`, `.orca_filament`, `.orca_filaments` og individuelle profilfiler i `.json`. Bruk samme Orca-versjon på PC og server for best samsvar mellom innebygde profiler.
5. Velg profilene og last inn en modell. Appen husker profilvalgene for hver skriver. Med STL kan du flytte og rotere modellen på byggeplaten fra skriverprofilen. Dra med to fingre for å rotere kameraet og klyp for å zoome. Orca 3MF kan bruke prosjektets prosess- og filamentinnstillinger.
6. Bruk **Utskriftsinnstillinger** for støtte, brim, vegger, topp- og bunnlag, fyllgrad og fyllmønster. Velg **Bruk profilen** for å bruke Orca-profilens verdier.
7. Trykk **Slice** når modellen er klar. Orca bruker plasseringen og rotasjonen fra STL-visningen. Når jobben er ferdig, kan du se et bilde fra utskriftsbanene med eventuell støtte og brim, laste ned resultatet, laste G-koden opp til skriveren eller velge **Skriv ut**. Skriveren må være ledig for å laste opp eller starte utskriften. Serveren holder på den nyeste jobben per skriver, opptil seks resultater fram til omstart.

Rundt **4 GB RAM** er et utgangspunkt for små jobber. La sliceren være av på en Orange Pi med **1 GB RAM**. Store modeller kan trenge mer. Serveren kjører én jobb om gangen i et avgrenset miljø uten nettverk. Linux må tillate brukernavnerom for Bubblewrap. Sliceren bruker ingen Orca-prosess mellom jobbene.

## Centauri3D OS på minnekort

**Centauri3D OS er under testing.** Det er et oppstartbart serverbilde basert på Armbian og Debian 13. Det finnes et felles ARM64-bilde for Raspberry Pi 3A+, 3B, 3B+ og 4B, og kortspesifikke bilder for Orange Pi 5, Zero 3, Zero 2W, Zero 3W og 4 Pro. Raspberry Pi 3 og 4 har også et eget Control-testbilde for berøringsskjerm. [Se installasjons- og byggeveiledningen](deploy/armbian/README.md).

## Centauri3D Control

Centauri3D Control åpner utskriftsstyringen i nettleseren. Velg **Berøringsvisning** for å få store knapper og loddrett meny på høyre side. Første gangs oppstart leder gjennom oppsettskode, valg av konto og tilkobling til skriver. Åpne **Koble til app** for å vise QR-koden på skjermen eller fra en nettleser på lokalnettet.

I **Kamera** kan du velge **Fullskjerm** både i nettleseren og i Android-appen. **Avslutt fullskjerm** går tilbake til normal visning. I Android kan du også bruke Tilbake. I nettleseren kan du bruke Escape, og kameraet åpnes i en stor visning hvis nettleseren ikke gir tilgang til fullskjerm.

Fra **Filer** i nettgrensesnittet kan du følge overføringen av G-kode og eventuelt avbryte. Skriverens filliste oppdateres etter at skriveren har tatt imot filen. Velg et annet navn hvis en fil med samme navn allerede ligger på skriveren.

Control bruker de dokumenterte grensesnittene fra [OctoPrint](https://github.com/OctoPrint/OctoPrint) (AGPL-3.0) og [Moonraker](https://github.com/Arksine/moonraker) for å koble til eksisterende installasjoner. Se [Control-testbildet](deploy/armbian/README.md#centauri3d-control-med-berøringsskjerm) for skjerm og touch på Raspberry Pi.

## Server på Debian eller Raspberry Pi

Installer pakken som passer serveren. Bruk [Centauri3D for Debian amd64](https://github.com/isaksen20/centauri3d-releases/releases/download/v0.3.17/centauri3d_0.3.17-1_amd64.deb) på Intel/AMD og [Centauri3D for Debian arm64](https://github.com/isaksen20/centauri3d-releases/releases/download/v0.3.17/centauri3d_0.3.17-1_arm64.deb) på 64-bit Raspberry Pi OS eller Debian.

```sh
sudo apt install ./centauri3d_0.3.17-1_amd64.deb
# På en 64-bit Raspberry Pi:
sudo apt install ./centauri3d_0.3.17-1_arm64.deb
```

Pakken installerer systemd-tjenesten og beholder innlogging, skrivere, sertifikat og paringer i `/var/lib/centauri3d` ved oppgradering. Bruk `/usr/bin/centauri3d` i kommandoene nedenfor når du har installert med `.deb`.

### Førstegangsoppsett

1. Start **Centauri3D Control** fra startmenyen eller med **Launch** i Discover. Ved en ny installasjon åpnes veiviseren i nettleseren. Fra en annen maskin på lokalnettet kan du åpne `https://centauri3d.local:8554/`.
2. Høyreklikk på **Centauri3D Control** i startmenyen på serveren og velg **Vis oppsettskoden**. På en server uten skrivebord kan du hente koden med `sudo cat /var/lib/centauri3d-setup/setup-code`. Her står også sertifikatets fingeravtrykk.
3. Lim inn oppsettskoden, velg brukernavn og passord og trykk **Opprett konto og åpne kontrollpanelet**. Koden blir ugyldig så snart kontoen er opprettet.

### Kontrollpanel

På serverens skrivebord åpner du **Centauri3D Control** fra startmenyen, eller bruker **Launch** i KDE Discover etter installasjon. Den kjørbare filen `/usr/bin/centauri3d-panel` åpner kontrollpanelet på `https://localhost:8554/` i standardnettleseren. Debian starter selve serveren som en systemd-tjeneste. Hvis tjenesten er stoppet, ber snarveien systemd starte den før nettleseren åpnes. Skrivebordet kan be om administratorgodkjenning.

Åpne **https://centauri3d.local:8554/** på samme lokalnett. Hvis nettleseren ikke finner navnet, bruk `https://SERVERENS-IP:8554/`. Debian-pakken bruker Avahi for å publisere `centauri3d.local`. Serveren bruker et selvsignert sertifikat, så nettleseren kan vise en advarsel. Sammenlign sertifikatets SHA-256-fingeravtrykk med opplysningene fra serveren før du skriver inn koden eller logger inn første gang.

I kontrollpanelet kan du finne, legge til, redigere, teste og fjerne skrivere. Du kan også lage QR-koder, se sertifikatfingeravtrykk, trekke tilbake app-paringer, slå av serversøk i appen og endre innlogging. Nytt brukernavn eller passord avslutter nettleserøktene. App-paringer administreres med egne knapper i panelet.

Kontrollpanelet lytter på TCP 8554 og appens API på TCP 8553. Videresend bare 8553 hvis du bruker appen fra internett. Installasjon, oppgradering og administrasjon av selve systemd-tjenesten gjøres på Debian. Ved en egen port eller en deaktivert adminlytter kan du endre systemd-oppstarten med `-admin-listen`.

### Alternativ installasjon fra kommandolinjen

Hvis du vil velge brukernavnet, kan du kjøre serveren manuelt under en egen bruker:

```sh
./dist/centauri3d-linux-amd64 init -data ./data -user mittnavn
./dist/centauri3d-linux-amd64 serve -data ./data
```

### Par automatisk på lokalnettet

Oppdater serveren til samme utgave som appen. På telefonen velger du **Par med server → Finn server på lokalnettet**. Velg serveren fra listen. Lag deretter en engangskode i terminalen på serveren.

```sh
sudo -u centauri3d /usr/bin/centauri3d pair-code -data /var/lib/centauri3d
```

Du kan også lage engangskoden med **Paring → Par med lokal adresse → Lag lokal QR-kode** i kontrollpanelet. Velg **Skann QR-kode** i appen eller lim inn kodelinjen som terminalen viser. Koden inneholder serveradresse og sertifikatfingeravtrykk og kan brukes én gang innen ti minutter. Ved flere nettverkskort eller en egen TCP-port bruker du `-address IP:port` på serverkommandoen. Skanning og innliming fungerer også hvis serveren ikke dukker opp i søket. Serversøket bruker UDP 8553 innenfor lokalnettet.

### Par manuelt eller bruk serveren utenfra

Med **Paring → Lag QR-kode for mobilnett** kan serveren slå opp offentlig IPv4 via ipify og sette inn appens port automatisk. Skann koden med Wi-Fi slått av. Ekstern paring med QR krever **TCP 8553** videresendt til serveren i standardoppsettet. Bruk **Hjelp** i kontrollpanelet for veiledning.

1. Gi Debian-serveren en fast lokal IP i ruteren, gjerne med DHCP-reservasjon.
2. Videresend **TCP 8553** i ruteren til **TCP 8553 på Debian-serveren**. Gi samme port tilgang i serverens brannmur hvis den er aktiv. Hold skriverens egne porter på privatnettet. Port `85532` ligger utenfor området 1–65535.
3. I appen, velg **Par med server → Par manuelt** og oppgi ruterens offentlige IP eller DDNS-navn med port, brukernavn, passord og fingeravtrykket fra serveren. Appen verifiserer fingeravtrykket ved hver TLS-tilkobling. Legg så til skriveren med søk eller IP. Søk i servermodus kjøres på Debian-nettet.
4. Test fra mobildata med Wi-Fi slått av. Hvis forbindelsen din bruker CGNAT, trenger du en offentlig tilgjengelig adresse eller tilgang til serveren over et privat VPN. Ved VPN kan du bruke serverens VPN-adresse direkte.

Du kan endre lytteporten med `serve -listen :PORT`. For systemd må du sette et tjenesteoverstyringstillegg med samme `ExecStart` inkludert ønsket `-listen`. Husk å bruke valgt port i appen.

TLS 1.3 beskytter forbindelsen. Telefonen lagrer et tilfeldig, tilbakekallbart paringstoken i kryptert lagring via Android Keystore. Serveren lagrer token-hasher, bruker en saltet passordhash, begrenser paringsforsøk og utløper paringer etter 90 dager. Skrivernøkler ligger i serverens beskyttede datamappe i servermodus og i den private appmappen i lokalmodus.

```sh
sudo systemctl status centauri3d
sudo -u centauri3d /usr/bin/centauri3d fingerprint -data /var/lib/centauri3d

# Stopp tjenesten før du trekker tilbake alle paringer.
sudo systemctl stop centauri3d
sudo -u centauri3d /usr/bin/centauri3d revoke-all -data /var/lib/centauri3d
sudo systemctl start centauri3d
```

Bruk `password` i stedet for `revoke-all` når du også vil ha nytt passord. Du kan fjerne den enkelte aktive paringen fra skriverlisten i appen.

## Skriverfunksjoner

| Skriver | Funksjoner |
| --- | --- |
| Centauri Carbon 1 | Utskriftsstatus, lag, temperaturer, vifter, utskriftshastighet, posisjon, lysstatus, kamera, historikk, G-kodeliste, filopplasting og sletting, start, pause, fortsett og avbryt. Under **Styring** kan du flytte eller home X, Y og Z, styre delvifte, sidevifte, kammervifte, lys og temperatur for dyse og byggeplate. Manuell bevegelse er tilgjengelig når skriveren er ledig. Hastigheten kan endres under utskrift med CC1s fire moduser, 50, 100, 130 eller 160 %. Vifter og hastighet har både skyveknapp og prosentfelt. CANVAS viser fire fargede spoler, filamentbaner og aktivt spor. Trykk på en spole for materialtype, merke og temperaturintervall. Ved start kan du velge kalibrering, tidsforløp og knytte G-kodens verktøy T0, T1 osv. til spor. |
| Klipper / Moonraker | Status, filer, opplasting, utskriftsstyring, registrerte varmere og sensorer, bevegelse, delvifte, hastighet, historikk, kamera og nødstopp når de nødvendige API-ene og objektene finnes. |
| OctoPrint | Status, filer, opplasting, utskriftsstyring, temperaturstyring, bevegelse og kamera når kameraet er konfigurert. API-nøkkelen må ha rettigheter til handlingene du vil bruke. |

Kameraet bruker en sammenhengende MJPEG-strøm når skriveren tilbyr den. Oversikten har en forhåndsvisning med redusert bildefrekvens. Trykk på bildet for å åpne full kameravisning. Servermodus krever at Debian-serveren er oppdatert for løpende video. Kameraer som bare tilbyr enkeltbilder fortsetter med regelmessige øyeblikksbilder. Klipper og OctoPrint kan bruke en valgfri relativ kamerasti når kameraet ikke oppdages automatisk. CC1s panelstyrte filamentinnlasting og -utlasting blir fortsatt gjort på skriveren. Utskriftsdialogen viser filfargene og de monterte CANVAS-spolene. Velg montert spole for hver filfarge. Under **Oversikt → Tidsforløp** kan du se opptakene og lagre dem som MP4 når CC1 er ledig.

## Diagnostikk

Åpne **Diagnostikk** fra startsiden eller skriverlisten. Appen lagrer siste appkrasj og avslutningsårsaker Android rapporterer. Slå på **Detaljert logging** før du prøver å gjenskape problemet. Da logger appen blant annet skjermbytter, kameraoppstart og minnebruk mens oversikten er åpen. Rapporten lagres på telefonen og kan deles med **Del rapport**. Bruk bryteren **Kameraforhåndsvisning** for å undersøke stabiliteten med kameraet av på oversikten.

## Bygg fra kildekode

- Server: Go 1.25 eller nyere. Kjør `./scripts/build-deb.sh` med `dpkg-deb` tilgjengelig for å bygge begge Debian-pakkene. `./scripts/build-server.sh` bygger de frittstående binærfilene.
- Android: Go 1.25 eller nyere, JDK, Android SDK Platform 35, Build Tools 35.0.0, NDK r28c, `zip`, `unzip`, `curl`, `sha256sum` og `openssl`. Sett `JAVA_HOME` og `ANDROID_HOME`, og kjør `./scripts/build-android.sh`. Android-bygget velger Go 1.26.11 for å få cgo-rettelsen som trengs på ARM64. APK-filen får versjonsnummeret fra Android-manifestet. Skriptet gjenbruker en lokal signeringsnøkkel fra byggebufferen. Sett `CENTAURI_KEYSTORE` for å signere med egen nøkkel.
- Kontroller Go-koden med `go test ./...` og `go vet ./...`.

Protokollreferanser: [CC1 SDCP](https://docs.opencentauri.cc/software/api/), [Moonraker](https://moonraker.readthedocs.io/en/latest/external_api/printer/), [OctoPrint](https://docs.octoprint.org/en/main/api/index.html).

## Oppdateringer og utgivelser

Åpne **Oppdateringer** i appen. Når en nyere APK er tilgjengelig, velger du **Last ned og installer** og godkjenner i Android. Appen viser også tilgjengelige oppdateringer for den parede serveren. Under **Oppdateringer** i serverpanelet velger du **Sjekk etter oppdatering** og **Last ned oppdatering**. Åpne Debian-pakken i Discover på serveren eller installer den med apt. Serverinstallasjonen krever versjon 0.3.5 eller nyere for å kunne rapportere oppdateringer.

Ved publisering bygges både APK-en og Debian-pakkene med de eksisterende byggeskriptene. Kjør deretter `scripts/publish-release.sh /sti/til/utgivelsesnotater.md` på byggemaskinen med GitHub-tilgang. Publiseringen kontrollerer APK-signaturen og Debian-pakkene, laster opp artefaktene og oppdaterer release.json etter verifisering.

GitHub Actions bygger og tester Debian-pakkene på amd64 og arm64. Testene dekker nyinstallasjon og migrering fra 0.3.45 i isolerte Debian 13-miljøer. Testpakkene ligger ved arbeidsflytkjøringen. Offentlige pakker signeres og publiseres separat med utgivelsesskriptet.

### Signert APT-kanal for Debian 13

Den [offentlige APT-kanalen](https://isaksen20.github.io/centauri3d-releases/) leverer Centauri3D for amd64 og arm64. Hent den offentlige nøkkelen og kildedefinisjonen.

```sh
curl -fSLO https://isaksen20.github.io/centauri3d-releases/apt/centauri3d-archive-keyring.gpg
curl -fSLO https://isaksen20.github.io/centauri3d-releases/apt/centauri3d.sources
gpg --show-keys --fingerprint centauri3d-archive-keyring.gpg
```

Kontroller at fingeravtrykket er `699C BDA5 1B77 58D9 7EF7 DAD6 53DC AD05 7666 090F`. Installer deretter APT-kilden. Vent til skriverne er ledige før installasjon eller oppgradering. En manuell APT-oppgradering kan starte Centauri3D-tjenesten på nytt. Kanalen har lav standardprioritet og velges eksplisitt med `-t centauri3d-trixie`.

```sh
sudo install -d -m 0755 /etc/apt/keyrings
sudo install -m 0644 centauri3d-archive-keyring.gpg /etc/apt/keyrings/
sudo install -m 0644 centauri3d.sources /etc/apt/sources.list.d/
sudo apt update
sudo apt install -t centauri3d-trixie centauri3d
```

Etter oppsettet kan du også velge **Oppdater server via APT** under **Oppdateringer** i nettgrensesnittet og Android-appen. Hvis oppdateringsagenten er deaktivert, aktiver den én gang på serveren med `sudo systemctl enable --now centauri3d-updater.socket`. Serveren sjekker at alle skrivere er ledige, henter pakken via APT og starter Centauri3D-tjenesten på nytt ved oppgradering.

#### Publisere og fornye APT-kanalen

Kjør `scripts/publish-apt.sh vX.Y.Z` med `GNUPGHOME` for APT-nøkkelen og `CENTAURI_APT_ARCHIVE_FINGERPRINT` satt til hele fingeravtrykket. `CENTAURI_APT_PASSPHRASE_FILE` kan peke på en lokal passfrasefil. Byggemaskinen trenger Go, GitHub CLI, GnuPG, `apt-utils` og `dpkg`.

Skriptet henter bare en offentlig stabil GitHub-utgivelse, verifiserer begge Debian-pakkene mot Centauri3Ds signerte utgivelsesmanifest og publiserer arkivet på `gh-pages`. GitHub Pages publiserer grenen samlet. Tidligere pakker og `by-hash`-indekser beholdes. Kjør samme kommando med gjeldende tag for å fornye de signerte indeksene før de utløper etter 90 dager. Sett `CENTAURI_RELEASE_APT=1` ved kjøring av `scripts/publish-release.sh` for å publisere APT-kanalen som siste del av neste utgivelse. [Debian om pakkesignering](https://www.debian.org/doc/manuals/debian-handbook/sect.package-authentication.en.html)

## Lisens

Centauri3D er åpen kildekode under [MIT-lisensen](LICENSE). Tredjepartsbibliotekenes lisenser ligger i deploy/licenses og android/assets/licenses.
