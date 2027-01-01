// Package orgchart builds a school's organisation chart (principal, vice
// principals, teachers, accountants, staff, and the divisions with their
// class teachers) and the school insights behind the charts screen
// (students by standard, division and gender, staff numbers, attendance).
//
// Both are read-only. The chart holds names and designations, never a
// phone number, email or anything about a child but the head counts; the
// insights hold only numbers.
package orgchart

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"vidhya-service/src/model"
	"vidhya-service/src/platform/daily"
)

// Service builds charts and insights.
type Service struct {
	db  *gorm.DB
	now func() time.Time
}

// NewService creates a Service.
func NewService(db *gorm.DB) *Service { return &Service{db: db, now: time.Now} }

// Teaching is one subject a teacher teaches in a division.
type Teaching struct {
	Subject  string `json:"subject"`
	Division string `json:"division"`
}

// Person is one member of staff on the chart.
type Person struct {
	UserID      string     `json:"userId"`
	Name        string     `json:"name"`
	Role        model.Role `json:"role"`
	Designation string     `json:"designation"` // Principal, Vice principal, Teacher, Accountant, or the custom roles
	// ClassTeacherOf and Teaches are the teacher's work (with workload).
	ClassTeacherOf []string   `json:"classTeacherOf,omitempty"`
	Teaches        []Teaching `json:"teaches,omitempty"`
	// CustomRoles are a STAFF member's custom roles in force today.
	CustomRoles []string `json:"customRoles,omitempty"`
	// Expertise is the subjects a teacher may teach; HeadOf the subjects
	// whose department they head.
	Expertise []string `json:"expertise,omitempty"`
	HeadOf    []string `json:"headOf,omitempty"`
}

// Dept is a department on the chart: a subject, its head and its teachers
// (the subject's experts; a teacher expert in two subjects is in both).
type Dept struct {
	SubjectID string `json:"subjectId"`
	Subject   string `json:"subject"`
	HOD       *Lite  `json:"hod,omitempty"`
	Teachers  []Lite `json:"teachers"`
}

// Lite names a person in a division card.
type Lite struct {
	UserID string `json:"userId"`
	Name   string `json:"name"`
}

// SubjectTeacher is who teaches a subject in a division.
type SubjectTeacher struct {
	Subject string `json:"subject"`
	Teacher *Lite  `json:"teacher,omitempty"`
}

// Division is one division (class and section) on the class-wise chart.
type Division struct {
	ClassID      string           `json:"classId"`
	Name         string           `json:"name"` // e.g. "6-A"
	Standard     string           `json:"standard"`
	Section      string           `json:"section,omitempty"`
	GradeLevel   *int             `json:"gradeLevel,omitempty"`
	ClassTeacher *Lite            `json:"classTeacher,omitempty"`
	Subjects     []SubjectTeacher `json:"subjects"`
	Counts       Counts           `json:"students"`
}

// Counts splits a head count by gender.
type Counts struct {
	Total int `json:"total"`
	Boys  int `json:"boys"`
	Girls int `json:"girls"`
	Other int `json:"other"` // another gender, or not recorded
}

func (c *Counts) add(gender string) {
	c.Total++
	switch normGender(gender) {
	case "BOY":
		c.Boys++
	case "GIRL":
		c.Girls++
	default:
		c.Other++
	}
}

// normGender reads the free-text gender field: M, Male, Boy... -> BOY.
func normGender(g string) string {
	switch strings.ToUpper(strings.TrimSpace(g)) {
	case "M", "MALE", "BOY":
		return "BOY"
	case "F", "FEMALE", "GIRL":
		return "GIRL"
	}
	return ""
}

