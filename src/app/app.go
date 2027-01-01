// Package app wires together configuration, the database connection, and
// every repository/service into a single App object used by the HTTP router
// and by main.go.
package app

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"vidhya-service/src/cache"
	"vidhya-service/src/config"
	"vidhya-service/src/db"
	"vidhya-service/src/logger"
	"vidhya-service/src/messaging"
	"vidhya-service/src/platform/audit"
	"vidhya-service/src/platform/idempotency"
	"vidhya-service/src/platform/media"
	"vidhya-service/src/platform/notify"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/academic"
	"vidhya-service/src/services/activity"
	"vidhya-service/src/services/analytics"
	"vidhya-service/src/services/attendance"
	"vidhya-service/src/services/auth"
	"vidhya-service/src/services/calendar"
	"vidhya-service/src/services/childprotection"
	"vidhya-service/src/services/complaint"
	"vidhya-service/src/services/compliance"
	"vidhya-service/src/services/department"
	"vidhya-service/src/services/emergency"
	"vidhya-service/src/services/exam"
	"vidhya-service/src/services/familyconcern"
	"vidhya-service/src/services/familynotify"
	"vidhya-service/src/services/fees"
	"vidhya-service/src/services/grading"
	"vidhya-service/src/services/learning"
	"vidhya-service/src/services/me"
	"vidhya-service/src/services/meeting"
	"vidhya-service/src/services/monitoring"
	"vidhya-service/src/services/onboarding"
	"vidhya-service/src/services/operations"
	"vidhya-service/src/services/orgchart"
	"vidhya-service/src/services/parent"
	"vidhya-service/src/services/people"
	"vidhya-service/src/services/principal"
	"vidhya-service/src/services/privacy"
	"vidhya-service/src/services/records"
	"vidhya-service/src/services/retention"
	"vidhya-service/src/services/rolepolicy"
	"vidhya-service/src/services/school"
	"vidhya-service/src/services/schoolview"
	"vidhya-service/src/services/sensitive"
	"vidhya-service/src/services/settings"
	"vidhya-service/src/services/staff"
	"vidhya-service/src/services/student"
	"vidhya-service/src/services/teacher"
	"vidhya-service/src/util"
)

// App holds every dependency the HTTP layer needs.
type App struct {
	Config *config.Configuration
	DB     *gorm.DB

	JWTIssuer *util.JWTIssuer

	ParentRepo       *repository.ParentRepository
	UserRepo         *repository.UserRepository
	Tenant           *repository.TenantRepository
	AuditRecorder    *audit.Recorder
	IdempotencyStore *idempotency.Store
	NotifyOutbox     *notify.Outbox
	MailDispatcher   *notify.Dispatcher

	AuthService       *auth.Service
	SchoolService     *school.Service
	AcademicService   *academic.Service
	StudentService    *student.Service
	TeacherService    *teacher.Service
	AttendanceService *attendance.Service
	ExamService       *exam.Service
	ParentService     *parent.Service
	PeopleService     *people.Service
	SchoolView        *schoolview.Service
	PrincipalService  *principal.Service
	CalendarService   *calendar.Service
	OperationsService *operations.Service
	FeesService       *fees.Service
	MeService         *me.Service
	SettingsService   *settings.Service
	MonitoringService *monitoring.Service
	ComplianceService *compliance.Service
	AnalyticsService  *analytics.Service
	// OrgChart builds the organisation chart and the school charts data.
	OrgChart *orgchart.Service
	// Departments holds subject expertise and heads of department.
	Departments *department.Service
	// RolePolicy holds each school's role permissions (on or off).
	RolePolicy        *rolepolicy.Service
	GradingService    *grading.Service
	OnboardingService *onboarding.Service
	StaffService      *staff.Service
	ActivityService   *activity.Service
	// SensitiveService holds Aadhaar, category and medical details, encrypted.
	SensitiveService *sensitive.Service
	// RetentionService records leavers and erases their data a year later.
	RetentionService *retention.Service
	// PrivacyService: privacy notices, data-rights requests, breach incidents.
	PrivacyService *privacy.Service
	// MeetingService: parent-teacher meetings and the in-app notification inbox.
	MeetingService *meeting.Service
	// ChildProtectionService: POCSO concerns, encrypted, officers only.
	ChildProtectionService *childprotection.Service
	// ComplaintService: the complaint box (abuse reported by students and
	// parents), read only by the filer, the principal and trustees.
	ComplaintService *complaint.Service
	// EmergencyService: the emergency button.
	EmergencyService *emergency.Service
	// LearningService: syllabus, courses of videos, enrolment, progress.
	LearningService *learning.Service
	// FamilyNotifier sends in-app + email notices to parents and staff.
	FamilyNotifier *familynotify.Notifier
	// FamilyConcernService is the two-way thread about a child.
	FamilyConcernService *familyconcern.Service
	// RecordsService: staff police verification, admission register.
	RecordsService *records.Service

	shutdowns []func() error
}

