package config

import (
	"fmt"
	"os"
	"time"
	_ "time/tzdata" // time zones without relying on the host's tz database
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
	// Timed reminders. Dates ("starts tomorrow") and quiet hours are judged in ReminderTZ.
	ReminderTZ *time.Location
	// Lets an external cron run reminders via POST /v1/internal/reminders. Empty disables that route.
	CronSecret string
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
		ReminderTZ:       mustLoadTZ(getOptEnv("REMINDER_TZ", "Asia/Kathmandu")),
		CronSecret:       getOptEnv("CRON_SECRET", ""),
	}
}

func mustLoadTZ(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(fmt.Sprintf("REMINDER_TZ %q: %v", name, err))
	}
	return loc
}
