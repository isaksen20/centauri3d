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


## Raspberry Pi-test med oppsettfil og signerte serverpakker

- Raspberry Pi bruker den eksisterende FAT-partisjonen for `usrwificonfig.txt`. Tjenesten beholder Centauri3D på den lokale konsollen mens oppsett venter, validerer filen, bruker Armbians Netplan med systemd-networkd, oppretter første Centauri3D-administrator og erstatter filen med en tom mal. Ethernet krever bare administratorfeltene. Det er ingen partisjonstabellendring. Funksjonen er avgrenset til det nye Pi-bildet.
- Serveren bruker kun en Ed25519-signert oppdateringsliste. Den offentlige nøkkelen er bygd inn. GitHubs eksisterende Android-manifest beholdes parallelt for APK-oppdateringer. Publiseringsskriptet signerer og kontrollerer servermanifestet før det oppdaterer feeden, og tar nøkkelstien fra `CENTAURI_UPDATE_SIGNING_KEY`. Tidligere utgaver kan installere oppdatereren som én vanlig Debian-pakke.
- Første testflyt er verifisert nedlasting og eksplisitt installasjon via APT. Arbeidet med separat installasjonsagent, venting på ledig skriver, aktivering fra nett/app, signert APT-repository og gjenoppretting står fortsatt igjen. Ingen GitHub-feed eller offentlig utgivelse er endret.

### Verifisering av Raspberry Pi-testbildet

- `go test ./...` og `go vet ./internal/updates ./server` bestod. Testene dekker BOM, CRLF, spesialtegn, ugyldige felt og bevaring av en eksisterende administrator.
- Debian 13-containeren installerte `0.3.18~ota1-1`, avviste endret pakke, feil arkitektur, usignert liste og allerede installert versjon, og oppgraderte til signert `0.3.18-1`. Identitet og data under `/var/lib/centauri3d` var byte-identiske etter oppgradering. En separat nettverksisolert test av prosessen bekreftet loopback før admin-import og vanlig binding på begge porter etterpå.
- Imagebygget verifiserte offline pakkeavhengigheter, skrive- og lesetest av malen på FAT, uendret partisjonstabell og `e2fsck -fn` og `fsck.fat -n`. `sha256sum -c` og `xz --test` på det ferdige arkivet bestod. Netplan 1.x genererte konfigurasjon for Raspberry Pis nettverksbackend med norsk landkode, spesialtegn i SSID og avledet WPA-nøkkel.
- Fysisk oppstart, radiodriver, DHCP, mDNS og ARM64-oppgradering testes på selve Pi-en. Bootpartisjonen bruker eksisterende FAT og er skrivebeskyttet mot ordinære Linux-brukere mens systemet kjører. FAT-malen kan redigeres fra en PC før første oppstart.

## Raspberry Pi-test med Marlin USB og Linux-terminal

- USB-tillegget pakker OctoPrint 2.0.3 som en separat, uendret seriell utskriftsmotor. Testbildet inneholder ARM64-avhengigheter for offline installasjon ved første oppstart. Serverrollen må velges før USB-noden annonseres. Hovedserveren slipper til via en avgrenset TLS-forbindelse med nøkkel og eksplisitt sertifikatfingeravtrykk.
- Søket annonserer en USB-node etter at OctoPrint har rapportert en aktiv USB-seriell tilkobling. Hovedserveren kan styre både Pi-noden og en vanlig nettverkstilkoblet CC1. Det skrives ingen printerfirmware.
- Linux-terminalen bruker Cockpit med lokal socket, Linux-pålogging, ny Centauri3D-bekreftelse og en tidsbegrenset økt. Terminalen er tilgjengelig på dedikerte Pi-testbilder. Debian-verter kan aktivere den med et eget vertsskript. APT-veiledningen beskriver både Debian-pakker og vanlig manuell Centauri3D-oppgradering.
- Debian 13-integrasjonstesten bekreftet søk, tilkoblet Marlin-simulator, innlesing av temperatur, filopplasting fra hovedserveren og utføring av den opplastede testfilen på en pseudoterminal. Separat test logget inn som Linux-bruker i Cockpit, kjørte `apt-get --version` gjennom en PTY og stengte tilgangen da terminaløkten ble deaktivert. Fysisk Raspberry Pi og Marlin-maskinvare er neste akseptansetest. Klipper over direkte USB er en separat leveranse.

## Godkjenning av USB-node og test av serveroppdatering

Centauri3D Web og Android kan velge en tilkoblet Marlin USB-node fra lokalnettsøket. Noden krever at en administrator godkjenner den enkelte klienten. Centauri3D gir godkjente klienter en avgrenset tilgang og bruker OctoPrint-nøkkelen internt på Pi-en. Sertifikatet låses fra første kontakt, forespørsler utløper, og tilgang kan fjernes under **Serverrolle**. Eksisterende tilkoblinger med API-nøkkel fungerer videre.

