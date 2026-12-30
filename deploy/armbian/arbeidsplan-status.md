# Gjennomgang av arbeidsplanen

Utgangspunktet er Centauri3D 0.3.17 på grenen `codex/centauri3d-arbeidsplan`. Serveren er skrevet i Go og bygger inn Control-nettgrensesnittet. Android bruker Java og den samme skriverbroen via Go Mobile. Koden er MIT-lisensiert. OctoPrint er en separat backend via API. Centauri Carbon/SDCP, Moonraker og OctoPrint bruker allerede samme Hub og det samme kapabilitetsformatet. Native serielle drivere og lokal klippy-administrasjon er egne leveranser.

- Serverpakken bygges for amd64 og arm64. Systemd kjører prosessen som `centauri3d`. Sertifikat, innlogging, appøkter, skrivere, innstillinger og slicerdata ligger under `/var/lib/centauri3d`. Nettpanelet lytter normalt på 8554 og appens TLS-API på 8553. Lokal oppdagelse og engangsparing er implementert.
- GitHub-kildekoden og utgivelsene ligger i hver sin repo. Klientene bruker manifestet fra `isaksen20/centauri3d-releases`. Dagens flyt kontrollerer SHA-256 og laster ned en pakke for manuell installasjon. Den har ingen signert APT-kanal eller separat agent med rett til å aktivere pakker. Debian-postinst kan restarte tjenesten ved oppgradering. En eksplisitt installasjon/aktivering krever å endre denne flyten og teste gamle installasjoner.
- Minnekortbildene er låst til kortspesifikke Armbian-baser med Debian 13. Pi 3/4-basen bruker MBR med egen FAT-oppstartspartisjon. Orange Pi 4 Pro, Zero 2W, Zero 3 og Zero 3W bruker MBR med én Linux-partisjon. Orange Pi 5 bruker GPT med én Linux-rotpartisjon. Pi 3/4 monterer FAT-partisjonen på `/boot/firmware`. Pi 3/4 og Orange Pi 5 bruker systemd-networkd, mens Orange Pi 4 Pro bruker NetworkManager. Å legge til en konfigurasjonspartisjon på Orange Pi krever separat kontroll av oppstartssektorer, sluttplass og rotutvidelse. Se [Armbian-veiledningen](README.md) og [pinnede grunnbilder](images.json).
- Førstegangsinstallasjonen legger inn Debian-pakken fra minnekortet og skriver oppsettskoden på fysisk konsoll. SSH er maskert i bildene. Før pakken er installert og enheten har en lokal IP kan nettleseren ikke nå serveren. Det forklarer et mulig symptom. Den konkrete tidligere feilen på fysisk Pi krever en bootlogg eller reproduksjon.
- Nettopplasting bruker den eksisterende broen og henter listen på nytt etter mottak. Filindeksering og fremdrift må håndteres særskilt. Kamera, PrintSheriff, CANVAS-valg, timelapse og slicer finnes allerede. PrintSheriff analyserer lokalt, separat fra OctoPrint-pluginen.

## Beslutninger

Behold dagens Go-tjeneste, printerbro og installasjonspakke. Førstegangsoppsett for et nytt minnekort hører hjemme i Armbian-overlegget. Parseren skal være avgrenset, med prosjektets eksisterende passordbehandling og en reversibel fysisk test per kort. Armbians nettverksrenderer må bestemmes fra hvert grunnbilde. Samme `usrwificonfig.txt` og samme parser kan brukes på alle nye bilder. Raspberry Pi kan bruke eksisterende FAT. For Orange Pi skal en egen FAT-partisjon ligge der den ikke overlapper kortets oppstartsdata, og rotfilsystemet må fortsatt kunne utvides. Orange Pi 5 krever separat GPT-validering. Partisjonering av eksisterende installasjoner inngår ikke i pakkeoppdateringer.

Videre OTA-arbeid må skille Centauri3D fra Armbian-kernel og firmware. Behold den eksisterende nedlastingsveien til en signert kanal, aktiveringsagent, vedlikeholdslås og migrering er verifisert. Signering skal bruke etablert kryptografi og en dedikert utgivernøkkel. Deling i flere pakker vurderes når integrasjonen har en konkret migrering.

Fullskjermkamera kan gjennomføres uavhengig. Gjenbruk den aktive kameravisningen og tilkoblingen i begge klientene.

## Implementert på grenen

- Serverens systemd-enhet kan starte når nettverksstakken er oppe, selv om det ikke er tildelt adresse. Publisering av `centauri3d.local` prøves på nytt når en adresse kommer. Det fjerner ventingen på `network-online.target` ved førstegangsinstallasjon. Det er fortsatt nødvendig å bekrefte den opprinnelige feilen på Pi med en bootlogg.
- Nettleser og Android har fullskjermkamera som beholder samme valgte skriver og kameratilkobling. Nettleseren kan også åpne en stor kameravisning der Fullscreen API er utilgjengelig.
- Nettopplasting viser fremdrift fra nettleseren til serveren, avbrudd og status for videre overføring til skriver. Fillisten hentes fra skriveren og prøves på nytt ved forsinket indeksering. En identisk filstørrelse gir bare gjenbruk ved eksisterende slicer-retry, og et opptatt filnavn blir avvist i Control.

## Baseline

`go test ./...` bestod på Go 1.26.12. Testingen i denne grenen publiserer ingen pakker. Boot og Wi-Fi på fysisk SBC og USB på faktiske printere er fortsatt egne akseptansetester.

## Verifisering av første leveranse

- `go test ./...` består, inkludert regresjon for duplikat med samme filstørrelse og gjenbruk av slicerresultat.
- Firefox med simulert Moonraker bekreftet nettleserens fullskjerm, stor visning ved manglende API, tilbake og uendret kamera-URL. En fil med forsinket indeksering dukket opp etter ny lesing av skriverens filliste.
- Signert Android-test-APK ble installert i Android 36-emulatoren. Fullskjerm, rotasjon, lukkeknapp og systemets tilbakeknapp bestod med den simulerte kamerakilden.
- `sh scripts/build-deb.sh 0.3.18~arbeidsplan1-1` bygget begge arkitekturer. `dpkg-deb -x` og `systemd-analyze verify` kontrollerte den pakkede tjenesteenheten. Den gamle enhetsfilen til migreringssjekken beholdes.
- Kamera og nettopplasting trenger videre fysisk test. Oppsettfilen, FAT-endringene for Orange Pi og OTA-agenten er ikke implementert i denne leveransen.
