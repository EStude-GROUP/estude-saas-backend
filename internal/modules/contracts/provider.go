// Package contracts issues, renders and e-mails the online service contract that is
// created for every paid EStude order, and holds the public legal documents.
package contracts

import (
	"os"
	"strings"
)

// Version identifies the legal texts (terms, privacy, payment/refund policy and the
// contract template). Bump it whenever any wording changes; a buyer's acceptance and
// every issued contract record the version they were shown.
const Version = "2026-11-25"

// Party is one side of the contract.
type Party struct {
	Name           string `json:"name"`
	City           string `json:"city,omitempty"`
	Address        string `json:"address,omitempty"`
	TaxCode        string `json:"taxCode,omitempty"`
	Representative string `json:"representative,omitempty"`
	Title          string `json:"title,omitempty"`
	Phone          string `json:"phone,omitempty"`
	Email          string `json:"email,omitempty"`
	Bank           string `json:"bank,omitempty"`
}

// ProviderFromEnv reads the legal entity that sells the service. The values are
// deployment configuration, never code: the defaults are visible placeholders so an
// unconfigured deployment cannot silently issue contracts with invented company details.
func ProviderFromEnv() Party {
	get := func(key, fallback string) string {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value
		}
		return fallback
	}
	return Party{
		Name:           get("CONTRACT_PROVIDER_NAME", "Công ty TNHH Công nghệ EStude"),
		City:           get("CONTRACT_PROVIDER_CITY", ""),
		Address:        get("CONTRACT_PROVIDER_ADDRESS", "[ĐỊA CHỈ TRỤ SỞ]"),
		TaxCode:        get("CONTRACT_PROVIDER_TAX_CODE", "[MÃ SỐ THUẾ]"),
		Representative: get("CONTRACT_PROVIDER_REPRESENTATIVE", "[NGƯỜI ĐẠI DIỆN THEO PHÁP LUẬT]"),
		Title:          get("CONTRACT_PROVIDER_TITLE", "Giám đốc"),
		Phone:          get("CONTRACT_PROVIDER_PHONE", "[SỐ ĐIỆN THOẠI]"),
		Email:          get("CONTRACT_PROVIDER_EMAIL", "[EMAIL HỖ TRỢ]"),
		Bank:           get("CONTRACT_PROVIDER_BANK", ""),
	}
}

// Configured reports whether the placeholders were replaced.
func (p Party) Configured() bool {
	return !strings.Contains(p.Address, "[") && !strings.Contains(p.TaxCode, "[") && !strings.Contains(p.Representative, "[")
}
