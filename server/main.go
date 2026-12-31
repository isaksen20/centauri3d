package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math/big"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"centauri3d/bridge"
	"centauri3d/internal/lanpair"
	"centauri3d/internal/updates"
)

const defaultPort = "8553"
const defaultAdminPort = "8554"

type credentials struct {
	User         string
	Salt         []byte
	Hash         []byte
	Setup        bool `json:",omitempty"`
	ControlSetup bool `json:",omitempty"`
}
type session struct {
	Expires time.Time
}
type app struct {
	terminal            *terminalState
	serverContext       context.Context
	usbAvailable        bool
	usbRole             usbRole
	usbReady            atomic.Bool
	serial              serialState
	printerPower        map[string]printerPowerConfig
	roomCameras         []roomCamera
	usbPending          map[string]*usbRequest
	updates             updates.Checker
	updateStage         *updates.Stager
	autoUpdate          autoUpdateQueue
	addonUpdates        addonInstaller
	updateNoticeMu      sync.Mutex
	maintenance         maintenanceGate
	nodeActionMu        sync.Mutex
	octoSlicerTLS       octoSlicerTLS
	octoSlicerListening atomic.Bool
	nodeUpdateTarget    string
	slicer              *slicerState
	failure             *failureMonitor
	hub                 *bridge.Hub
	directory           string
	credentials         credentials
	credentialMu        sync.RWMutex
	settings            adminSettings
	browserSessions     map[string]browserSession
	started             time.Time
	apiPort             string
	apiPortFixed        bool
	apiBindHost         string
	apiPortNotice       string
	configuredPanelHost string
	activePanelHost     string
	panelPort           string
	panelNotice         string
	panelFingerprint    string
	pairingMu           sync.Mutex
	sync.Mutex
	sessions    map[string]session
	limit       map[string]quota
	global      quota
	pairSlots   chan struct{}
	uploads     chan struct{}
	discovery   chan struct{}
	cameraSlots chan struct{}
}
type quota struct {
	since time.Time
	count int
}

