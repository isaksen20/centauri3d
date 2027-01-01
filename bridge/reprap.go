package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
)

type reprapSession struct {
	sync.Mutex
	key string
}

// RepRapFirmware 3.5+ allocates a session separate from Duet Web Control.
// Use only read operations and retry them once if the session expires.
func (p *Printer) reprapRead(endpoint string, query url.Values) (Object, error) {
	p.reprap.Lock()
	defer p.reprap.Unlock()
	for attempt := 0; attempt < 2; attempt++ {
		if p.reprap.key == "" {
			params := url.Values{"sessionKey": {"yes"}}
			if p.Key != "" {
				params.Set("password", p.Key)
			}
			reply, _, err := p.reprapRequest("/rr_connect", params, "")
			if err != nil {
				return nil, err
			}
			if !numeric(reply["err"]) || num(reply["err"]) != 0 {
				return nil, errors.New("RepRapFirmware godtok ikke innloggingen. Sjekk skriverpassord og tilgjengelige økter")
			}
			if !whole(reply["sessionKey"], 0, 4294967295) {
				return nil, errors.New("Skriveren må støtte egne HTTP-økter i RepRapFirmware 3.5 eller nyere")
			}
			p.reprap.key = strconv.FormatUint(uint64(num(reply["sessionKey"])), 10)
		}
		reply, status, err := p.reprapRequest(endpoint, query, p.reprap.key)
		if status != http.StatusUnauthorized {
			return reply, err
		}
		p.reprap.key = ""
	}
	return nil, errors.New("RepRapFirmware avviste skriverøkten")
}

func (p *Printer) reprapRequest(endpoint string, query url.Values, key string) (Object, int, error) {
	u, err := p.endpoint()
	if err != nil {
		return nil, 0, err
	}
	u.Path, u.RawQuery = endpoint, query.Encode()
	r, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, 0, err
	}
	if key != "" {
		r.Header.Set("X-Session-Key", key)
	}
	res, err := lanHTTP.Do(r)
	if err != nil {
		// The firmware's login URL can contain the printer password.
		return nil, 0, errors.New("Fikk ikke kontakt med RepRapFirmware")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, res.StatusCode, fmt.Errorf("RepRapFirmware svarte HTTP %d", res.StatusCode)
	}
	var reply Object
	if err := json.NewDecoder(io.LimitReader(res.Body, 256<<10)).Decode(&reply); err != nil || reply == nil {
		return nil, res.StatusCode, errors.New("RepRapFirmware ga et ugyldig svar")
	}
	return reply, res.StatusCode, nil
}

func (p *Printer) reprapModel(key string) (any, error) {
	reply, err := p.reprapRead("/rr_model", url.Values{"key": {key}, "flags": {"ovd3"}})
	if err != nil {
		return nil, err
	}
	if reply["key"] != key || !exists(reply, "result") {
		return nil, errors.New("RepRapFirmware mangler data for " + key)
	}
	return reply["result"], nil
}

func (p *Printer) reprapStatus() (Object, error) {
	state, err := p.reprapModel("state")
	if err != nil {
		return nil, err
	}
	raw := str(obj(state)["status"])
	if raw == "" {
		return nil, errors.New("RepRapFirmware oppga ingen skriverstatus")
	}
	status := p.baseStatus()
	caps := obj(status["caps"])
	caps["readOnly"], caps["upload"] = true, false
	switch raw {
	case "idle":
		status["state"] = "idle"
	case "processing":
		status["state"] = "printing"
	case "paused", "held":
		status["state"] = "paused"
	case "disconnected", "off":
		status["state"] = "offline"
	case "halted":
		status["state"] = "error"
	case "starting", "updating", "pausing", "resuming", "cancelling", "simulating", "busy", "changingTool":
		status["state"] = "busy"
	}
	if status["state"] == "printing" || status["state"] == "paused" {
		if job, err := p.reprapModel("job"); err == nil {
			reprapJob(status, obj(job))
		}
	}
	if heat, err := p.reprapModel("heat"); err == nil {
		reprapTemperatures(obj(status["temps"]), obj(heat))
	}
	return status, nil
}

func reprapJob(status, job Object) {
	file := obj(job["file"])
	if name := path.Base(str(file["fileName"])); validFile(name) {
		status["filename"] = name
	}
	if size, position := num(file["size"]), job["filePosition"]; size > 0 && numeric(position) && num(position) >= 0 {
		status["progress"] = min(100, 100*num(position)/size)
	}
	if value := job["duration"]; numeric(value) && num(value) >= 0 {
		status["elapsed"] = value
	}
	if value := obj(job["timesLeft"])["file"]; numeric(value) && num(value) >= 0 {
		status["remaining"] = value
	}
}

func reprapTemperatures(out, heat Object) {
	labels := map[int]string{}
	for _, group := range []struct{ name, label string }{{"bed", "Byggeplate"}, {"chamber", "Kammer"}} {
		var heaters []any
		for _, mapping := range arr(heat[group.name+"HeaterMapping"]) {
			heaters = append(heaters, arr(mapping)...)
		}
		if len(heaters) == 0 {
			heaters = arr(heat[group.name+"Heaters"])
		}
		for i, index := range heaters {
			if !whole(index, 0, 255) {
				continue
			}
			label := group.label
			if i != 0 {
				label += " " + strconv.Itoa(i+1)
			}
			labels[int(num(index))] = label
		}
	}
	for i, heater := range arr(heat["heaters"]) {
		h := obj(heater)
		label := labels[i]
		if label == "" {
			label = "Varmer " + strconv.Itoa(i)
		}
		var target any
		switch str(h["state"]) {
		case "active":
			target = h["active"]
		case "standby":
			target = h["standby"]
		}
		temp(out, label, h["current"], target)
	}
}

func (p *Printer) reprapFiles() ([]Object, error) {
	out := []Object{}
	first := 0
	for range 64 {
		list, err := p.reprapRead("/rr_filelist", url.Values{"dir": {"0:/gcodes"}, "first": {strconv.Itoa(first)}})
		if err != nil {
			return nil, err
		}
		if !numeric(list["err"]) || num(list["err"]) != 0 || !whole(list["next"], 0, 100000) {
			return nil, errors.New("RepRapFirmware kunne ikke lese G-kode-mappen")
		}
		for _, entry := range arr(list["files"]) {
			file := obj(entry)
			name := str(file["name"])
			if file["type"] == "f" && validFile(name) && !strings.Contains(name, "/") {
				out = append(out, Object{"name": name, "size": file["size"]})
			}
		}
		next := int(num(list["next"]))
		if next == 0 {
			return out, nil
		}
		if next <= first {
			break
		}
		first = next
	}
	return nil, errors.New("RepRapFirmware ga en ufullstendig filliste")
}