Pi-en ble oppgradert fra `0.3.19~marlin3-1` til `0.3.20-1` via nettleserterminalen. Den installerte versjonen verifiserte signaturen på manifest og ARM64-pakke. APT-simuleringen endret bare `centauri3d`. Den separate systemd-jobben installerte pakken, og Marlin-skriveren forble registrert. En testhovedserver fant den fysiske Pi-en med lokal kringkasting og leste dyse- og platetemperaturen etter godkjenning. Testtilgangen ble opphevet og avvist ved neste forespørsel.

Neste skriveretappe begynner med støtte for en eksisterende Moonraker på `http://127.0.0.1:7125`. Den deler den vanlige Klipper-adapteren. Fysisk Klipper over USB og oppsett av klippy gjenstår.

## Kamera på USB-skrivernoden og første del av tilleggskatalogen

Centauri3D 0.3.21 deler USB-nodens kamerakilde mellom OctoPrint, den lokale Centauri3D-serveren og godkjente klienter. µStreamer lytter på loopback, mens Centauri3D tilbyr autentisert MJPEG og stillbilder. Fjernserveren bruker samme autentisering og sertifikatkontroll som ved utskriftsstyring. Kameraet annonseres bare mens kameratjenesten rapporterer et aktivt bilde.

En Debian 13-test med OctoPrint, simulert seriell Marlin og imitert kamerakilde bekreftet at hovedserveren kunne hente et stillbilde og tre ulike MJPEG-bilder, og at kameraendepunktet avviste en klient uten tilgang. Pi-en til brukeren viste interne kodeker, men ingen kameraenhet ved første inspeksjon. Fysisk kameratest krever en tilgjengelig capture-enhet.

**Tillegg** i adminpanelet samler status og oppsett for PrintSheriff, OrcaSlicer og Bubblewrap. Bubblewrap-testen kjører en avgrenset prosess med samme grunnisolasjon som sliceren. Installerkommandoene kjøres i en separat, administratorgodkjent Linux-terminal. Direkte webinstallasjon og avinstallasjon er fortsatt egne leveranser.

## Fysisk CSI-kamera og oppdagelse av lokal Moonraker

På Raspberry Pi 3 B med OV5647 måtte oppstartskonfigurasjonen velge Armbian-kjernens Unicam-driver. CSI-tjenesten kan bruke libcamera eller lese Bayer-bilder fra Unicam og gjøre dem om til JPEG med GStreamer. Kameraet ble testet gjennom OctoPrint, nodens Centauri3D Control og hovedserverens nettvisning og Android-API. Etter at hovedserveren ble oppdatert fra 0.3.20-1 til 0.3.21-1, leverte den 640 × 480 og omtrent 10 bilder/s via nodens eksisterende paring. Tilgang uten godkjent nodeparing ble avvist.

Skriversøket i Control-veiviseren og Android koblet til en Centauri3D-server finner nå en eksisterende Moonraker på `http://127.0.0.1:7125`. Ved krav om API-nøkkel kan brukeren oppgi adressen og nøkkelen manuelt. En isolert integrasjonstest bekreftet oppdagelse, registrering og temperaturstatus med en simulert Moonraker. Fysisk Klipper-maskinvare og veiviser for å konfigurere klippy og MCU er fortsatt egne oppgaver.

## Klargjøring av signert serveroppdatering

Administrator kan starte klargjøring fra oppdateringssiden. Centauri3D bruker det eksisterende signerte manifestet, viser mottatte byte og lagrer én verifisert pakke. Fremdriften er tilgjengelig i nettleseren og for paret Android. En ferdig pakke kontrolleres på nytt mot den lokalt lagrede signerte listen ved nedlasting og kan hentes etter omstart uten internett. En avbrutt jobb må startes på nytt.

`go test -race ./internal/updates ./server` bekreftet samtidighetskontroll, gjenoppretting og avvisning ved endring av pakken. En isolert Debian 13-test klargjorde de signerte amd64-pakkene 0.3.21-1 og 0.3.22-1, målte bytefremdrift i Android-API-et, hentet identiske pakkedata etter omstart med utilgjengelig oppdateringskilde, og avviste en manipulert pakke. APK 0.3.22 ble bygd og verifisert mot samme signeringssertifikat som 0.3.21. Kontrollert installasjon, separat aktivering og gjenoppretting etter mislykket installasjon er neste del av OTA.

`scripts/publish-release.sh --stage-only MAPPE UTGIVELSESNOTATER` bruker samme pakkekrav, utgivernøkkel og sjekksummer som publiseringsflyten. Den versjonerte testmappen kan gjennomgås lokalt før GitHub-utgivelsen.

## APT-forhåndskontroll og bildejustering for OV5647

Forhåndskontrollen verifiserer den klargjorte pakken, krever at registrerte skrivere svarer med ledig status og simulerer en APT-oppgradering. Kontrollen avviser tilleggspakker, fjerning og pakker som er eldre enn eller like nye som Debian-pakken på verten. Debian 13-integrasjonstesten bekreftet den signerte 0.3.23-1-pakken og at simuleringen beholdt installert 0.3.22-1. Den sjekker situasjonen når den kjøres. Neste OTA-etappe er å holde en vedlikeholdslås fra siste sjekk til kontrollert installasjon og aktivering.

