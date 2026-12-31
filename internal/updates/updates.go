package updates

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const Repository = "isaksen20/centauri3d-releases"
const site = "https://github.com/" + Repository
const feed = "https://raw.githubusercontent.com/" + Repository + "/main/release.json"
const signedFeed = "https://raw.githubusercontent.com/" + Repository + "/main/release-signed.json"
const MaxPackage = 64 << 20

var debianVersionPattern = regexp.MustCompile(`^([0-9]{1,8}\.[0-9]{1,8}\.[0-9]{1,8})(~[A-Za-z0-9.]{1,40})?(-[0-9]{1,8})?$`)
var versionPattern = regexp.MustCompile(`^[0-9]{1,8}\.[0-9]{1,8}\.[0-9]{1,8}(-[0-9]{1,8})?$`)

type Asset struct {
	Version string `json:"version"`
	File    string `json:"file"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
	URL     string `json:"url"`
}

// Download writes and verifies one published asset before returning it to an installer.
func Download(ctx context.Context, asset Asset, file *os.File) error {
	return download(ctx, asset, file, nil)
}

func download(ctx context.Context, asset Asset, file *os.File, progress func(int64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
	if err != nil {
		return err
	}
	client := releaseClient(45 * time.Second)
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || (res.ContentLength >= 0 && res.ContentLength != asset.Size) {
		return errors.New("GitHub leverte ikke den forventede oppdateringspakken")
	}
	var output io.Writer = file
	if progress != nil {
		output = io.MultiWriter(file, progressWriter(progress))
	}
	if err := verifyPackage(asset, res.Body, output); err != nil {
		return err
	}
	_, err = file.Seek(0, io.SeekStart)
	return err
}

func releaseClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		host := req.URL.Hostname()
		if len(via) > 4 || req.URL.Scheme != "https" ||
			(host != "github.com" && host != "release-assets.githubusercontent.com" && host != "objects.githubusercontent.com") {
			return errors.New("GitHub returnerte en ugyldig nedlastingsadresse")
		}
		return nil
	}}
}

type progressWriter func(int64)

func (write progressWriter) Write(p []byte) (int, error) {
	write(int64(len(p)))
	return len(p), nil
}

func verifyPackage(asset Asset, reader io.Reader, output io.Writer) error {
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(output, hash), io.LimitReader(reader, asset.Size+1))
	if err != nil {
		return err
	}
	if n != asset.Size || !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), asset.SHA256) {
		return errors.New("Oppdateringspakken samsvarer ikke med sjekksummen")
	}
	return nil
}

type Manifest struct {
	Schema     int              `json:"schema_version"`
	Repository string           `json:"repository"`
	Tag        string           `json:"release_tag"`
	ReleaseURL string           `json:"release_url"`
	Notes      string           `json:"notes,omitempty"`
	Components map[string]Asset `json:"components"`
}

type Status struct {
	Installed  string `json:"installed"`
	Available  bool   `json:"available"`
	Latest     Asset  `json:"latest"`
	ReleaseURL string `json:"release_url,omitempty"`
	Notes      string `json:"notes,omitempty"`
}

func (m Manifest) valid() bool {
	tagVersion := strings.TrimPrefix(m.Tag, "v")
	return m.Schema == 1 && m.Repository == Repository && m.Tag == "v"+tagVersion &&
		versionPattern.MatchString(tagVersion) && !strings.Contains(tagVersion, "-") &&
		m.ReleaseURL == site+"/releases/tag/"+m.Tag
}

func (m Manifest) Check(component, installed string) (Status, error) {
	status := Status{Installed: installed}
	asset := m.Components[component]
	if !m.valid() || !versionPattern.MatchString(asset.Version) {
		return status, errors.New("Ugyldig eller manglende versjonsinformasjon")
	}
	var filename string
	switch component {
	case "android":
		if !versionPattern.MatchString(installed) {
			return status, errors.New("Ugyldig installert Android-versjon")
		}
		if asset.Version != strings.TrimPrefix(m.Tag, "v") {
			return status, errors.New("Android-versjonen samsvarer ikke med utgivelsen")
		}
		filename = "Centauri3D-" + asset.Version + ".apk"
	case "usb_arm64":
		filename = "centauri3d-usb_" + asset.Version + "_arm64.deb"
	case "server_amd64", "server_arm64":
		if base, _, ok := strings.Cut(asset.Version, "-"); !ok || "v"+base != m.Tag {
			return status, errors.New("Debian-versjonen samsvarer ikke med utgivelsen")
		}
		filename = "centauri3d_" + asset.Version + "_" + strings.TrimPrefix(component, "server_") + ".deb"
	default:
		return status, errors.New("Plattformen har ingen Centauri3D-pakke")
	}
	hash, err := hex.DecodeString(asset.SHA256)
	if err != nil || len(hash) != 32 || asset.Size <= 0 || asset.Size > MaxPackage || asset.File != filename ||
		asset.URL != site+"/releases/download/"+m.Tag+"/"+filename {
		return status, errors.New("Utgivelsen mangler en gyldig oppdateringsfil")
	}
	status.Latest = asset
	status.ReleaseURL, status.Notes = m.ReleaseURL, m.Notes
	if component == "android" {
		status.Available = newer(asset.Version, installed)
		return status, nil
	}
	current := debianVersionPattern.FindStringSubmatch(installed)
	if current == nil {
		return status, errors.New("Ugyldig installert Centauri3D-versjon")
	}
	base := strings.SplitN(asset.Version, "-", 2)[0]
	if current[2] != "" && current[1] == base {
		// Debian sorts a tilde suffix before the base release.
		status.Available = true
	} else {
		status.Available = newer(asset.Version, current[1]+current[3])
	}
	return status, nil
}

func newer(candidate, installed string) bool {
	parse := func(s string) [4]int {
		var result [4]int
		for i, part := range strings.Split(strings.ReplaceAll(s, "-", "."), ".") {
			result[i], _ = strconv.Atoi(part)
		}
		return result
	}
	latest, current := parse(candidate), parse(installed)
	for i := range latest {
		if latest[i] != current[i] {
			return latest[i] > current[i]
		}
	}
	return false
}

type Checker struct {
	sync.Mutex
	manifest Manifest
	err      error
	expires  time.Time
	key      ed25519.PublicKey
	signed   []byte
}

func (c *Checker) Check(ctx context.Context, component, installed string, refresh bool) (Status, error) {
	c.Lock()
	defer c.Unlock()
	return c.checkLocked(ctx, component, installed, refresh)
}

func (c *Checker) checkLocked(ctx context.Context, component, installed string, refresh bool) (Status, error) {
	if time.Now().After(c.expires) || (refresh && time.Until(c.expires) < 29*time.Minute) {
		c.signed = nil
		c.manifest, c.err = c.load(ctx)
		delay := 30 * time.Minute
		if c.err != nil {
			delay = time.Minute
		}
		c.expires = time.Now().Add(delay)
	}
	if c.err != nil {
		return Status{Installed: installed}, c.err
	}
	return c.manifest.Check(component, installed)
}

func (c *Checker) load(ctx context.Context) (Manifest, error) {
	var m Manifest
	url, limit := feed, maxManifest
	if c.key != nil {
		url, limit = signedFeed, maxEnvelope
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return m, err
	}
	req.Header.Set("Accept-Encoding", "identity")
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	res, err := client.Do(req)
	if err != nil {
		return m, errors.New("Kunne ikke kontakte GitHub")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return m, fmt.Errorf("Oppdateringslisten på GitHub er utilgjengelig (HTTP %d)", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if err != nil || len(data) > limit {
		return m, errors.New("GitHub returnerte en ugyldig oppdateringsliste")
	}
	if c.key != nil {
		verified, err := verifyEnvelope(data, c.key)
		if err == nil {
			c.signed = data
		}
		return verified, err
	}
	if json.Unmarshal(data, &m) != nil || !m.valid() {
		return m, errors.New("GitHub returnerte en ugyldig oppdateringsliste")
	}
	return m, nil
}
