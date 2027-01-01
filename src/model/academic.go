package model

import "time"

// Class represents a grade/section within a school, e.g. "10-A" for the
// 2026-27 academic year.
type Class struct {
	ID             string  `json:"id" gorm:"column:id;primaryKey"`
	SchoolID       string  `json:"schoolId" gorm:"column:school_id"`
	Name           string  `json:"name" gorm:"column:name"`       // e.g. "10"
	Section        string  `json:"section" gorm:"column:section"` // e.g. "A"
	GradeLevel     *int    `json:"gradeLevel,omitempty" gorm:"column:grade_level"`
	AcademicYear   string  `json:"academicYear" gorm:"column:academic_year"`
	ClassTeacherID *string `json:"classTeacherId,omitempty" gorm:"column:class_teacher_id"`
	// ClassTeacherName is the class teacher's full name, filled by the API
	// so a screen never has to show the ID.
	ClassTeacherName string    `json:"classTeacherName,omitempty" gorm:"-"`
	CreatedAt        time.Time `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt        time.Time `json:"updatedAt" gorm:"column:updated_at"`
}

// TableName pins the GORM table name explicitly.
func (Class) TableName() string { return "classes" }

// Subject represents a teachable subject, e.g. "Mathematics".
type Subject struct {
	ID       string `json:"id" gorm:"column:id;primaryKey"`
	SchoolID string `json:"schoolId" gorm:"column:school_id"`
	Name     string `json:"name" gorm:"column:name"`
	Code     string `json:"code,omitempty" gorm:"column:code"`
	// HODTeacherID is the head of the subject's department: a teacher
	// expert in it, appointed by the principal. Set only through
	// PUT .../subjects/{id}/hod.
	HODTeacherID *string   `json:"hodTeacherId,omitempty" gorm:"column:hod_teacher_id"`
	CreatedAt    time.Time `json:"createdAt" gorm:"column:created_at"`
	UpdatedAt    time.Time `json:"updatedAt" gorm:"column:updated_at"`
}

// TableName pins the GORM table name explicitly.
func (Subject) TableName() string { return "subjects" }

// TeacherSubject records that a teacher is expert in a subject. Only an
// expert may teach the subject in a division or a timetable period.
type TeacherSubject struct {
	TeacherUserID string    `json:"teacherUserId" gorm:"column:teacher_user_id;primaryKey"`
	SubjectID     string    `json:"subjectId" gorm:"column:subject_id;primaryKey"`
	SchoolID      string    `json:"schoolId" gorm:"column:school_id"`
	CreatedAt     time.Time `json:"createdAt" gorm:"column:created_at"`
}

// TableName pins the GORM table name explicitly.
func (TeacherSubject) TableName() string { return "teacher_subjects" }

// ClassSubject links a subject to a class and assigns the teacher who
// teaches it, e.g. "10-A takes Mathematics, taught by Mr. Sharma".
type ClassSubject struct {
	ID        string    `json:"id" gorm:"column:id;primaryKey"`
	ClassID   string    `json:"classId" gorm:"column:class_id"`
	SubjectID string    `json:"subjectId" gorm:"column:subject_id"`
	TeacherID *string   `json:"teacherId,omitempty" gorm:"column:teacher_id"`
	CreatedAt time.Time `json:"createdAt" gorm:"column:created_at"`
}

// TableName pins the GORM table name explicitly.
func (ClassSubject) TableName() string { return "class_subjects" }
