package config

import "os"

type BusinessInfo struct {
	Name          string
	Tagline       string
	Phone         string
	Email         string
	Address       string
	Area          string
	BankName      string
	AccountHolder string
	AccountType   string
	AccountNumber string
	BranchCode    string
	SwiftBic      string
	VATPercentage float64
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

var Business = BusinessInfo{
	Name:          "PP Electrical & Maintenance",
	Tagline:       "Electrical • Automation • Solar • Industrial",
	Phone:         envOr("BUSINESS_PHONE", "082 610 1136"),
	Email:         envOr("BUSINESS_EMAIL", "pedrieelectrical@gmail.com"),
	Address:       envOr("BUSINESS_ADDRESS", "Nigel, Gauteng, South Africa"),
	Area:          envOr("BUSINESS_AREA", "Nigel, Gauteng • South Africa"),
	BankName:      envOr("BANK_NAME", "Capitec"),
	AccountHolder: envOr("BANK_ACCOUNT_HOLDER", "PP Electrical & Maintenance"),
	AccountType:   envOr("BANK_ACCOUNT_TYPE", "Main Account"),
	AccountNumber: envOr("BANK_ACCOUNT_NUMBER", "Configured via BANK_ACCOUNT_NUMBER"),
	BranchCode:    envOr("BANK_BRANCH_CODE", "470010"),
	SwiftBic:      envOr("BANK_SWIFT_BIC", "Configured via BANK_SWIFT_BIC"),
	VATPercentage: 15.0,
}
