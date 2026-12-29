package config

import (
	"fmt"
	"os"
)

type envConfig struct {
	Port             string
	PostgresqlUrl    string
	JWTSecret        string
	NominatimContact string // contact email for the geocoder User-Agent; empty disables geocoding
	GoogleClientID   string // OAuth client ID; audience ID tokens are validated against. Empty disables Google sign-in.
	// Web push (VAPID). Generate a pair once and keep it: changing it orphans every saved subscription.
	// Any of the three empty disables push.
	VAPIDPublicKey  string
	VAPIDPrivateKey string
	VAPIDSubject    string // "mailto:..." or an https URL the push services can reach the operator at
}

// PushEnabled reports whether web push is configured.
func (e envConfig) PushEnabled() bool {
	return e.VAPIDPublicKey != "" && e.VAPIDPrivateKey != "" && e.VAPIDSubject != ""
}

var Env envConfig

// getEnv returns the env var or panics if unset (required config).
func getEnv(name string) string {
	v, ok := os.LookupEnv(name)
	if !ok {
		panic(fmt.Sprintf("%s must be set", name))
	}
	return v
}

// getOptEnv returns the env var or def if unset (optional config).
func getOptEnv(name, def string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	return def
}

// InitConfig loads config from environment variables.
func InitConfig() {
	Env = envConfig{
		Port:             getOptEnv("PORT", "8080"),
		PostgresqlUrl:    getEnv("POSTGRESQL_URL"),
		JWTSecret:        getEnv("JWT_SECRET"),
		NominatimContact: getOptEnv("NOMINATIM_CONTACT", ""),
		GoogleClientID:   getOptEnv("GOOGLE_CLIENT_ID", ""),
		VAPIDPublicKey:   getOptEnv("VAPID_PUBLIC_KEY", ""),
		VAPIDPrivateKey:  getOptEnv("VAPID_PRIVATE_KEY", ""),
		VAPIDSubject:     getOptEnv("VAPID_SUBJECT", ""),
	}
}
