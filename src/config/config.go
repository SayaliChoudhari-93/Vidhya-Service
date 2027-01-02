// Package config loads Vidhya Service configuration from environment variables.
//
// Local development values are provided via devops/local/.env (loaded by
// docker-compose). In AWS, the same environment variable names are injected
// by the ECS task definition (see aws.cfn.app.yml), sourced from SSM
// Parameter Store / Secrets Manager.
package config

import (
	"fmt"
	"net/mail"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Configuration is the singleton application configuration object.
type Configuration struct {
	// Env is the deployment environment: "local", "dev", "staging" or
	// "production". Anything other than "local"/"test" is treated as a real
	// environment and triggers strict secret validation (see validate()).
	Env      string
	Server   ServerConfig
	Database DatabaseConfig
	JWT      JWTConfig
	Redis    RedisConfig
	Kafka    KafkaConfig
	Log      LogConfig
	Seed     SeedConfig
	Security SecurityConfig
	Mail     MailConfig
}

// SecurityConfig groups authentication-hardening knobs.
type SecurityConfig struct {
	// MFAEncryptionKey encrypts TOTP secrets at rest (AES-256-GCM). Must be
	// at least 32 characters in real environments.
	MFAEncryptionKey string
	// PIIEncryptionKey encrypts sensitive student fields at rest (Aadhaar,
	// category, medical details) and keys the Aadhaar duplicate check.
	// At least 32 characters and different from the JWT and MFA keys in
	// real environments. Losing it makes those fields unreadable.
	PIIEncryptionKey string
	// MFARequiredRoles forces these roles to enrol in two-factor sign-in
	// before they can use any API other than /auth/me and /auth/mfa/*.
	// Defaults to MandatoryMFARoles; production cannot drop any of them.
	MFARequiredRoles []string
	// MaxFailedLogins locks an account after this many consecutive bad
	// passwords; LockoutDuration is how long the lock lasts.
	MaxFailedLogins int
	LockoutDuration time.Duration
	// AuthRateLimitPerMinute caps login/reset/MFA attempts per client IP.
	AuthRateLimitPerMinute int
	// MetricsToken, when set, allows scraping /metrics with
	// "Authorization: Bearer <token>" instead of an ADMIN JWT.
	MetricsToken string
	// InviteTokenTTL is how long a "set your password" link stays valid.
	InviteTokenTTL time.Duration
	// SessionIdleTimeout is how long a session lasts without the user
	// choosing to continue it (at most 1h). Background calls do not extend it.
	SessionIdleTimeout time.Duration
	// SessionMaxLifetime ends every session this long after sign-in, even
	// if the user keeps continuing it.
	SessionMaxLifetime time.Duration
	// EndSessionsOnStart signs everyone out when the API starts (a restart
	// or a new deploy). Required outside local and test.
	EndSessionsOnStart bool
	// PublicAppURL is the frontend base URL used in email links.
	PublicAppURL string
}

// MailConfig configures outbound email delivery (see platform/notify).
type MailConfig struct {
	// Driver is "log" (default: write emails to the log, for local dev) or
	// "smtp" (deliver through SMTPHost).
	Driver       string
	SMTPHost     string
	SMTPPort     int
	SMTPUsername string
	SMTPPassword string
	// From is the sender of every email, e.g.
	// "Vidhya School ERP <no-reply@mail.yourschoolerp.in>". Its domain must
	// have SPF, DKIM and DMARC set up (docs/operations/email-domain.md).
	From string
	// DispatchInterval is how often the outbox dispatcher polls for mail.
	DispatchInterval time.Duration
	MaxAttempts      int
}

// IsProduction reports whether strict production rules apply.
func (c *Configuration) IsProduction() bool {
	switch strings.ToLower(c.Env) {
	case "local", "test", "":
		return false
	default:
		return true
	}
}

// ServerConfig controls the HTTP server.
type ServerConfig struct {
	Address           string // e.g. ":8080"
	URLPrefix         string // e.g. "/vidhyaservice"
	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	AllowedOrigins    []string // for CORS, so the UI dev team can call the API from localhost
	MaxBodyBytes      int64
	IdempotencyTTL    time.Duration
	// TrustProxyHeaders makes the service read the client IP from the
	// right-most X-Forwarded-For entry (set true only behind the ALB).
	TrustProxyHeaders bool
	// RateLimitPerMinute caps requests per client IP per route (0 = off).
	RateLimitPerMinute int
	// MediaDir holds uploaded lesson videos and syllabus PDFs (a Docker
	// volume on a server). MaxVideoMB caps one video upload.
	MediaDir   string
	MaxVideoMB int
	// MediaS3URL switches file storage to S3 ("s3://bucket/prefix" or
	// "https://bucket.s3.ap-south-1.amazonaws.com/prefix"). Empty: files
	// stay in MediaDir. Credentials come from the server's IAM role.
	MediaS3URL      string
	MediaS3Region   string
	MediaS3Endpoint string // S3-compatible stores only (MinIO); empty for AWS
	// PaymentGateway takes Premium Pro fees online: "" (off: the student
	// pays ProUPIID and gives the reference) or "demo" (a test payment that
	// moves no money; refused outside local and test). A real gateway
	// comes later.
	PaymentGateway string
	// ProUPIID is the company's UPI ID that Premium Pro fees are paid to
	// (LEARNING_PRO_UPI_ID, e.g. "company@okhdfc"); ProPayeeName the name
	// shown with it. Empty: Premium Pro cannot be paid yet (demo aside).
	ProUPIID     string
	ProPayeeName string
}

// upiIDPattern is a UPI ID: name@bank.
var upiIDPattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{2,256}@[a-zA-Z]{2,64}$`)

// DatabaseConfig configures the Postgres connection (works for local Postgres
// today, and for AWS Aurora PostgreSQL once DB_HOST/DB_* are pointed at it).
type DatabaseConfig struct {
	Host               string
	Port               int
	User               string
	Password           string
	DBName             string
	SSLMode            string
	MaxOpenConnections int
	MaxIdleConnections int
}

// JWTConfig configures locally issued access/refresh tokens.
type JWTConfig struct {
	Secret              string
	AccessTokenDuration time.Duration
	Issuer              string
}

// RedisConfig configures the optional cache connection. Not required for the
// service to start locally; kept ready for future use (sessions, caching).
type RedisConfig struct {
	Enabled  bool
	Address  string
	Password string
	DB       int
}

// KafkaConfig configures the optional messaging connection. Not required for
// the service to start locally; kept ready for future async integrations
// (e.g. notifications, cross-service events).
type KafkaConfig struct {
	Enabled bool
	Brokers []string
}

// LogConfig configures structured logging.
type LogConfig struct {
	Level  string // DEBUG, INFO, WARN, ERROR
	Format string // TEXT or JSON
}

// SeedConfig controls whether/how the service seeds a first admin user so
// that a brand-new local database is immediately usable via the API.
type SeedConfig struct {
	Enabled       bool
	AdminEmail    string
	AdminPassword string
	AdminPhone    string
}

// Read loads configuration from environment variables, applying sensible
// local-development defaults so the service can run with a minimal .env.
func Read() (*Configuration, error) {
	cfg := &Configuration{
		Env: getEnv("APP_ENV", "local"),
		Server: ServerConfig{
			Address:            getEnv("APP_SERVER_ADDRESS", ":8080"),
			URLPrefix:          getEnv("APP_SERVER_URL_PREFIX", "/vidhyaservice"),
			ReadHeaderTimeout:  getEnvDuration("APP_SERVER_READ_HEADER_TIMEOUT", 5*time.Second),
			ReadTimeout:        getEnvDuration("APP_SERVER_READ_TIMEOUT", 10*time.Second),
			WriteTimeout:       getEnvDuration("APP_SERVER_WRITE_TIMEOUT", 15*time.Second),
			IdleTimeout:        getEnvDuration("APP_SERVER_IDLE_TIMEOUT", 60*time.Second),
			AllowedOrigins:     getEnvList("APP_SERVER_ALLOWED_ORIGINS", []string{"http://localhost:3000", "http://localhost:5173"}),
			MaxBodyBytes:       int64(getEnvInt("APP_SERVER_MAX_BODY_BYTES", 1<<20)),
			TrustProxyHeaders:  getEnvBool("APP_TRUST_PROXY_HEADERS", false),
			RateLimitPerMinute: getEnvInt("APP_RATE_LIMIT_PER_MINUTE", 300),
			IdempotencyTTL:     getEnvDuration("APP_IDEMPOTENCY_TTL", 24*time.Hour),
			MediaDir:           getEnv("MEDIA_DIR", "./data/media"),
			MaxVideoMB:         getEnvInt("LEARNING_MAX_VIDEO_MB", 500),
			MediaS3URL:         getEnv("MEDIA_S3_URL", ""),
			MediaS3Region:      getEnv("MEDIA_S3_REGION", "ap-south-1"),
			MediaS3Endpoint:    getEnv("MEDIA_S3_ENDPOINT", ""),
			PaymentGateway:     strings.ToLower(strings.TrimSpace(getEnv("LEARNING_PAYMENT_GATEWAY", ""))),
			ProUPIID:           strings.TrimSpace(getEnv("LEARNING_PRO_UPI_ID", "")),
			ProPayeeName:       strings.TrimSpace(getEnv("LEARNING_PRO_PAYEE_NAME", "")),
		},
		Database: DatabaseConfig{
			Host:               getEnv("DB_HOST", "localhost"),
			Port:               getEnvInt("DB_PORT", 5432),
			User:               getEnv("DB_USER", "appuser"),
			Password:           getEnv("DB_PASS", "appuser"),
			DBName:             getEnv("DB_NAME", "vidhyadb"),
			SSLMode:            getEnv("DB_SSLMODE", "disable"),
			MaxOpenConnections: getEnvInt("DB_MAX_OPEN_CONNECTIONS", 25),
			MaxIdleConnections: getEnvInt("DB_MAX_IDLE_CONNECTIONS", 10),
		},
		JWT: JWTConfig{
			Secret:              getEnv("JWT_SECRET", "please-change-this-secret-in-every-environment"),
			AccessTokenDuration: getEnvDuration("JWT_ACCESS_TOKEN_DURATION", 15*time.Minute),
			Issuer:              getEnv("JWT_ISSUER", "vidhya-service"),
		},
		Redis: RedisConfig{
			Enabled:  getEnvBool("REDIS_ENABLED", false),
			Address:  getEnv("REDIS_ADDRESS", "localhost:6379"),
			Password: getEnv("REDIS_PASSWORD", ""),
			DB:       getEnvInt("REDIS_DB", 0),
		},
		Kafka: KafkaConfig{
			Enabled: getEnvBool("KAFKA_ENABLED", false),
			Brokers: getEnvList("KAFKA_BROKERS", []string{"localhost:9092"}),
		},
		Log: LogConfig{
			Level:  getEnv("LOG_LEVEL", "INFO"),
			Format: strings.ToUpper(strings.TrimSpace(getEnv("LOG_FORMAT", "TEXT"))),
		},
		Seed: SeedConfig{
			Enabled:       getEnvBool("SEED_ADMIN_ENABLED", true),
			AdminEmail:    getEnv("SEED_ADMIN_EMAIL", "admin@vidhya.local"),
			AdminPassword: getEnv("SEED_ADMIN_PASSWORD", defaultSeedPassword),
			AdminPhone:    getEnv("SEED_ADMIN_PHONE", "+10000000000"),
		},
		Security: SecurityConfig{
			MFAEncryptionKey:       getEnv("MFA_ENCRYPTION_KEY", ""),
			PIIEncryptionKey:       getEnv("PII_ENCRYPTION_KEY", ""),
			MFARequiredRoles:       mfaRoles(os.Getenv("APP_MFA_REQUIRED_ROLES")),
			MaxFailedLogins:        getEnvInt("AUTH_MAX_FAILED_LOGINS", 5),
			LockoutDuration:        getEnvDuration("AUTH_LOCKOUT_DURATION", 15*time.Minute),
			AuthRateLimitPerMinute: getEnvInt("AUTH_RATE_LIMIT_PER_MINUTE", 20),
			MetricsToken:           getEnv("METRICS_TOKEN", ""),
			InviteTokenTTL:         getEnvDuration("AUTH_INVITE_TOKEN_TTL", 72*time.Hour),
			SessionIdleTimeout:     getEnvDuration("AUTH_SESSION_IDLE_TIMEOUT", time.Hour),
			SessionMaxLifetime:     getEnvDuration("AUTH_SESSION_MAX_LIFETIME", 12*time.Hour),
			EndSessionsOnStart:     getEnvBool("AUTH_END_SESSIONS_ON_START", true),
			PublicAppURL:           strings.TrimRight(getEnv("APP_PUBLIC_URL", "http://localhost:3000"), "/"),
		},
		Mail: MailConfig{
			Driver:           strings.ToLower(getEnv("MAIL_DRIVER", "log")),
			SMTPHost:         getEnv("SMTP_HOST", ""),
			SMTPPort:         getEnvInt("SMTP_PORT", 587),
			SMTPUsername:     getEnv("SMTP_USERNAME", ""),
			SMTPPassword:     getEnv("SMTP_PASSWORD", ""),
			From:             getEnv("MAIL_FROM", "Vidhya <no-reply@vidhya.local>"),
			DispatchInterval: getEnvDuration("MAIL_DISPATCH_INTERVAL", 10*time.Second),
			MaxAttempts:      getEnvInt("MAIL_MAX_ATTEMPTS", 5),
		},
	}
	if cfg.Security.MFAEncryptionKey == "" && !cfg.IsProduction() {
		// Local/test convenience only; validate() refuses this in real envs.
		cfg.Security.MFAEncryptionKey = "local-dev-mfa-key-change-me-0123456789"
	}
	if cfg.Security.PIIEncryptionKey == "" && !cfg.IsProduction() {
		cfg.Security.PIIEncryptionKey = "local-dev-pii-key-change-me-0123456789"
	}

	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("config.Read: %w", err)
	}

	return cfg, nil
}

// defaultJWTSecret is the placeholder shipped in .env.example. It must never
// be accepted outside local development.
const defaultJWTSecret = "please-change-this-secret-in-every-environment"

// defaultSeedPassword is the local-only seed admin password (meets policy).
const defaultSeedPassword = "Vidhya@Local1"

// MandatoryMFARoles must use two-factor sign-in. This is the default for
// APP_MFA_REQUIRED_ROLES, and production refuses to start if any of them is
// left out. STUDENT and PARENT may be added; they can always opt in.
var MandatoryMFARoles = []string{"ADMIN", "PRINCIPAL", "TEACHER"}

var knownRoles = map[string]bool{"ADMIN": true, "PRINCIPAL": true, "TEACHER": true, "STUDENT": true, "PARENT": true, "ACCOUNTANT": true, "STAFF": true}

// AlwaysMFARoles always use two-factor sign-in, whatever
// APP_MFA_REQUIRED_ROLES lists (except "none" in local/test): roles that
// handle money (ACCOUNTANT) or hold delegated access to children's data
// through a custom role (STAFF). They are added to the list so existing
// settings keep working.
var AlwaysMFARoles = []string{"ACCOUNTANT", "STAFF"}

// mfaRoles parses APP_MFA_REQUIRED_ROLES. Unset means MandatoryMFARoles;
// "none" switches mandatory MFA off (accepted only in local/test).
func mfaRoles(v string) []string {
	v = strings.TrimSpace(v)
	if strings.EqualFold(v, "none") {
		return []string{}
	}
	var out []string
	if v == "" {
		out = append(out, MandatoryMFARoles...)
	}
	seen := map[string]bool{}
	for _, p := range strings.Split(v, ",") {
		if p = strings.ToUpper(strings.TrimSpace(p)); p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, r := range out {
		seen[r] = true
	}
	for _, r := range AlwaysMFARoles {
		if !seen[r] {
			out = append(out, r)
		}
	}
	return out
}

// reservedMailDomains can never deliver real mail.
var reservedMailDomains = []string{"localhost", ".local", ".localhost", ".test", ".example", ".invalid", "example.com", "example.org", "example.net"}

// FromAddress returns the bare sender address of MAIL_FROM.
func (m MailConfig) FromAddress() (*mail.Address, error) {
	a, err := mail.ParseAddress(m.From)
	if err != nil {
		return nil, fmt.Errorf("MAIL_FROM %q is not a valid email address: %w", m.From, err)
	}
	return a, nil
}

// FromDomain returns the domain emails are sent from (the part after @).
func (m MailConfig) FromDomain() string {
	a, err := m.FromAddress()
	if err != nil {
		return ""
	}
	return strings.ToLower(a.Address[strings.LastIndex(a.Address, "@")+1:])
}

func isReservedDomain(d string) bool {
	for _, r := range reservedMailDomains {
		if d == strings.TrimPrefix(r, ".") || (strings.HasPrefix(r, ".") && strings.HasSuffix(d, r)) || d == r {
			return true
		}
	}
	return !strings.Contains(d, ".")
}

func (c *Configuration) validate() error {
	if c.Database.Host == "" {
		return fmt.Errorf("DB_HOST is required")
	}
	if c.JWT.Secret == "" {
		return fmt.Errorf("JWT_SECRET is required")
	}
	if c.Security.MaxFailedLogins <= 0 {
		return fmt.Errorf("AUTH_MAX_FAILED_LOGINS must be positive")
	}
	// Session limits hold in every environment: at most an hour without the
	// user choosing to continue, and a hard end to any session.
	if c.Security.SessionIdleTimeout < 5*time.Minute || c.Security.SessionIdleTimeout > time.Hour {
		return fmt.Errorf("AUTH_SESSION_IDLE_TIMEOUT must be between 5m and 1h")
	}
	if c.Security.SessionMaxLifetime < c.Security.SessionIdleTimeout || c.Security.SessionMaxLifetime > 24*time.Hour {
		return fmt.Errorf("AUTH_SESSION_MAX_LIFETIME must be between AUTH_SESSION_IDLE_TIMEOUT and 24h")
	}
	if c.JWT.AccessTokenDuration <= 0 || c.JWT.AccessTokenDuration > time.Hour {
		return fmt.Errorf("JWT_ACCESS_TOKEN_DURATION must be more than 0 and at most 1h")
	}
	if c.Mail.Driver != "log" && c.Mail.Driver != "smtp" {
		return fmt.Errorf("MAIL_DRIVER must be 'log' or 'smtp'")
	}
	if c.Log.Format != "TEXT" && c.Log.Format != "JSON" {
		return fmt.Errorf("LOG_FORMAT must be TEXT or JSON")
	}
	if c.Server.PaymentGateway != "" && c.Server.PaymentGateway != "demo" {
		return fmt.Errorf("LEARNING_PAYMENT_GATEWAY must be empty (pay by UPI and give the reference) or demo")
	}
	if c.Server.ProUPIID != "" && !upiIDPattern.MatchString(c.Server.ProUPIID) {
		return fmt.Errorf("LEARNING_PRO_UPI_ID must be a UPI ID such as company@okhdfc")
	}
	if len([]rune(c.Server.ProPayeeName)) > 60 {
		return fmt.Errorf("LEARNING_PRO_PAYEE_NAME must be at most 60 characters")
	}
	if _, err := c.Mail.FromAddress(); err != nil {
		return err
	}
	for _, r := range c.Security.MFARequiredRoles {
		if !knownRoles[r] {
			return fmt.Errorf("APP_MFA_REQUIRED_ROLES: unknown role %q (use ADMIN, PRINCIPAL, TEACHER, ACCOUNTANT, STAFF, STUDENT, PARENT or 'none')", r)
		}
	}
	if !c.IsProduction() {
		return nil
	}

	// ---- strict checks for every real (non-local) environment ----
	var problems []string
	if c.Server.PaymentGateway == "demo" {
		problems = append(problems, "LEARNING_PAYMENT_GATEWAY=demo takes no money and is for local and test only")
	}
	if c.JWT.Secret == defaultJWTSecret || len(c.JWT.Secret) < 32 {
		problems = append(problems, "JWT_SECRET must be a random value of at least 32 characters")
	}
	if len(c.Security.MFAEncryptionKey) < 32 {
		problems = append(problems, "MFA_ENCRYPTION_KEY must be at least 32 characters")
	}
	if c.Security.MFAEncryptionKey == c.JWT.Secret {
		problems = append(problems, "MFA_ENCRYPTION_KEY must differ from JWT_SECRET")
	}
	if len(c.Security.PIIEncryptionKey) < 32 {
		problems = append(problems, "PII_ENCRYPTION_KEY must be at least 32 characters")
	}
	if c.Security.PIIEncryptionKey == c.JWT.Secret || c.Security.PIIEncryptionKey == c.Security.MFAEncryptionKey {
		problems = append(problems, "PII_ENCRYPTION_KEY must differ from JWT_SECRET and MFA_ENCRYPTION_KEY")
	}
	for _, o := range c.Server.AllowedOrigins {
		if o == "*" {
			problems = append(problems, "APP_SERVER_ALLOWED_ORIGINS must list explicit origins (no '*')")
		}
	}
	if c.Database.SSLMode == "disable" {
		problems = append(problems, "DB_SSLMODE must not be 'disable'")
	}
	if c.Seed.Enabled && c.Seed.AdminPassword == defaultSeedPassword {
		problems = append(problems, "SEED_ADMIN_PASSWORD must be changed from the default (or set SEED_ADMIN_ENABLED=false)")
	}
	if c.Mail.Driver != "smtp" || c.Mail.SMTPHost == "" {
		problems = append(problems, "MAIL_DRIVER=smtp and SMTP_HOST are required so users receive invites and resets")
	}
	if os.Getenv("MAIL_FROM") == "" {
		problems = append(problems, "MAIL_FROM must be set to your sending address, e.g. \"Vidhya <no-reply@mail.yourdomain.in>\"")
	} else if d := c.Mail.FromDomain(); isReservedDomain(d) {
		problems = append(problems, fmt.Sprintf("MAIL_FROM domain %q cannot deliver real email; use a domain you own with SPF/DKIM/DMARC", d))
	}
	required := map[string]bool{}
	for _, r := range c.Security.MFARequiredRoles {
		required[r] = true
	}
	for _, r := range MandatoryMFARoles {
		if !required[r] {
			problems = append(problems, fmt.Sprintf("APP_MFA_REQUIRED_ROLES must include %s (two-factor sign-in is mandatory for %s)", r, strings.Join(MandatoryMFARoles, ", ")))
		}
	}
	if !c.Security.EndSessionsOnStart {
		problems = append(problems, "AUTH_END_SESSIONS_ON_START must be true (a restart signs everyone out)")
	}
	if len(problems) > 0 {
		return fmt.Errorf("insecure configuration for APP_ENV=%s: %s", c.Env, strings.Join(problems, "; "))
	}
	return nil
}

// PostgresDSN builds the "key=value" DSN string used by the Postgres driver.
func (d DatabaseConfig) PostgresDSN() string {
	return fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		d.Host, d.Port, d.User, d.Password, d.DBName, d.SSLMode,
	)
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	i, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return i
}

func getEnvBool(key string, fallback bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return d
}

func getEnvList(key string, fallback []string) []string {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return fallback
	}
	return out
}