// Chart is the organisation chart. Sections the caller may not see are
// left out (nil), not emptied.
type Chart struct {
	School         string     `json:"school"`
	AcademicYear   string     `json:"academicYear,omitempty"`
	Principals     []Person   `json:"principals"`
	VicePrincipals []Person   `json:"vicePrincipals"`
	Teachers       []Person   `json:"teachers,omitempty"`
	Departments    []Dept     `json:"departments,omitempty"`
	Accountants    []Person   `json:"accountants"`
	Staff          []Person   `json:"staff"`
	Divisions      []Division `json:"divisions,omitempty"`
	Totals         Totals     `json:"totals"`
}

// Totals counts the people on the chart.
type Totals struct {
	Principals     int `json:"principals"`
	VicePrincipals int `json:"vicePrincipals"`
	Teachers       int `json:"teachers"` // vice principals included
	HODs           int `json:"hods"`     // teachers heading a department
	Accountants    int `json:"accountants"`
	Staff          int `json:"staff"`
	Students       int `json:"students"`
	Divisions      int `json:"divisions"`
}

// Options says which sections the caller may see.
type Options struct {
	Teachers  bool // the teacher list (vice principals are always shown)
	Workload  bool // what each teacher teaches
	Divisions bool // the class-wise chart and student head counts
}

// Everything is the chart for ADMIN and PRINCIPAL.
var Everything = Options{Teachers: true, Workload: true, Divisions: true}

type userRow struct {
	ID, FirstName, LastName string
	Role                    model.Role
	Designation             string
}

func name(f, l string) string { return strings.TrimSpace(f + " " + l) }

type classRow struct {
	ID, Name, Section, AcademicYear string
	GradeLevel                      *int
	ClassTeacherID                  *string
}

func divName(c classRow) string {
	if c.Section == "" {
		return c.Name
	}
	return c.Name + "-" + c.Section
}

// currentClasses returns the divisions of the current academic year (all
// divisions when no year is marked current), in standard order.
func (s *Service) currentClasses(ctx context.Context, schoolID string) ([]classRow, string, error) {
	db := s.db.WithContext(ctx)
	var year model.AcademicYear
	yearName := ""
	if err := db.Where("school_id = ? AND is_current = ?", schoolID, true).Limit(1).Find(&year).Error; err != nil {
		return nil, "", err
	}
	yearName = year.Name
	q := db.Table("classes").Select("id, name, section, academic_year, grade_level, class_teacher_id").Where("school_id = ?", schoolID)
	if yearName != "" {
		q = q.Where("academic_year = ?", yearName)
	}
	var rows []classRow
	if err := q.Scan(&rows).Error; err != nil {
		return nil, "", err
	}
	sort.SliceStable(rows, func(i, j int) bool {
		gi, gj := gradeOf(rows[i]), gradeOf(rows[j])
		if gi != gj {
			return gi < gj
		}
		if rows[i].Name != rows[j].Name {
			return rows[i].Name < rows[j].Name
		}
		return rows[i].Section < rows[j].Section
	})
	return rows, yearName, nil
}

func gradeOf(c classRow) int {
	if c.GradeLevel != nil {
		return *c.GradeLevel
	}
	return 100
}

type studentRow struct {
	ClassID *string
	Gender  string
}

func (s *Service) students(ctx context.Context, schoolID string) ([]studentRow, error) {
	var rows []studentRow
	err := s.db.WithContext(ctx).Table("students st").Select("st.class_id, st.gender").
		Joins("JOIN users u ON u.id = st.user_id").
		Where("st.school_id = ? AND u.deleted_at IS NULL AND u.left_on IS NULL", schoolID).
		Scan(&rows).Error
	return rows, err
}

