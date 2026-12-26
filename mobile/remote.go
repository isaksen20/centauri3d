package mobile

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"centauri3d/bridge"
)

// Remote verifies the exact certificate fingerprint provided at pairing.
type Remote struct {
	address string
	token   string
	http    *http.Client
}

func Connect(address, fingerprint, token string) (*Remote, error) {
	address = strings.TrimSpace(address)
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("Oppgi en HTTPS-serveradresse")
	}
	if u.Port() == "" {
		u.Host = net.JoinHostPort(u.Hostname(), "8553")
	}
	fingerprint = strings.NewReplacer(":", "", " ", "", "\n", "", "\r", "", "\t", "").Replace(fingerprint)
	pin, err := hex.DecodeString(fingerprint)
	if err != nil || len(pin) != 32 {
		return nil, errors.New("Fingeravtrykket må ha 64 heksadesimale tegn")
	}
	config := &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // VerifyConnection replaces the public CA and hostname policy with the exact pin.
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) == 0 {
				return errors.New("TLS-sertifikat mangler")
			}
			cert := s.PeerCertificates[0]
			hash := sha256.Sum256(cert.Raw)
			if subtle.ConstantTimeCompare(hash[:], pin) != 1 {
				return errors.New("Serverens sertifikat samsvarer ikke med fingeravtrykket")
			}
			now := time.Now()
			if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
				return errors.New("Serverens sertifikat er utløpt eller ikke gyldig ennå")
			}
			return nil
		},
	}
	transport := &http.Transport{TLSClientConfig: config, DialContext: (&net.Dialer{Timeout: 7 * time.Second}).DialContext, TLSHandshakeTimeout: 7 * time.Second, ResponseHeaderTimeout: 40 * time.Second, IdleConnTimeout: 30 * time.Second}
	client := &http.Client{Transport: transport, Timeout: 12 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &Remote{address: strings.TrimSuffix(u.String(), "/"), token: token, http: client}, nil
}
func (r *Remote) Pair(user, password string) (string, error) {
	b, _ := json.Marshal(bridge.Object{"user": user, "password": password})
	v, err := r.request("POST", "/v1/pair", "application/json", bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return "", err
	}
	var result struct {
		Token string `json:"token"`
	}
	if err = json.Unmarshal(v, &result); err != nil || result.Token == "" {
		return "", errors.New("Serveren returnerte ingen paring")
	}
	r.token = result.Token
	return result.Token, nil
}
func (r *Remote) Call(op, id, input string) (string, error) {
	path := "/v1/call/" + url.PathEscape(op) + "?id=" + url.QueryEscape(id)
	b, err := r.request("POST", path, "application/json", strings.NewReader(input), int64(len(input)))
	return string(b), err
}
func (r *Remote) Photo(id string) ([]byte, error) {
	return r.request("GET", "/v1/photo?id="+url.QueryEscape(id), "", nil, 0)
}
func (r *Remote) DownloadTimelapse(id, name, file string) error {
	params := url.Values{"id": {id}, "name": {name}}
	req, err := http.NewRequest(http.MethodGet, r.address+"/v1/timelapse?"+params.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+r.token)
	client := *r.http
	transport := r.http.Transport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 2 * time.Minute
	defer transport.CloseIdleConnections()
	client.Transport = transport
	video, err := client.Do(req)
	if err != nil {
		return err
	}
	if video.StatusCode != http.StatusOK || video.Header.Get("Content-Type") != "video/mp4" || video.ContentLength > bridge.MaxTimelapse {
		defer video.Body.Close()
		if video.StatusCode == http.StatusOK {
			return errors.New("Serveren returnerte ingen gyldig MP4-video")
		}
		data, _ := io.ReadAll(io.LimitReader(video.Body, 4096))
		return responseError(video.StatusCode, data)
	}
	return saveTimelapse(file, video)
}

func saveTimelapse(file string, video *http.Response) error {
	out, err := os.Create(file)
	if err != nil {
		video.Body.Close()
		return err
	}
	return errors.Join(bridge.CopyTimelapse(out, video), out.Close())
}
func (r *Remote) Upload(id, name, file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() == 0 || info.Size() > bridge.MaxUpload {
		return errors.New("Filen må være mellom 1 byte og 256 MB")
	}
	_, err = r.request("POST", "/v1/upload?id="+url.QueryEscape(id)+"&file="+url.QueryEscape(name), "application/octet-stream", f, info.Size())
	return err
}
func (r *Remote) Logout() error {
	_, err := r.request("POST", "/v1/logout", "", nil, 0)
	return err
}
func (r *Remote) request(method, path, contentType string, body io.Reader, size int64) ([]byte, error) {
	return r.requestLimited(method, path, contentType, body, size, 8<<20)
}

func (r *Remote) requestLimited(method, path, contentType string, body io.Reader, size, limit int64) ([]byte, error) {
	req, err := http.NewRequest(method, r.address+path, body)
	if err != nil {
		return nil, err
	}
	req.ContentLength = size
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if r.token != "" {
		req.Header.Set("Authorization", "Bearer "+r.token)
	}
	res, err := r.http.Do(req)
	if err != nil {
		if ue, ok := err.(*url.Error); ok {
			return nil, ue.Err
		}
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("Serveren svarte med for mye data")
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, responseError(res.StatusCode, data)
	}
	return data, nil
}

func responseError(status int, data []byte) error {
	var reply struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(data, &reply) == nil && reply.Error != "" {
		return errors.New(reply.Error)
	}
	return fmt.Errorf("Serveren svarte HTTP %d", status)
}