På den fysiske Pi 3 B er automatisk eksponering, forsterkning og hvitbalanse på som standard. Administrator kan justere lysstyrke, kontrast, fargemetning og gamma via nettinnstillingene på noden. Justeringen lagres i kameratjenestens tilstandsmappe. Forhåndsvisning og lagring ble testet på OV5647-kameraet med målbar effekt på JPEG-bildet.

## Servervarsler, strømstyring og vedlikehold av én node om gangen

Centauri3D Control viser en varselbjelle og strømknapp. Et oppdateringsvarsel bruker den signerte oppdateringslisten og vises til aktuell eller nyere versjon kjører, også ved midlertidig brudd mot utgivelseskilden. Varslet kan starte klargjøring. Det vises også når oppdateringssjekk, klargjøring eller aktivert feiloppdagelse har et problem.

Strømstyring bruker en lokal systemd-sokkel med to faste handlinger. Et gyldig administratorpassord og ledige skrivere kreves før serveren planlegger omstart eller avslutning. Vedlikeholdslåsen sperrer nye skriverjobber og overføringer gjennom Centauri3D mens handlingen planlegges. Nye OS-bilder aktiverer sokkelen ved førstegangsoppsett. Vanlige Debian-installasjoner og eldre bilder kan aktivere den lokalt.

Under **Oppdateringer → Skrivernoder** kan en administrator starte klargjøring for én godkjent node om gangen og be om omstart av en valgt node. En egen vedlikeholdstillatelse tildeles på noden til den eksisterende hovedserverparingen. Isolert integrasjonstest med to noder bekreftet at bare valgt node startet nedlasting, at neste node ventet, at feil passord og pauset skriver blokkerte omstart, og at oppdateringsvarselet overlevde en omstart uten tilgjengelig kilde. systemd-enhetene og de faste strømkommandoene ble sjekket med en simulert mottaker. Serverstyrt APT-installasjon og automatisk gjenoppretting er fortsatt neste OTA-etappe.

## Kontrollert installasjon og separat aktivering

Serverpakken 0.3.25-1 legger til **Installer oppdatering** og **Aktiver ny versjon** under **Oppdateringer**. Begge handlingene krever administratorbekreftelse og at registrerte skrivere rapporterer ledig status. Den lokale systemd-agenten verifiserer signaturen og pakken, sjekker APT-planen og lagrer en beskyttet kopi av konfigurasjonen. Deretter installerer `dpkg` Centauri3D-pakken. Den kjørende tjenesten starter på nytt først ved aktivering. Vedlikeholdssperren holdes til den nye versjonen har bekreftet oppstart. Hovedserveren kan gjøre begge trinnene for én skrivernode om gangen etter at den er gitt egen tillatelse til installasjon og aktivering på noden.

En isolert Debian-test verifiserte signerte pakker, avviste en endret pakke og en pauset skriver, og gjennomførte en ekte pakkeoppgradering fra 0.3.25-1 til 0.3.26-1 via hovedserveren. Testen brukte en simulert systemd-prosessleder for å starte den faktiske Centauri3D-tjenesten. Den bekreftet at gammel prosess fortsatte fram til aktivering, at konfigurasjon og TLS-nøkkel ble bevart, og at kommandoen `sudo centauri3d update-recover` frigjorde sperren etter en simulert avbrutt jobb da riktig versjon kjørte. ARM64-pakken er bygd. Fysisk Pi-testing og automatisk tilbakeføring står igjen.

## Direkte nedlasting fra GitHub på hovedserver og node

Oppdateringspanelet viser hvor pakken lastes ned. Hver enhet leser det signerte GitHub-manifestet og velger Debian-pakken som passer sin egen arkitektur. En hovedserver sender en forespørsel til den valgte noden. Noden laster ned og verifiserer pakken selv og rapporterer fremdrift tilbake. Klargjøringen lagrer pakken lokalt fram til administratoren velger å installere den.

Publiseringsskriptet kontrollerer at begge Debian-pakkene og det signerte manifestet kan lastes ned fra offentlige GitHub-lenker før det oppdaterer kanalen. `scripts/publish-release.sh --stage-only` kontrollerer Android-signaturen, Debian-pakkenes metadata og filenes sjekksummer før publisering. Testutgivelsen 0.3.26 omfatter den eksisterende Android-signaturen og begge Debian-arkitekturene. Minnekortbilder publiseres som egne utgivelser.

Den offentlige kanalen leverte begge signerte pakkene til to uavhengige klargjøringsjobber. Den fysiske Raspberry Pi-noden ble først oppgradert fra 0.3.23-1 til 0.3.25-1 gjennom nettleserterminalen for å aktivere oppdateringsagenten. Noden lastet deretter selv ned ARM64-pakken 0.3.26-1 fra GitHub og installerte den via **Oppdateringer**. Den gamle tjenesten fortsatte til eksplisitt aktivering. Versjon 0.3.26-1 bestod oppstartskontrollen, Marlin svarte med ledig status, og CSI-kameraet leverte et JPEG-bilde. AMD64-pakken ble klargjort i en egen testprosess. Hovedserveren i drift ble holdt utenfor testen.