func (q *quota) take(now time.Time, max int) bool {
	if now.Sub(q.since) >= time.Minute {
		*q = quota{since: now}
	}
	if q.count >= max {
		return false
	}
	q.count++
	return true
}
func random(n int) []byte    { b := make([]byte, n); rand.Read(b); return b }
func token(n int) string     { return base64.RawURLEncoding.EncodeToString(random(n)) }
func digest(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func passwordHash(password string, salt []byte) []byte {
	hash, err := pbkdf2.Key(sha256.New, password, salt, 600000, 32)
	if err != nil {
		panic(err)
	}
	return hash
}
func writeJSONFile(name string, value any) error {
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(name), ".centauri3d-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), name)
}
func readJSONFile(name string, out any) error {
	b, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}
func main() {
	if len(os.Args) < 2 {
		log.Fatal("Bruk centauri3d init, serve, fingerprint, pair-code, password, revoke-all eller verify-update")
	}
	mode := os.Args[1]
	f := flag.NewFlagSet(mode, flag.ExitOnError)
	data := f.String("data", "./data", "Datamappe")
	listen := f.String("listen", ":"+defaultPort, "Lytteadresse for HTTPS-API")
	adminListen := f.String("admin-listen", ":"+defaultAdminPort, "Lytteadresse for administrasjon, tom for å slå av")
	user := f.String("user", "admin", "Brukernavn ved init")
	setup := f.Bool("setup", false, "Opprett en engangskode for nettleseroppsett ved init")
	imageLocal := f.Bool("image-setup-local", false, "Begrens uferdig minnekortoppsett til konsollen")
	imageBoot := f.String("boot", "", "Montert oppstartspartisjon for minnekortoppsett")
	renderer := f.String("renderer", "", "Netplan-backend i minnekortbildet")
	manifest := f.String("manifest", "", "Signert oppdateringsliste")
	address := f.String("address", "", "Lokal IP:port for en engangskode")
	apiPort := f.String("api-port", "", "App-port for minnekortoppsett")
	httpsAddress := f.String("https-address", "", "Lokal HTTPS-adresse for minnekortoppsett")
	f.Parse(os.Args[2:])
	var err error
	switch mode {
	case "version":
		fmt.Println(version)
	case "orca-addon-version":
		if os.Geteuid() == 0 {
			log.Fatal("OrcaSlicer-versjonen må leses som en vanlig Linux-bruker")
		}
		fmt.Println(managedOrcaVersion(context.Background()))
	case "update-agent":
		err = updateAgent()
	case "update-recover":
		err = recoverUpdate()
	case "init":
		if *setup {
			err = initSetup(*data)
		} else {
			err = initServer(*data, *user)
		}
	case "serve":
		fixedPort := false
		f.Visit(func(option *flag.Flag) { fixedPort = fixedPort || option.Name == "listen" })
		err = serve(*data, *listen, *adminListen, *imageLocal, fixedPort)
	case "image-setup":
		err = configureImage(*data, *imageBoot, *renderer)
	case "image-credentials":
		err = importImageCredentials(*data, *user, os.Stdin, *apiPort, *httpsAddress)
	case "pair-code":
		err = printInvitation(*data, *address)
	case "fingerprint":
		err = printFingerprint(*data)
	case "password":
		err = resetPassword(*data)
	case "verify-update":
		if *manifest == "" || f.NArg() != 1 {
			err = errors.New("Bruk centauri3d verify-update -manifest release-signed.json <pakke.deb>")
		} else {
			err = verifyLocalServerUpdate(*manifest, f.Arg(0))
		}
	case "revoke-all":
		err = revokePairings(*data)
	default:
		err = errors.New("Ukjent kommando")
	}
	if err != nil {
		log.Fatal(err)
	}
}
func initServer(dir, user string) error {
	user = strings.TrimSpace(user)
	if user == "" || len(user) > 96 {
		return errors.New("Ugyldig brukernavn")
	}
	if err := initTLS(dir); err != nil {
		return err
	}
	return setPassword(dir, user)
}

func initSetup(dir string) error {
	if err := initTLS(dir); err != nil {
		return err
	}
	return setPassword(dir, "")
}

func initTLS(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	for _, name := range []string{"credentials.json", "tls.key", "tls.crt"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			return errors.New("Datamappen inneholder allerede serveroppsett")
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	now := time.Now()
	template := x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "Centauri3D"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(5, 0, 0),
		DNSNames: []string{"centauri3d.local", "localhost"}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	for _, b := range []struct {
		name, kind string
		der        []byte
	}{{"tls.key", "PRIVATE KEY", keyDER}, {"tls.crt", "CERTIFICATE", der}} {
		if err = os.WriteFile(filepath.Join(dir, b.name), pem.EncodeToMemory(&pem.Block{Type: b.kind, Bytes: b.der}), 0600); err != nil {
			return err
		}
	}
	return nil
}
func setPassword(dir, user string) error {
	password := token(24)
	c := newCredentials(user, password)
	c.Setup = user == ""
	if err := writeJSONFile(filepath.Join(dir, "credentials.json"), c); err != nil {
		return err
	}
	if c.Setup {
		fmt.Printf("Oppsettskode   %s\n", password)
	} else {
		fmt.Printf("Brukernavn  %s\nPassord     %s\n", user, password)
	}
	return printFingerprint(dir)
}

func newCredentials(user, password string) credentials {
	salt := random(16)
	return credentials{User: user, Salt: salt, Hash: passwordHash(password, salt)}
}
func resetPassword(dir string) error {
	var c credentials
	if err := readJSONFile(filepath.Join(dir, "credentials.json"), &c); err != nil {
		return err
	}
	if err := revokePairings(dir); err != nil {
		return err
	}
	return setPassword(dir, c.User)
}
func printFingerprint(dir string) error {
	value, err := serverFingerprint(dir)
	if err != nil {
		return err
	}
	fmt.Printf("Fingeravtrykk  %s\n", value)
	return nil
}
func serverFingerprint(dir string) (string, error) {
	b, err := os.ReadFile(filepath.Join(dir, "tls.crt"))
	if err != nil {
		return "", err
	}
	cert, _ := pem.Decode(b)
	if cert == nil {
		return "", errors.New("Ugyldig sertifikat")
	}
	h := sha256.Sum256(cert.Bytes)
	return strings.ToUpper(hex.EncodeToString(h[:])), nil
}
func serve(dir, listen, adminListen string, imageLocal, fixedPort bool) error {
	a := &app{updates: updates.ServerChecker(), directory: dir, sessions: make(map[string]session), limit: make(map[string]quota), pairSlots: make(chan struct{}, 2), uploads: make(chan struct{}, 2), discovery: make(chan struct{}, 1), cameraSlots: make(chan struct{}, 6)}
	a.started = time.Now()
	a.settings = adminSettings{Name: "Centauri3D", Discovery: true}
	if err := readJSONFile(filepath.Join(dir, "server-settings.json"), &a.settings); err != nil && !os.IsNotExist(err) {
		return err
	}
	a.browserSessions = make(map[string]browserSession)
	a.apiPortFixed = fixedPort
	a.apiBindHost, _, _ = net.SplitHostPort(listen)
	selectedPort, panelHost, err := parseServerNetwork(a.settings.APIPort, a.settings.PanelHost)
	if err != nil {
		return err
	}
	a.configuredPanelHost, a.settings.PanelHost = panelHost, panelHost
	if fixedPort {
		selectedPort = ""
	}
	if err := readJSONFile(filepath.Join(dir, "credentials.json"), &a.credentials); err != nil {
		return err
	}
	if len(a.credentials.Salt) != 16 || len(a.credentials.Hash) != 32 || (a.credentials.User == "") != a.credentials.Setup {
		return errors.New("Ugyldig brukeroppsett")
	}
	if imageLocal && a.credentials.Setup {
		listen = imageSetupListen(listen)
		adminListen = imageSetupListen(adminListen)
		log.Print("Fullfør førstegangsoppsettet på den fysiske enheten eller med usrwificonfig.txt.")
	}
	if err := readJSONFile(filepath.Join(dir, "sessions.json"), &a.sessions); err != nil && !os.IsNotExist(err) {
		return err
	}
	if a.sessions == nil {
		a.sessions = make(map[string]session)
	}
	listener, port, notice, err := openAPIListener(listen, selectedPort)
	if err != nil {
		return err
	}
	defer listener.Close()
	a.apiPort, a.apiPortNotice = port, notice
	a.hub, err = bridge.NewHub(filepath.Join(dir, "printers.json"))
	if err != nil {
		return err
	}
	_ = readJSONFile(filepath.Join(dir, "node-update-target.json"), &a.nodeUpdateTarget)
	a.failure, err = newFailureMonitor(dir)
	if err != nil {
		return err
	}
	srv := &http.Server{Addr: listen, Handler: a.routes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 5 * time.Minute, WriteTimeout: 12 * time.Minute, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 16 << 10, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13}}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	a.serverContext = ctx
	a.updateStage = updates.NewStager(ctx, &a.updates, filepath.Join(dir, "update-stage"), "server_"+runtime.GOARCH, version)
	a.autoUpdate.load(dir)
	if err := readJSONFile(filepath.Join(dir, "room-cameras.json"), &a.roomCameras); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := readJSONFile(filepath.Join(dir, "printer-power.json"), &a.printerPower); err != nil && !os.IsNotExist(err) {
		return err
	}
	a.slicer = newSlicer(ctx, dir)
	go a.failure.run(ctx, a)
	var slicerPrinters []string
	for _, printer := range a.hub.List() {
		slicerPrinters = append(slicerPrinters, printer.ID)
	}
	if err := a.slicer.migratePrinters(slicerPrinters); err != nil {
		return err
	}
	adminReady := adminListen == ""
	if adminListen != "" {
		a.terminal = newTerminal()
		if _, err := os.Stat(usbService); err == nil && !a.credentials.Setup {
			a.usbAvailable = true
			if err := readJSONFile(filepath.Join(dir, "usb-node.json"), &a.usbRole); err != nil && !os.IsNotExist(err) {
				return err
			}
			_ = readJSONFile(filepath.Join(dir, "serial-connection.json"), &a.serial.last)
			a.serveUSBNode(ctx, adminListen)
		}
		adminReady = a.serveAdmin(ctx, adminListen)
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 7*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
	}()
	host, _, splitErr := net.SplitHostPort(listen)
	if portNumber, parseErr := strconv.Atoi(a.apiPort); splitErr == nil && parseErr == nil {
		ip := net.ParseIP(host)
		if host == "" || host == "0.0.0.0" || host == "::" || lanpair.Private(ip) {
			if host == "::" {
				ip = nil
			}
			go func() {
				if err := lanpair.Serve(ctx, ip, func() (lanpair.Offer, bool) {
					a.credentialMu.RLock()
					defer a.credentialMu.RUnlock()
					a.Lock()
					defer a.Unlock()
					return lanpair.Offer{Name: a.settings.Name, Port: portNumber}, !a.credentials.Setup && a.settings.Discovery && (!a.usbAvailable || a.usbRole.Role == "main")
				}); err != nil {
					log.Printf("Lokal oppdagelse er utilgjengelig: %v", err)
				}
			}()
		}
	}
	pair, err := tls.LoadX509KeyPair(filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key"))
	if err != nil {
		return err
	}
	srv.TLSConfig.Certificates = []tls.Certificate{pair}
	go a.runAutoUpdate(ctx)
	if os.Getenv("RUNTIME_DIRECTORY") == filepath.Dir(serverReadyFile) && adminReady {
		if err := writeJSONFile(serverReadyFile, serverReady{Version: version, PID: os.Getpid()}); err != nil {
			log.Printf("Kunne ikke skrive oppstartskontroll: %v", err)
		} else {
			go confirmPendingVersion(ctx)
		}
	}
	log.Printf("Centauri3D lytter med HTTPS på %s", listener.Addr())
	err = srv.ServeTLS(listener, "", "")
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
func jsonReply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value)
}
func fail(w http.ResponseWriter, status int, msg string) {
	jsonReply(w, status, bridge.Object{"error": msg})
}
func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/pair", a.pair)
	mux.HandleFunc("POST /v1/pair/local", a.pairLocal)
	mux.HandleFunc("POST /v1/pair/remote", func(w http.ResponseWriter, r *http.Request) { a.pairInvitation(w, r, true) })
	mux.HandleFunc("POST /v1/logout", a.authed(a.logout))
	mux.HandleFunc("POST /v1/call/{op}", a.authed(a.call))
	mux.HandleFunc("GET /v1/octoprint", a.authed(a.octoManagementAPI))
	mux.HandleFunc("GET /v1/room-cameras", a.authed(a.listRoomCameraAPI))
	mux.HandleFunc("GET /v1/room-camera/photo", a.authed(a.roomCameraSource))
	mux.HandleFunc("GET /v1/room-camera/stream", a.authed(a.roomCameraSource))
	mux.HandleFunc("POST /v1/octoprint", a.authed(a.octoManagementAPI))
	mux.HandleFunc("POST /v1/printer-power", a.authed(a.printerPowerAPI))
	mux.HandleFunc("GET /v1/update/addons", a.authed(a.addonUpdatesAPI))
	mux.HandleFunc("POST /v1/update/addons", a.authed(a.addonUpdatesAPI))
	mux.HandleFunc("GET /v1/photo", a.authed(a.photo))
	mux.HandleFunc("GET /v1/failure-image", a.authed(a.failureImage))
	mux.HandleFunc("GET /v1/failure-settings", a.authed(a.failureSettingsAPI))
	mux.HandleFunc("PUT /v1/failure-settings", a.authed(a.failureSettingsAPI))
	mux.HandleFunc("GET /v1/file-preview", a.authed(a.filePreview))
	mux.HandleFunc("GET /v1/camera", a.authed(a.camera))
	mux.HandleFunc("GET /v1/camera-settings", a.authed(a.cameraSettingsAPI))
	mux.HandleFunc("PUT /v1/camera-settings", a.authed(a.cameraSettingsAPI))
	mux.HandleFunc("GET /v1/timelapse", a.authed(a.timelapse))
	mux.HandleFunc("GET /v1/update", a.authed(a.serverUpdate))
	mux.HandleFunc("POST /v1/update", a.authed(a.serverUpdateAction))
	mux.HandleFunc("GET /v1/update/node", a.authed(a.nodeUpdateAPI))
	mux.HandleFunc("POST /v1/update/node", a.authed(a.nodeUpdateAPI))
	mux.HandleFunc("GET /v1/update/node-access", a.authed(a.manageNodeAccess))
	mux.HandleFunc("POST /v1/update/node-access", a.authed(a.manageNodeAccess))
	mux.HandleFunc("POST /v1/upload", a.authed(a.guardPrinterMutation(a.upload)))
	mux.HandleFunc("GET /v1/slicer", a.authed(a.slicerAPI))
	mux.HandleFunc("POST /v1/slicer", a.authed(a.guardPrinterMutation(a.slicerAPI)))
	mux.HandleFunc("POST /v1/slicer/profiles", a.authed(a.guardPrinterMutation(a.slicerAPI)))
	mux.HandleFunc("GET /v1/slicer/result", a.authed(a.slicerResult))
	mux.HandleFunc("POST /v1/slicer/result", a.authed(a.guardPrinterMutation(a.slicerResult)))
	mux.HandleFunc("GET /v1/slicer/bed", a.authed(a.slicerAPI))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}