// Build returns the school's organisation chart.
func (s *Service) Build(ctx context.Context, schoolID string, opt Options) (*Chart, error) {
	db := s.db.WithContext(ctx)
	var school model.School
	if err := db.Where("id = ?", schoolID).Limit(1).Find(&school).Error; err != nil {
		return nil, fmt.Errorf("orgchart.Build: %w", err)
	}
	var users []userRow
	if err := db.Table("users u").
		Select("u.id, u.first_name, u.last_name, u.role, COALESCE(t.designation, '') AS designation").
		Joins("LEFT JOIN teachers t ON t.user_id = u.id").
		Where("u.school_id = ? AND u.deleted_at IS NULL AND u.is_active = ? AND u.role IN ?", schoolID, true,
			[]model.Role{model.RolePrincipal, model.RoleTeacher, model.RoleAccountant, model.RoleStaff}).
		Order("u.first_name, u.last_name").Scan(&users).Error; err != nil {
		return nil, fmt.Errorf("orgchart.Build: %w", err)
	}
	classes, year, err := s.currentClasses(ctx, schoolID)
	if err != nil {
		return nil, fmt.Errorf("orgchart.Build: %w", err)
	}
	names := map[string]string{}
	for _, u := range users {
		names[u.ID] = name(u.FirstName, u.LastName)
	}
	lite := func(id *string) *Lite {
		if id == nil || names[*id] == "" {
			return nil
		}
		return &Lite{UserID: *id, Name: names[*id]}
	}

	// Who teaches what, in the current divisions.
	classByID := map[string]classRow{}
	classIDs := []string{}
	for _, c := range classes {
		classByID[c.ID] = c
		classIDs = append(classIDs, c.ID)
	}
	var subj []struct {
		ClassID, Subject string
		TeacherID        *string
	}
	if len(classIDs) > 0 {
		if err := db.Table("class_subjects cs").Select("cs.class_id, s.name AS subject, cs.teacher_id").
			Joins("JOIN subjects s ON s.id = cs.subject_id").
			Where("cs.class_id IN ?", classIDs).Order("s.name").Scan(&subj).Error; err != nil {
			return nil, fmt.Errorf("orgchart.Build: %w", err)
		}
	}
	teaches := map[string][]Teaching{}
	classTeacherOf := map[string][]string{}
	for _, c := range classes {
		if c.ClassTeacherID != nil {
			classTeacherOf[*c.ClassTeacherID] = append(classTeacherOf[*c.ClassTeacherID], divName(c))
		}
	}
	bySubject := map[string][]SubjectTeacher{}
	for _, r := range subj {
		c := classByID[r.ClassID]
		bySubject[r.ClassID] = append(bySubject[r.ClassID], SubjectTeacher{Subject: r.Subject, Teacher: lite(r.TeacherID)})
		if r.TeacherID != nil {
			teaches[*r.TeacherID] = append(teaches[*r.TeacherID], Teaching{Subject: r.Subject, Division: divName(c)})
		}
	}

	roles, err := s.liveCustomRoles(ctx, schoolID)
	if err != nil {
		return nil, fmt.Errorf("orgchart.Build: %w", err)
	}
	depts, expertise, headOf, err := s.departments(ctx, schoolID, names)
	if err != nil {
		return nil, fmt.Errorf("orgchart.Build: %w", err)
	}

	ch := &Chart{School: school.Name, AcademicYear: year,
		Principals: []Person{}, VicePrincipals: []Person{}, Accountants: []Person{}, Staff: []Person{}}
	if opt.Teachers {
		ch.Teachers = []Person{}
	}
	if opt.Teachers && opt.Workload {
		ch.Departments = depts
	}
	for _, u := range users {
		p := Person{UserID: u.ID, Name: name(u.FirstName, u.LastName), Role: u.Role}
		if opt.Workload && u.Role == model.RoleTeacher {
			p.ClassTeacherOf, p.Teaches = classTeacherOf[u.ID], teaches[u.ID]
			p.Expertise = expertise[u.ID]
		}
		if u.Role == model.RoleTeacher {
			p.HeadOf = headOf[u.ID]
		}
		switch u.Role {
		case model.RolePrincipal:
			p.Designation = "Principal"
			ch.Principals = append(ch.Principals, p)
		case model.RoleTeacher:
			ch.Totals.Teachers++
			if u.Designation == model.DesignationVicePrincipal {
				ch.Totals.VicePrincipals++
				p.Designation = "Vice principal"
				ch.VicePrincipals = append(ch.VicePrincipals, p)
			} else if opt.Teachers {
				p.Designation = "Teacher"
				if len(p.HeadOf) > 0 {
					p.Designation = "HOD " + strings.Join(p.HeadOf, ", ")
				}
				ch.Teachers = append(ch.Teachers, p)
			}
			if len(p.HeadOf) > 0 {
				ch.Totals.HODs++
			}
		case model.RoleAccountant:
			p.Designation = "Accountant"
			ch.Accountants = append(ch.Accountants, p)
		case model.RoleStaff:
			p.CustomRoles = roles[u.ID]
			p.Designation = "Staff"
			if len(p.CustomRoles) > 0 {
				p.Designation = strings.Join(p.CustomRoles, ", ")
			}
			ch.Staff = append(ch.Staff, p)
		}
	}
	ch.Totals.Principals, ch.Totals.Accountants, ch.Totals.Staff = len(ch.Principals), len(ch.Accountants), len(ch.Staff)
	ch.Totals.Divisions = len(classes)

	studs, err := s.students(ctx, schoolID)
	if err != nil {
		return nil, fmt.Errorf("orgchart.Build: %w", err)
	}
	ch.Totals.Students = len(studs)
	if opt.Divisions {
		counts := map[string]*Counts{}
		for _, st := range studs {
			if st.ClassID == nil {
				continue
			}
			if counts[*st.ClassID] == nil {
				counts[*st.ClassID] = &Counts{}
			}
			counts[*st.ClassID].add(st.Gender)
		}
		ch.Divisions = []Division{}
		for _, c := range classes {
			d := Division{ClassID: c.ID, Name: divName(c), Standard: c.Name, Section: c.Section, GradeLevel: c.GradeLevel,
				ClassTeacher: lite(c.ClassTeacherID), Subjects: bySubject[c.ID]}
			if d.Subjects == nil {
				d.Subjects = []SubjectTeacher{}
			}
			if n := counts[c.ID]; n != nil {
				d.Counts = *n
			}
			ch.Divisions = append(ch.Divisions, d)
		}
	}
	return ch, nil
}

