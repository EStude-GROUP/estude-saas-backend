package adapters

import (
	"errors"
	"github.com/EStude-IUH/estude-backend/internal/platform/mailer"
	"github.com/EStude-IUH/estude-backend/internal/platform/storage"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"os"
	"strings"
)

func Load(store *tenancy.Store, production bool) (*storage.Service, *mailer.Service, error) {
	var files *storage.Service
	var mail *mailer.Service
	if endpoint := os.Getenv("STORAGE_ENDPOINT"); endpoint != "" {
		public := os.Getenv("STORAGE_PUBLIC_ENDPOINT")
		if production && (!strings.HasPrefix(endpoint, "https://") || !strings.HasPrefix(public, "https://")) {
			return nil, nil, errors.New("production storage endpoints require HTTPS")
		}
		backend, err := storage.NewS3(endpoint, public, os.Getenv("STORAGE_BUCKET"), os.Getenv("STORAGE_REGION"), os.Getenv("STORAGE_ACCESS_KEY"), os.Getenv("STORAGE_SECRET_KEY"))
		if err != nil {
			return nil, nil, err
		}
		files = &storage.Service{Store: store, Backend: backend}
	}
	if address := os.Getenv("SMTP_ADDRESS"); address != "" {
		host := os.Getenv("SMTP_HOST")
		if host == "" || os.Getenv("SMTP_FROM") == "" {
			return nil, nil, errors.New("SMTP_HOST and SMTP_FROM are required")
		}
		tls := production || os.Getenv("SMTP_REQUIRE_TLS") == "true"
		sender := &mailer.SMTP{Address: address, Host: host, Username: os.Getenv("SMTP_USERNAME"), Password: os.Getenv("SMTP_PASSWORD"), From: os.Getenv("SMTP_FROM"), RequireTLS: tls}
		var err error
		mail, err = mailer.New(store, sender, os.Getenv("MAIL_ENCRYPTION_KEY"))
		if err != nil {
			return nil, nil, err
		}
	}
	if production && (files == nil || mail == nil) {
		return nil, nil, errors.New("production requires configured private storage and SMTP adapters")
	}
	return files, mail, nil
}
