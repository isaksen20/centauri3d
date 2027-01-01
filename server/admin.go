package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"centauri3d/bridge"
	"centauri3d/internal/lanpair"
	"centauri3d/internal/updates"
	qrcode "github.com/skip2/go-qrcode"
)

//go:embed admin/*
var adminFiles embed.FS
var adminPage = template.Must(template.ParseFS(adminFiles, "admin/*.html"))

const adminCookie = "centauri3d_admin"

type adminSettings struct {
	Name             string
	Discovery        bool
	TerminalDisabled bool   `json:",omitempty"`
	APIPort          string `json:",omitempty"`
	PanelHost        string `json:",omitempty"`
}

type browserSession struct {
	CSRF    string
	Expires time.Time
}

type shownPairing struct{ ID, Label, Expiry string }

type adminData struct {
	USBAvailable                              bool
	PowerTargets                              map[string]string
	CameraSettingsAvailable                   bool
	ShowUpdates                               bool
	Version, UpdateError                      string
	Update                                    updates.Status
	UpdatePlatform                            updatePlatform
	UpdateSize                                string
	UpdateStage                               updates.StageStatus
	UpdatePreflight                           string
	UpdatePreflightError                      string
	UpdateInstall                             installStatus
	UpdateAuto                                updates.AutoInstallStatus
	UpdateInstallerAvailable                  bool
	UpdateAPTConfigured                       bool
	NodeUpdates                               []nodeUpdateRow
	Login, Setup                              bool
	ControlLogin                              bool
	CameraLogin                               bool
	ControlView                               string
	AddingPrinter                             bool
	User, CSRF, Notice, Error                 string
	Address, API, Fingerprint                 string
	RemoteAddress                             string
	PanelURL, PanelFingerprint, NetworkNotice string
	NetworkPending, APIPortFixed              bool
	Uptime, QRText                            string
	QR                                        template.URL
	Settings                                  adminSettings
	Printers, Found                           []bridge.Device
	Pairings                                  []shownPairing
	FailureReady                              bool
	FailurePrinterID                          string
	FailureSettings                           map[string]failureSetting
	FailureErrors                             map[string]string
}

func (a *app) serveAdmin(ctx context.Context, address string) bool {
	socket, err := net.Listen("tcp", address)
	if err != nil {
		log.Printf("Kontrollpanelet kunne ikke lytte på %s: %v", address, err)
		return false
	}
	srv := &http.Server{
		Handler: a.adminRoutes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 16 << 10,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13},
	}
	if a.configuredPanelHost != "" {
		base, err := tls.LoadX509KeyPair(filepath.Join(a.directory, "tls.crt"), filepath.Join(a.directory, "tls.key"))
		if err == nil {
			var cert *tls.Certificate
			cert, err = panelCertificate(a.directory, a.configuredPanelHost, base)
			if err == nil {
				srv.TLSConfig.Certificates = []tls.Certificate{base}
				srv.TLSConfig.GetCertificate = func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
					if strings.EqualFold(hello.ServerName, a.configuredPanelHost) {
						return cert, nil
					}
					return nil, nil
				}
				sum := sha256.Sum256(cert.Certificate[0])
				a.panelFingerprint = strings.ToUpper(hex.EncodeToString(sum[:]))
			}
		}
		if err != nil {
			log.Printf("Kunne ikke klargjøre HTTPS for %s: %v", a.configuredPanelHost, err)
			a.panelNotice = "Den valgte HTTPS-adressen kunne ikke aktiveres. Åpne kontrollpanelet via lokal IP."
		}
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
	}()
	host, _, _ := net.SplitHostPort(address)
	bound := net.ParseIP(host)
	a.activePanelHost = localAdminName
	if a.usbAvailable {
		if fingerprint, err := serverFingerprint(a.directory); err == nil && len(fingerprint) >= 8 {
			a.activePanelHost = "centauri3d-" + strings.ToLower(fingerprint[:8]) + ".local"
		}
	}
	if a.panelFingerprint != "" {
		a.activePanelHost = a.configuredPanelHost
	}
	a.panelPort = strconv.Itoa(socket.Addr().(*net.TCPAddr).Port)
	if host == "" || (bound != nil && !bound.IsLoopback()) {
		go advertiseAdmin(ctx, bound, a.activePanelHost)
	}
	log.Printf("Centauri3D-kontrollpanelet lytter med HTTPS på %s", socket.Addr())
	go func() {
		if err := srv.ServeTLS(socket, filepath.Join(a.directory, "tls.crt"), filepath.Join(a.directory, "tls.key")); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("Kontrollpanelet stoppet: %v", err)
		}
	}()
	return true
}