// liveCustomRoles maps each STAFF user to the names of their custom roles
// in force today.
func (s *Service) liveCustomRoles(ctx context.Context, schoolID string) (map[string][]string, error) {
	var rows []struct {
		UserID, Name string
		ValidFrom    time.Time
		ValidUntil   *time.Time
	}
	err := s.db.WithContext(ctx).Table("staff_assignments sa").
		Select("sa.user_id, cr.name, sa.valid_from, sa.valid_until").
		Joins("JOIN custom_roles cr ON cr.id = sa.custom_role_id").
		Where("sa.school_id = ? AND sa.revoked_at IS NULL AND cr.is_active = ?", schoolID, true).
		Order("cr.name").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	today := s.now()
	out := map[string][]string{}
	seen := map[string]bool{}
	for _, r := range rows {
		a := model.StaffAssignment{ValidFrom: r.ValidFrom, ValidUntil: r.ValidUntil}
		if !a.ActiveOn(today) || seen[r.UserID+"|"+r.Name] {
			continue
		}
		seen[r.UserID+"|"+r.Name] = true
		out[r.UserID] = append(out[r.UserID], r.Name)
	}
	return out, nil
}

// ------------------------------------------------------------ insights ---

// Group is one bar of a chart: a label and its gender split.
type Group struct {
	Label      string `json:"label"`
	ClassID    string `json:"classId,omitempty"`
	GradeLevel *int   `json:"gradeLevel,omitempty"`
	Counts
}

// DayRate is one day of the attendance trend. Every day of the 30 is
// listed; a day with no marks says why (Note: "Sunday", a holiday's name,
// or "Not marked"), so the chart's 30 days match its table.
type DayRate struct {
	Date    string  `json:"date"`
	Marked  int     `json:"marked"`
	Present int     `json:"present"` // present or late
	Rate    float64 `json:"rate"`    // % present
	Note    string  `json:"note,omitempty"`
}

