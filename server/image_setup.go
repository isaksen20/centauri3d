package main

import (
	"context"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const imageConfigName = "usrwificonfig.txt"

var linuxUserPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,30}$`)

type imageConfig struct {
	user, password, ssid, wifiPassword, country, linuxUser, linuxPassword string
	apiPort, httpsAddress                                                 string
}

func readImageConfig(reader io.Reader) (imageConfig, error) {
	var config imageConfig
	raw, err := io.ReadAll(io.LimitReader(reader, 8193))
	if err != nil || len(raw) > 8192 || !utf8.Valid(raw) {
		return config, errors.New("usrwificonfig.txt må være en UTF-8-fil på høyst 8 KiB")
	}
	fields := map[string]*string{
		"USERNAME": &config.user, "PASSWORD": &config.password, "WIFI_SSID": &config.ssid,
		"WIFI_PASSWORD": &config.wifiPassword, "WIFI_COUNTRY": &config.country,
		"LINUX_USERNAME": &config.linuxUser, "LINUX_PASSWORD": &config.linuxPassword,
		"API_PORT": &config.apiPort, "HTTPS_ADDRESS": &config.httpsAddress,
	}
	for i, line := range strings.Split(strings.TrimPrefix(string(raw), "\uFEFF"), "\n") {
		line = strings.TrimSuffix(line, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		name, value, found := strings.Cut(line, "=")
		field, known := fields[strings.TrimSpace(name)]
		if !found || !known || strings.ContainsFunc(value, unicode.IsControl) {
			return imageConfig{}, fmt.Errorf("ugyldig eller gjentatt felt på linje %d i %s", i+1, imageConfigName)
		}
		*field = value
		delete(fields, strings.TrimSpace(name))
	}
	port, host, err := parseServerNetwork(config.apiPort, config.httpsAddress)
	if err != nil {
		return imageConfig{}, fmt.Errorf("%s: %w", imageConfigName, err)
	}
	config.apiPort, config.httpsAddress = port, host
	if config.user == "" && config.password == "" && config.ssid == "" && config.wifiPassword == "" &&
		config.linuxUser == "" && config.linuxPassword == "" {
		return imageConfig{}, nil
	}
	if config.user != strings.TrimSpace(config.user) || !validNewCredentials(config.user, config.password, config.password) ||
		strings.TrimSpace(config.password) == "" {
		return imageConfig{}, errors.New("fyll inn USERNAME og et PASSWORD på minst 12 tegn")
	}
	if config.linuxUser != "" || config.linuxPassword != "" {
		if !linuxUserPattern.MatchString(config.linuxUser) || config.linuxUser == "root" ||
			strings.Contains(config.linuxPassword, ":") || len(config.linuxPassword) < 12 ||
			len(config.linuxPassword) > 128 || strings.TrimSpace(config.linuxPassword) == "" ||
			config.linuxPassword == config.password {
			return imageConfig{}, errors.New("Linux-kontoen krever et navn med små bokstaver og et eget passord på minst 12 tegn uten kolon")
		}
	}
	if config.country != "" && !imageCountryCode(config.country) {
		return imageConfig{}, errors.New("WIFI_COUNTRY må være en landskode med to store bokstaver")
	}
	if config.ssid == "" {
		if config.wifiPassword != "" {
			return imageConfig{}, errors.New("fyll inn WIFI_SSID sammen med WIFI_PASSWORD")
		}
	} else if len(config.ssid) > 32 || len(config.wifiPassword) < 8 || len(config.wifiPassword) > 63 ||
		strings.ContainsFunc(config.wifiPassword, func(r rune) bool { return r < 32 || r > 126 }) || config.country == "" {
		return imageConfig{}, errors.New("Wi-Fi krever SSID på 1–32 byte, WPA-passord på 8–63 byte og landskode")
	}
	return config, nil
}

func imageCountryCode(code string) bool {
	if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
		return false
	}
	database, err := os.ReadFile("/usr/share/zoneinfo/iso3166.tab")
	if err != nil {
		return false
	}
	return strings.Contains(string(database), "\n"+code+"\t")
}

func importImageCredentials(dir, user string, input io.Reader, port, address string) error {
	password, err := io.ReadAll(io.LimitReader(input, 257))
	if err != nil || !utf8.Valid(password) || !validNewCredentials(user, string(password), string(password)) {
		return errors.New("ugyldig administratoroppsett")
	}
	path := filepath.Join(dir, "credentials.json")
	var current credentials
	if err := readJSONFile(path, &current); err != nil {
		return err
	}
	if !current.Setup {
		return errors.New("administrator finnes allerede")
	}
	port, host, err := parseServerNetwork(port, address)
	if err != nil {
		return err
	}
	settingsPath := filepath.Join(dir, "server-settings.json")
	settings := adminSettings{Name: "Centauri3D", Discovery: true}
	if err := readJSONFile(settingsPath, &settings); err != nil && !os.IsNotExist(err) {
		return err
	}
	settings.APIPort, settings.PanelHost = port, host
	if err := writeJSONFile(settingsPath, settings); err != nil {
		return err
	}
	next := newCredentials(user, string(password))
	next.ControlSetup = true
	return writeJSONFile(path, next)
}

func applyImageWiFi(config imageConfig, renderer string) error {
	if renderer != "networkd" && renderer != "NetworkManager" {
		return errors.New("ukjent nettverksoppsett for dette minnekortbildet")
	}
	interfaceName := imageWiFiInterface()
	if interfaceName == "" {
		return errors.New("fant ikke Wi-Fi-adapter ved oppstart")
	}
	const path = "/etc/netplan/90-centauri3d-wifi.yaml"
	network, err := imageWiFiNetwork(config, renderer, interfaceName)
	if err != nil {
		return err
	}
	if err := writeJSONFile(path, network); err != nil {
		return errors.New("kunne ikke lagre Wi-Fi-oppsettet")
	}
	if err := applyImageNetwork(); err == nil && waitImageWiFi(interfaceName) {
		return nil
	}
	// Preserve Ethernet and allow a corrected boot file on the next boot.
	if err := os.Remove(path); err == nil {
		_ = applyImageNetwork()
	}
	return errors.New("Wi-Fi fikk ingen adresse. Sjekk usrwificonfig.txt, eller tøm Wi-Fi-feltene og bruk Ethernet")
}

func imageWiFiInterface() string {
	for range 10 {
		wifi, _ := filepath.Glob("/sys/class/net/*/phy80211")
		for _, device := range wifi {
			name := filepath.Base(filepath.Dir(device))
			if name == "wlan0" {
				return name
			}
		}
		if len(wifi) == 1 {
			return filepath.Base(filepath.Dir(wifi[0]))
		}
		time.Sleep(time.Second)
	}
	return ""
}

func imageWiFiNetwork(config imageConfig, renderer, interfaceName string) (map[string]any, error) {
	// Derive the WPA-Personal key as specified by IEEE 802.11. Netplan then
	// receives a hex key, independent of punctuation in the user's passphrase.
	key, err := pbkdf2.Key(sha1.New, config.wifiPassword, []byte(config.ssid), 4096, 32)
	if err != nil {
		return nil, errors.New("kunne ikke klargjøre Wi-Fi-passordet")
	}
	return map[string]any{"network": map[string]any{
		"version": 2,
		"wifis": map[string]any{interfaceName: map[string]any{
			"renderer": renderer, "dhcp4": true, "optional": true, "regulatory-domain": config.country,
			"access-points": map[string]any{config.ssid: map[string]string{"password": hex.EncodeToString(key)}},
		}},
	}}, nil
}

func applyImageNetwork() error {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "netplan", "apply").Run()
}

func waitImageWiFi(name string) bool {
	for range 25 {
		device, err := net.InterfaceByName(name)
		if err == nil && device.Flags&net.FlagRunning != 0 {
			addresses, _ := device.Addrs()
			for _, address := range addresses {
				if ipNet, ok := address.(*net.IPNet); ok && ipNet.IP.To4() != nil && ipNet.IP.IsGlobalUnicast() {
					return true
				}
			}
		}
		time.Sleep(time.Second)
	}
	return false
}

func configureImage(dir, boot, renderer string) error {
	configPath := filepath.Join(boot, imageConfigName)
	// Refuse to process a copy under an unmounted FAT mount point.
	if err := exec.Command("mountpoint", "-q", boot).Run(); err != nil {
		return errors.New("oppstartspartisjonen er ikke montert")
	}
	file, err := os.Open(configPath)
	if os.IsNotExist(err) {
		return errors.New("mangler usrwificonfig.txt på oppstartspartisjonen")
	}
	if err != nil {
		return err
	}
	config, err := readImageConfig(file)
	file.Close()
	if err != nil || config.user == "" {
		return err
	}

	var current credentials
	if err := readJSONFile(filepath.Join(dir, "credentials.json"), &current); err != nil {
		return err
	}
	template, err := os.ReadFile("/usr/share/doc/centauri3d/usrwificonfig.txt")
	if os.IsNotExist(err) {
		template, err = os.ReadFile("/usr/local/share/centauri3d-image/usrwificonfig.txt")
	}
	if err != nil {
		return err
	}
	if current.Setup {
		if config.ssid != "" {
			if err := applyImageWiFi(config, renderer); err != nil {
				return err
			}
		}
		if config.linuxUser != "" {
			if err := createImageLinuxAdmin(config); err != nil {
				return err
			}
		}
		cmd := exec.Command("runuser", "-u", "centauri3d", "--", "/usr/bin/centauri3d",
			"image-credentials", "-data", dir, "-user", config.user, "-api-port", config.apiPort, "-https-address", config.httpsAddress)
		cmd.Stdin = strings.NewReader(config.password)
		if err := cmd.Run(); err != nil {
			return errors.New("kunne ikke lagre første administrator")
		}
	} else if current.User != config.user ||
		subtle.ConstantTimeCompare(current.Hash, passwordHash(config.password, current.Salt)) != 1 {
		return errors.New("Centauri3D er allerede satt opp. Fjern passordene fra oppstartsfilen")
	}

	// Keep the original file if staging the replacement fails.
	replacement := configPath + ".tmp"
	output, err := os.OpenFile(replacement, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	_, err = output.Write(template)
	if err == nil {
		err = output.Sync()
	}
	closeErr := output.Close()
	if err := errors.Join(err, closeErr); err != nil {
		return err
	}
	if err := os.Rename(replacement, configPath); err != nil {
		return err
	}
	bootDir, err := os.Open(boot)
	if err != nil {
		return err
	}
	defer bootDir.Close()
	return bootDir.Sync()
}

func createImageLinuxAdmin(config imageConfig) error {
	const receipt = "/var/lib/centauri3d-image/initial-linux-user"
	reserved, err := os.ReadFile(receipt)
	if err != nil && !os.IsNotExist(err) {
		return errors.New("kunne ikke lese status for Linux-kontoen")
	}
	exists := exec.Command("getent", "passwd", config.linuxUser).Run() == nil
	if exists && string(reserved) != config.linuxUser {
		return errors.New("Linux-brukernavnet er allerede i bruk. Velg et annet navn")
	}
	if !exists {
		if err := os.WriteFile(receipt, []byte(config.linuxUser), 0600); err != nil {
			return errors.New("kunne ikke lagre status for Linux-kontoen")
		}
		if err := exec.Command("useradd", "--create-home", "--shell", "/bin/bash", "--groups", "sudo",
			"--", config.linuxUser).Run(); err != nil {
			return errors.New("kunne ikke opprette Linux-kontoen")
		}
	}
	password := exec.Command("chpasswd")
	password.Stdin = strings.NewReader(config.linuxUser + ":" + config.linuxPassword + "\n")
	if err := password.Run(); err != nil {
		return errors.New("kunne ikke lagre Linux-passordet")
	}
	return nil
}

func imageSetupListen(address string) string {
	if address == "" {
		return ""
	}
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		return net.JoinHostPort("127.0.0.1", "0")
	}
	return net.JoinHostPort("127.0.0.1", port)
}
