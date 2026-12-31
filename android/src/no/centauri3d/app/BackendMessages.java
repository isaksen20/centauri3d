package no.centauri3d.app;

import android.content.Context;

/** Localize known API messages without changing printer-supplied names or codes. */
final class BackendMessages {
    private BackendMessages() {}

    static String render(Context context,String message) {
        if (message==null || message.isEmpty()) return "";
        switch (message) {
            case "Adressen svarte ikke som Moonraker": return context.getString(R.string.adressen_svarte_ikke_som_moonraker);
            case "Adressen svarte ikke som OctoPrint": return context.getString(R.string.adressen_svarte_ikke_som_octoprint);
            case "Aksen er utilgjengelig": return context.getString(R.string.aksen_er_utilgjengelig);
            case "Android-versjonen samsvarer ikke med utgivelsen": return context.getString(R.string.android_versjonen_samsvarer_ikke_med_utgivelsen);
            case "Automatisk nivellering mislyktes": return context.getString(R.string.automatisk_nivellering_mislyktes);
            case "Bekreft at du vil fjerne skriveren": return context.getString(R.string.bekreft_at_du_vil_fjerne_skriveren);
            case "Bekreft at du vil trekke tilbake paringen": return context.getString(R.string.bekreft_at_du_vil_trekke_tilbake_paringen);
            case "Bevegelse er utilgjengelig": return context.getString(R.string.bevegelse_er_utilgjengelig);
            case "Bruk en privat IPv4-adresse, eventuelt med port": return context.getString(R.string.bruk_en_privat_ipv4_adresse_eventuelt_med);
            case "CANVAS er ikke tilkoblet": return context.getString(R.string.canvas_er_ikke_tilkoblet);
            case "CANVAS er utilgjengelig": return context.getString(R.string.canvas_er_utilgjengelig);
            case "CC1 bruker .gcode-filer": return context.getString(R.string.cc1_bruker_gcode_filer);
            case "CC1 bruker port 3030": return context.getString(R.string.cc1_bruker_port_3030);
            case "CC1 kunne ikke levere videoen. Opptaket kan være slettet eller ufullstendig.": return context.getString(R.string.cc1_kunne_ikke_levere_videoen_opptaket_kan);
            case "CC1 kunne ikke slette filen": return context.getString(R.string.cc1_kunne_ikke_slette_filen);
            case "CC1 rapporterte ingen støttet plateside": return context.getString(R.string.cc1_rapporterte_ingen_stottet_plateside);
            case "CC1 returnerte en ugyldig kameraadresse": return context.getString(R.string.cc1_returnerte_en_ugyldig_kameraadresse);
            case "CC1 returnerte ingen filinformasjon": return context.getString(R.string.cc1_returnerte_ingen_filinformasjon);
            case "CC1 støtter 50, 100, 130 og 160 prosent": return context.getString(R.string.cc1_stotter_50_100_130_og_160);
            case "CC1 svarte ikke på LAN-oppdagelse": return context.getString(R.string.cc1_svarte_ikke_pa_lan_oppdagelse);
            case "CC1 svarte ikke på forespørselen": return context.getString(R.string.cc1_svarte_ikke_pa_foresporselen);
            case "CC1 svarte uten gyldig statuskode": return context.getString(R.string.cc1_svarte_uten_gyldig_statuskode);
            case "Datamappen inneholder allerede serveroppsett": return context.getString(R.string.datamappen_inneholder_allerede_serveroppsett);
            case "Debian-versjonen samsvarer ikke med utgivelsen": return context.getString(R.string.debian_versjonen_samsvarer_ikke_med_utgivelsen);
            case "Denne appversjonen er allerede oppdatert": return context.getString(R.string.denne_appversjonen_er_allerede_oppdatert);
            case "Denne varmeren kan ikke styres": return context.getString(R.string.denne_varmeren_kan_ikke_styres);
            case "Dette er ikke en Centauri3D-paringskode": return context.getString(R.string.dette_er_ikke_en_centauri3d_paringskode);
            case "En engangskode kan bare brukes på serverens lokalnett": return context.getString(R.string.en_engangskode_kan_bare_brukes_pa_serverens);
            case "En fil med dette navnet finnes allerede på skriveren": return context.getString(R.string.en_fil_med_dette_navnet_finnes_allerede);
            case "Et skriversøk pågår allerede": return context.getString(R.string.et_skriversok_pagar_allerede);
            case "Et søk pågår allerede": return context.getString(R.string.et_sok_pagar_allerede);
            case "Et valgt CANVAS-spor er tomt eller utilgjengelig": return context.getString(R.string.et_valgt_canvas_spor_er_tomt_eller);
            case "Fant ingen aktiv paring med denne ID-en": return context.getString(R.string.fant_ingen_aktiv_paring_med_denne_id);
            case "Fant ingen lokal IPv4-adresse. Oppgi -address IP:port": return context.getString(R.string.fant_ingen_lokal_ipv4_adresse_oppgi_address);
            case "Fant ingen offentlig IPv4-adresse for fjernparing.": return context.getString(R.string.fant_ingen_offentlig_ipv4_adresse_for_fjernparing);
            case "Fant ingen støttet skriver. Velg type og oppgi API-nøkkel hvis skriveren krever det": return context.getString(R.string.fant_ingen_stottet_skriver_velg_type_og);
            case "Feil brukernavn eller passord": return context.getString(R.string.feil_brukernavn_eller_passord);
            case "Feil i G-kodefilen": return context.getString(R.string.feil_i_g_kodefilen);
            case "Fikk ikke et bilde fra kameraet": return context.getString(R.string.fikk_ikke_et_bilde_fra_kameraet);
            case "Fikk ikke kontakt med serveren. Sjekk at TCP-port ": return context.getString(R.string.fikk_ikke_kontakt_med_serveren_sjekk_at);
            case "Fikk ikke kontakt med skriveren": return context.getString(R.string.fikk_ikke_kontakt_med_skriveren);
            case "Filamentet sitter fast": return context.getString(R.string.filamentet_sitter_fast);
            case "Filen finnes ikke på skriveren": return context.getString(R.string.filen_finnes_ikke_pa_skriveren);
            case "Filen inneholder mer enn 32 filamentvalg": return context.getString(R.string.filen_inneholder_mer_enn_32_filamentvalg);
            case "Filen må være mellom 1 byte og 256 MB": return context.getString(R.string.filen_ma_vaere_mellom_1_byte_og);
            case "Fingeravtrykket må ha 64 heksadesimale tegn": return context.getString(R.string.fingeravtrykket_ma_ha_64_heksadesimale_tegn);
            case "For mange filamentvalg": return context.getString(R.string.for_mange_filamentvalg);
            case "For mange paringsforsøk. Prøv igjen om ett minutt.": return context.getString(R.string.for_mange_paringsforsok_prov_igjen_om_ett);
            case "For mange samtidige kameravisninger": return context.getString(R.string.for_mange_samtidige_kameravisninger);
            case "Forbindelsen til CC1 ble brutt": return context.getString(R.string.forbindelsen_til_cc1_ble_brutt);
            case "Fullfør førstegangsoppsettet i kontrollpanelet": return context.getString(R.string.fullfor_forstegangsoppsettet_i_kontrollpanelet);
            case "Fullfør førstegangsoppsettet i kontrollpanelet før du parer appen": return context.getString(R.string.fullfor_forstegangsoppsettet_i_kontrollpanelet_for_du_parer);
            case "GitHub leverte ikke den forventede oppdateringspakken": return context.getString(R.string.github_leverte_ikke_den_forventede_oppdateringspakken);
            case "GitHub returnerte en ugyldig nedlastingsadresse": return context.getString(R.string.github_returnerte_en_ugyldig_nedlastingsadresse);
            case "GitHub returnerte en ugyldig oppdateringsliste": return context.getString(R.string.github_returnerte_en_ugyldig_oppdateringsliste);
            case "Handlingen er utilgjengelig på CC1": return context.getString(R.string.handlingen_er_utilgjengelig_pa_cc1);
            case "Historikk er utilgjengelig": return context.getString(R.string.historikk_er_utilgjengelig);
            case "Ingen aktiv utskrift å avbryte": return context.getString(R.string.ingen_aktiv_utskrift_a_avbryte);
            case "Ingen aktiv utskrift å sette på pause": return context.getString(R.string.ingen_aktiv_utskrift_a_sette_pa_pause);
            case "Innloggingen er opptatt": return context.getString(R.string.innloggingen_er_opptatt);
            case "Innloggingen er opptatt. Prøv igjen om litt.": return context.getString(R.string.innloggingen_er_opptatt_prov_igjen_om_litt);
            case "Kamera er ikke konfigurert": return context.getString(R.string.kamera_er_ikke_konfigurert);
            case "Kamera må angis som en sti på skriveren": return context.getString(R.string.kamera_ma_angis_som_en_sti_pa);
            case "Kamerabildet er for stort": return context.getString(R.string.kamerabildet_er_for_stort);
            case "Kameraet returnerte ikke et gyldig JPEG-bilde": return context.getString(R.string.kameraet_returnerte_ikke_et_gyldig_jpeg_bilde);
            case "Kjør Home for denne aksen før du flytter den": return context.getString(R.string.kjor_home_for_denne_aksen_for_du);
            case "Kjør home før aksen flyttes": return context.getString(R.string.kjor_home_for_aksen_flyttes);
            case "Kunne ikke fjerne paringen": return context.getString(R.string.kunne_ikke_fjerne_paringen);
            case "Kunne ikke hente offentlig IP. Sjekk at serveren kommer på internett.": return context.getString(R.string.kunne_ikke_hente_offentlig_ip_sjekk_at);
            case "Kunne ikke koble til CC1": return context.getString(R.string.kunne_ikke_koble_til_cc1);
            case "Kunne ikke kontakte GitHub": return context.getString(R.string.kunne_ikke_kontakte_github);
            case "Kunne ikke lagre paringen": return context.getString(R.string.kunne_ikke_lagre_paringen);
            case "Kunne ikke opprette en midlertidig fil.": return context.getString(R.string.kunne_ikke_opprette_en_midlertidig_fil);
            case "Lyset er utilgjengelig": return context.getString(R.string.lyset_er_utilgjengelig);
            case "Nåværende passord er feil": return context.getString(R.string.navaerende_passord_er_feil);
            case "Oppdateringspakken samsvarer ikke med sjekksummen": return context.getString(R.string.oppdateringspakken_samsvarer_ikke_med_sjekksummen);
            case "Oppgi en HTTPS-serveradresse": return context.getString(R.string.oppgi_en_https_serveradresse);
            case "Oppgi en privat IPv4-adresse med port": return context.getString(R.string.oppgi_en_privat_ipv4_adresse_med_port);
            case "Oppgi et brukernavn og to like passord på minst 12 tegn": return context.getString(R.string.oppgi_et_brukernavn_og_to_like_passord);
            case "Oppgi et servernavn på inntil 100 byte": return context.getString(R.string.oppgi_et_servernavn_pa_inntil_100_byte);
            case "Oppgi skrivernavn og skrivertype": return context.getString(R.string.oppgi_skrivernavn_og_skrivertype);
            case "Overføringen til skriveren ble brutt": return context.getString(R.string.overforingen_til_skriveren_ble_brutt);
            case "Paring er opptatt": return context.getString(R.string.paring_er_opptatt);
            case "Paringen er utløpt eller trukket tilbake": return context.getString(R.string.paringen_er_utlopt_eller_trukket_tilbake);
            case "Paringskoden er allerede brukt": return context.getString(R.string.paringskoden_er_allerede_brukt);
            case "Paringskoden er utløpt eller brukt. Lag en ny kode på serveren.": return context.getString(R.string.paringskoden_er_utlopt_eller_brukt_lag_en);
            case "Paringskoden mangler gyldig adresse, fingeravtrykk eller engangsnøkkel": return context.getString(R.string.paringskoden_mangler_gyldig_adresse_fingeravtrykk_eller_engangsnokkel);
            case "Plattformen har ingen Centauri3D-pakke": return context.getString(R.string.plattformen_har_ingen_centauri3d_pakke);
            case "Serveren har for mange aktive paringer": return context.getString(R.string.serveren_har_for_mange_aktive_paringer);
            case "Serveren overfører allerede andre filer. Prøv igjen om litt.": return context.getString(R.string.serveren_overforer_allerede_andre_filer_prov_igjen);
            case "Serveren returnerte ingen gyldig MP4-video": return context.getString(R.string.serveren_returnerte_ingen_gyldig_mp4_video);
            case "Serveren returnerte ingen paring": return context.getString(R.string.serveren_returnerte_ingen_paring);
            case "Serveren svarte med for mye data": return context.getString(R.string.serveren_svarte_med_for_mye_data);
            case "Serverens sertifikat er utløpt eller ikke gyldig ennå": return context.getString(R.string.serverens_sertifikat_er_utlopt_eller_ikke_gyldig);
            case "Serverens sertifikat samsvarer ikke med fingeravtrykket": return context.getString(R.string.serverens_sertifikat_samsvarer_ikke_med_fingeravtrykket);
            case "Skriveren er ikke lagt til": return context.getString(R.string.skriveren_er_ikke_lagt_til);
            case "Skriveren fant ikke hjemmeposisjonen": return context.getString(R.string.skriveren_fant_ikke_hjemmeposisjonen);
            case "Skriveren har blitt endret. Oppdater siden.": return context.getString(R.string.skriveren_har_blitt_endret_oppdater_siden);
            case "Skriveren må være ledig": return context.getString(R.string.skriveren_ma_vaere_ledig);
            case "Skriveren oppga ikke alle vifteverdiene": return context.getString(R.string.skriveren_oppga_ikke_alle_vifteverdiene);
            case "Skriveren returnerte ingen gyldig MP4-video": return context.getString(R.string.skriveren_returnerte_ingen_gyldig_mp4_video);
            case "Skriveren returnerte ingen nedlastbar video": return context.getString(R.string.skriveren_returnerte_ingen_nedlastbar_video);
            case "Skriveren tilbyr ikke denne jobbstyringen": return context.getString(R.string.skriveren_tilbyr_ikke_denne_jobbstyringen);
            case "TLS-sertifikat mangler": return context.getString(R.string.tls_sertifikat_mangler);
            case "Temperaturen er utenfor tillatt område": return context.getString(R.string.temperaturen_er_utenfor_tillatt_omrade);
            case "Temperaturfeil": return context.getString(R.string.temperaturfeil);
            case "Tidsforløp er utilgjengelig på denne skriveren": return context.getString(R.string.tidsforlop_er_utilgjengelig_pa_denne_skriveren);
            case "Tomt for filament": return context.getString(R.string.tomt_for_filament);
            case "Ugyldig G-kodefil for CC1": return context.getString(R.string.ugyldig_g_kodefil_for_cc1);
            case "Ugyldig akse": return context.getString(R.string.ugyldig_akse);
            case "Ugyldig bevegelse": return context.getString(R.string.ugyldig_bevegelse);
            case "Ugyldig brukernavn": return context.getString(R.string.ugyldig_brukernavn);
            case "Ugyldig brukeroppsett": return context.getString(R.string.ugyldig_brukeroppsett);
            case "Ugyldig eller manglende versjonsinformasjon": return context.getString(R.string.ugyldig_eller_manglende_versjonsinformasjon);
            case "Ugyldig engangsnøkkel": return context.getString(R.string.ugyldig_engangsnokkel);
            case "Ugyldig filnavn": return context.getString(R.string.ugyldig_filnavn);
            case "Ugyldig forespørsel": return context.getString(R.string.ugyldig_foresporsel);
            case "Ugyldig lokal serveradresse": return context.getString(R.string.ugyldig_lokal_serveradresse);
            case "Ugyldig paringsforespørsel": return context.getString(R.string.ugyldig_paringsforesporsel);
            case "Ugyldig paringskode": return context.getString(R.string.ugyldig_paringskode);
            case "Ugyldig sertifikat": return context.getString(R.string.ugyldig_sertifikat);
            case "Ugyldig skjema": return context.getString(R.string.ugyldig_skjema);
            case "Ugyldig skjemaøkt": return context.getString(R.string.ugyldig_skjemaokt);
            case "Ugyldig svar fra skriveren": return context.getString(R.string.ugyldig_svar_fra_skriveren);
            case "Ugyldig temperatur eller varmer": return context.getString(R.string.ugyldig_temperatur_eller_varmer);
            case "Ugyldig tidsforløp for denne skriveren": return context.getString(R.string.ugyldig_tidsforlop_for_denne_skriveren);
            case "Ugyldig vifte eller verdi": return context.getString(R.string.ugyldig_vifte_eller_verdi);
            case "Ukjent handling": return context.getString(R.string.ukjent_handling);
            case "Ukjent kommando": return context.getString(R.string.ukjent_kommando);
            case "Ukjent skriver": return context.getString(R.string.ukjent_skriver);
            case "Ukjent skrivertype": return context.getString(R.string.ukjent_skrivertype);
            case "Utgivelsen mangler en gyldig oppdateringsfil": return context.getString(R.string.utgivelsen_mangler_en_gyldig_oppdateringsfil);
            case "Utskriften er ikke satt på pause": return context.getString(R.string.utskriften_er_ikke_satt_pa_pause);
            case "Utskriften har løsnet fra byggeplaten": return context.getString(R.string.utskriften_har_losnet_fra_byggeplaten);
            case "Utskriftshastighet kan endres under utskrift": return context.getString(R.string.utskriftshastighet_kan_endres_under_utskrift_402);
            case "Varmeren er utilgjengelig": return context.getString(R.string.varmeren_er_utilgjengelig);
            case "Velg en .gcode-, .gco- eller .g-fil": return context.getString(R.string.velg_en_gcode_gco_eller_g_fil);
            case "Velg et steg på 0,1, 0,5, 1, 10 eller 100 mm":
            case "Velg et steg på 0,1, 1, 10 eller 100 mm": return context.getString(R.string.velg_et_steg_pa_0_1_1);
            case "Velg ett CANVAS-spor for hver farge i filen": return context.getString(R.string.velg_ett_canvas_spor_for_hver_farge);
            case "Vent til CC1 er ledig før du laster ned tidsforløpet": return context.getString(R.string.vent_til_cc1_er_ledig_for_du);
            case "Vent til CC1 er ledig før du overfører en fil": return context.getString(R.string.vent_til_cc1_er_ledig_for_du_408);
            case "Vent til en annen overføring er ferdig.": return context.getString(R.string.vent_til_en_annen_overforing_er_ferdig);
            case "Vent til en opplasting er ferdig": return context.getString(R.string.vent_til_en_opplasting_er_ferdig);
            case "Verdien eller funksjonen er utilgjengelig": return context.getString(R.string.verdien_eller_funksjonen_er_utilgjengelig);
            case "Videoen er for stor eller nedlastingen ble avbrutt": return context.getString(R.string.videoen_er_for_stor_eller_nedlastingen_ble);
            default: break;
        }
        if (message.startsWith("CC1-kameraet svarte HTTP ") && message.endsWith("")) {
            String detail=message.substring(25,message.length()-0);
            if (detail.matches("[0-9]+")) return context.getString(R.string.cc1_kameraet_svarte_http_1_s,detail);
        }
        if (message.startsWith("Kameraet svarte HTTP ") && message.endsWith("")) {
            String detail=message.substring(21,message.length()-0);
            if (detail.matches("[0-9]+")) return context.getString(R.string.kameraet_svarte_http_1_s,detail);
        }
        if (message.startsWith("Serveren svarte HTTP ") && message.endsWith("")) {
            String detail=message.substring(21,message.length()-0);
            if (detail.matches("[0-9]+")) return context.getString(R.string.serveren_svarte_http_1_s,detail);
        }
        if (message.startsWith("Skriveren svarte HTTP ") && message.endsWith("")) {
            String detail=message.substring(22,message.length()-0);
            if (detail.matches("[0-9]+")) return context.getString(R.string.skriveren_svarte_http_1_s,detail);
        }
        if (message.startsWith("Skriverfeil (kode ") && message.endsWith(")")) {
            String detail=message.substring(18,message.length()-1);
            if (detail.matches("[0-9]+")) return context.getString(R.string.skriverfeil_kode_1_s,detail);
        }
        if (message.startsWith("Skriverfeil (årsakskode ") && message.endsWith(")")) {
            String detail=message.substring(24,message.length()-1);
            if (detail.matches("[0-9]+")) return context.getString(R.string.skriverfeil_arsakskode_1_s,detail);
        }
        if (message.startsWith("Fikk ikke kontakt med serveren. Sjekk at TCP-port ") && message.endsWith(" er åpnet i ruteren og videresendt til Centauri3D-serveren. Prøv igjen på mobildata med Wi-Fi av.")) {
            String detail=message.substring(50,message.length()-97);
            if (detail.matches("[0-9]+")) return context.getString(R.string.remote_port_error,detail);
        }
        return message;
    }
}