// StatusCounts counts attendance marks by status.
type StatusCounts struct {
	Present int `json:"present"`
	Late    int `json:"late"`
	HalfDay int `json:"halfDay"`
	Absent  int `json:"absent"`
	Leave   int `json:"leave"`
	// NotMarked is people with no mark for the day.
	NotMarked int `json:"notMarked"`
}

// DivisionRate is a division's attendance over the last 30 days.
type DivisionRate struct {
	Label      string  `json:"label"`
	ClassID    string  `json:"classId"`
	Standard   string  `json:"standard"`             // the standard's label: "Nursery", "5"
	GradeLevel *int    `json:"gradeLevel,omitempty"` // for ordering
	Marked     int     `json:"marked"`
	Present    int     `json:"present"`
	Rate       float64 `json:"rate"`
}

// StandardRate is one standard's attendance over the last 30 days, all its
// divisions together.
type StandardRate struct {
	Label      string  `json:"label"`
	GradeLevel *int    `json:"gradeLevel,omitempty"`
	Divisions  int     `json:"divisions"`
	Marked     int     `json:"marked"`
	Present    int     `json:"present"`
	Rate       float64 `json:"rate"`
}

// Insights is everything behind the school charts screen. Numbers only:
// no field names or identifies a child.
type Insights struct {
	AcademicYear         string         `json:"academicYear,omitempty"`
	Students             Counts         `json:"students"`
	ByStandard           []Group        `json:"byStandard"`
	ByDivision           []Group        `json:"byDivision"`
	Staff                Totals         `json:"staff"`
	AttendanceToday      StatusCounts   `json:"attendanceToday"`
	AttendanceTrend      []DayRate      `json:"attendanceTrend"`
	AttendanceByDivision []DivisionRate `json:"attendanceByDivision"`
	AttendanceByStandard []StandardRate `json:"attendanceByStandard"`
	// SchoolDays is how many of the 30 days have attendance marked.
	SchoolDays             int          `json:"schoolDays"`
	TeacherAttendanceToday StatusCounts `json:"teacherAttendanceToday"`
	Date                   string       `json:"date"`
}

func rate(present, marked int) float64 {
	if marked == 0 {
		return 0
	}
	return math.Round(float64(present)*1000/float64(marked)) / 10
}

