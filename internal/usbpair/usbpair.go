package usbpair

import (
	"crypto/rand"
	"encoding/base64"
	"strings"
	"time"

	"centauri3d/internal/lanpair"
)

const Port = "8555"
const Lifetime = 5 * time.Minute
const TokenPrefix = "usb_"

const (
	Pending  = "pending"
	Approved = "approved"
	Denied   = "denied"
)

func Secret() string {
	var secret [24]byte
	rand.Read(secret[:])
	return base64.RawURLEncoding.EncodeToString(secret[:])
}

func ValidToken(token string) bool {
	return strings.HasPrefix(token, TokenPrefix) && lanpair.ValidSecret(strings.TrimPrefix(token, TokenPrefix))
}

type Request struct {
	Label  string `json:"label,omitempty"`
	ID     string `json:"id,omitempty"`
	Secret string `json:"secret"`
}

type Reply struct {
	ID    string `json:"id,omitempty"`
	State string `json:"state,omitempty"`
	Token string `json:"token,omitempty"`
}