// InitApp reads configuration, opens the database (and optionally
// Redis/Kafka), and constructs every repository and service.
func InitApp(ctx context.Context) (*App, error) {
	cfg, err := config.Read()
	if err != nil {
		return nil, fmt.Errorf("app.InitApp: read configuration: %w", err)
	}

	logger.Configure(cfg.Log.Level, cfg.Log.Format)
	logger.Log.Info("", "Configuration loaded: server=%s db=%s@%s:%d/%s",
		cfg.Server.Address, cfg.Database.User, cfg.Database.Host, cfg.Database.Port, cfg.Database.DBName)

	gormDB, err := db.Open(cfg.Database)
	if err != nil {
		return nil, fmt.Errorf("app.InitApp: open database: %w", err)
	}
	logger.Log.Info("", "Connected to Postgres at %s:%d/%s", cfg.Database.Host, cfg.Database.Port, cfg.Database.DBName)

	a, err := New(ctx, cfg, gormDB)
	if err != nil {
		return nil, err
	}
	a.shutdowns = append(a.shutdowns, func() error {
		sqlDB, err := gormDB.DB()
		if err != nil {
			return err
		}
		return sqlDB.Close()
	})

	redisClient, err := cache.Connect(ctx, cfg.Redis)
	if err != nil {
		logger.Log.Warn("", "Redis unavailable, continuing without cache: %s", err)
	}
	if redisClient != nil {
		a.shutdowns = append(a.shutdowns, redisClient.Close)
	}

	kafkaProducer, err := messaging.Connect(ctx, cfg.Kafka, "vidhya-events")
	if err != nil {
		logger.Log.Warn("", "Kafka unavailable, continuing without messaging: %s", err)
	}
	if kafkaProducer != nil {
		a.shutdowns = append(a.shutdowns, kafkaProducer.Close)
	}

	// A restart or a new deploy signs everyone out. This must work: an API
	// that cannot end old sessions does not start.
	if cfg.Security.EndSessionsOnStart {
		n, err := a.AuthService.EndAllSessions(ctx)
		if err != nil {
			return nil, fmt.Errorf("app.InitApp: end sessions: %w", err)
		}
		logger.Log.Info("", "SESSIONS_ENDED_ON_START: every user must sign in again (%d saved sessions ended)", n)
	}

	if cfg.Seed.Enabled {
		if err := a.seedAdmin(ctx); err != nil {
			logger.Log.Warn("", "Failed to seed default admin user: %s", err)
		}
	}

	logger.Log.Info("", "Application initialized successfully (env=%s)", cfg.Env)
	return a, nil
}