// SchoolInsights returns the school's charts data.
func (s *Service) SchoolInsights(ctx context.Context, schoolID string) (*Insights, error) {
	ch, err := s.Build(ctx, schoolID, Everything)
	if err != nil {
		return nil, err
	}
	now := s.now()
	// India's date: between midnight and 5:30 IST the UTC date is yesterday.
	todayDate := daily.Today(now)
	today := todayDate.Format("2006-01-02")
	in := &Insights{AcademicYear: ch.AcademicYear, Staff: ch.Totals, Date: today,
		ByStandard: []Group{}, ByDivision: []Group{}, AttendanceTrend: []DayRate{}, AttendanceByDivision: []DivisionRate{}, AttendanceByStandard: []StandardRate{}}

	studs, err := s.students(ctx, schoolID)
	if err != nil {
		return nil, fmt.Errorf("orgchart.SchoolInsights: %w", err)
	}
	for _, st := range studs {
		in.Students.add(st.Gender)
	}
	std := map[string]*Group{}
	order := []string{}
	labelOf := map[string]string{}
	divOf := map[string]Division{}
	for _, d := range ch.Divisions {
		labelOf[d.ClassID] = d.Name
		divOf[d.ClassID] = d
		in.ByDivision = append(in.ByDivision, Group{Label: d.Name, ClassID: d.ClassID, GradeLevel: d.GradeLevel, Counts: d.Counts})
		g := std[d.Standard]
		if g == nil {
			g = &Group{Label: standardLabel(d.Standard, d.GradeLevel), GradeLevel: d.GradeLevel}
			std[d.Standard] = g
			order = append(order, d.Standard)
		}
		g.Total += d.Counts.Total
		g.Boys += d.Counts.Boys
		g.Girls += d.Counts.Girls
		g.Other += d.Counts.Other
	}
	for _, k := range order {
		in.ByStandard = append(in.ByStandard, *std[k])
	}

	// Student attendance, last 30 days (the current divisions).
	since := todayDate.AddDate(0, 0, -29)
	var marks []struct {
		ClassID string
		Date    time.Time
		Status  model.AttendanceStatus
	}
	if err := s.db.WithContext(ctx).Model(&model.Attendance{}).Select("class_id, date, status").
		Where("school_id = ? AND date >= ? AND subject_id IS NULL", schoolID, since).Scan(&marks).Error; err != nil {
		return nil, fmt.Errorf("orgchart.SchoolInsights: %w", err)
	}
	days := map[string]*DayRate{}
	divs := map[string]*DivisionRate{}
	markedToday := 0
	for _, m := range marks {
		d := m.Date.Format("2006-01-02")
		present := m.Status == model.AttendancePresent || m.Status == model.AttendanceLate || m.Status == model.AttendanceHalfDay
		if days[d] == nil {
			days[d] = &DayRate{Date: d}
		}
		days[d].Marked++
		if present {
			days[d].Present++
		}
		if dv, ok := divOf[m.ClassID]; ok {
			if divs[m.ClassID] == nil {
				divs[m.ClassID] = &DivisionRate{Label: dv.Name, ClassID: m.ClassID, Standard: standardLabel(dv.Standard, dv.GradeLevel), GradeLevel: dv.GradeLevel}
			}
			divs[m.ClassID].Marked++
			if present {
				divs[m.ClassID].Present++
			}
		}
		if d == today {
			markedToday++
			switch m.Status {
			case model.AttendancePresent:
				in.AttendanceToday.Present++
			case model.AttendanceLate:
				in.AttendanceToday.Late++
			case model.AttendanceHalfDay:
				in.AttendanceToday.HalfDay++
			case model.AttendanceAbsent:
				in.AttendanceToday.Absent++
			case model.AttendanceLeave:
				in.AttendanceToday.Leave++
			}
		}
	}
	if n := in.Students.Total - markedToday; n > 0 {
		in.AttendanceToday.NotMarked = n
	}
	var hols []model.Holiday
	if err := s.db.WithContext(ctx).Where("school_id = ? AND date >= ? AND date <= ?", schoolID, since, todayDate).
		Find(&hols).Error; err != nil {
		return nil, fmt.Errorf("orgchart.SchoolInsights: %w", err)
	}
	holiday := map[string]string{}
	for _, h := range hols {
		holiday[h.Date.Format("2006-01-02")] = h.Name
	}
	for i := 0; i < 30; i++ {
		day := since.AddDate(0, 0, i)
		d := day.Format("2006-01-02")
		r := days[d]
		if r == nil {
			r = &DayRate{Date: d}
			switch {
			case holiday[d] != "":
				r.Note = "Holiday: " + holiday[d]
			case day.Weekday() == time.Sunday:
				r.Note = "Sunday"
			default:
				r.Note = "Not marked"
			}
		} else {
			r.Rate = rate(r.Present, r.Marked)
			in.SchoolDays++
		}
		in.AttendanceTrend = append(in.AttendanceTrend, *r)
	}
	stdRate := map[string]*StandardRate{}
	var stdOrder []string
	for _, d := range ch.Divisions {
		r := divs[d.ClassID]
		if r == nil {
			continue
		}
		r.Rate = rate(r.Present, r.Marked)
		in.AttendanceByDivision = append(in.AttendanceByDivision, *r)
		g := stdRate[r.Standard]
		if g == nil {
			g = &StandardRate{Label: r.Standard, GradeLevel: r.GradeLevel}
			stdRate[r.Standard] = g
			stdOrder = append(stdOrder, r.Standard)
		}
		g.Divisions++
		g.Marked += r.Marked
		g.Present += r.Present
	}
	for _, k := range stdOrder {
		g := stdRate[k]
		g.Rate = rate(g.Present, g.Marked)
		in.AttendanceByStandard = append(in.AttendanceByStandard, *g)
	}

	// Teachers today.
	var tmarks []model.TeacherAttendance
	start := todayDate
	if err := s.db.WithContext(ctx).Where("school_id = ? AND date >= ? AND date < ?", schoolID, start, start.AddDate(0, 0, 1)).
		Find(&tmarks).Error; err != nil {
		return nil, fmt.Errorf("orgchart.SchoolInsights: %w", err)
	}
	for _, t := range tmarks {
		switch t.Status {
		case model.TeacherPresent:
			in.TeacherAttendanceToday.Present++
		case model.TeacherLate:
			in.TeacherAttendanceToday.Late++
		case model.TeacherHalfDay:
			in.TeacherAttendanceToday.HalfDay++
		case model.TeacherAbsent:
			in.TeacherAttendanceToday.Absent++
		case model.TeacherOnLeave:
			in.TeacherAttendanceToday.Leave++
		}
	}
	if n := ch.Totals.Teachers - len(tmarks); n > 0 {
		in.TeacherAttendanceToday.NotMarked = n
	}
	return in, nil
}

