package model

import "time"

// Student holds the academic-record fields for a user with Role=RoleStudent.
// UserID is a 1:1 reference back to the users table (name/email/login live
// there); this table only carries student-specific enrollment data.
type Student struct {
	UserID          string     `json:"userId" gorm:"column:user_id;primaryKey"`
	SchoolID        string     `json:"schoolId" gorm:"column:school_id"`
	AdmissionNumber string     `json:"admissionNumber" gorm:"column:admission_number"`
	RollNumber      string     `json:"rollNumber,omitempty" gorm:"column:roll_number"`
	ClassID         *string    `json:"classId,omitempty" gorm:"column:class_id"`
	ParentID        *string    `json:"parentId,omitempty" gorm:"column:parent_id"`
	DateOfBirth     *time.Time `json:"dateOfBirth,omitempty" gorm:"column:date_of_birth"`
	Gender          string     `json:"gender,omitempty" gorm:"column:gender"`
	Address         string     `json:"address,omitempty" gorm:"column:address"`
	BloodGroup      string     `json:"bloodGroup,omitempty" gorm:"column:blood_group"`
	// TCNumber is the number of the Transfer Certificate issued on leaving.
	TCNumber string `json:"tcNumber,omitempty" gorm:"column:tc_number"`
	// DOBProof is the document that proved the date of birth (one of
	// DOBProofs); shown wherever the date of birth is.
	DOBProof  string    `json:"dobProof,omitempty" gorm:"column:dob_proof"`
	CreatedAt time.Time `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt time.Time `json:"updatedAt" gorm:"column:updated_at"`
}

// TableName pins the GORM table name explicitly.
func (Student) TableName() string { return "students" }

// Documents accepted as proof of age. Under RTE s.14 no child may be
// refused admission for want of one; a parent's declaration is enough.
const (
	DOBProofBirthCertificate  = "BIRTH_CERTIFICATE"
	DOBProofHospitalRecord    = "HOSPITAL_RECORD"
	DOBProofAnganwadiRecord   = "ANGANWADI_RECORD"
	DOBProofParentDeclaration = "PARENT_DECLARATION"
	DOBProofOther             = "OTHER"
)

// DOBProofs lists the accepted DOBProof values.
var DOBProofs = []string{DOBProofBirthCertificate, DOBProofHospitalRecord, DOBProofAnganwadiRecord, DOBProofParentDeclaration, DOBProofOther}

// StudentWithUser is a read-friendly projection joining the student and the
// underlying user row, used for API responses.
type StudentWithUser struct {
	Student
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Email     string `json:"email"`
	Phone     string `json:"phone,omitempty"`
	IsActive  bool   `json:"isActive"`
}

// Teacher holds the fields for a user with Role=RoleTeacher.
type Teacher struct {
	UserID         string `json:"userId" gorm:"column:user_id;primaryKey"`
	SchoolID       string `json:"schoolId" gorm:"column:school_id"`
	EmployeeNumber string `json:"employeeNumber,omitempty" gorm:"column:employee_number"`
	// Designation is how the teacher is shown (TEACHER or VICE_PRINCIPAL).
	// It is a title only: a vice principal has exactly a teacher's access.
	Designation string    `json:"designation" gorm:"column:designation;default:TEACHER"`
	CreatedAt   time.Time `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt   time.Time `json:"updatedAt" gorm:"column:updated_at"`
}

// TableName pins the GORM table name explicitly.
func (Teacher) TableName() string { return "teachers" }

// Teacher designations. A designation never grants access.
const (
	DesignationTeacher       = "TEACHER"
	DesignationVicePrincipal = "VICE_PRINCIPAL"
)

// Designations lists the teacher designations.
var Designations = []string{DesignationTeacher, DesignationVicePrincipal}

// ValidDesignation reports whether d is a teacher designation.
func ValidDesignation(d string) bool {
	return d == DesignationTeacher || d == DesignationVicePrincipal
}