// New constructs every repository and service on top of an open database
// handle. Tests call it directly with an in-memory database.
func New(_ context.Context, cfg *config.Configuration, gormDB *gorm.DB) (*App, error) {
	a := &App{Config: cfg, DB: gormDB}

	// Repositories
	userRepo := repository.NewUserRepository(gormDB)
	tokenRepo := repository.NewTokenRepository(gormDB)
	parentRepo := repository.NewParentRepository(gormDB)
	pilotRepo := repository.NewPilotRepository(gormDB)
	schoolRepo := repository.NewSchoolRepository(gormDB)
	academicRepo := repository.NewAcademicRepository(gormDB)
	studentRepo := repository.NewStudentRepository(gormDB)
	teacherRepo := repository.NewTeacherRepository(gormDB)
	attendanceRepo := repository.NewAttendanceRepository(gormDB)
	examRepo := repository.NewExamRepository(gormDB)
	privacyRepo := repository.NewPrivacyRepository(gormDB)

	a.ParentRepo = parentRepo
	a.UserRepo = userRepo
	a.Tenant = repository.NewTenantRepository(gormDB)
	a.AuditRecorder = audit.NewRecorder(gormDB)
	a.IdempotencyStore = idempotency.NewStore(gormDB, cfg.Server.IdempotencyTTL)
	a.NotifyOutbox = notify.NewOutbox(gormDB)

	// Services
	a.JWTIssuer = util.NewJWTIssuer(cfg.JWT.Secret, cfg.JWT.Issuer, cfg.JWT.AccessTokenDuration)
	authSvc, err := auth.NewService(userRepo, tokenRepo, a.JWTIssuer, a.NotifyOutbox, auth.Options{
		SessionIdle:      cfg.Security.SessionIdleTimeout,
		SessionMax:       cfg.Security.SessionMaxLifetime,
		MFAKey:           cfg.Security.MFAEncryptionKey,
		MFARequiredRoles: cfg.Security.MFARequiredRoles,
		MaxFailedLogins:  cfg.Security.MaxFailedLogins,
		LockoutDuration:  cfg.Security.LockoutDuration,
		InviteTTL:        cfg.Security.InviteTokenTTL,
		PublicAppURL:     cfg.Security.PublicAppURL,
		TOTPIssuer:       "Vidhya",
	})
	if err != nil {
		return nil, fmt.Errorf("app.New: %w", err)
	}
	a.AuthService = authSvc
	a.SchoolService = school.NewService(schoolRepo)
	a.AcademicService = academic.NewService(academicRepo)
	a.StudentService = student.NewService(studentRepo, userRepo, a.AuthService)
	a.TeacherService = teacher.NewService(teacherRepo, userRepo, a.AuthService)
	a.AttendanceService = attendance.NewService(attendanceRepo)
	a.GradingService = grading.NewService(pilotRepo)
	a.ExamService = exam.NewService(examRepo, a.GradingService)
	a.ParentService = parent.NewService(parentRepo, userRepo, a.AuthService)
	a.PeopleService = people.NewService(gormDB)
	a.SchoolView = schoolview.NewService(gormDB)
	a.PrincipalService = principal.NewService(a.SchoolService, a.AuthService)
	a.CalendarService = calendar.NewService(pilotRepo)
	a.OperationsService = operations.NewService(pilotRepo, studentRepo, a.StudentService, a.NotifyOutbox)
	feeRepo := repository.NewFeeRepository(gormDB)
	a.FeesService = fees.NewService(pilotRepo, feeRepo)
	a.SettingsService = settings.NewService(repository.NewSettingsRepository(gormDB))
	a.MonitoringService = monitoring.NewService(repository.NewAlertsRepository(gormDB), feeRepo, a.FeesService, a.SettingsService)
	a.MeService = me.NewService(repository.NewMeRepository(gormDB), feeRepo, a.FeesService)
	a.ComplianceService = compliance.NewService(pilotRepo, attendanceRepo, examRepo, studentRepo, privacyRepo)
	a.AnalyticsService = analytics.NewService(pilotRepo)
	a.OrgChart = orgchart.NewService(gormDB)
	a.Departments = department.NewService(gormDB)
	a.RolePolicy = rolepolicy.NewService(gormDB)
	a.OnboardingService = onboarding.NewService(gormDB, a.AuthService)
	a.StaffService = staff.NewService(repository.NewStaffRepository(gormDB), a.AuthService)
	a.ActivityService = activity.NewService(repository.NewActivityRepository(gormDB))
	a.SensitiveService, err = sensitive.NewService(repository.NewSensitiveRepository(gormDB), cfg.Security.PIIEncryptionKey)
	if err != nil {
		return nil, fmt.Errorf("app.New: %w", err)
	}
	a.RetentionService = retention.NewService(repository.NewRetentionRepository(gormDB), a.AuditRecorder)
	a.ChildProtectionService, err = childprotection.NewService(repository.NewChildProtectionRepository(gormDB), cfg.Security.PIIEncryptionKey)
	if err != nil {
		return nil, fmt.Errorf("app.New: %w", err)
	}
	a.RecordsService = records.NewService(repository.NewRecordsRepository(gormDB))
	a.PrivacyService = privacy.NewService(privacyRepo, parentRepo, a.SettingsService, a.NotifyOutbox)
	meetingRepo := repository.NewMeetingRepository(gormDB)
	a.MeetingService = meeting.NewService(meetingRepo, parentRepo, a.NotifyOutbox)
	// Parents hear the same day when their child is marked absent.
	familyRepo := repository.NewFamilyRepository(gormDB)
	a.AttendanceService.EnableFamilyAlerts(parentRepo, meetingRepo, a.NotifyOutbox, familyRepo, a.SettingsService)
	// One notifier for every notice to families and staff (fees, holidays,
	// announcements, family concerns).
	a.FamilyNotifier = familynotify.New(familyRepo, parentRepo, meetingRepo, a.NotifyOutbox)
	a.EmergencyService = emergency.NewService(repository.NewEmergencyRepository(gormDB), a.FamilyNotifier)
	store, err := media.NewStore(cfg.Server.MediaDir)
	if err != nil {
		return nil, fmt.Errorf("app.New: media folder: %w", err)
	}
	// S3 when MEDIA_S3_URL is set; otherwise the disk folder above.
	if err := store.EnableS3(context.Background(), media.S3Config{URL: cfg.Server.MediaS3URL, Region: cfg.Server.MediaS3Region, Endpoint: cfg.Server.MediaS3Endpoint}); err != nil {
		return nil, fmt.Errorf("app.New: %w", err)
	}
	logger.Log.Info("", "media: new uploads are stored on %s", store.Location())
	a.LearningService = learning.NewService(repository.NewLearningRepository(gormDB), store, media.NewSigner(cfg.JWT.Secret),
		a.FamilyNotifier, int64(cfg.Server.MaxVideoMB)<<20)
	a.LearningService.SetPaymentGateway(cfg.Server.PaymentGateway)
	a.LearningService.SetProPayee(cfg.Server.ProUPIID, cfg.Server.ProPayeeName)
	a.FeesService.EnableFamilyNotices(a.FamilyNotifier)
	a.CalendarService.EnableFamilyNotices(a.FamilyNotifier)
	a.OperationsService.EnableFamilyNotices(a.FamilyNotifier)
	fc, err := familyconcern.NewService(repository.NewFamilyConcernRepository(gormDB), cfg.Security.PIIEncryptionKey, parentRepo, a.Tenant, a.FamilyNotifier)
	if err != nil {
		return nil, err
	}
	a.FamilyConcernService = fc
	a.ComplaintService, err = complaint.NewService(repository.NewComplaintRepository(gormDB), cfg.Security.PIIEncryptionKey,
		a.StaffService, meetingRepo, a.NotifyOutbox)
	if err != nil {
		return nil, fmt.Errorf("app.New: %w", err)
	}
	a.MailDispatcher = notify.NewDispatcher(gormDB, notify.NewSender(cfg.Mail), cfg.Mail.DispatchInterval, cfg.Mail.MaxAttempts)
	logger.Log.Info("", "Email: driver=%s sending domain=%s; two-factor sign-in mandatory for %v",
		cfg.Mail.Driver, cfg.Mail.FromDomain(), cfg.Security.MFARequiredRoles)

	return a, nil
}

// StartBackground launches background workers (email dispatcher). They stop
// when ctx is cancelled.
func (a *App) StartBackground(ctx context.Context) {
	go a.MailDispatcher.Run(ctx)
	logger.Log.Info("", "Mail dispatcher started (driver=%s)", a.Config.Mail.Driver)
	go a.RetentionService.RunDaily(ctx)
	go a.AuditRecorder.RunDaily(ctx)
	go a.ComplaintService.RunDaily(ctx)
	go a.FeesService.RunDailyReminders(ctx)
	logger.Log.Info("", "Complaint box daily summary started (08:00 IST to principals and trustees)")
	logger.Log.Info("", "Audit seal job started (each day's audit rows hashed and chained)")
	logger.Log.Info("", "Retention job started (personal data erased 1 year after leaving)")
}

// Cleanup releases every resource opened during InitApp (DB, Redis, Kafka).
func (a *App) Cleanup() {
	for _, shutdown := range a.shutdowns {
		if err := shutdown(); err != nil {
			logger.Log.Error("", "SHUTDOWN_ERROR", "%s", err)
		}
	}
}