// standardLabel names a standard: Nursery, LKG, UKG, Class 6...
func standardLabel(name string, grade *int) string {
	if grade != nil {
		switch *grade {
		case -3:
			return "Nursery"
		case -2:
			return "LKG"
		case -1:
			return "UKG"
		}
		return fmt.Sprintf("Class %d", *grade)
	}
	return name
}

// departments lists each subject with its head and expert teachers (active
// teachers only), and maps each teacher to their subjects and to the
// subjects they head.
func (s *Service) departments(ctx context.Context, schoolID string, names map[string]string) ([]Dept, map[string][]string, map[string][]string, error) {
	db := s.db.WithContext(ctx)
	var subs []model.Subject
	if err := db.Where("school_id = ?", schoolID).Order("name").Find(&subs).Error; err != nil {
		return nil, nil, nil, err
	}
	var rows []struct{ SubjectID, TeacherUserID string }
	if err := db.Table("teacher_subjects").Select("subject_id, teacher_user_id").Where("school_id = ?", schoolID).Scan(&rows).Error; err != nil {
		return nil, nil, nil, err
	}
	bySubject := map[string][]string{}
	for _, r := range rows {
		if names[r.TeacherUserID] != "" { // active teachers of the school only
			bySubject[r.SubjectID] = append(bySubject[r.SubjectID], r.TeacherUserID)
		}
	}
	expertise, headOf := map[string][]string{}, map[string][]string{}
	out := []Dept{}
	for _, sb := range subs {
		d := Dept{SubjectID: sb.ID, Subject: sb.Name, Teachers: []Lite{}}
		if sb.HODTeacherID != nil && names[*sb.HODTeacherID] != "" {
			d.HOD = &Lite{UserID: *sb.HODTeacherID, Name: names[*sb.HODTeacherID]}
			headOf[*sb.HODTeacherID] = append(headOf[*sb.HODTeacherID], sb.Name)
		}
		ids := bySubject[sb.ID]
		sort.Slice(ids, func(i, j int) bool { return names[ids[i]] < names[ids[j]] })
		for _, id := range ids {
			expertise[id] = append(expertise[id], sb.Name)
			if d.HOD != nil && d.HOD.UserID == id {
				continue // shown as the head, not again below
			}
			d.Teachers = append(d.Teachers, Lite{UserID: id, Name: names[id]})
		}
		out = append(out, d)
	}
	return out, expertise, headOf, nil
}
