package model

import "time"

// Modules a school can switch off. Settings, people, classes and subjects
// are always on.
const (
	ModuleFees          = "FEES"
	ModuleExams         = "EXAMS"
	ModuleAttendance    = "ATTENDANCE"
	ModuleTimetable     = "TIMETABLE"
	ModuleHomework      = "HOMEWORK"
	ModuleAnnouncements = "ANNOUNCEMENTS"
	ModuleLeave         = "LEAVE"
	ModuleActivities    = "ACTIVITIES"
)

// Modules lists every module that can be switched off.
var Modules = []string{ModuleFees, ModuleExams, ModuleAttendance, ModuleTimetable, ModuleHomework, ModuleAnnouncements, ModuleLeave, ModuleActivities}

// SchoolSettings holds a school's module switches and alert thresholds.
type SchoolSettings struct {
	SchoolID             string     `json:"schoolId" gorm:"column:school_id;primaryKey"`
	DisabledModules      StringList `json:"disabledModules" gorm:"column:disabled_modules;type:varchar(300)"`
	AttendanceMinPercent int        `json:"attendanceMinPercent" gorm:"column:attendance_min_percent"`
	AbsenceAlertDays     int        `json:"absenceAlertDays" gorm:"column:absence_alert_days"`
	Board                string     `json:"board" gorm:"column:board"`
	AffiliationNo        string     `json:"affiliationNo" gorm:"column:affiliation_no"`
	UpdatedBy            *string    `json:"updatedBy,omitempty" gorm:"column:updated_by"`
	UpdatedAt            time.Time  `json:"updatedAt" gorm:"column:updated_at"`
}

// TableName pins the GORM table name.
func (SchoolSettings) TableName() string { return "school_settings" }

// DefaultSchoolSettings is what a school without a settings row gets.
func DefaultSchoolSettings(schoolID string) SchoolSettings {
	return SchoolSettings{SchoolID: schoolID, DisabledModules: StringList{}, AttendanceMinPercent: 75, AbsenceAlertDays: 3}
}

// ModuleOn reports whether the module is switched on.
func (s SchoolSettings) ModuleOn(module string) bool {
	for _, m := range s.DisabledModules {
		if m == module {
			return false
		}
	}
	return true
}