## Tilbakeføring av Debian-pakken

Oppdateringsagenten lagrer forrige og ny pakke med de tilhørende signerte manifestene i et lokalt lager som bare root kan lese. Første gang kan den hente den nøyaktige installerte versjonen fra dens GitHub-utgivelse. Agenten stopper før pakkeinstallasjon hvis forrige pakke mangler eller ikke kan verifiseres. Ved oppstartsfeil etter aktivering verifiserer agenten forrige pakke på nytt, ruller tilbake bare Centauri3D og sjekker at tjenesten kjører. Dette kan gjøres uten internett. Tilbakeføring skriver ikke konfigurasjonsbackup tilbake over brukerdata. En avbrutt `dpkg`-transaksjon og mislykket tilbakeføring beholder vedlikeholdssperren for lokal oppfølging.

Isolert Debian 13-test med den ekte pakkebehandleren gjennomførte installasjon av 0.3.28-1, simulerte at den nye tjenesten uteble og slo av testens oppdateringskilde. Agenten installerte 0.3.27-1 igjen. Den forrige tjenesten bestod oppstartskontrollen, og innlogging og TLS-nøkkel var byte-identiske. Ingen oppstartsfeil ble utløst på den fysiske Pi-en.

## Android-vedlikehold og detaljer før installasjon

Android kan klargjøre, installere og aktivere en oppdatering på den parede serveren. Hver forespørsel krever den eksisterende paringen og et nytt administratorpassord. Den samme serverjobben brukes fra app og nett, og status kan leses etter en tjenesteomstart. Android viser klargjøring, installasjon, venting på aktivering og eventuell tilbakeføring. På eldre servere beholdes den eksisterende lesemodusen.

`go test ./...`, `go vet ./internal/updates ./server ./mobile` og `go test -race ./internal/updates ./server ./mobile` bestod. Android 36-emulatoren paret med en testserver og klargjorde en verifisert pakke fra den offentlige GitHub-kanalen. Den samme HTTPS-ruten gjennomførte klargjøring, installasjon og aktivering med ekte `dpkg` i en separat Debian-test. En tredje test uten en signert pakke for forrige versjon stoppet før installasjon, og den gamle tjenesten fortsatte å kjøre. APK og begge Debian-pakkene er kontrollert med `scripts/publish-release.sh --stage-only`.

Oppdateringssidene viser kjørende versjon, Linux-utgave, arkitektur, filnavn og pakkestørrelse. Publiseringsskriptet kan legge utgivelsesnotater i det signerte manifestet. Web og Android viser notatene som tekst. Neste OTA-oppgaver er fysisk akseptansetest på begge arkitekturer og bedre lokal gjenoppretting ved avbrutt pakketransaksjon. De større leveransene som gjenstår er felles skriverveiviser, RepRapFirmware, fysisk Klipper over USB, tilleggshåndtering, OctoPrint-plugins og Orange Pi-testing.

## Anslått framdrift i hele planen

Rundt 75–80 % er et grovt anslag basert på leveransene og akseptansetestene i de ti fasene.

| Fase | Status |
|---|---|
| Baseline og arkitektur | Gjennomgått og dokumentert. |
| Førstegangsoppsett | Oppsettfil, Wi-Fi og fysisk Pi-test. Orange Pi-oppsett og maskinvaretester gjenstår. |
| Web, kamera og strøm | Opplastingsfremdrift, fullskjerm, sentral kamerajustering og strømstyring finnes. |
| OTA og migrering | Signerte pakker, kø, aktivering og tilbakeføring er implementert. Pi-oppdatering 0.3.31 er testet fysisk. Bred migrasjons- og avbruddstest samt APT-kanal gjenstår. |
| Varsler og oppdatering | Web og Android kan starte oppdatering på hovedserver og godkjente noder. Bjellen viser også tilleggsoppdateringer. |
| Skriverveiviser og USB | Veiviser, tilkoblingstest og valgfri profil med akse- og temperaturgrenser i web og Android. Marlin via OctoPrint er testet på fysisk Pi. Egen RepRapFirmware-adapter gjenstår. |
| Klipper | Støtte for nettverk og lokal Moonraker. Fysisk Klipper over USB gjenstår. |
| Tillegg | Katalog, installasjonsveiledning og styrte oppdateringer fra GUI og Android. Samlet installasjon og avinstallering gjenstår. |
| OctoPrint-plugins og terminal | Terminal med separat Linux-pålogging og SSH-snarvei. Pluginmatrise og bredere integrasjon gjenstår. |
| Sluttesting og publisering | Signerte APK- og Debian-utgivelser. Fysisk akseptansetest av flere kort og samlet OS-test gjenstår. |

## Vedlikehold av hovedserver og skrivernoder fra Android

