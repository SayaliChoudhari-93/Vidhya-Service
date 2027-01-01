package config

import (
	"strings"
	"testing"
)

// prodEnv is a production configuration that passes validation; tests
// override one variable at a time.
func prodEnv(t *testing.T) {
	t.Helper()
	for k, v := range map[string]string{
		"APP_ENV":                    "production",
		"DB_HOST":                    "db.internal",
		"DB_SSLMODE":                 "require",
		"JWT_SECRET":                 "prod-jwt-secret-0123456789abcdefghijklmnop",
		"MFA_ENCRYPTION_KEY":         "prod-mfa-key-0123456789abcdefghijklmnopqrs",
		"PII_ENCRYPTION_KEY":         "prod-pii-key-0123456789abcdefghijklmnopqrs",
		"APP_SERVER_ALLOWED_ORIGINS": "https://app.vidhya.in",
		"SEED_ADMIN_ENABLED":         "false",
		"MAIL_DRIVER":                "smtp",
		"SMTP_HOST":                  "email-smtp.ap-south-1.amazonaws.com",
		"MAIL_FROM":                  "Vidhya School ERP <no-reply@mail.vidhya.in>",
		"APP_MFA_REQUIRED_ROLES":     "",
	} {
		t.Setenv(k, v)
	}
}

func TestProductionBaselineIsValid(t *testing.T) {
	prodEnv(t)
	cfg, err := Read()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Mail.FromDomain(); got != "mail.vidhya.in" {
		t.Fatalf("FromDomain = %q", got)
	}
}

func TestMFAMandatoryForAdminPrincipalTeacherByDefault(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	t.Setenv("APP_MFA_REQUIRED_ROLES", "")
	cfg, err := Read()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(cfg.Security.MFARequiredRoles, ",") != "ADMIN,PRINCIPAL,TEACHER,ACCOUNTANT,STAFF" {
		t.Fatalf("default MFA roles = %v", cfg.Security.MFARequiredRoles)
	}
}