func (a *app) filePreview(w http.ResponseWriter, r *http.Request) {
	select {
	case a.cameraSlots <- struct{}{}:
		defer func() { <-a.cameraSlots }()
	default:
		fail(w, http.StatusTooManyRequests, "For mange samtidige bildeforespørsler")
		return
	}
	query := r.URL.Query()
	data, err := a.hub.FilePreview(r.Context(), query.Get("id"), query.Get("file"))
	if err != nil && a.slicer != nil {
		if generated, previewErr := a.slicer.uploadedPreview(r.Context(), query.Get("id"), query.Get("file")); previewErr == nil {
			data, err = generated, nil
		}
	}
	if err != nil {
		fail(w, http.StatusNotFound, err.Error())
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(data))
	_, _ = w.Write(data)
}

func (a *app) timelapse(w http.ResponseWriter, r *http.Request) {
	select {
	case a.uploads <- struct{}{}:
		defer func() { <-a.uploads }()
	default:
		fail(w, http.StatusTooManyRequests, "Serveren overfører allerede andre filer. Prøv igjen om litt.")
		return
	}
	query := r.URL.Query()
	video, err := a.hub.Timelapse(r.Context(), query.Get("id"), query.Get("name"))
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	if video.ContentLength >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(video.ContentLength, 10))
	}
	if err := bridge.CopyTimelapse(w, video); err != nil {
		panic(http.ErrAbortHandler)
	}
}