Fra 0.3.28 viser Android hovedserveren og de registrerte, parede skrivernodene med egne oppdaterings- og strømvalg. Samme serverjobb vises i appen og nettgrensesnittet, og hovedserveren bruker samme kø for å vedlikeholde én node om gangen. Alle skrivehandlinger i appen krever en gyldig paring og ny bekreftelse med hovedserverens administratorpassord. Tilgang til avslutning gis separat under **Serverrolle** på noden. Det eksisterende omstartsvalget på hovedserverens nettside har fått et eget avslutningsvalg for noden. Tilgjengeligheten til GitHub-manifestet påvirker oppdateringssjekken, mens serveren fortsatt kan vise strømstyring ved bortfall av GitHub.

0.3.27 er publisert og den signerte oppdateringskanalen er verifisert for amd64 og arm64. 0.3.28 er klargjort lokalt med APK og begge Debian-pakkene. Maskinvaretest av strømstyringen og resten av gjenopprettingen ved avbrutt Debian-transaksjon står igjen.

## Automatisk installasjon med separat aktivering

**Last ned og installer oppdateringen** starter én jobb på serveren eller den valgte noden. Jobben lagres på enheten uten administratorpassord. Den laster ned og sjekker den valgte signerte pakken, venter på ledige skrivere og overlever at appen, nettleseren eller tjenesten lukkes. Pakken aktiveres med **Aktiver og start Centauri3D på nytt**. En ny tjeneste som kommer opp etter separat omstart bekrefter den installerte versjonen til agenten.

To isolerte Debian-tester gjennomførte automatisk installasjon med ekte `dpkg`, separat aktivering og sperre ved pauset skriver. Nodetesten bekreftet at en ventende jobb fortsatte etter omstart av den gamle tjenesten. Separate tester av omstart og avslutning verifiserte at kommandoen nådde bare den valgte hovedserveren eller noden via en simulert strømsokkel, også når oppdateringskilden var utilgjengelig. Nodens avslutningskommando ble avvist før tillatelsen ble gitt. Centauri3D OS-provisjoneringen aktiverer oppdaterings- og strømsoklene uten ekstra Linux-oppsett på nyinstallasjonen.

Android 36-emulatoren sendte én startforespørsel for valgt node og en egen aktiveringsforespørsel etter bekreftelse. En Debian-test verifiserte også at agenten kunne bekrefte en separat tjenesteomstart uten en ny installasjonsforespørsel. En test av Armbian-provisjoneringen verifiserte at begge enhetene ble aktivert og at begge soklene bruker `root:centauri3d` og filmodus `0660`. Ny minnekortavbildning og fysisk test av strømstyringen gjenstår.

## Innebygd Linux-terminal og snarvei til kamerainnstillinger

**Innstillinger → Terminal** viser Cockpit direkte i Centauri3D med eget skjema for å avslutte eller deaktivere. Innlogging skjer med Centauri3D-passord og en eksisterende Linux-konto. En økt er tidsbegrenset, holder skriverhandlinger og oppdateringer på vent og frigis ved avslutning eller frakobling av terminalen. Ordinære Debian-verter aktiverer terminalen eksplisitt med det pakkede `/usr/lib/centauri3d/terminal/enable`. Cockpit-tjenesten lytter på loopback, og det samme lokale HTTPS-kravet som for resten av kontrollpanelet gjelder.

Kameravisningen har et tannhjul ved siden av fullskjermknappen. For en paret USB-skrivernode peker det til noden som kjører kameraet. Lenken vises også i Android for parede servere og åpner innstillingssiden på lokalnettet. En bruker som mangler nettleserøkt, kommer tilbake til kamerainnstillingene etter innlogging.

Firefox viste den ekte Cockpit-innloggingen inne på terminalsiden og verifiserte tannhjulet ved fullskjerm med en testet nodestatus. En isolert Debian-test logget inn i en ekte PTY som vanlig Linux-bruker, kjørte `apt-get --version`, avviste en skriverhandling under økten og verifiserte at deaktivering brøt WebSocket-forbindelsen. Android-APK og begge Debian-pakkene er kontrollert og signert. Fysisk test av det nye kameravalget og nye minnekortbilder gjenstår.

## USB-tilkobling og administrasjon fra hovedserveren

- Centauri3D Control og Android kan koble til en frakoblet Marlin-printer. Noden bruker sist vellykkede baudrate fra OctoPrint før automatisk søk. Godkjent paring brukes til å sende forespørselen. Testen med simulert OctoPrint bekreftet begge forsøkene og at en allerede tilkoblet skriver beholdt forbindelsen.
- Noden gjenbruker en fungerende nøkkel fra sin lokale OctoPrint-registrering dersom den gjeldende nøkkelen blir avvist. En integrasjonstest med to serverprosesser bekreftet at skriveren ble tilgjengelig fra hovedserveren med samme paring.
- Brukeren kan endre visningsnavn, redigere CSI-innstillinger og administrere hver nodes vedlikeholdstilgang sentralt. En SSH-snarvei åpner riktig node i en SSH-klient. Dette krever at noden har SSH aktivert.

## Oppdateringer for tillegg

