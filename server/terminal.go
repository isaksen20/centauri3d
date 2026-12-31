package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"centauri3d/bridge"
)

const terminalOptIn = "/etc/centauri3d/linux-terminal"
const terminalLifetime = 20 * time.Minute
const terminalLoginWindow = 2 * time.Minute
const terminalPageCSP = "default-src 'none'; style-src 'self'; frame-src 'self'; frame-ancestors 'none'; form-action 'self'; base-uri 'none'"

type terminalGrant struct {
	admin     string
	ctx       context.Context
	cancel    context.CancelFunc
	sockets   int
	connected bool
}

type terminalState struct {
	optedIn func() bool
	sync.Mutex
	active terminalGrant
	proxy  http.Handler
}

func terminalOptedIn() bool {
	marker, err := os.Lstat(terminalOptIn)
	return err == nil && marker.Mode().IsRegular() && marker.Mode().Perm()&0022 == 0 && marker.Sys().(*syscall.Stat_t).Uid == 0
}

func newTerminal() *terminalState {
	target := &url.URL{Scheme: "http", Host: "127.0.0.1:9090"}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.Host = r.In.Host
			r.Out.Header.Del("X-Real-IP")
			r.Out.Header.Del("Cookie")
			for _, cookie := range r.In.Cookies() {
				if cookie.Name != adminCookie && cookie.Name != usbCookie {
					r.Out.AddCookie(cookie)
				}
			}
			r.SetXForwarded()
		},
		Transport: &http.Transport{ResponseHeaderTimeout: 15 * time.Second, IdleConnTimeout: 30 * time.Second},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			http.Error(w, "Linux-terminalen er utilgjengelig. Kontroller Cockpit-tjenesten.", http.StatusBadGateway)
		},
	}
	return &terminalState{optedIn: terminalOptedIn, proxy: proxy}
}

func (t *terminalState) grant(ctx context.Context, key string, release func()) error {
	t.Lock()
	defer t.Unlock()
	if t.active.ctx != nil && t.active.ctx.Err() == nil {
		return errors.New("Lukk den aktive Linux-terminaløkten først")
	}
	session, cancel := context.WithTimeout(ctx, terminalLifetime)
	var finish sync.Once
	end := func() { finish.Do(func() { cancel(); release() }) }
	t.active = terminalGrant{admin: key, ctx: session, cancel: end}
	log.Print("Linux-terminal åpnet via lokal administrasjon")
	go func() {
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		login := time.NewTimer(terminalLoginWindow)
		defer login.Stop()
		defer end()
		for session.Err() == nil {
			select {
			case <-session.Done():
			case <-login.C:
				t.Lock()
				if t.active.ctx == session && !t.active.connected {
					end()
				}
				t.Unlock()
			case <-tick.C:
				if !t.optedIn() {
					end()
				}
			}
		}
		log.Print("Linux-terminaløkten er avsluttet")
	}()
	return nil
}

func (t *terminalState) trackSocket(grant context.Context) func() {
	t.Lock()
	if t.active.ctx != grant || grant.Err() != nil {
		t.Unlock()
		return func() {}
	}
	t.active.sockets++
	t.active.connected = true
	t.Unlock()
	return func() {
		t.Lock()
		defer t.Unlock()
		if t.active.ctx != grant || grant.Err() != nil {
			return
		}
		t.active.sockets--
		if t.active.sockets == 0 {
			time.AfterFunc(3*time.Second, func() {
				t.Lock()
				defer t.Unlock()
				if t.active.ctx == grant && t.active.sockets == 0 {
					t.active.cancel()
				}
			})
		}
	}
}

func (t *terminalState) stop(admin string) {
	t.Lock()
	defer t.Unlock()
	if t.active.cancel != nil && (admin == "" || t.active.admin == admin) {
		t.active.cancel()
		t.active = terminalGrant{}
	}
}

func (t *terminalState) get(key string) context.Context {
	t.Lock()
	defer t.Unlock()
	if t.active.admin == key && t.active.ctx != nil && t.active.ctx.Err() == nil {
		return t.active.ctx
	}
	return nil
}