func (a *app) allowed(r *http.Request) bool {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	now := time.Now()
	a.Lock()
	defer a.Unlock()
	for ip, q := range a.limit {
		if now.Sub(q.since) >= time.Minute {
			delete(a.limit, ip)
		}
	}
	q := a.limit[host]
	if !q.take(now, 5) || !a.global.take(now, 30) {
		return false
	}
	a.limit[host] = q
	return true
}
func (a *app) pair(w http.ResponseWriter, r *http.Request) {
	var body struct{ User, Password string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&body) != nil || len(body.User) > 96 || len(body.Password) > 256 {
		fail(w, 400, "Ugyldig paringsforespørsel")
		return
	}
	if !a.allowed(r) {
		fail(w, 429, "For mange paringsforsøk. Prøv igjen om ett minutt.")
		return
	}
	select {
	case a.pairSlots <- struct{}{}:
		defer func() { <-a.pairSlots }()
	default:
		fail(w, 429, "Paring er opptatt")
		return
	}
	a.credentialMu.RLock()
	defer a.credentialMu.RUnlock()
	if !validCredentials(a.credentials, body.User, body.Password) {
		fail(w, 401, "Feil brukernavn eller passord")
		return
	}
	a.issuePairing(w)
}

func validCredentials(c credentials, user, password string) bool {
	if c.Setup {
		return false
	}
	h := passwordHash(password, c.Salt)
	return subtle.ConstantTimeCompare(h, c.Hash) == 1 && subtle.ConstantTimeCompare([]byte(digest(user)), []byte(digest(c.User))) == 1
}