Bjellen og Oppdateringer i nett og Android viser kvalifiserte pakker på hovedserveren og på noder med vedlikeholdstilgang. Installasjon krever administratorbekreftelse, og for en node også delegert installasjonstilgang. Oppdateringsagenten tillater bare Bubblewrap, µStreamer, OctoPrint og OrcaSlicer. Bubblewrap og µStreamer bruker lokale Debian-kilder. OctoPrint bruker en nyere Centauri3D USB-pakke fra konfigurert APT-kilde eller den signerte utgivelseslisten. En slik signert ARM64-pakke kan legges ved utgivelsen med `CENTAURI_USB_RELEASE_DEB`. OrcaSlicer bruker Debian-kilden eller den godkjente AppImage-utgaven med arkitekturspesifikk sjekksum. Integrasjonstesten simulerte en pågående utskrift på en node, bekreftet venting og kontrollerte at varselet forsvant etter installasjon på noden.


## Aktiv økt for oppdateringer og ordinære innstillinger

Web bruker den innloggede økten og CSRF-kontrollen. Android bruker eksisterende paring. Oppdateringer og lagring av kamerainnstillinger bruker disse øktene uten å etterspørre hovedserverens passord på nytt. Godkjenning av endrede nodetilganger krever fortsatt nodens legitimasjon. Vedlikeholdslås og verifisering av pakker brukes som før.

Skriverveiviseren kan åpnes etter førstegangsoppsettet. Web og Android deler en tilkoblingstest som bruker den samme adresse- og drivervalideringen som registrering av en ny skriver. Testen lagrer ingen skriver. En USB-node godkjennes fortsatt med den eksisterende paringen.

## OctoPrint-plugins per node og nytt Pi-bilde

OctoPrint administreres fra egen Plugins-fane på den valgte USB-noden og fra Android. Støtten bruker Plugin Manager på den eksisterende, avgrensede OctoPrint-tjenesten. Nettpanelet viser pluginstatus, USB-port, baudrate, automatisk tilkobling og historikk når jobbjournalen er installert. Koble fra krever ledig skriver. Nodeinstallasjon krever delegert installasjonstilgang. Hovedserveren sender aldri OctoPrint-nøkkelen til appen.

| Plugin | Støtte |
|---|---|
| Centauri3D Job History | Installert, brukt og avinstallert mot OctoPrint 2.0.3 med simulert Marlin på en pseudoterminal. |
| Lokalt installerte OctoPrint-plugins i pluginmappen | Visning og styring gjennom OctoPrints Plugin Manager der den angir støtte. |
| Innebygde plugins og plugins fra OctoPrints Debian-pakke | Visning av status. Pakkehåndtering følger OctoPrint-pakken. |
| PrintSheriff | Centauri3D har egen lokal integrasjon. OctoPrint-pluginen er en egen backend. |
| PrintTimeGenius og andre pakkebaserte tredjepartsplugins | Krever separat testing og en installasjonsmåte for ekstra pakker i den avgrensede OctoPrint-tjenesten. |

Raspberry Pi-utgaven og Control-utgaven med touch inkluderer samme nye Centauri3D-server og OctoPrint USB-pakken. Bildene er testbilder. Fysisk oppstart av de nye bildefilene gjenstår.

## Kameraoversikt for en paret server

Android viser alle tilgjengelige skriverkameraer og serverens romkameraer under **Kameraer**. **Paret server** viser bare romkameraene. Forhåndsvisninger oppdateres for synlige kort med begrenset samtidighet. Åpne et kort for større JPEG- eller MJPEG-visning. Oppsettet på serveren lagrer en privat adresse per ESP32- eller romkamera. Den parede appen får navn og kamerabilder via serveren. Oppsett i nettgrensesnitt, tilgangskontroll, JPEG-forhåndsvisning og MJPEG-strøm ble testet mot en simulert ESP32-tjener.

## Fast USB-port ved gjentilkobling

Centauri3D bruker porten som er valgt i OctoPrint, eller porten som sist var tilkoblet dersom OctoPrint står på automatisk portvalg. Hvis porten mangler, viser Centauri3D en feilmelding i tilkoblingskortet. Et bevisst bytte av port i OctoPrint overstyrer den gamle porten. Tidligere baudrate prøves bare på samme port. Go-testene dekker manglende port, bytte av port og automatisk baudrate.

## Skriverprofil og byggevolum

Centauri3D kan lagre en valgfri profil per registrerte skriver. Profilen finnes under **Skrivere → Skriverprofil** i nettgrensesnittet og i menyen ved skriveren i Android. Brukeren kan registrere modell, byggevolum, plateform, nullpunkt, kinematikk, ekstrudere og dyse samt oppvarmet plate og kammer. Forhåndsvisningen viser platens proporsjoner, nullpunkt og alle tre mål. Endringer krever en bekreftet ledig skriver. Eksisterende installasjoner kan fortsatt bruke skrivere uten profil. Skriverens fastvare og Orca-profilene styrer fremdeles de tekniske utskriftsinnstillingene.

Den første leveransen av profiler bruker manuelle mål. En egen RepRapFirmware-adapter er videre arbeid. Go-testene dekker eldre registreringer, validering, bevaring ved navnebytte og sperre under en pauset utskrift. Firefox med simulert Moonraker bekreftet forhåndsvisning, lagring, sperre under utskrift og fjerning.