func (a *app) terminalSettings(w http.ResponseWriter, r *http.Request) {
	key, session := a.adminSession(r)
	if key == "" {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	available := a.terminal != nil && a.terminal.optedIn()
	message := ""
	if r.Method == http.MethodPost {
		if !adminForm(w, r) {
			return
		}
		if subtle.ConstantTimeCompare([]byte(session.CSRF), []byte(r.PostForm.Get("csrf"))) != 1 {
			http.Error(w, "Ugyldig skjemaøkt", http.StatusForbidden)
			return
		}
		action := r.PostForm.Get("action")
		if action == "close" && a.terminal != nil {
			a.terminal.stop(key)
			target := "/admin/terminal"
			if r.PostForm.Get("return") == "settings" {
				target = "/admin#settings"
			}
			http.Redirect(w, r, target, http.StatusSeeOther)
			return
		}
		if action != "open" && action != "enable" && action != "disable" {
			http.Error(w, "Ukjent terminalhandling", http.StatusBadRequest)
			return
		}
		if !available {
			http.Error(w, "Aktiver terminalen på Linux-verten først.", http.StatusForbidden)
			return
		}
		if _, ok := a.maintenancePassword(w, r); !ok {
			return
		}
		var err error
		if action == "open" {
			err = a.openTerminal(r.Context(), key)
		} else {
			err = a.setTerminalDisabled(action == "disable")
		}
		if err == nil {
			http.Redirect(w, r, "/admin/terminal", http.StatusSeeOther)
			return
		}
		message = err.Error()
	}
	w.Header().Set("Content-Security-Policy", terminalPageCSP)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	data := struct {
		CSRF, Error                 string
		Available, Disabled, Active bool
	}{session.CSRF, message, available, a.terminalDisabled(), available && a.terminal.get(key) != nil}
	if err := adminPage.ExecuteTemplate(w, "terminal.html", data); err != nil {
		log.Printf("Kunne ikke vise terminalinnstillinger: %v", err)
	}
}

func (a *app) terminalDisabled() bool {
	a.Lock()
	defer a.Unlock()
	return a.settings.TerminalDisabled
}

func (a *app) setTerminalDisabled(disabled bool) error {
	a.Lock()
	next := a.settings
	next.TerminalDisabled = disabled
	err := writeJSONFile(filepath.Join(a.directory, "server-settings.json"), next)
	if err == nil {
		a.settings = next
	}
	a.Unlock()
	if err == nil && disabled {
		a.terminal.stop("")
	}
	return err
}

func (a *app) openTerminal(ctx context.Context, key string) error {
	if a.terminalDisabled() {
		return errors.New("Terminalen er deaktivert")
	}
	if !a.maintenance.arm() {
		return errors.New("Vent til pågående vedlikehold og skriverhandlinger er ferdige, eller lukk en åpen terminaløkt.")
	}
	opened := false
	defer func() {
		if !opened {
			a.maintenance.disarm()
		}
	}()
	stage := a.stageStatus()
	if a.autoUpdate.status().Active() || installState(updateAgentState).BlocksWork() || stage.Phase == "checking" || stage.Phase == "downloading" {
		return errors.New("Fullfør den pågående oppdateringen før du åpner terminalen.")
	}
	if a.slicer != nil {
		a.slicer.mu.Lock()
		busy := a.slicer.runningPrinter != ""
		a.slicer.mu.Unlock()
		if busy {
			return errors.New("Vent til sliceren er ferdig før du åpner terminalen.")
		}
	}
	if !a.terminalPrintersIdle(ctx) {
		return errors.New("Vent til skriverne er ledige før du åpner terminalen.")
	}
	// Serialize the final check with changes to the terminal setting.
	a.Lock()
	defer a.Unlock()
	if a.settings.TerminalDisabled || !a.terminal.optedIn() {
		return errors.New("Terminalen er deaktivert")
	}
	err := a.terminal.grant(a.serverContext, key, a.maintenance.disarm)
	opened = err == nil
	return err
}

func (a *app) terminalProxy(w http.ResponseWriter, r *http.Request) {
	if a.terminal == nil || !a.terminal.optedIn() || a.terminalDisabled() {
		http.NotFound(w, r)
		return
	}
	key, _ := a.adminSession(r)
	grant := a.terminal.get(key)
	if key == "" || grant == nil {
		http.Error(w, "Åpne en ny økt under Innstillinger → Linux-terminal.", http.StatusUnauthorized)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "https://"+r.Host {
		http.Error(w, "Ugyldig opprinnelse for terminalforbindelsen.", http.StatusForbidden)
		return
	}
	websocket := strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
	if websocket && r.Header.Get("Origin") == "" {
		http.Error(w, "Terminalforbindelsen mangler opprinnelse.", http.StatusForbidden)
		return
	}
	w.Header().Del("Content-Security-Policy")
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(grant, cancel)
	defer stop()
	if websocket {
		defer a.terminal.trackSocket(grant)()
	}
	a.terminal.proxy.ServeHTTP(w, r.WithContext(ctx))
}

func (a *app) terminalPrintersIdle(ctx context.Context) bool {
	return a.printersIdle(ctx, true)
}

func (a *app) printersIdle(ctx context.Context, allowOffline bool) bool {
	usb := a.usbConfig()
	if usb.Role == "node" {
		if usb.Key == "" {
			return allowOffline && a.registeredPrintersIdle(ctx, allowOffline)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:5000/api/job", nil)
		if err != nil {
			return false
		}
		req.Header.Set("X-Api-Key", usb.Key)
		client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		defer client.CloseIdleConnections()
		res, err := client.Do(req)
		if err != nil {
			return false
		}
		defer res.Body.Close()
		var data struct{ State string }
		if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&data) != nil {
			return false
		}
		switch strings.ToLower(data.State) {
		case "operational", "ready":
		case "offline", "closed", "offline after error":
			if !allowOffline {
				return false
			}
		default:
			return false
		}
	}
	return a.registeredPrintersIdle(ctx, allowOffline)
}

func (a *app) registeredPrintersIdle(ctx context.Context, allowOffline bool) bool {
	for _, printer := range a.hub.List() {
		if ctx.Err() != nil {
			return false
		}
		state, err := a.hub.Call("status", printer.ID, nil)
		device, ok := state.(bridge.Object)
		if err != nil || !ok || (device["state"] != "idle" && !(allowOffline && device["state"] == "offline")) {
			return false
		}
	}
	return true
}