func (a *app) issuePairing(w http.ResponseWriter) {
	a.Lock()
	defer a.Unlock()
	now := time.Now()
	for key, s := range a.sessions {
		if !now.Before(s.Expires) {
			delete(a.sessions, key)
		}
	}
	if len(a.sessions) >= 80 {
		fail(w, 409, "Serveren har for mange aktive paringer")
		return
	}
	secret := token(32)
	key := digest(secret)
	a.sessions[key] = session{Expires: now.AddDate(0, 0, 90)}
	if err := a.saveSessions(); err != nil {
		delete(a.sessions, key)
		fail(w, 500, "Kunne ikke lagre paringen")
		return
	}
	jsonReply(w, 200, bridge.Object{"token": secret})
}
func (a *app) saveSessions() error {
	return writeJSONFile(filepath.Join(a.directory, "sessions.json"), a.sessions)
}
func sessionKey(r *http.Request) string {
	s, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(s) != 43 {
		return ""
	}
	return digest(s)
}
func (a *app) authed(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a.Lock()
		s := a.sessions[sessionKey(r)]
		a.Unlock()
		if !time.Now().Before(s.Expires) {
			fail(w, 401, "Paringen er utløpt eller trukket tilbake")
			return
		}
		next(w, r)
	}
}
func (a *app) logout(w http.ResponseWriter, r *http.Request) {
	a.Lock()
	defer a.Unlock()
	key := sessionKey(r)
	s := a.sessions[key]
	delete(a.sessions, key)
	if err := a.saveSessions(); err != nil {
		a.sessions[key] = s
		fail(w, 500, "Kunne ikke fjerne paringen")
		return
	}
	jsonReply(w, 200, bridge.Object{})
}
func (a *app) call(w http.ResponseWriter, r *http.Request) {
	op := r.PathValue("op")
	if op == "disconnect-serial" {
		a.disconnectSerial(w, r, false)
		return
	}
	if op == "connect-serial" {
		a.serialEndpoint(w, r, false)
		return
	}
	if op == "discover" || op == "probe" {
		select {
		case a.discovery <- struct{}{}:
			defer func() { <-a.discovery }()
		default:
			fail(w, 429, "Et søk eller en tilkoblingstest pågår allerede")
			return
		}
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16384))
	if err != nil {
		fail(w, 400, "Ugyldig forespørsel")
		return
	}
	switch op {
	case "action":
		if !allowSafetyAction(b) {
			if !a.maintenanceRequest(w) {
				return
			}
			defer a.maintenance.leave()
		}
	case "add", "remove", "rename", "printer_profile", "usb_pair_start", "usb_pair_status":
		if !a.maintenanceRequest(w) {
			return
		}
		defer a.maintenance.leave()
	}
	v, err := a.hub.Call(op, r.URL.Query().Get("id"), b)
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	if op == "status" {
		a.addStatusDetails(r.URL.Query().Get("id"), v)
		a.updateSerialStatus(r.URL.Query().Get("id"), v)
	}
	jsonReply(w, 200, v)
}
func (a *app) photo(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	image, err := a.hub.PhotoContext(ctx, r.URL.Query().Get("id"))
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Write(image)
}
func (a *app) camera(w http.ResponseWriter, r *http.Request) {
	key := sessionKey(r)
	a.streamCamera(w, r, func() bool {
		a.Lock()
		defer a.Unlock()
		return time.Now().Before(a.sessions[key].Expires)
	})
}