Android-emulatoren bekreftet at et lagret byggevolum åpnes, at forhåndsvisningen oppdateres når Z endres, og at målet lagres gjennom den lokale broen.

## Forslag til skriverprofil

**Hent forslag** og **Bruk forslag** er tilgjengelig på skriverprofilen i Centauri3D Control og Android. Hentingen leser en fast kilde for den valgte skriveren. Bruk av forslaget fyller inn de oppgitte feltene i skjemaet. Lagring krever fortsatt at brukeren velger **Lagre** og at skriveren er ledig.

- Den fysiske CC1-en oppga et avvikende `XYZsize`. Centauri3D identifiserer modellen via skriveren og viser ELEGOOs spesifikasjon på 256 × 256 × 256 mm for Centauri Carbon. [ELEGOO](https://www.elegoo.com/products/centauri-carbon)
- Moonraker oppgir aksevandring og støttede konfigurasjonsfelt. Skjemaet merker målene som aksevandring, siden faktisk utskriftsområde må kontrolleres. [Moonraker](https://moonraker.readthedocs.io/en/stable/printer_objects/)
- OctoPrint bruker aktiv skriveprofil, med unntak av den generiske fabrikkprofilen. Nyere USB-noder kan hente profilen via godkjent paring. Reléet tillater kun lesing av profillisten. [OctoPrint](https://docs.octoprint.org/en/main/api/printerprofiles.html)

Go-testene kontrollerer ufullstendige svar, OctoPrints aktive profil og lesetilgangen på USB-noden. Firefox og Android-emulatoren bekreftet at forslaget må godkjennes før feltene fylles ut og at godkjenning alene ikke lagrer profilen.

## Forskyvning av nullpunkt

Skriverprofilen kan lagre X- og Y-forskyvning fra hjørnet foran til venstre eller fra platens sentrum. Positive verdier går mot høyre og bakover. Prikken i forhåndsvisningen markerer nullpunktet, også når det ligger utenfor byggeplaten. **Nullstill forskyvning** tømmer feltene før lagring. Eldre profiler og tomme felt bruker 0 mm. Forskyvningen beskriver byggeplaten i Centauri3D. Fastvaren og Orca-profilene bruker sine egne koordinater.

## Port og lokalt HTTPS-navn

Førstegangsoppsettet fra minnekort leser `API_PORT` og `HTTPS_ADDRESS`. De samme valgene finnes under **Innstillinger → Server → Nettverk** og aktiveres ved omstart. Lokal oppdagelse og QR-kodene bruker den aktive app-porten. Avahi annonserer det valgte .local-navnet. Nettleserpanelet bruker et eget sertifikat for dette navnet og beholder det opprinnelige sertifikatet på localhost. Appen og nodeparingene fortsetter med sitt eksisterende sertifikat.

## Skriverprofil i veiviseren

Etter registrering i skriverveiviseren åpnes den samme profilredigeringen som for en eksisterende skriver. I Android skjer dette også etter godkjent USB-paring. Nettveiviseren beholder skjermmodusen gjennom USB-godkjenning og når brukeren fortsetter etter profilen. **Sett opp senere** beholder skriveren i listen og går videre. Forslag må fremdeles godkjennes i skjemaet før lagring. Profilendringer krever at skriveren svarer med ledig status.

`go test ./...` og `go vet ./bridge ./server` bestod. Nettflyten ble testet med simulert Moonraker og USB-node, inkludert retur til berøringsgrensesnittet, lagring, hopp over og gjentatt avlesning av en godkjent USB-paring. Android-emulatoren bekreftet registrering av Moonraker og overgang til skriveroversikten etter **Sett opp senere**. Den signerte test-APK-en ble bygd og verifisert.

## Akse- og temperaturgrenser

Skriverprofilen kan lagre minimum og maksimum for hver akse samt makstemperatur for dyse, plate og kammer. De valgfrie feltene vises under **Akse- og temperaturgrenser**. Verdiene er referanser for brukeren. Fastvaren håndhever grensene, og eksisterende profiler kan åpnes med tomme felt. Ny server beholder de lagrede grensene når en eldre klient redigerer grunnopplysningene i profilen.

Klipper via Moonraker kan foreslå aksegrenser for kartesisk og CoreXY og temperaturgrenser for dyse og plate når verdiene finnes i aktiv konfigurasjon. Kammergrense kan fylles ut manuelt. For skrivere med flere dyser foreslås en felles temperaturgrense bare når alle dysene oppgir samme grense. Brukeren godkjenner og kontrollerer forslaget før lagring. [Moonraker](https://moonraker.readthedocs.io/en/latest/printer_objects/#toolhead) · [Klipper](https://www.klipper3d.org/Config_Reference.html#extruder)

`go test ./...` og `go vet ./bridge ./server` bestod. Firefox med simulert Moonraker bekreftet at forslaget krever godkjenning, at et ufullstendig aksepar avvises og at null, negative verdier og manuelt registrert kammergrense overlever lagring. Android-emulatoren viste de lagrede X-grensene i det utvidede profilskjemaet. Den signerte Android-testpakken ble bygd og verifisert.

## Gjenstående før ferdigmelding

| Arbeid | Gjenstående akseptanse |
|---|---|
| Oppdateringer | APT-knappen er verifisert på fysisk Raspberry Pi med ARM64. Test av migrering fra de eldste støttede avbildningene, avbrutt installasjon på fysisk testmedium og førstegangsoppstart med APT-kilden innebygd gjenstår. |
| Fastvare | RepRapFirmware 3.5+ har en skrivebeskyttet testdriver over nettverk. Fysisk Duet-test, utskriftsstyring og USB-adapter gjenstår. Test lokal Klipper/Moonraker med en kompatibel USB-MCU. |
| Minnekort | Avslutt førstegangsoppsett og test oppstart, Wi-Fi, USB og oppdatering på de Orange Pi-kortene som skal annonseres som støttet. Bruk separat testmedium ved strømbrudd- og recovery-test. |
| Tillegg | Verifiser installasjon, avinstallering og feilflyt per støttet plattform. Oppdater OctoPrint-listen med testet plugin-versjon og funksjonsstøtte. |
| Utgivelse | Kjør samlet regresjonstest for CC1 med CANVAS, simulert og fysisk USB der tilgjengelig, Android og oppdateringer. Før inn resultat og begrensninger før ny pakke- eller OS-utgivelse. |

## Signert APT-arkiv og første RepRapFirmware-driver

`scripts/build-apt.sh` bygger et signert arkiv for Debian 13 med amd64 og arm64. Testen brukte APT mot et lokalt HTTP-arkiv og en separat testnøkkel. Begge nedlastede pakker ble sammenlignet byte for byte. APT avviste både en ukjent nøkkel og en endret pakkeindeks. APT beholdt den installerte testversjonen som standardkandidat og valgte nyere pakke da testkanalen ble valgt eksplisitt.

Den offentlige kanalen `centauri3d-trixie` bruker en egen produksjonsnøkkel og leverer den stabile Centauri3D-pakken `0.3.44-1` via HTTPS. Publiseringsskriptet verifiserer begge Debian-pakkene mot det signerte utgivelsesmanifestet og beholder tidligere pakker og indekser som APT kan ha i bruk. [APT-kanal og installasjon](https://isaksen20.github.io/centauri3d-releases/)

Oppgradering via den offentlige kanalen fra `0.3.43-1` til `0.3.44-1` bestod i et Debian 13-miljø på amd64 og i en emulert Debian 13-maskin på arm64. Begge testene bekreftet at APT krevde eksplisitt valg av kanalen, at den installerte binæren rapporterte riktig versjon, og at innlogging, TLS-filer, skriverregistrering og øktdata ble bevart. Testene utsatte tjenestestart og brukte syntetiske skriverdata.

Den fysiske Raspberry Pi-noden oppgraderte fra `0.3.45-1` til `0.3.46-1` via APT-knappen etter at arkivnøkkel og kilde var lagt til. Systemd-agenten startet Centauri3D på nytt og bekreftet versjonen. Hovedserveren fikk kontakt igjen, og USB-skriveren rapporterte ledig.

Armbian-bygget legger nå inn den dedikerte nøkkelen og kilden i nye Debian 13-bilder. `python3 scripts/test-image-overlay.py` kontrollerer filer, tilgangsmoduser, nøkkelens fingeravtrykk og at den eksisterende Debian-kilden består, både med og uten Raspberry Pi-oppstartskonfigurasjon. Fysiske oppstartstester av nye bilder gjenstår. GitHub-arbeidsflyten `Debian-pakketest` bygger og tester pakker på begge arkitekturer og lagrer testartefakter.

RepRapFirmware 3.5+ kan velges manuelt i nettveiviseren, serverinnstillingene og Android. Driveren bruker egen HTTP-økt, fornyer økten ved utløp og leser utskriftsstatus, fremdrift, temperaturer og filer i `0:/gcodes`. Skriveoperasjoner er sperret i Centauri3D. Go-testene dekker øktfornyelse, avvisning av eldre IP-baserte økter, sideinndelt filliste og sperret jobbkontroll. Nettveiviser, status og filliste ble også testet mot simulert RepRapFirmware. Den signerte Android-testpakken ble bygd og verifisert. [Duet3D om HTTP-økter og objektmodellen](https://github.com/Duet3D/RepRapFirmware/wiki/HTTP-requests)

**Hent forslag fra skriveren** kan nå lese referansegrensene for X, Y og Z fra RepRapFirmwares objektmodell i nettgrensesnittet og Android. Brukeren velger å bruke og lagre forslaget. Aksenes vandring brukes bare som referansegrense. Byggeplatens mål fylles inn separat. Simulatoren dekker ufullstendige, omvendte, dupliserte og urealistiske grenser. [Duet3D om objektmodellen](https://github.com/Duet3D/RepRapFirmware/wiki/Object-Model-Documentation#moveaxes)
