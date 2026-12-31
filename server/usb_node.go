package main

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"errors"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"path/filepath"
	"strings"
	"time"

	"centauri3d/bridge"
	"centauri3d/internal/lanpair"
	"centauri3d/internal/usbpair"
	"centauri3d/internal/usbvideo"
)

const usbService = "/usr/lib/systemd/system/centauri3d-usb.service"
const usbCookie = "centauri3d_usb"
const usbPort = usbpair.Port

type usbRole struct {
	Role         string
	Key          string
	Peers        map[string]usbPeer `json:",omitempty"`
	SlicerDigest string             `json:",omitempty"`
	SlicerIssuer string             `json:",omitempty"`
}

func (a *app) usbConfig() usbRole {
	a.Lock()
	defer a.Unlock()
	return a.usbRole
}

func (a *app) usbSetup(w http.ResponseWriter, r *http.Request) {
	key, session := a.adminSession(r)
	if key == "" {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	if !a.usbAvailable {
		http.NotFound(w, r)
		return
	}
	config := a.usbConfig()
	message := ""
	if r.Method == http.MethodPost {
		if !adminForm(w, r) {
			return
		}
		if subtle.ConstantTimeCompare([]byte(session.CSRF), []byte(r.PostForm.Get("csrf"))) != 1 {
			http.Error(w, "Ugyldig skjemaøkt", http.StatusForbidden)
			return
		}
		if !a.maintenanceRequest(w) {
			return
		}
		defer a.maintenance.leave()
		if action := r.PostForm.Get("peer_action"); action != "" {
			if err := a.manageUSBPeer(action, r.PostForm.Get("peer")); err != nil {
				http.Error(w, err.Error(), http.StatusUnprocessableEntity)
				return
			}
			http.Redirect(w, r, "/admin/usb", http.StatusSeeOther)
			return
		}
		role := r.PostForm.Get("role")
		if role != "main" && role != "node" {
			http.Error(w, "Velg en serverrolle", http.StatusBadRequest)
			return
		}
		a.Lock()
		next := a.usbRole
		next.Role = role
		if role == "main" {
			next.Key = ""
			next.Peers = nil
			next.SlicerDigest, next.SlicerIssuer = "", ""
		} else if value := strings.TrimSpace(r.PostForm.Get("key")); value != "" {
			next.Key = value
		}
		openSetup := a.usbRole.Role != "node" && role == "node"
		err := writeJSONFile(filepath.Join(a.directory, "usb-node.json"), next)
		if err == nil {
			if next.Key != a.usbRole.Key || role != a.usbRole.Role {
				a.usbReady.Store(false)
			}
			if role == "main" {
				a.usbPending = nil
			}
			a.usbRole = next
		}
		a.Unlock()
		if err != nil {
			http.Error(w, "Kunne ikke lagre serverrollen", http.StatusInternalServerError)
			return
		}
		if openSetup {
			http.Redirect(w, r, usbSetupURL(r.Host), http.StatusSeeOther)
			return
		}
		config, message = next, "Serverrollen er lagret."
	}
	fingerprint, _ := serverFingerprint(a.directory)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	pending, peers := a.pendingUSBPeers()
	data := struct {
		CSRF, Role, Address, Fingerprint, Notice string
		Ready                                    bool
		Pending, Peers                           []shownUSBPeer
	}{session.CSRF, config.Role, usbSetupURL(r.Host), fingerprint, message, a.usbReady.Load(), pending, peers}
	if err := adminPage.ExecuteTemplate(w, "usb.html", data); err != nil {
		log.Printf("Kunne ikke vise USB-oppsett: %v", err)
	}
}

func usbSetupURL(address string) string {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		host = strings.Trim(address, "[]")
	}
	return (&url.URL{Scheme: "https", Host: net.JoinHostPort(host, usbPort), Path: "/admin/usb/open"}).String()
}

func usbAPIAllowed(method, endpoint string) bool {
	if path.Clean(endpoint) != endpoint || strings.Contains(endpoint, "\\") {
		return false
	}
	switch endpoint {
	case "/api/job":
		return method == http.MethodGet || method == http.MethodPost
	case "/api/printer", "/api/connection", "/api/printerprofiles":
		return method == http.MethodGet
	case "/api/printer/printhead", "/api/printer/tool", "/api/printer/bed", "/api/printer/chamber":
		return method == http.MethodPost
	case "/api/files/local":
		return method == http.MethodGet || method == http.MethodPost
	}
	return strings.HasPrefix(endpoint, "/api/files/local/") && (method == http.MethodPost || method == http.MethodDelete)
}