func (a *app) streamCamera(w http.ResponseWriter, r *http.Request, authorized func() bool) {
	a.streamCameraSource(w, r, func(ctx context.Context) (*bridge.JPEGStream, error) {
		return a.hub.OpenCamera(ctx, r.URL.Query().Get("id"))
	}, authorized)
}

func (a *app) streamCameraSource(w http.ResponseWriter, r *http.Request, source func(context.Context) (*bridge.JPEGStream, error), authorized func() bool) {
	select {
	case a.cameraSlots <- struct{}{}:
		defer func() { <-a.cameraSlots }()
	default:
		fail(w, 429, "For mange samtidige kameravisninger")
		return
	}
	stream, err := source(r.Context())
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	defer stream.Close()
	frame, err := stream.Next()
	if err != nil {
		fail(w, 422, "Fikk ikke et bilde fra kameraet")
		return
	}
	if !stream.Live() {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(frame)
		return
	}
	writer := multipart.NewWriter(w)
	w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary="+writer.Boundary())
	w.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	var sent time.Time
	preview := r.URL.Query().Get("preview") == "1"
	for {
		if !preview || time.Since(sent) >= 200*time.Millisecond {
			if !authorized() {
				return
			}
			controller.SetWriteDeadline(time.Now().Add(5 * time.Second))
			part, err := writer.CreatePart(textproto.MIMEHeader{"Content-Type": {"image/jpeg"}, "Content-Length": {strconv.Itoa(len(frame))}})
			if err != nil {
				return
			}
			if _, err = part.Write(frame); err != nil {
				return
			}
			if err = controller.Flush(); err != nil {
				return
			}
			sent = time.Now()
		}
		frame, err = stream.Next()
		if err != nil {
			return
		}
	}
}

func (a *app) upload(w http.ResponseWriter, r *http.Request) {
	select {
	case a.uploads <- struct{}{}:
		defer func() { <-a.uploads }()
	default:
		fail(w, 429, "Vent til en opplasting er ferdig")
		return
	}
	v, err := a.hub.Upload(r.URL.Query().Get("id"), r.URL.Query().Get("file"), http.MaxBytesReader(w, r.Body, bridge.MaxUpload))
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	jsonReply(w, 200, v)
}