func (a *app) adminRoutes() http.Handler {
	routes := http.NewServeMux()
	routes.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin/control", http.StatusSeeOther)
	})
	routes.HandleFunc("GET /admin", a.showAdmin)
	routes.HandleFunc("GET /admin/addons", a.adminAddons)
	routes.HandleFunc("GET /admin/updates/addons", a.webAddonUpdates)
	routes.HandleFunc("POST /admin/updates/addons", a.webAddonUpdates)
	routes.HandleFunc("GET /admin/addon-updates.js", func(w http.ResponseWriter, r *http.Request) {
		script, _ := adminFiles.ReadFile("admin/addon-updates.js")
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write(script)
	})
	routes.HandleFunc("GET /admin/printer-profile", a.printerProfile)
	routes.HandleFunc("POST /admin/printer-profile", a.printerProfile)
	routes.HandleFunc("POST /admin/printer-profile/suggest", a.suggestPrinterProfile)
	routes.HandleFunc("GET /admin/printer-profile.js", func(w http.ResponseWriter, r *http.Request) {
		script, _ := adminFiles.ReadFile("admin/printer-profile.js")
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write(script)
	})
	routes.HandleFunc("GET /admin/camera", a.cameraSettings)
	routes.HandleFunc("GET /admin/room-cameras", a.adminRoomCameras)
	routes.HandleFunc("POST /admin/room-cameras", a.adminRoomCameras)
	routes.HandleFunc("POST /admin/camera", a.cameraSettings)
	routes.HandleFunc("GET /admin/camera/preview", a.cameraSettingsPreview)
	routes.HandleFunc("GET /admin/camera-settings.js", func(w http.ResponseWriter, r *http.Request) {
		script, _ := adminFiles.ReadFile("admin/camera-settings.js")
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write(script)
	})
	routes.HandleFunc("GET /admin/terminal", a.terminalSettings)
	routes.HandleFunc("POST /admin/terminal", a.terminalSettings)
	routes.HandleFunc("/admin/linux/", a.terminalProxy)
	routes.HandleFunc("GET /admin/octoprint-slicer", a.octoSlicerSettings)
	routes.HandleFunc("POST /admin/octoprint-slicer", a.octoSlicerSettings)
	routes.HandleFunc("GET /admin/octo-slicer.js", func(w http.ResponseWriter, r *http.Request) {
		script, _ := adminFiles.ReadFile("admin/octo-slicer.js")
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(script)
	})
	routes.HandleFunc("GET /admin/usb", a.usbSetup)
	routes.HandleFunc("POST /admin/usb", a.usbSetup)
	routes.HandleFunc("GET /admin/usb/connect", a.usbConnect)
	routes.HandleFunc("POST /admin/usb/connect", a.usbConnect)
	routes.HandleFunc("GET /admin/usb-connect.js", func(w http.ResponseWriter, r *http.Request) {
		script, _ := adminFiles.ReadFile("admin/usb-connect.js")
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write(script)
	})
	a.controlRoutes(routes)
	routes.HandleFunc("GET /admin/slicer", a.adminSlicer)
	routes.HandleFunc("POST /admin/slicer/enable", a.adminSlicer)
	routes.HandleFunc("GET /admin/slicer.js", func(w http.ResponseWriter, r *http.Request) {
		script, _ := adminFiles.ReadFile("admin/slicer.js")
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write(script)
	})
	routes.HandleFunc("GET /admin/updates", a.showUpdates)
	routes.HandleFunc("GET /admin/updates/download", a.downloadUpdate)
	routes.HandleFunc("POST /admin/updates/stage", a.startUpdateStage)
	routes.HandleFunc("POST /admin/updates/preflight", a.updatePreflight)
	routes.HandleFunc("POST /admin/updates/install", a.adminInstallUpdate)
	routes.HandleFunc("GET /admin/updates/node", a.manageNodeUpdate)
	routes.HandleFunc("POST /admin/updates/node", a.manageNodeUpdate)
	routes.HandleFunc("GET /admin/updates/node-access", a.manageNodeAccessWeb)
	routes.HandleFunc("POST /admin/updates/node-access", a.manageNodeAccessWeb)
	routes.HandleFunc("GET /admin/updates/stage", a.showUpdateStage)
	routes.HandleFunc("GET /admin/updates/staged-package", a.downloadStagedUpdate)
	routes.HandleFunc("GET /admin/update-stage.js", func(w http.ResponseWriter, r *http.Request) {
		script, _ := adminFiles.ReadFile("admin/update-stage.js")
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write(script)
	})
	routes.HandleFunc("GET /admin/node-updates.js", func(w http.ResponseWriter, r *http.Request) {
		script, _ := adminFiles.ReadFile("admin/node-updates.js")
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Write(script)
	})
	routes.HandleFunc("POST /admin/setup", a.finishSetup)
	routes.HandleFunc("POST /admin/login", a.loginAdmin)
	routes.HandleFunc("POST /admin/action", a.adminAction)
	routes.HandleFunc("GET /admin/logo.png", func(w http.ResponseWriter, r *http.Request) {
		logo, _ := adminFiles.ReadFile("admin/logo.png")
		w.Header().Set("Content-Type", "image/png")
		w.Write(logo)
	})
	routes.HandleFunc("GET /admin/style.css", func(w http.ResponseWriter, r *http.Request) {
		css, _ := adminFiles.ReadFile("admin/style.css")
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Write(css)
	})
	origin := http.NewCrossOriginProtection().Handler(routes)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		if r.TLS == nil || (!ip.IsLoopback() && !lanpair.FromLocalNetwork(ip, lanpair.Interfaces())) ||
			r.Header.Get("Forwarded") != "" || r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Real-IP") != "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; connect-src 'self'; img-src 'self' data:; frame-ancestors 'none'; form-action 'self'; base-uri 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		origin.ServeHTTP(w, r)
	})
}

