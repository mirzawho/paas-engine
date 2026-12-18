package networkconfig

import (
	"errors"
	"regexp"
)

const (
	HTTP  = "http"
	HTTPS = "traefik-https"
)

type Settings struct {
	Mode, HTTPEntrypoint, HTTPSEntrypoint, CertificateResolver string
}

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,62}$`)

func Normalize(s Settings) (Settings, error) {
	if s.Mode == "" {
		s.Mode = HTTP
	}
	if s.HTTPEntrypoint == "" {
		s.HTTPEntrypoint = "web"
	}
	if s.HTTPSEntrypoint == "" {
		s.HTTPSEntrypoint = "websecure"
	}
	if s.CertificateResolver == "" {
		s.CertificateResolver = "letsencrypt"
	}
	if (s.Mode != HTTP && s.Mode != HTTPS) || !identifier.MatchString(s.HTTPEntrypoint) || !identifier.MatchString(s.HTTPSEntrypoint) || !identifier.MatchString(s.CertificateResolver) || s.HTTPEntrypoint == s.HTTPSEntrypoint {
		return Settings{}, errors.New("invalid network settings")
	}
	if s.Mode == HTTP && (s.HTTPEntrypoint != "web" || s.HTTPSEntrypoint != "websecure" || s.CertificateResolver != "letsencrypt") {
		return Settings{}, errors.New("HTTP mode requires default Traefik settings")
	}
	return s, nil
}
