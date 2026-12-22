package model

import "time"

// Role is a platform-wide RBAC role. Every user has exactly one role in
// phase 1; permissions are derived purely from this field (no separate
// permissions table yet - see docs for the phase-2 fine-grained plan).
type Role string

// Supported roles for phase 1.
const (
	RoleAdmin     Role = "ADMIN"     // full access across all schools
	RolePrincipal Role = "PRINCIPAL" // full access within their own school
	RoleTeacher   Role = "TEACHER"   // manage attendance/marks for classes they teach
	RoleStudent   Role = "STUDENT"   // read-only access to their own records
	RoleParent    Role = "PARENT"    // read-only access to their children's records
	// RoleAccountant collects fees and runs fee reports in their own school.
	// It has no access to marks or attendance, and always uses 2FA.
	RoleAccountant Role = "ACCOUNTANT"
)

// IsValid reports whether r is one of the known roles.
func (r Role) IsValid() bool {
	switch r {
	case RoleAdmin, RolePrincipal, RoleTeacher, RoleStudent, RoleParent, RoleAccountant, RoleStaff:
		return true
	default:
		return false
	}
}

// User is any authenticated principal in the system: admin, principal,
// teacher, student, or parent. Role-specific data (e.g. which class a
// student is in) lives in the Student/Teacher tables, joined by UserID.
type User struct {
	ID           string  `json:"id" gorm:"column:id;primaryKey"`
	SchoolID     *string `json:"schoolId,omitempty" gorm:"column:school_id"` // null for platform ADMIN
	Role         Role    `json:"role" gorm:"column:role"`
	FirstName    string  `json:"firstName" gorm:"column:first_name"`
	LastName     string  `json:"lastName" gorm:"column:last_name"`
	Email        string  `json:"email" gorm:"column:email"`
	Phone        string  `json:"phone,omitempty" gorm:"column:phone"`
	PasswordHash string  `json:"-" gorm:"column:password_hash"`
	IsActive     bool    `json:"isActive" gorm:"column:is_active"`

	// Two-factor sign-in (TOTP). MFASecret is AES-GCM encrypted at rest and
	// never serialised. MFAPendingSecret holds a secret during enrolment
	// until the user proves possession with a valid code.
	MFAEnabled       bool   `json:"mfaEnabled" gorm:"column:mfa_enabled"`
	MFASecret        string `json:"-" gorm:"column:mfa_secret"`
	MFAPendingSecret string `json:"-" gorm:"column:mfa_pending_secret"`
	// MFALastStep is the last TOTP time step accepted for this user. A code
	// for that step or an earlier one is refused, so a code cannot be reused.
	MFALastStep int64 `json:"-" gorm:"column:mfa_last_step"`

	// Brute-force protection: consecutive failed logins and lock expiry.
	FailedLoginCount int        `json:"-" gorm:"column:failed_login_count"`
	LockedUntil      *time.Time `json:"-" gorm:"column:locked_until"`

	// TokenVersion is embedded in every access token; bumping it (password
	// change, deactivation, role change, "log out everywhere") instantly
	// invalidates all outstanding tokens for the user.
	TokenVersion int `json:"-" gorm:"column:token_version"`

	// Leaving the school (DATA-09): LeftOn is the Transfer Certificate date
	// for a student or the last working day for staff. One year later the
	// retention job erases personal data and sets PersonalDataErasedAt.
	LeftOn               *time.Time `json:"leftOn,omitempty" gorm:"column:left_on;type:date"`
	LeavingReason        string     `json:"leavingReason,omitempty" gorm:"column:leaving_reason"`
	PersonalDataErasedAt *time.Time `json:"personalDataErasedAt,omitempty" gorm:"column:personal_data_erased_at"`
	// Police verification of staff (child-safety directions): the date of
	// the verification certificate and its reference.
	PoliceVerifiedOn      *time.Time `json:"policeVerifiedOn,omitempty" gorm:"column:police_verified_on;type:date"`
	PoliceVerificationRef string     `json:"policeVerificationRef,omitempty" gorm:"column:police_verification_ref"`

	CreatedAt time.Time  `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt time.Time  `json:"updatedAt" gorm:"column:updated_at"`
	DeletedAt *time.Time `json:"-" gorm:"column:deleted_at"`
}

// TableName pins the GORM table name explicitly.
func (User) TableName() string { return "users" }

// Why someone left. Students: TC_ISSUED (transfer), PASSED_OUT (finished the
// last class), WITHDRAWN (left without a TC), OTHER. Staff: RESIGNED,
// RETIRED, CONTRACT_ENDED, TERMINATED, OTHER.
const (
	LeavingTCIssued      = "TC_ISSUED"
	LeavingPassedOut     = "PASSED_OUT"
	LeavingWithdrawn     = "WITHDRAWN"
	LeavingResigned      = "RESIGNED"
	LeavingRetired       = "RETIRED"
	LeavingContractEnded = "CONTRACT_ENDED"
	LeavingTerminated    = "TERMINATED"
	LeavingOther         = "OTHER"
)

// StudentLeavingReasons and StaffLeavingReasons list the accepted values.
var (
	StudentLeavingReasons = []string{LeavingTCIssued, LeavingPassedOut, LeavingWithdrawn, LeavingOther}
	StaffLeavingReasons   = []string{LeavingResigned, LeavingRetired, LeavingContractEnded, LeavingTerminated, LeavingOther}
)

// FullName returns the user's display name.
func (u User) FullName() string {
	return u.FirstName + " " + u.LastName
}