func TestMFARolesParsing(t *testing.T) {
	for in, want := range map[string]string{
		"":                                  "ADMIN,PRINCIPAL,TEACHER,ACCOUNTANT,STAFF",
		"none":                              "",
		" admin , principal,teacher,PARENT": "ADMIN,PRINCIPAL,TEACHER,PARENT,ACCOUNTANT,STAFF",
		"ADMIN,PRINCIPAL,TEACHER,ACCOUNTANT,admin": "ADMIN,PRINCIPAL,TEACHER,ACCOUNTANT,STAFF",
	} {
		if got := strings.Join(mfaRoles(in), ","); got != want {
			t.Errorf("mfaRoles(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestProductionRejects(t *testing.T) {
	cases := map[string][2]string{
		"teacher dropped from MFA": {"APP_MFA_REQUIRED_ROLES", "ADMIN,PRINCIPAL"},
		"MFA switched off":         {"APP_MFA_REQUIRED_ROLES", "none"},
		"unknown MFA role":         {"APP_MFA_REQUIRED_ROLES", "ADMIN,PRINCIPAL,TEACHER,JANITOR"},
		"MAIL_FROM missing":        {"MAIL_FROM", ""},
		"MAIL_FROM .local domain":  {"MAIL_FROM", "no-reply@vidhya.local"},
		"MAIL_FROM example.com":    {"MAIL_FROM", "Vidhya <no-reply@example.com>"},
		"MAIL_FROM not an address": {"MAIL_FROM", "vidhya school"},
		"MAIL_FROM single-label":   {"MAIL_FROM", "no-reply@intranet"},
		"log mail driver":          {"MAIL_DRIVER", "log"},
		"PII key missing":          {"PII_ENCRYPTION_KEY", ""},
		"PII key short":            {"PII_ENCRYPTION_KEY", "short"},
		"PII key equals MFA key":   {"PII_ENCRYPTION_KEY", "prod-mfa-key-0123456789abcdefghijklmnopqrs"},
		"PII key equals JWT":       {"PII_ENCRYPTION_KEY", "prod-jwt-secret-0123456789abcdefghijklmnop"},
		"sessions kept on restart": {"AUTH_END_SESSIONS_ON_START", "false"},
	}
	for name, kv := range cases {
		t.Run(name, func(t *testing.T) {
			prodEnv(t)
			t.Setenv(kv[0], kv[1])
			if _, err := Read(); err == nil {
				t.Fatalf("expected production config with %s=%q to be rejected", kv[0], kv[1])
			}
		})
	}
}

func TestLocalAllowsOptOutAndRejectsBadValues(t *testing.T) {
	t.Setenv("APP_ENV", "local")
	t.Setenv("APP_MFA_REQUIRED_ROLES", "none")
	if _, err := Read(); err != nil {
		t.Fatalf("local opt-out should be allowed: %v", err)
	}
	t.Setenv("APP_MFA_REQUIRED_ROLES", "SUPERUSER")
	if _, err := Read(); err == nil {
		t.Fatal("unknown role must be rejected in every environment")
	}
	t.Setenv("APP_MFA_REQUIRED_ROLES", "")
	t.Setenv("MAIL_FROM", "not an email")
	if _, err := Read(); err == nil {
		t.Fatal("invalid MAIL_FROM must be rejected in every environment")
	}
}

func TestLogFormat(t *testing.T) {
	t.Setenv("APP_ENV", "test")
	t.Setenv("LOG_FORMAT", " json ")
	cfg, err := Read()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Log.Format != "JSON" {
		t.Fatalf("Format = %q", cfg.Log.Format)
	}
	t.Setenv("LOG_FORMAT", "yaml")
	if _, err := Read(); err == nil || !strings.Contains(err.Error(), "LOG_FORMAT") {
		t.Fatalf("want a LOG_FORMAT error, got %v", err)
	}
}

// Session limits hold in every environment, local included.
func TestSessionLimits(t *testing.T) {
	t.Setenv("APP_ENV", "local")
	cfg, err := Read()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Security.SessionIdleTimeout.Hours() != 1 || cfg.Security.SessionMaxLifetime.Hours() != 12 ||
		cfg.JWT.AccessTokenDuration.Minutes() != 15 || !cfg.Security.EndSessionsOnStart {
		t.Fatalf("defaults: idle=%s max=%s access=%s endOnStart=%v", cfg.Security.SessionIdleTimeout,
			cfg.Security.SessionMaxLifetime, cfg.JWT.AccessTokenDuration, cfg.Security.EndSessionsOnStart)
	}
	for name, kv := range map[string][2]string{
		"idle over an hour":    {"AUTH_SESSION_IDLE_TIMEOUT", "61m"},
		"idle too short":       {"AUTH_SESSION_IDLE_TIMEOUT", "1m"},
		"hard end before idle": {"AUTH_SESSION_MAX_LIFETIME", "30m"},
		"hard end over a day":  {"AUTH_SESSION_MAX_LIFETIME", "25h"},
		"access token over 1h": {"JWT_ACCESS_TOKEN_DURATION", "2h"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("APP_ENV", "local")
			t.Setenv(kv[0], kv[1])
			if _, err := Read(); err == nil || !strings.Contains(err.Error(), kv[0]) {
				t.Fatalf("expected %s=%q to be refused, got %v", kv[0], kv[1], err)
			}
		})
	}
}

// The company's UPI ID for Premium Pro fees must look like one, in every
// environment; a production deployment may leave it empty (not set up).
func TestProUPIID(t *testing.T) {
	prodEnv(t)
	for _, bad := range []string{"not-a-upi", "a@", "@okhdfc", "x y@okhdfc", "https://pay.example/x"} {
		t.Setenv("LEARNING_PRO_UPI_ID", bad)
		if _, err := Read(); err == nil || !strings.Contains(err.Error(), "LEARNING_PRO_UPI_ID") {
			t.Fatalf("%q: want a LEARNING_PRO_UPI_ID error, got %v", bad, err)
		}
	}
	t.Setenv("LEARNING_PRO_UPI_ID", " vidhyalearning@okhdfc ")
	t.Setenv("LEARNING_PRO_PAYEE_NAME", "Vidhya Learning")
	cfg, err := Read()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.ProUPIID != "vidhyalearning@okhdfc" || cfg.Server.ProPayeeName != "Vidhya Learning" {
		t.Fatalf("got %q %q", cfg.Server.ProUPIID, cfg.Server.ProPayeeName)
	}
	t.Setenv("LEARNING_PRO_PAYEE_NAME", strings.Repeat("x", 61))
	if _, err := Read(); err == nil {
		t.Fatal("a payee name over 60 characters must be rejected")
	}
	t.Setenv("LEARNING_PRO_UPI_ID", "")
	t.Setenv("LEARNING_PRO_PAYEE_NAME", "")
	if _, err := Read(); err != nil {
		t.Fatalf("empty (not set up) must be allowed: %v", err)
	}
}
