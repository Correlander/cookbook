package main

import (
	"database/sql"
	"errors"
	"net"
	"net/http"
	"net/mail"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type config struct {
	address            string
	database           string
	mediaDir           string
	trashRetentionDays int
	trustedProxies     []*net.IPNet
	// followClient reads followed cookbooks on other sites. Tests replace it.
	followClient *http.Client
	// importClient reads recipe pages on other websites. Tests replace it.
	importClient *http.Client
}

func provisionAdministrator(db *sql.DB) error {
	email := strings.ToLower(strings.TrimSpace(os.Getenv("COOKBOOK_ADMIN_EMAIL")))
	if email == "" {
		return nil
	}
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email {
		return errors.New("COOKBOOK_ADMIN_EMAIL must be a valid email address")
	}
	var users int
	if err := db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&users); err != nil {
		return errors.New("could not check administrator bootstrap state")
	}
	if users != 0 {
		return nil
	}
	uid := newID()
	name := strings.TrimSpace(os.Getenv("COOKBOOK_ADMIN_NAME"))
	if name == "" {
		name = strings.Split(email, "@")[0]
	}
	if _, err := db.Exec(`INSERT INTO users(id,email,display_name,is_admin,created_at) VALUES(?,?,?,1,?)`, uid, email, name, timestamp()); err != nil {
		return errors.New("could not create bootstrap administrator")
	}
	return nil
}

func configureRegistrationPolicy(db *sql.DB) error {
	policy := strings.TrimSpace(os.Getenv("COOKBOOK_REGISTRATION"))
	if policy != "" && policy != "open" && policy != "invite_only" && policy != "disabled" {
		return errors.New("COOKBOOK_REGISTRATION must be open, invite_only, or disabled")
	}
	var configured int
	if err := db.QueryRow(`SELECT registration_policy_configured FROM instance_settings WHERE id=1`).Scan(&configured); err != nil {
		return errors.New("could not read COOKBOOK_REGISTRATION state")
	}
	if configured == 1 {
		return nil
	}
	if _, err := db.Exec(`UPDATE instance_settings SET registration_policy=CASE WHEN ?='' THEN registration_policy ELSE ? END,registration_policy_configured=1 WHERE id=1`, policy, policy); err != nil {
		return errors.New("could not apply COOKBOOK_REGISTRATION")
	}
	return nil
}

func loadConfig() (config, error) {
	address := strings.TrimSpace(os.Getenv("COOKBOOK_ADDR"))
	if address == "" {
		address = "127.0.0.1:8000"
	}
	if !strings.Contains(address, ":") {
		return config{}, errors.New("COOKBOOK_ADDR must be a host:port address")
	}
	database := strings.TrimSpace(os.Getenv("COOKBOOK_DATABASE"))
	if database == "" {
		database = "cookbook.db"
	}
	mediaDir := strings.TrimSpace(os.Getenv("COOKBOOK_MEDIA_DIR"))
	if mediaDir == "" {
		mediaDir = filepath.Join(filepath.Dir(database), "media")
	}
	retentionDays := 30
	if raw := strings.TrimSpace(os.Getenv("COOKBOOK_TRASH_RETENTION_DAYS")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 || parsed > 3650 {
			return config{}, errors.New("COOKBOOK_TRASH_RETENTION_DAYS must be between 0 and 3650")
		}
		retentionDays = parsed
	}
	var trustedProxies []*net.IPNet
	if raw := strings.TrimSpace(os.Getenv("COOKBOOK_TRUSTED_PROXIES")); raw != "" {
		for _, entry := range strings.Split(raw, ",") {
			_, network, err := net.ParseCIDR(strings.TrimSpace(entry))
			if err != nil {
				return config{}, errors.New("COOKBOOK_TRUSTED_PROXIES must be comma-separated IP CIDRs")
			}
			trustedProxies = append(trustedProxies, network)
		}
	}
	return config{address: address, database: database, mediaDir: mediaDir, trashRetentionDays: retentionDays, trustedProxies: trustedProxies}, nil
}