func usbProxy(target *url.URL) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.Host = r.In.Host
			r.Out.Header.Del("Authorization")
			r.Out.Header.Del("X-Real-IP")
			r.Out.Header.Del("X-Script-Name")
			r.Out.Header.Del("X-Scheme")
			r.Out.Header.Del("Cookie")
			for _, cookie := range r.In.Cookies() {
				if cookie.Name != adminCookie && cookie.Name != usbCookie {
					r.Out.AddCookie(cookie)
				}
			}
			r.SetXForwarded()
		},
		Transport: &http.Transport{
			ResponseHeaderTimeout: 7 * time.Minute, IdleConnTimeout: 30 * time.Second,
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			http.Error(w, "USB-skrivertjenesten er ikke tilgjengelig", http.StatusBadGateway)
		},
	}
}

func (a *app) usbEdge(proxy http.Handler) http.Handler {
	cameraProxy := usbProxy(&url.URL{Scheme: "http", Host: usbvideo.Address})
	cameraProxy.FlushInterval = -1
	return http.NewCrossOriginProtection().Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(host)
		config := a.usbConfig()
		if a.setupPending() || config.Role != "node" ||
			(!ip.IsLoopback() && !lanpair.FromLocalNetwork(ip, lanpair.Interfaces())) ||
			r.Header.Get("Forwarded") != "" || r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Real-IP") != "" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/node/pair" || r.URL.Path == "/node/pair/status" {
			a.usbPairAPI(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/node/") {
			endpoint := strings.TrimPrefix(r.URL.Path, "/node")
			if !usbClientAllowed(config, r) {
				http.NotFound(w, r)
				return
			}
			if endpoint == "/serial/disconnect" && r.Method == http.MethodPost {
				a.disconnectSerial(w, r, true)
				return
			}
			if endpoint == "/serial/reconnect" && (r.Method == http.MethodGet || r.Method == http.MethodPost) {
				a.serialEndpoint(w, r, true)
				return
			}
			if endpoint == "/camera/settings" {
				a.nodePictureSettings(w, r, config)
				return
			}
			if action, camera := strings.CutPrefix(endpoint, "/camera/"); camera {
				a.serveUSBVideo(w, r, cameraProxy, action, func() bool { return usbClientAllowed(a.usbConfig(), r) })
				return
			}
			if strings.HasPrefix(endpoint, "/maintenance/") {
				a.nodeMaintenance(w, r, config, endpoint)
				return
			}
			if !usbAPIAllowed(r.Method, endpoint) {
				http.NotFound(w, r)
				return
			}
			if r.Method != http.MethodGet {
				if !a.maintenanceRequest(w) {
					return
				}
				defer a.maintenance.leave()
			}
			r.Header.Set("X-Api-Key", config.Key)
			r.URL.Path = endpoint
			r.URL.RawPath = ""
			r.Header.Del("Cookie")
			r.Body = http.MaxBytesReader(w, r.Body, bridge.MaxUpload+(2<<20))
			proxy.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/admin/usb/open" {
			key, session := a.adminSession(r)
			if key == "" {
				http.Error(w, "Logg inn på Centauri3D på samme vertsadresse, og åpne USB-oppsettet derfra.", http.StatusUnauthorized)
				return
			}
			cookie, _ := r.Cookie(adminCookie)
			http.SetCookie(w, &http.Cookie{Name: usbCookie, Value: cookie.Value, Path: "/", Expires: session.Expires,
				HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		if !a.usbBrowserAllowed(r) {
			http.Error(w, "Åpne USB-oppsettet fra Centauri3D-kontrollpanelet.", http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/webcam/" || r.URL.Path == "/webcam" {
			action := r.URL.Query().Get("action")
			if action == "stream" || action == "snapshot" {
				a.serveUSBVideo(w, r, cameraProxy, action, func() bool {
					return a.usbConfig().Role == "node" && a.usbBrowserAllowed(r)
				})
				return
			}
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if !a.maintenanceRequest(w) {
				return
			}
			defer a.maintenance.leave()
		}
		proxy.ServeHTTP(w, r)
	}))
}

func usbClientAllowed(config usbRole, r *http.Request) bool {
	if config.Role != "node" || config.Key == "" {
		return false
	}
	bearer, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if usbpair.ValidToken(bearer) {
		_, allowed := config.Peers[digest(bearer)]
		return allowed
	}
	return subtle.ConstantTimeCompare([]byte(digest(r.Header.Get("X-Api-Key"))), []byte(digest(config.Key))) == 1
}

func (a *app) usbBrowserAllowed(r *http.Request) bool {
	cookie, err := r.Cookie(usbCookie)
	if err != nil || len(cookie.Value) != 43 {
		return false
	}
	a.Lock()
	defer a.Unlock()
	return time.Now().Before(a.browserSessions[digest(cookie.Value)].Expires)
}

func (a *app) serveUSBVideo(w http.ResponseWriter, r *http.Request, proxy http.Handler, action string, authorized func() bool) {
	endpoint := usbvideo.Endpoint(action)
	if r.Method != http.MethodGet || endpoint == "" {
		http.NotFound(w, r)
		return
	}
	if action != "state" {
		select {
		case a.cameraSlots <- struct{}{}:
			defer func() { <-a.cameraSlots }()
		default:
			fail(w, http.StatusTooManyRequests, "For mange samtidige kameravisninger")
			return
		}
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	if action == "stream" {
		go func() {
			ticker := time.NewTicker(3 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if !authorized() {
						cancel()
						return
					}
				}
			}
		}()
	}
	request := r.Clone(ctx)
	request.URL.Path, request.URL.RawPath, request.URL.RawQuery = endpoint, "", ""
	request.Header.Del("Cookie")
	request.Header.Del("X-Api-Key")
	request.Header.Del("Authorization")
	proxy.ServeHTTP(w, request)
}

func (a *app) serveUSBNode(ctx context.Context, adminListen string) {
	host, _, err := net.SplitHostPort(adminListen)
	if err != nil {
		return
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(host, usbPort))
	if err != nil {
		log.Printf("USB-noden kan ikke lytte: %v", err)
		return
	}
	target := &url.URL{Scheme: "http", Host: "127.0.0.1:5000"}
	a.serveOctoSlicer(ctx, host, usbProxy(target))
	srv := &http.Server{Handler: a.usbEdge(usbProxy(target)), ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13}}
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	go func() {
		if err := srv.ServeTLS(listener, filepath.Join(a.directory, "tls.crt"), filepath.Join(a.directory, "tls.key")); err != http.ErrServerClosed {
			log.Printf("USB-noden stoppet: %v", err)
		}
	}()
	go a.refreshUSBStatus(ctx)
	go func() {
		if err := bridge.ServeUSBDiscovery(ctx, func() (string, bool) {
			a.Lock()
			defer a.Unlock()
			return a.settings.Name + " · Marlin USB", a.usbRole.Role == "node" && a.usbReady.Load()
		}); err != nil {
			log.Printf("USB-oppdagelse utilgjengelig: %v", err)
		}
	}()
}

func isUSBPort(name string) bool {
	// OctoPrint reports the open port from its own USB-capable service. The
	// gateway itself deliberately runs with systemd PrivateDevices.
	if name == "" || filepath.Clean(name) != name {
		return false
	}
	for _, prefix := range []string{"/dev/ttyUSB", "/dev/ttyACM"} {
		if suffix, found := strings.CutPrefix(name, prefix); found {
			return suffix != "" && strings.Trim(suffix, "0123456789") == ""
		}
	}
	dir := filepath.Dir(name)
	return dir == "/dev/serial/by-id" || dir == "/dev/serial/by-path"
}

func (a *app) refreshUSBStatus(ctx context.Context) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		config := a.usbConfig()
		var connection serialConnection
		if config.Role == "node" {
			connection = a.readNodeSerial(ctx, config, func(ctx context.Context, key string) (serialConnection, error) {
				return octoSerial(ctx, usbSerialHTTP, octoConnectionURL, key, "", 0)
			})
			a.rememberSerial(connection)
		}
		a.usbReady.Store(connection.connected())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// The OctoPrint credential stays on the node. Reuse its saved loopback
// credential if OctoPrint rejects the older key in the node configuration.
func (a *app) readNodeSerial(ctx context.Context, config usbRole, read func(context.Context, string) (serialConnection, error)) serialConnection {
	if config.Key != "" {
		connection, err := read(ctx, config.Key)
		if !errors.Is(err, errOctoUSBAccess) {
			return connection
		}
	}
	key := a.hub.LocalUSBKey()
	if key == "" || key == config.Key {
		return serialConnection{}
	}
	connection, err := read(ctx, key)
	if err != nil {
		return serialConnection{}
	}
	a.Lock()
	defer a.Unlock()
	current := a.usbRole
	if current.Role != "node" || current.Key != config.Key || a.hub.LocalUSBKey() != key {
		return serialConnection{}
	}
	current.Key = key
	if err := writeJSONFile(filepath.Join(a.directory, "usb-node.json"), current); err != nil {
		log.Printf("Kunne ikke lagre fungerende OctoPrint-nøkkel for noden: %v", err)
		return serialConnection{}
	}
	a.usbRole = current
	log.Print("USB-noden tok i bruk den gyldige OctoPrint-nøkkelen fra sin lokale skriver")
	return connection
}