func (a *app) adminSession(r *http.Request) (string, browserSession) {
	cookie, err := r.Cookie(adminCookie)
	if err != nil || len(cookie.Value) != 43 {
		return "", browserSession{}
	}
	key := digest(cookie.Value)
	a.Lock()
	defer a.Unlock()
	s := a.browserSessions[key]
	if !time.Now().Before(s.Expires) {
		delete(a.browserSessions, key)
		return "", browserSession{}
	}
	return key, s
}

func setAdminCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: adminCookie, Value: value, Path: "/admin", MaxAge: maxAge,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

func (a *app) renderAdmin(w http.ResponseWriter, r *http.Request, data adminData, status int) {
	if !data.Login && !data.Setup {
		data.USBAvailable = a.usbAvailable
		data.CameraSettingsAvailable = pictureSocketAvailable()
		a.credentialMu.RLock()
		data.User = a.credentials.User
		a.credentialMu.RUnlock()
		a.Lock()
		data.Settings = a.settings
		for id, s := range a.sessions {
			if time.Now().Before(s.Expires) && len(id) >= 10 {
				data.Pairings = append(data.Pairings, shownPairing{ID: id, Label: id[:10], Expiry: s.Expires.Local().Format("02.01.2006 15:04")})
			}
		}
		a.Unlock()
		data.NetworkPending = a.networkPending(data.Settings)
		data.APIPortFixed = a.apiPortFixed
		data.PanelURL = panelURL(a.activePanelHost, a.panelPort)
		data.PanelFingerprint = a.panelFingerprint
		data.NetworkNotice = strings.TrimSpace(a.apiPortNotice + " " + a.panelNotice)
		sort.Slice(data.Pairings, func(i, j int) bool { return data.Pairings[i].Expiry < data.Pairings[j].Expiry })
		data.Printers = a.hub.List()
		data.PowerTargets = make(map[string]string)
		for _, printer := range data.Printers {
			if a.hub.IsUSB(printer.ID) {
				data.PowerTargets[printer.ID] = a.configuredPrinterPower(printer.ID).Address
			}
		}
		if data.ShowUpdates {
			data.UpdatePlatform = currentUpdatePlatform()
			if data.Update.Latest.Size > 0 {
				data.UpdateSize = fmt.Sprintf("%.1f MiB", float64(data.Update.Latest.Size)/(1<<20))
			}
			data.NodeUpdates = a.nodeUpdateRows()
			data.UpdateInstall = installState(updateAgentState)
			data.UpdateAuto = a.autoUpdate.status()
			data.UpdateInstallerAvailable = installerAvailable()
			data.UpdateAPTConfigured = aptUpgradeConfigured()
		}
		if a.failure != nil {
			data.FailureReady = a.failure.ready()
			a.failure.mu.Lock()
			data.FailureSettings = make(map[string]failureSetting, len(a.failure.settings))
			data.FailureErrors = make(map[string]string, len(a.failure.errors))
			for id, setting := range a.failure.settings {
				data.FailureSettings[id] = setting
				data.FailureErrors[id] = a.failure.errors[id]
			}
			a.failure.mu.Unlock()
		}
		sort.Slice(data.Printers, func(i, j int) bool { return data.Printers[i].Name < data.Printers[j].Name })
		data.Fingerprint, _ = serverFingerprint(a.directory)
		data.API = a.apiPort
		data.Version = version
		data.Uptime = time.Since(a.started).Round(time.Second).String()
		if data.Address == "" {
			host := r.Host
			if v, _, err := net.SplitHostPort(host); err == nil {
				host = v
			}
			if ip := net.ParseIP(host); lanpair.Private(ip) {
				data.Address = net.JoinHostPort(host, a.apiPort)
			} else if ip := preferredLANAddress(nil); ip != nil {
				data.Address = net.JoinHostPort(ip.String(), a.apiPort)
			}
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := adminPage.ExecuteTemplate(w, "index.html", data); err != nil {
		log.Printf("Kunne ikke vise kontrollpanelet: %v", err)
	}
}

func (a *app) showAdmin(w http.ResponseWriter, r *http.Request) {
	if a.setupPending() {
		a.renderAdmin(w, r, adminData{Setup: true}, http.StatusOK)
		return
	}
	key, s := a.adminSession(r)
	a.renderAdmin(w, r, adminData{Login: key == "", CSRF: s.CSRF}, http.StatusOK)
}

func (a *app) setupPending() bool {
	a.credentialMu.RLock()
	defer a.credentialMu.RUnlock()
	return a.credentials.Setup
}

func (a *app) finishSetup(w http.ResponseWriter, r *http.Request) {
	if !a.setupPending() {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	if !adminForm(w, r) {
		return
	}
	user := strings.TrimSpace(r.PostForm.Get("user"))
	password, repeat := r.PostForm.Get("password"), r.PostForm.Get("repeat")
	code := strings.TrimSpace(r.PostForm.Get("setup_code"))
	data := adminData{Setup: true, User: user, ControlView: controlView(r.PostForm.Get("view"))}
	reject := func(status int, message string) {
		data.Error = message
		a.renderAdmin(w, r, data, status)
	}
	if !validNewCredentials(user, password, repeat) {
		reject(http.StatusBadRequest, "Oppgi et brukernavn og to like passord på minst 12 tegn.")
		return
	}
	if len(code) != 32 {
		reject(http.StatusBadRequest, "Lim inn oppsettskoden fra serveren.")
		return
	}
	if !a.allowed(r) {
		reject(http.StatusTooManyRequests, "For mange forsøk. Prøv igjen om ett minutt.")
		return
	}
	select {
	case a.pairSlots <- struct{}{}:
		defer func() { <-a.pairSlots }()
	default:
		reject(http.StatusTooManyRequests, "Serveren er opptatt. Prøv igjen om litt.")
		return
	}
	a.credentialMu.Lock()
	defer a.credentialMu.Unlock()
	if !a.credentials.Setup {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	if subtle.ConstantTimeCompare(passwordHash(code, a.credentials.Salt), a.credentials.Hash) != 1 {
		reject(http.StatusUnauthorized, "Oppsettskoden er feil.")
		return
	}
	next := newCredentials(user, password)
	next.ControlSetup = true
	if err := writeJSONFile(filepath.Join(a.directory, "credentials.json"), next); err != nil {
		log.Printf("Kunne ikke lagre førstegangsoppsettet: %v", err)
		reject(http.StatusInternalServerError, "Kunne ikke lagre oppsettet. Prøv igjen.")
		return
	}
	a.credentials = next
	a.startAdminSession(w, r, controlLocation(data.ControlView))
}

func adminForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") || r.ParseForm() != nil {
		http.Error(w, "Ugyldig skjema", http.StatusBadRequest)
		return false
	}
	return true
}

func (a *app) loginAdmin(w http.ResponseWriter, r *http.Request) {
	if a.setupPending() {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	if !adminForm(w, r) {
		return
	}
	data := adminData{Login: true, CameraLogin: r.PostForm.Get("camera") == "1", ControlLogin: r.PostForm.Get("control") == "1", ControlView: controlView(r.PostForm.Get("view"))}
	reject := func(status int, message string) {
		data.Error = message
		a.renderAdmin(w, r, data, status)
	}
	user, password := r.PostForm.Get("user"), r.PostForm.Get("password")
	if len(user) > 96 || len(password) > 256 {
		reject(http.StatusBadRequest, "Ugyldig brukernavn eller passord.")
		return
	}
	if !a.allowed(r) {
		reject(http.StatusTooManyRequests, "For mange innloggingsforsøk. Prøv igjen om ett minutt.")
		return
	}
	select {
	case a.pairSlots <- struct{}{}:
		defer func() { <-a.pairSlots }()
	default:
		http.Error(w, "Innloggingen er opptatt", http.StatusTooManyRequests)
		return
	}
	a.credentialMu.RLock()
	defer a.credentialMu.RUnlock()
	if !validCredentials(a.credentials, user, password) {
		reject(http.StatusUnauthorized, "Feil brukernavn eller passord.")
		return
	}
	destination := "/admin"
	if data.ControlLogin {
		destination = controlLocation(data.ControlView)
	} else if data.CameraLogin {
		destination = "/admin/camera"
	}
	a.startAdminSession(w, r, destination)
}

func (a *app) startAdminSession(w http.ResponseWriter, r *http.Request, destination string) {
	secret := token(32)
	now := time.Now()
	a.Lock()
	for key, s := range a.browserSessions {
		if !now.Before(s.Expires) {
			delete(a.browserSessions, key)
		}
	}
	if len(a.browserSessions) >= 32 {
		a.Unlock()
		a.renderAdmin(w, r, adminData{Login: true, Error: "For mange aktive nettleserøkter."}, http.StatusTooManyRequests)
		return
	}
	a.browserSessions[digest(secret)] = browserSession{CSRF: token(24), Expires: now.Add(8 * time.Hour)}
	a.Unlock()
	setAdminCookie(w, secret, 8*60*60)
	if a.usbAvailable && a.usbConfig().Role == "" {
		destination = "/admin/usb"
	}
	http.Redirect(w, r, destination, http.StatusSeeOther)
}

func (a *app) adminAction(w http.ResponseWriter, r *http.Request) {
	key, s := a.adminSession(r)
	if key == "" {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	if !adminForm(w, r) {
		return
	}
	if subtle.ConstantTimeCompare([]byte(s.CSRF), []byte(r.PostForm.Get("csrf"))) != 1 {
		http.Error(w, "Ugyldig skjemaøkt", http.StatusForbidden)
		return
	}
	value := r.PostForm.Get
	data := adminData{CSRF: s.CSRF}
	var err error
	switch value("action") {
	case "add", "edit", "rename", "remove", "printer-power-settings":
		if !a.maintenanceRequest(w) {
			return
		}
		defer a.maintenance.leave()
	}
	switch value("action") {
	case "logout":
		if a.terminal != nil {
			a.terminal.stop(key)
		}
		a.Lock()
		delete(a.browserSessions, key)
		a.Unlock()
		setAdminCookie(w, "", -1)
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	case "discover":
		select {
		case a.discovery <- struct{}{}:
			defer func() { <-a.discovery }()
		default:
			err = errors.New("Et skriversøk pågår allerede")
		}
		if err == nil {
			data.Found = bridge.Discover()
			data.Notice = fmt.Sprintf("Fant %d skrivere på lokalnettet.", len(data.Found))
		}
	case "add", "edit":
		d := bridge.Device{ID: value("id"), Name: value("name"), Address: value("address"), Kind: value("kind"), Key: value("api_key"), Camera: value("camera"), Fingerprint: value("fingerprint")}
		if value("action") == "add" {
			if d.Kind == "marlin" && d.Key == "" {
				a.Lock()
				label := a.settings.Name
				a.Unlock()
				var connection bridge.USBPairProgress
				connection, err = a.hub.StartUSBPair(r.Context(), d.Address, d.Name, label)
				if err == nil {
					params := url.Values{"request": {connection.ID}}
					if value("control_setup") == "1" {
						params.Set("setup", controlView(value("view")))
					}
					http.Redirect(w, r, "/admin/usb/connect?"+params.Encode(), http.StatusSeeOther)
					return
				}
			} else {
				var added bridge.Device
				added, err = a.hub.Add(d)
				if err == nil && value("control_setup") == "1" {
					http.Redirect(w, r, profileSetupLocation(added.ID, value("view")), http.StatusSeeOther)
					return
				}
				data.Notice = "Skriveren er lagt til."
			}
		} else {
			err = a.hub.Update(d, value("clear_key") == "on")
			data.Notice = "Skriveren er oppdatert."
		}
	case "printer-power-settings":
		err = a.editPrinterPower(value("id"), value("ha_address"), value("ha_on"), value("ha_off"), value("ha_remove") == "on")
		if err == nil {
			http.Redirect(w, r, "/admin#printers", http.StatusSeeOther)
			return
		}
	case "rename":
		_, err = a.hub.Rename(value("id"), value("name"))
		if err == nil && value("updates") == "1" {
			http.Redirect(w, r, "/admin/updates#node-updates", http.StatusSeeOther)
			return
		}
		data.Notice = "Visningsnavnet er lagret."
	case "remove":
		if value("confirm") != "on" {
			err = errors.New("Bekreft at du vil fjerne skriveren")
			break
		}
		err = a.hub.Remove(value("id"))
		data.Notice = "Skriveren er fjernet."
	case "test":
		var result any
		result, err = a.hub.Call("status", value("id"), nil)
		if err == nil {
			status, _ := result.(bridge.Object)
			state, _ := status["state"].(string)
			labels := map[string]string{"idle": "klar", "printing": "skriver ut", "paused": "på pause", "offline": "frakoblet", "busy": "opptatt", "error": "feil"}
			word := labels[state]
			if word == "" {
				word = state
			}
			data.Notice = "Skriveren svarte. Tilstand: " + word + "."
		}
	case "invite", "invite-remote":
		data.Address = strings.TrimSpace(value("address"))
		remote := value("action") == "invite-remote"
		if remote {
			data.RemoteAddress, err = publicPairAddress(r.Context(), a.apiPort)
			if err != nil {
				break
			}
		}
		a.pairingMu.Lock()
		var invite lanpair.Invitation
		if remote {
			invite, err = storeInvitation(a.directory, data.RemoteAddress, true)
		} else {
			invite, err = newInvitation(a.directory, data.Address)
		}
		a.pairingMu.Unlock()
		if err == nil {
			data.QRText = invite.String()
			var png []byte
			png, err = qrcode.Encode(data.QRText, qrcode.Medium, 340)
			if err == nil {
				data.QR = template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(png))
			}
		}
	case "revoke", "revoke-all":
		if value("confirm") != "on" {
			err = errors.New("Bekreft at du vil trekke tilbake paringen")
			break
		}
		err = a.revokeBrowserPairings(value("action") == "revoke-all", value("id"))
		data.Notice = "Valgte paringer er trukket tilbake."
	case "failure-settings":
		id := value("id")
		if !a.hasFailurePrinter(id) {
			err = errors.New("Skriveren er ikke lagt til")
			break
		}
		data.FailurePrinterID = id
		interval, _ := strconv.Atoi(value("interval"))
		threshold, _ := strconv.Atoi(value("pause_threshold"))
		immediate, _ := strconv.Atoi(value("immediate_threshold"))
		err = a.failure.configure(id, failureSetting{
			Enabled: value("enabled") == "on", Mode: value("mode"), Crop: value("crop"),
			Interval: interval, PauseThreshold: threshold, ImmediateThreshold: immediate,
		})
		data.Notice = "Feiloppdagelse er oppdatert."
	case "settings":
		settings := adminSettings{Name: strings.TrimSpace(value("name")), Discovery: value("discovery") == "on"}
		if settings.Name == "" || len(settings.Name) > 100 {
			err = errors.New("Oppgi et servernavn på inntil 100 byte")
			break
		}
		a.Lock()
		settings.TerminalDisabled = a.settings.TerminalDisabled
		settings.APIPort, settings.PanelHost = a.settings.APIPort, a.settings.PanelHost
		err = writeJSONFile(filepath.Join(a.directory, "server-settings.json"), settings)
		if err == nil {
			a.settings = settings
		}
		a.Unlock()
		data.Notice = "Serverinnstillingene er lagret."
	case "network-settings":
		var pending bool
		pending, err = a.saveServerNetwork(value("api_port"), value("https_address"))
		data.Notice = "Nettverksinnstillingene er lagret."
		if pending {
			data.Notice = "Nettverksinnstillingene er lagret. Start Centauri3D på nytt for å bruke dem."
		}
	case "password":
		err = a.updateAdminCredentials(value("user"), value("current"), value("password"), value("repeat"))
		if err == nil {
			setAdminCookie(w, "", -1)
			a.renderAdmin(w, r, adminData{Login: true, Notice: "Ny innlogging er lagret. Logg inn på nytt."}, http.StatusOK)
			return
		}
	default:
		err = errors.New("Ukjent handling")
	}
	code := http.StatusOK
	if err != nil {
		data.Notice = ""
		data.Error = err.Error()
		code = http.StatusUnprocessableEntity
	}
	if value("control_setup") == "1" && (value("action") == "add" || value("action") == "discover") {
		data.ControlView = controlView(value("view"))
		data.AddingPrinter = value("adding_printer") == "1"
		a.renderControl(w, data, code, true)
		return
	}
	a.renderAdmin(w, r, data, code)
}

func (a *app) revokeBrowserPairings(all bool, id string) error {
	a.pairingMu.Lock()
	defer a.pairingMu.Unlock()
	a.Lock()
	defer a.Unlock()
	if all {
		if err := os.RemoveAll(filepath.Join(a.directory, "invites")); err != nil {
			return err
		}
		old := a.sessions
		a.sessions = make(map[string]session)
		if err := a.saveSessions(); err != nil {
			a.sessions = old
			return err
		}
		return nil
	}
	previous, ok := a.sessions[id]
	if !ok {
		return errors.New("Fant ingen aktiv paring med denne ID-en")
	}
	delete(a.sessions, id)
	if err := a.saveSessions(); err != nil {
		a.sessions[id] = previous
		return err
	}
	return nil
}

func (a *app) updateAdminCredentials(user, current, password, repeat string) error {
	user = strings.TrimSpace(user)
	if len(current) > 256 || !validNewCredentials(user, password, repeat) {
		return errors.New("Oppgi et brukernavn og to like passord på minst 12 tegn")
	}
	select {
	case a.pairSlots <- struct{}{}:
		defer func() { <-a.pairSlots }()
	default:
		return errors.New("Innloggingen er opptatt. Prøv igjen om litt.")
	}
	a.credentialMu.Lock()
	defer a.credentialMu.Unlock()
	if !validCredentials(a.credentials, a.credentials.User, current) {
		return errors.New("Nåværende passord er feil")
	}
	n := newCredentials(user, password)
	n.ControlSetup = a.credentials.ControlSetup
	if err := writeJSONFile(filepath.Join(a.directory, "credentials.json"), n); err != nil {
		return err
	}
	a.credentials = n
	a.Lock()
	clear(a.browserSessions)
	a.Unlock()
	if a.terminal != nil {
		a.terminal.stop("")
	}
	return nil
}

func validNewCredentials(user, password, repeat string) bool {
	return user != "" && len(user) <= 96 && len(password) >= 12 && len(password) <= 256 && password == repeat
}
