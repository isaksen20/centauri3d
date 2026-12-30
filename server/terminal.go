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
	"strings"
	"sync"
	"time"

	"centauri3d/bridge"
)

const terminalOptIn = "/etc/centauri3d/linux-terminal"
const terminalLifetime = 20 * time.Minute

type terminalGrant struct {
	admin  string
	ctx    context.Context
	cancel context.CancelFunc
}

type terminalState struct {
	available bool
	sync.Mutex
	active terminalGrant
	proxy  http.Handler
}

func newTerminal() *terminalState {
	marker, err := os.Stat(terminalOptIn)
	if err != nil || !marker.Mode().IsRegular() {
		return &terminalState{}
	}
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
	return &terminalState{available: true, proxy: proxy}
}

func (t *terminalState) grant(ctx context.Context, key string) error {
	t.Lock()
	defer t.Unlock()
	if t.active.ctx != nil && t.active.ctx.Err() == nil {
		return errors.New("Lukk den aktive Linux-terminaløkten først")
	}
	session, cancel := context.WithTimeout(ctx, terminalLifetime)
	t.active = terminalGrant{admin: key, ctx: session, cancel: cancel}
	log.Print("Linux-terminal åpnet via lokal administrasjon")
	go func() {
		<-session.Done()
		log.Print("Linux-terminaløkten er avsluttet")
	}()
	return nil
}

func (t *terminalState) stop(admin string) {
	t.Lock()
	defer t.Unlock()
	if t.active.cancel != nil && t.active.admin == admin {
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
	if a.terminal == nil || !a.terminal.available {
		http.NotFound(w, r)
		return
	}
	key, session := a.adminSession(r)
	if key == "" {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	message := ""
	if r.Method == http.MethodPost {
		if !adminForm(w, r) {
			return
		}
		if subtle.ConstantTimeCompare([]byte(session.CSRF), []byte(r.PostForm.Get("csrf"))) != 1 {
			http.Error(w, "Ugyldig skjemaøkt", http.StatusForbidden)
			return
		}
		if r.PostForm.Get("action") == "close" {
			a.terminal.stop(key)
			http.Redirect(w, r, "/admin/terminal", http.StatusSeeOther)
			return
		}
		if r.PostForm.Get("action") != "open" {
			http.Error(w, "Ukjent terminalhandling", http.StatusBadRequest)
			return
		}
		if !a.allowed(r) {
			http.Error(w, "For mange innloggingsforsøk", http.StatusTooManyRequests)
			return
		}
		password := r.PostForm.Get("password")
		a.credentialMu.RLock()
		valid := len(password) <= 256 && validCredentials(a.credentials, a.credentials.User, password)
		a.credentialMu.RUnlock()
		switch {
		case !valid:
			message = "Feil Centauri3D-passord"
		case !a.terminalPrintersIdle(r.Context()):
			message = "Vent til skriverne er ledige før du åpner terminalen."
		default:
			if err := a.terminal.grant(a.serverContext, key); err != nil {
				message = err.Error()
			} else {
				http.Redirect(w, r, "/admin/linux/system/terminal", http.StatusSeeOther)
				return
			}
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	data := struct {
		CSRF, Error string
		Active      bool
	}{session.CSRF, message, a.terminal.get(key) != nil}
	if err := adminPage.ExecuteTemplate(w, "terminal.html", data); err != nil {
		log.Printf("Kunne ikke vise terminalinnstillinger: %v", err)
	}
}

func (a *app) terminalProxy(w http.ResponseWriter, r *http.Request) {
	if a.terminal == nil || !a.terminal.available {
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
	if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") && r.Header.Get("Origin") == "" {
		http.Error(w, "Terminalforbindelsen mangler opprinnelse.", http.StatusForbidden)
		return
	}
	w.Header().Del("Content-Security-Policy")
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(grant, cancel)
	defer stop()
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
		case "offline", "closed":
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
