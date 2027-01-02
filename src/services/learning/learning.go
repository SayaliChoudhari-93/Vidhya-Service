// Package learning runs each standard's syllabus and the courses of videos
// (docs/product/learning.md).
//
// Who sees what, in one place:
//   - Syllabus: open to the school: the principal, every teacher, every
//     student and every parent read every standard's syllabus and PDF; the
//     admin reads. Only the principal writes.
//   - Courses with a standard (SYLLABUS, PREMIUM, PREMIUM_PRO): a student
//     sees their own standard and every standard below it, never a higher
//     one; a parent what their children see.
//   - GENERAL courses: every student of the school; a platform course (no
//     school) every student of every school.
//   - SYLLABUS courses: no enrolment.
//   - PREMIUM courses are the platform's: every student (and staff member)
//     of a school whose Premium package is active watches them free; other
//     schools do not see them at all.
//   - PREMIUM_PRO courses are the platform's: a student enrols, pays the
//     company and the platform admin approves (pro.go). The school's staff
//     never see these courses, who enrolled or who paid; a student's own
//     parents do. Their writes go through /v1/learning/pro routes, whose
//     audit entries carry no school, so they stay out of the school's trail.
//   - The principal and teachers see and play every course of their school
//     (teachers: published ones and their own drafts); parents see their
//     children's courses and play GENERAL, SYLLABUS and PREMIUM videos.
//
// Anything a viewer may not see is "not found", never "forbidden", so IDs
// of other schools and standards cannot be probed.
package learning

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"vidhya-service/src/apperrors"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/daily"
	"vidhya-service/src/platform/media"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/familynotify"
)

// Limits.
const (
	MaxVideoBytesDefault = 500 << 20
	MaxSyllabusPDFBytes  = 20 << 20
	PlayLinkTTL          = 2 * time.Hour
	// CompleteAt is the share of a video that counts as watched: played
	// to the end (the last few seconds of credits may be skipped).
	CompleteAt = 0.95
)

// Notifier delivers in-app notices and email.
type Notifier interface {
	People(ctx context.Context, schoolID string, to []repository.Recipient, msg familynotify.Notice) (int, error)
}

// Service runs learning.
type Service struct {
	repo     *repository.LearningRepository
	store    *media.Store
	signer   *media.Signer
	notify   Notifier
	maxVideo int64
	gateway  string
	proUPI   string // the company's UPI ID for Premium Pro fees
	proPayee string // the name shown with it
	now      func() time.Time
}

// NewService builds the service. maxVideo <= 0 uses the default.
func NewService(repo *repository.LearningRepository, store *media.Store, signer *media.Signer, n Notifier, maxVideo int64) *Service {
	if maxVideo <= 0 {
		maxVideo = MaxVideoBytesDefault
	}
	return &Service{repo: repo, store: store, signer: signer, notify: n, maxVideo: maxVideo, now: time.Now}
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// MaxVideoBytes is the upload limit for a video.
func (s *Service) MaxVideoBytes() int64 { return s.maxVideo }

// Viewer is the signed-in caller.
type Viewer struct {
	UserID string
	Role   model.Role
}

func notFound(what string) error {
	return apperrors.WithMessage(apperrors.ErrNotFound, what+" not found")
}
func bad(msg string) error      { return apperrors.WithMessage(apperrors.ErrInvalidPayload, msg) }
func conflict(msg string) error { return apperrors.WithMessage(apperrors.ErrConflict, msg) }

// text trims s and checks its length.
func text(s, field string, min, max int) (string, error) {
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	if n < min || n > max {
		if min == 0 {
			return "", bad(fmt.Sprintf("%s must be at most %d characters", field, max))
		}
		return "", bad(fmt.Sprintf("%s must be %d to %d characters", field, min, max))
	}
	return s, nil
}

// ValidGrade reports whether g is a standard: Nursery -3 .. 12, not 0.
func ValidGrade(g int) bool { return g >= -3 && g <= 12 && g != 0 }

// GradeName is how a standard reads.
func GradeName(g int) string {
	switch g {
	case -3:
		return "Nursery"
	case -2:
		return "LKG"
	case -1:
		return "UKG"
	}
	return fmt.Sprintf("Class %d", g)
}

// audience is what a viewer may reach in a school.
type audience struct {
	staff     bool // principal, teacher, admin: whole school
	principal bool
	admin     bool
	teacher   bool
	student   *repository.Learner
	children  []repository.Learner
	grades    []int // standards a student or parent may reach
	premium   bool  // the school's Premium package is active today
}

func (s *Service) audienceOf(ctx context.Context, schoolID string, v Viewer) (*audience, error) {
	a := &audience{}
	switch v.Role {
	case model.RoleAdmin:
		a.staff, a.admin = true, true
	case model.RolePrincipal:
		a.staff, a.principal = true, true
	case model.RoleTeacher:
		a.staff, a.teacher = true, true
	case model.RoleStudent:
		l, err := s.repo.LearnerOf(ctx, schoolID, v.UserID)
		if err != nil {
			return nil, err
		}
		a.student = l
		if l != nil && l.GradeLevel != nil {
			a.grades = []int{*l.GradeLevel}
		}
	case model.RoleParent:
		kids, err := s.repo.ChildrenOf(ctx, schoolID, v.UserID)
		if err != nil {
			return nil, err
		}
		a.children = kids
		seen := map[int]bool{}
		for _, k := range kids {
			if k.GradeLevel != nil && !seen[*k.GradeLevel] {
				seen[*k.GradeLevel] = true
				a.grades = append(a.grades, *k.GradeLevel)
			}
		}
	}
	pkg, err := s.repo.PremiumPackage(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	a.premium = pkg.ActiveOn(daily.Today(s.now()))
	return a, nil
}

// learner reports whether the viewer is a student or a parent.
func (a *audience) learner() bool { return a.student != nil || len(a.children) > 0 }

// maxGrade is the highest standard of the student (or of a parent's
// children); ok is false when there is none.
func (a *audience) maxGrade() (int, bool) {
	if len(a.grades) == 0 {
		return 0, false
	}
	m := a.grades[0]
	for _, x := range a.grades[1:] {
		if x > m {
			m = x
		}
	}
	return m, true
}

// reachesGrade reports whether the viewer sees courses of standard g: the
// school's staff every standard; a student their own standard and every
// standard below it (a Class 5 student: Nursery to Class 5, never Class 6);
// a parent what their children see.
func (a *audience) reachesGrade(g int) bool {
	if a.staff {
		return true
	}
	m, ok := a.maxGrade()
	return ok && g <= m
}

// ---------------------------------------------------------------- courses ---

// CourseRequest creates or changes a course. On update, nil leaves a field.
type CourseRequest struct {
	Kind string `json:"kind"`
	// GradeLevels are the course's standards (one or more); a student of
	// the lowest of them or any higher standard sees it. [] (premium and
	// for-everyone courses): every standard. GradeLevel is the older
	// one-standard form; give one or the other.
	GradeLevels *[]int  `json:"gradeLevels,omitempty"`
	GradeLevel  *int    `json:"gradeLevel,omitempty"`
	SubjectID   *string `json:"subjectId,omitempty"`
	// SubjectName is a platform course's subject (English, Mathematics…);
	// "" clears it. A school's course uses subjectId.
	SubjectName *string `json:"subjectName,omitempty"`
	Title       *string `json:"title,omitempty"`
	Description *string `json:"description,omitempty"`
	Status      *string `json:"status,omitempty"`
	// PricePaise is a Premium Pro course's fee in paise (₹100 = 10000),
	// set by the platform admin. Every other course is free.
	PricePaise *int `json:"pricePaise,omitempty"`
}

// Progress is how much of a course a student has watched.
type Progress struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// Course is a course as a viewer sees it.
type Course struct {
	model.LearningCourse
	Platform      bool   `json:"platform"`
	GradeLevels   []int  `json:"gradeLevels,omitempty"`
	GradeName     string `json:"gradeName,omitempty"`
	SubjectName   string `json:"subjectName,omitempty"`
	CreatedByName string `json:"createdByName,omitempty"`
	Videos        int    `json:"videos"`
	ReadyVideos   int    `json:"readyVideos"`
	TotalSeconds  int    `json:"totalSeconds"`
	// Access: OPEN (watch now), STAFF (school staff or the admin), VIEW (a
	// parent sees a Premium Pro course; the student plays it). Premium Pro,
	// for the student, by enrolment: ENROL (may enrol), AWAITING_PAYMENT,
	// PAYMENT_SUBMITTED (waiting for the admin), APPROVED, REJECTED,
	// REVOKED.
	Access    string    `json:"access"`
	Enrolment *Enrol    `json:"enrolment,omitempty"`
	Progress  *Progress `json:"progress,omitempty"`
	CanEdit   bool      `json:"canEdit"`
	Lessons   []Lesson  `json:"lessons,omitempty"`
	// Payment says how to pay a Premium Pro fee (to the company).
	Payment *ProPayment `json:"payment,omitempty"`
	// CertificateID is set once the student has completed the course.
	CertificateID *string `json:"certificateId,omitempty"`
}

// Enrol is a student's Premium Pro enrolment as shown on a course.
type Enrol struct {
	ID                 string     `json:"id"`
	Status             string     `json:"status"`
	Reason             string     `json:"reason,omitempty"`
	DecidedAt          *time.Time `json:"decidedAt,omitempty"`
	AmountPaise        int        `json:"amountPaise"`
	PaymentRef         *string    `json:"paymentRef,omitempty"`
	PaymentSubmittedAt *time.Time `json:"paymentSubmittedAt,omitempty"`
}

// Lesson is a video as a viewer sees it.
type Lesson struct {
	model.LearningVideo
	CanPlay         bool       `json:"canPlay"`
	PositionSeconds int        `json:"positionSeconds,omitempty"`
	CompletedAt     *time.Time `json:"completedAt,omitempty"`
}

// canManage reports whether v may change course c (inSchool: reached
// through a school route).
func (s *Service) canManage(ctx context.Context, schoolID string, c *model.LearningCourse, v Viewer) (bool, error) {
	if c.SchoolID == nil {
		return v.Role == model.RoleAdmin && schoolID == "", nil
	}
	if schoolID == "" || *c.SchoolID != schoolID {
		return false, nil
	}
	switch v.Role {
	case model.RolePrincipal:
		return true, nil
	case model.RoleTeacher:
		if c.CreatedBy != v.UserID || c.GradeLevel == nil {
			return false, nil
		}
		grades, err := s.repo.ClassTeacherGrades(ctx, schoolID, v.UserID)
		if err != nil {
			return false, err
		}
		return allIn(CourseGrades(c), grades), nil
	}
	return false, nil
}

// MaxCourseGrades caps how many standards one course is tagged with.
const MaxCourseGrades = 16

// CourseGrades returns a course's standards, lowest first; nil: every
// standard.
func CourseGrades(c *model.LearningCourse) []int {
	if c.GradeTags == nil {
		if c.GradeLevel != nil {
			return []int{*c.GradeLevel}
		}
		return nil
	}
	var out []int
	for _, p := range strings.Split(strings.Trim(*c.GradeTags, ","), ",") {
		if g, err := strconv.Atoi(p); err == nil {
			out = append(out, g)
		}
	}
	sort.Ints(out)
	return out
}

// setGrades stores a course's standards: the tags, and the lowest as
// GradeLevel. nil or empty: every standard.
func setGrades(c *model.LearningCourse, gs []int) {
	if len(gs) == 0 {
		c.GradeLevel, c.GradeTags = nil, nil
		return
	}
	var b strings.Builder
	b.WriteString(",")
	for _, g := range gs {
		b.WriteString(strconv.Itoa(g) + ",")
	}
	low, tags := gs[0], b.String()
	c.GradeLevel, c.GradeTags = &low, &tags
}

// applyGrades checks and sets the standards a request gives a course.
func applyGrades(c *model.LearningCourse, req CourseRequest, create bool) error {
	if req.GradeLevels != nil && req.GradeLevel != nil {
		return bad("give gradeLevels or gradeLevel, not both")
	}
	var gs []int
	switch {
	case req.GradeLevels != nil:
		gs = append(gs, *req.GradeLevels...)
	case req.GradeLevel != nil:
		gs = []int{*req.GradeLevel}
	case create:
	default:
		return nil // unchanged
	}
	if len(gs) > MaxCourseGrades {
		return bad("a course has at most 16 standards")
	}
	seen := map[int]bool{}
	clean := gs[:0]
	for _, g := range gs {
		if !ValidGrade(g) {
			return bad("each standard must be -3 (Nursery), -2 (LKG), -1 (UKG) or 1 to 12")
		}
		if !seen[g] {
			seen[g] = true
			clean = append(clean, g)
		}
	}
	sort.Ints(clean)
	switch c.Kind {
	case model.CourseGeneral:
		if len(clean) > 0 {
			return bad("a course for everyone has no standard")
		}
	case model.CourseSyllabus:
		if len(clean) == 0 {
			return bad("a syllabus course needs at least one standard (gradeLevels)")
		}
	}
	setGrades(c, clean)
	return nil
}

// GradesName is how a course's standards read: "Class 5 to 7",
// "Class 5, 7", "Nursery to Class 2"; "" for every standard.
func GradesName(gs []int) string {
	if len(gs) == 0 {
		return ""
	}
	if len(gs) == 1 {
		return GradeName(gs[0])
	}
	run := true
	for i := 1; i < len(gs); i++ {
		next := gs[i-1] + 1
		if next == 0 {
			next = 1
		}
		if gs[i] != next {
			run = false
			break
		}
	}
	short := func(g int) string {
		if g >= 1 {
			return strconv.Itoa(g)
		}
		return GradeName(g)
	}
	if run {
		if gs[0] >= 1 {
			return "Class " + short(gs[0]) + " to " + short(gs[len(gs)-1])
		}
		return GradeName(gs[0]) + " to " + GradeName(gs[len(gs)-1])
	}
	parts := make([]string, len(gs))
	for i, g := range gs {
		parts[i] = short(g)
	}
	if gs[0] >= 1 {
		return "Class " + strings.Join(parts, ", ")
	}
	return strings.Join(parts, ", ")
}

func allIn(xs, in []int) bool {
	if len(xs) == 0 {
		return false
	}
	for _, x := range xs {
		if !contains(in, x) {
			return false
		}
	}
	return true
}

func contains(xs []int, x int) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// visible reports whether a viewer may see course c at all, from a school
// route (schoolID set) or the platform route (schoolID "").
func (s *Service) visible(c *model.LearningCourse, schoolID string, v Viewer, a *audience) bool {
	if schoolID == "" { // platform routes: the admin only
		return c.SchoolID == nil && v.Role == model.RoleAdmin
	}
	if c.SchoolID == nil {
		if c.Status != model.CoursePublished && !a.admin {
			return false
		}
		grade := c.GradeLevel == nil || a.reachesGrade(*c.GradeLevel)
		switch c.Kind {
		case model.CoursePremium:
			// The school's package: its staff and its students (of that
			// standard, when the course has one) see it.
			return a.admin || (a.premium && (a.staff || (a.learner() && grade)))
		case model.CoursePremiumPro:
			// The company's: students and their parents, never the
			// school's staff.
			return a.admin || (!a.staff && a.learner() && grade)
		}
		return true
	}
	if *c.SchoolID != schoolID {
		return false
	}
	switch {
	case a.admin, a.principal:
		return true
	case a.teacher:
		return c.Status == model.CoursePublished || (c.Status == model.CourseDraft && c.CreatedBy == v.UserID)
	}
	if c.Status != model.CoursePublished {
		return false
	}
	if c.Kind == model.CourseGeneral {
		return a.student != nil || len(a.children) > 0
	}
	return c.GradeLevel != nil && a.reachesGrade(*c.GradeLevel)
}

// loadCourse returns a course the viewer may see, or "not found".
func (s *Service) loadCourse(ctx context.Context, schoolID, id string, v Viewer) (*model.LearningCourse, *audience, error) {
	c, err := s.repo.Course(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, notFound("course")
	}
	if err != nil {
		return nil, nil, err
	}
	a := &audience{admin: v.Role == model.RoleAdmin, staff: v.Role == model.RoleAdmin}
	if schoolID != "" {
		if a, err = s.audienceOf(ctx, schoolID, v); err != nil {
			return nil, nil, err
		}
	}
	if !s.visible(c, schoolID, v, a) {
		return nil, nil, notFound("course")
	}
	return c, a, nil
}

// manageable loads a course the viewer may change.
func (s *Service) manageable(ctx context.Context, schoolID, id string, v Viewer) (*model.LearningCourse, error) {
	c, _, err := s.loadCourse(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	ok, err := s.canManage(ctx, schoolID, c, v)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the principal, or the class teacher who made it, changes this course")
	}
	return c, nil
}

// CreateCourse makes a draft course in a school (schoolID set) or, for the
// admin, on the platform (schoolID "": always GENERAL, for every school).
func (s *Service) CreateCourse(ctx context.Context, schoolID string, v Viewer, req CourseRequest) (*Course, error) {
	c := model.LearningCourse{ID: uuid.NewString(), Kind: strings.ToUpper(strings.TrimSpace(req.Kind)), Status: model.CourseDraft,
		CreatedBy: v.UserID, CreatedAt: s.now().UTC()}
	c.UpdatedAt = c.CreatedAt
	if schoolID == "" {
		if v.Role != model.RoleAdmin {
			return nil, apperrors.ErrForbidden
		}
		if c.Kind == "" {
			c.Kind = model.CourseGeneral
		}
		if c.Kind == model.CourseSyllabus {
			return nil, bad("a syllabus course belongs to a school; the platform makes GENERAL, PREMIUM and PREMIUM_PRO courses")
		}
		if req.SubjectID != nil {
			return nil, bad("a platform course takes subjectName (subjects of a school are its own)")
		}
	} else {
		if c.Kind == model.CoursePremium || c.Kind == model.CoursePremiumPro {
			return nil, apperrors.WithMessage(apperrors.ErrForbidden, "premium courses come from the platform; a school makes GENERAL and SYLLABUS courses")
		}
		sid := schoolID
		c.SchoolID = &sid
	}
	// Only a Premium Pro course has a price, and only the platform admin
	// makes those (applyCourse refuses a price on any other kind).
	if err := s.applyCourse(ctx, schoolID, &c, req, true); err != nil {
		return nil, err
	}
	if schoolID != "" {
		switch v.Role {
		case model.RolePrincipal:
		case model.RoleTeacher:
			if c.Kind == model.CourseGeneral {
				return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the principal makes a course for the whole school")
			}
			grades, err := s.repo.ClassTeacherGrades(ctx, schoolID, v.UserID)
			if err != nil {
				return nil, err
			}
			if !allIn(CourseGrades(&c), grades) {
				return nil, apperrors.WithMessage(apperrors.ErrForbidden, "a class teacher makes courses only for the standards of their own divisions")
			}
		default:
			return nil, apperrors.ErrForbidden
		}
	}
	if err := s.repo.SaveCourse(ctx, &c); err != nil {
		return nil, err
	}
	return s.GetCourse(ctx, schoolID, c.ID, v)
}

// applyCourse validates req onto c.
func (s *Service) applyCourse(ctx context.Context, schoolID string, c *model.LearningCourse, req CourseRequest, create bool) error {
	if create {
		if !contains3(model.CourseKinds, c.Kind) {
			return bad("kind must be GENERAL, SYLLABUS, PREMIUM or PREMIUM_PRO")
		}
		if req.Title == nil {
			return bad("title is required")
		}
	}
	if req.Title != nil {
		t, err := text(*req.Title, "title", 3, 200)
		if err != nil {
			return err
		}
		c.Title = t
	}
	if req.Description != nil {
		d, err := text(*req.Description, "description", 0, 4000)
		if err != nil {
			return err
		}
		c.Description = d
	}
	if req.PricePaise != nil {
		p := *req.PricePaise
		if p < 0 || p > MaxPricePaise {
			return bad("pricePaise must be 0 to 10000000 (₹1,00,000)")
		}
		if c.Kind != model.CoursePremiumPro && p != 0 {
			return bad("only a Premium Pro course has a price; every other course is free")
		}
		if c.Kind == model.CoursePremiumPro && p < MinProPricePaise {
			return bad("a Premium Pro course costs at least ₹1 (pricePaise 100)")
		}
		c.PricePaise = p
	} else if create && c.Kind == model.CoursePremiumPro {
		return bad("give the Premium Pro course's price (pricePaise, for example 10000 for ₹100)")
	}
	if err := applyGrades(c, req, create); err != nil {
		return err
	}
	if req.SubjectName != nil {
		if c.SchoolID != nil {
			return bad("a school's course takes subjectId (one of the school's subjects)")
		}
		name := strings.Join(strings.Fields(*req.SubjectName), " ")
		switch n := len([]rune(name)); {
		case n == 0:
			c.PlatformSubject = nil
		case n < 2 || n > 60:
			return bad("subjectName is 2 to 60 characters")
		default:
			c.PlatformSubject = &name
		}
	}
	if req.SubjectID != nil {
		sub := strings.TrimSpace(*req.SubjectID)
		if sub == "" {
			c.SubjectID = nil
		} else {
			ok, err := s.repo.SubjectInSchool(ctx, schoolID, sub)
			if err != nil {
				return err
			}
			if !ok {
				return bad("subjectId is not a subject of this school")
			}
			c.SubjectID = &sub
		}
	}
	if req.Status != nil {
		st := strings.ToUpper(strings.TrimSpace(*req.Status))
		if st != model.CourseDraft && st != model.CoursePublished && st != model.CourseArchived {
			return bad("status must be DRAFT, PUBLISHED or ARCHIVED")
		}
		if st == model.CoursePublished && c.Status != model.CoursePublished {
			videos, err := s.repo.Videos(ctx, []string{c.ID})
			if err != nil {
				return err
			}
			ready := 0
			for _, v := range videos {
				if v.Status == model.VideoReady {
					ready++
				}
			}
			if ready == 0 {
				return conflict("add at least one video before publishing")
			}
		}
		c.Status = st
	}
	return nil
}

func contains3(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// UpdateCourse changes a course (title, description, subject, status).
func (s *Service) UpdateCourse(ctx context.Context, schoolID, id string, v Viewer, req CourseRequest) (*Course, error) {
	c, err := s.manageable(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	if req.Kind != "" && !strings.EqualFold(req.Kind, c.Kind) {
		return nil, bad("the kind of a course cannot change; make a new course")
	}
	if c.SchoolID == nil && req.SubjectID != nil {
		return nil, bad("a course for every school takes subjectName, not subjectId")
	}
	if req.PricePaise != nil && *req.PricePaise != c.PricePaise && (c.Kind != model.CoursePremiumPro || v.Role != model.RoleAdmin) {
		return nil, bad("only a Premium Pro course has a price, set by the platform admin")
	}
	if err := s.applyCourse(ctx, schoolID, c, req, false); err != nil {
		return nil, err
	}
	if c.SchoolID != nil && v.Role == model.RoleTeacher {
		// New standards too must be of the class teacher's own divisions.
		grades, err := s.repo.ClassTeacherGrades(ctx, schoolID, v.UserID)
		if err != nil {
			return nil, err
		}
		if !allIn(CourseGrades(c), grades) {
			return nil, apperrors.WithMessage(apperrors.ErrForbidden, "a class teacher makes courses only for the standards of their own divisions")
		}
	}
	c.UpdatedAt = s.now().UTC()
	if err := s.repo.SaveCourse(ctx, c); err != nil {
		return nil, err
	}
	return s.GetCourse(ctx, schoolID, id, v)
}

// ListFilter narrows a course list.
type ListFilter struct {
	Kind       string
	GradeLevel *int
}

// ListCourses lists what the viewer may see in a school (platform courses
// included), or, on the platform route, the platform's courses.
func (s *Service) ListCourses(ctx context.Context, schoolID string, v Viewer, f ListFilter) ([]Course, error) {
	if f.Kind != "" && !contains3(model.CourseKinds, strings.ToUpper(f.Kind)) {
		return nil, bad("kind must be GENERAL, SYLLABUS, PREMIUM or PREMIUM_PRO")
	}
	rf := repository.CourseFilter{SchoolID: schoolID, Kind: strings.ToUpper(f.Kind), GradeLevel: f.GradeLevel}
	var a *audience
	if schoolID == "" {
		if v.Role != model.RoleAdmin {
			return nil, apperrors.ErrForbidden
		}
		rf.PlatformOnly = true
		a = &audience{admin: true, staff: true}
	} else {
		var err error
		if a, err = s.audienceOf(ctx, schoolID, v); err != nil {
			return nil, err
		}
		rf.WithPlatform = true
		switch {
		case a.admin, a.principal:
			rf.AllGrades = true
		case a.teacher:
			rf.AllGrades = true
			rf.Statuses = []string{model.CoursePublished}
			rf.OrOwnDrafts = v.UserID
		case a.student != nil || len(a.children) > 0:
			rf.Statuses = []string{model.CoursePublished}
			if m, ok := a.maxGrade(); ok {
				rf.MaxGrade = &m
			}
		default:
			return []Course{}, nil
		}
	}
	rows, err := s.repo.ListCourses(ctx, rf)
	if err != nil {
		return nil, err
	}
	out := make([]Course, 0, len(rows))
	keep := rows[:0]
	for i := range rows {
		if s.visible(&rows[i], schoolID, v, a) {
			keep = append(keep, rows[i])
		}
	}
	views, err := s.views(ctx, schoolID, v, a, keep, false)
	if err != nil {
		return nil, err
	}
	out = append(out, views...)
	return out, nil
}

// GetCourse returns one course with its lessons.
func (s *Service) GetCourse(ctx context.Context, schoolID, id string, v Viewer) (*Course, error) {
	c, a, err := s.loadCourse(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	views, err := s.views(ctx, schoolID, v, a, []model.LearningCourse{*c}, true)
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// views dresses courses for a viewer: counts, names, access, progress and
// (withLessons) the lessons.
func (s *Service) views(ctx context.Context, schoolID string, v Viewer, a *audience, rows []model.LearningCourse, withLessons bool) ([]Course, error) {
	ids, users, subjects := []string{}, []string{}, []string{}
	for _, c := range rows {
		ids = append(ids, c.ID)
		users = append(users, c.CreatedBy)
		if c.SubjectID != nil {
			subjects = append(subjects, *c.SubjectID)
		}
	}
	videos, err := s.repo.Videos(ctx, ids)
	if err != nil {
		return nil, err
	}
	byCourse := map[string][]model.LearningVideo{}
	videoIDs := []string{}
	for _, vd := range videos {
		byCourse[vd.CourseID] = append(byCourse[vd.CourseID], vd)
		videoIDs = append(videoIDs, vd.ID)
	}
	names, err := s.repo.Names(ctx, users)
	if err != nil {
		return nil, err
	}
	subj := map[string]string{}
	if schoolID != "" {
		if subj, err = s.repo.SubjectNames(ctx, schoolID, subjects); err != nil {
			return nil, err
		}
	}
	enrol := map[string]model.ProEnrolment{}
	progress := map[string]model.LearningProgress{}
	if a.student != nil {
		es, err := s.repo.ProEnrolments(ctx, repository.ProFilter{StudentIDs: []string{v.UserID}, CourseIDs: ids})
		if err != nil {
			return nil, err
		}
		for _, e := range es {
			enrol[e.CourseID] = e
		}
		if progress, err = s.repo.Progress(ctx, schoolID, v.UserID, videoIDs); err != nil {
			return nil, err
		}
	}
	certs := map[string]string{}
	if a.student != nil && schoolID != "" {
		cs, err := s.repo.Certificates(ctx, schoolID, []string{v.UserID})
		if err != nil {
			return nil, err
		}
		for _, c := range cs {
			certs[c.CourseID] = c.ID
		}
	}
	out := make([]Course, 0, len(rows))
	for i := range rows {
		c := rows[i]
		view := Course{LearningCourse: c, Platform: c.SchoolID == nil, CreatedByName: names[c.CreatedBy]}
		view.GradeLevels = CourseGrades(&c)
		view.GradeName = GradesName(view.GradeLevels)
		if c.SubjectID != nil {
			view.SubjectName = subj[*c.SubjectID]
		} else if c.PlatformSubject != nil {
			view.SubjectName = *c.PlatformSubject
		}
		var e *model.ProEnrolment
		if x, ok := enrol[c.ID]; ok && c.Kind == model.CoursePremiumPro {
			e = &x
			view.Enrolment = &Enrol{ID: x.ID, Status: x.Status, Reason: x.Reason, DecidedAt: x.DecidedAt,
				AmountPaise: x.AmountPaise, PaymentRef: x.PaymentRef, PaymentSubmittedAt: x.PaymentSubmittedAt}
		}
		view.Access = accessOf(&c, a, e)
		if view.Access == model.ProAwaitingPayment {
			view.Payment = s.proPayment(e.AmountPaise, c.Title)
		}
		if id, ok := certs[c.ID]; ok {
			view.CertificateID = &id
		}
		if view.CanEdit, err = s.canManage(ctx, schoolID, &c, v); err != nil {
			return nil, err
		}
		done := 0
		for _, vd := range byCourse[c.ID] {
			view.Videos++
			if vd.Status != model.VideoReady {
				continue
			}
			view.ReadyVideos++
			if vd.DurationSeconds != nil {
				view.TotalSeconds += *vd.DurationSeconds
			}
			if p, ok := progress[vd.ID]; ok && p.CompletedAt != nil {
				done++
			}
		}
		if a.student != nil {
			view.Progress = &Progress{Done: done, Total: view.ReadyVideos}
		}
		if withLessons {
			view.Lessons = []Lesson{}
			for _, vd := range byCourse[c.ID] {
				if vd.Status != model.VideoReady && !view.CanEdit && !a.staff {
					continue
				}
				l := Lesson{LearningVideo: vd, CanPlay: vd.Status == model.VideoReady && playable(view.Access)}
				if p, ok := progress[vd.ID]; ok {
					l.PositionSeconds, l.CompletedAt = p.PositionSeconds, p.CompletedAt
				}
				view.Lessons = append(view.Lessons, l)
			}
		}
		out = append(out, view)
	}
	return out, nil
}

// accessOf says how the viewer reaches a course they can see.
func accessOf(c *model.LearningCourse, a *audience, e *model.ProEnrolment) string {
	if a.staff {
		return "STAFF"
	}
	if c.Kind != model.CoursePremiumPro {
		return "OPEN"
	}
	if a.student == nil {
		return "VIEW"
	}
	if e == nil {
		return "ENROL"
	}
	return e.Status
}

func playable(access string) bool {
	return access == "STAFF" || access == "OPEN" || access == model.ProApproved
}

// ----------------------------------------------------------------- videos ---

// VideoRequest adds or changes a lesson. YouTubeURL makes it a link
// (GENERAL and SYLLABUS courses only); otherwise the file is uploaded next.
type VideoRequest struct {
	Title           *string `json:"title,omitempty"`
	Description     *string `json:"description,omitempty"`
	Position        *int    `json:"position,omitempty"`
	DurationSeconds *int    `json:"durationSeconds,omitempty"`
	YouTubeURL      *string `json:"youtubeUrl,omitempty"`
}

var ytID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// YouTubeID extracts the video ID of a youtube.com or youtu.be link.
func YouTubeID(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" {
		return "", false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	var id string
	switch host {
	case "youtube.com", "m.youtube.com", "youtube-nocookie.com":
		switch {
		case u.Path == "/watch":
			id = u.Query().Get("v")
		case strings.HasPrefix(u.Path, "/embed/"):
			id = strings.TrimPrefix(u.Path, "/embed/")
		case strings.HasPrefix(u.Path, "/shorts/"):
			id = strings.TrimPrefix(u.Path, "/shorts/")
		}
	case "youtu.be":
		id = strings.TrimPrefix(u.Path, "/")
	}
	return id, ytID.MatchString(id)
}

// AddVideo adds a lesson to a course the viewer manages.
func (s *Service) AddVideo(ctx context.Context, schoolID, courseID string, v Viewer, req VideoRequest) (*Lesson, error) {
	c, err := s.manageable(ctx, schoolID, courseID, v)
	if err != nil {
		return nil, err
	}
	if c.Status == model.CourseArchived {
		return nil, conflict("the course is archived")
	}
	if req.Title == nil {
		return nil, bad("title is required")
	}
	vd := model.LearningVideo{ID: uuid.NewString(), CourseID: c.ID, Source: model.VideoUpload, Status: model.VideoPending,
		CreatedBy: v.UserID, CreatedAt: s.now().UTC()}
	vd.UpdatedAt = vd.CreatedAt
	if err := s.applyVideo(c, &vd, req); err != nil {
		return nil, err
	}
	if req.Position == nil {
		if vd.Position, err = s.repo.NextPosition(ctx, c.ID); err != nil {
			return nil, err
		}
	}
	if err := s.repo.SaveVideo(ctx, &vd); err != nil {
		return nil, err
	}
	return &Lesson{LearningVideo: vd}, nil
}

func (s *Service) applyVideo(c *model.LearningCourse, vd *model.LearningVideo, req VideoRequest) error {
	if req.Title != nil {
		t, err := text(*req.Title, "title", 3, 200)
		if err != nil {
			return err
		}
		vd.Title = t
	}
	if req.Description != nil {
		d, err := text(*req.Description, "description", 0, 2000)
		if err != nil {
			return err
		}
		vd.Description = d
	}
	if req.Position != nil {
		if *req.Position < 0 || *req.Position > 10000 {
			return bad("position must be 0 to 10000")
		}
		vd.Position = *req.Position
	}
	if req.DurationSeconds != nil {
		if *req.DurationSeconds < 0 || *req.DurationSeconds > 86400 {
			return bad("durationSeconds must be 0 to 86400")
		}
		d := *req.DurationSeconds
		vd.DurationSeconds = &d
	}
	if req.YouTubeURL != nil {
		if c.Kind == model.CoursePremium || c.Kind == model.CoursePremiumPro {
			return bad("a premium video must be uploaded: anyone with a YouTube link can watch it")
		}
		if vd.Source == model.VideoUpload && vd.StorageKey != nil {
			return bad("this lesson has an uploaded file; delete the lesson to use a link instead")
		}
		id, ok := YouTubeID(*req.YouTubeURL)
		if !ok {
			return bad("youtubeUrl must be an https link to a YouTube video")
		}
		vd.Source, vd.YouTubeID, vd.Status = model.VideoYouTube, &id, model.VideoReady
	}
	return nil
}

// loadVideo returns a video and its course, if the viewer may see the
// course.
func (s *Service) loadVideo(ctx context.Context, schoolID, id string, v Viewer) (*model.LearningVideo, *model.LearningCourse, *audience, error) {
	vd, err := s.repo.Video(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, nil, notFound("video")
	}
	if err != nil {
		return nil, nil, nil, err
	}
	c, a, err := s.loadCourse(ctx, schoolID, vd.CourseID, v)
	if err != nil {
		return nil, nil, nil, notFound("video")
	}
	return vd, c, a, nil
}

func (s *Service) manageableVideo(ctx context.Context, schoolID, id string, v Viewer) (*model.LearningVideo, *model.LearningCourse, error) {
	vd, c, _, err := s.loadVideo(ctx, schoolID, id, v)
	if err != nil {
		return nil, nil, err
	}
	ok, err := s.canManage(ctx, schoolID, c, v)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, apperrors.WithMessage(apperrors.ErrForbidden, "only the principal, or the class teacher who made the course, changes its videos")
	}
	return vd, c, nil
}

// UpdateVideo changes a lesson's text, order or length.
func (s *Service) UpdateVideo(ctx context.Context, schoolID, id string, v Viewer, req VideoRequest) (*Lesson, error) {
	vd, c, err := s.manageableVideo(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	if err := s.applyVideo(c, vd, req); err != nil {
		return nil, err
	}
	vd.UpdatedAt = s.now().UTC()
	if err := s.repo.SaveVideo(ctx, vd); err != nil {
		return nil, err
	}
	return &Lesson{LearningVideo: *vd}, nil
}

// DeleteVideo removes a lesson and its file. A published course keeps at
// least one ready video.
func (s *Service) DeleteVideo(ctx context.Context, schoolID, id string, v Viewer) (string, error) {
	vd, c, err := s.manageableVideo(ctx, schoolID, id, v)
	if err != nil {
		return "", err
	}
	if c.Status == model.CoursePublished && vd.Status == model.VideoReady {
		all, err := s.repo.Videos(ctx, []string{c.ID})
		if err != nil {
			return "", err
		}
		ready := 0
		for _, x := range all {
			if x.Status == model.VideoReady {
				ready++
			}
		}
		if ready <= 1 {
			return "", conflict("this is the course's last video; move the course back to draft first")
		}
	}
	if err := s.repo.DeleteVideo(ctx, vd.ID); err != nil {
		return "", err
	}
	if vd.StorageKey != nil {
		_ = s.store.Delete(*vd.StorageKey)
	}
	return c.ID, nil
}

// UploadVideo stores the file of a lesson (MP4 or WebM, checked by its
// bytes) and marks it ready. A new file replaces the old one.
func (s *Service) UploadVideo(ctx context.Context, schoolID, id string, v Viewer, body io.Reader) (*Lesson, error) {
	vd, _, err := s.manageableVideo(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	if vd.Source == model.VideoYouTube {
		return nil, conflict("this lesson is a YouTube link")
	}
	if s.store == nil {
		return nil, apperrors.New(503, "UNAVAILABLE", "video storage is not configured")
	}
	key, kind, size, err := s.store.Put("videos", uuid.NewString(), body, s.maxVideo, media.SniffVideo)
	switch {
	case errors.Is(err, media.ErrTooLarge):
		return nil, apperrors.New(413, "PAYLOAD_TOO_LARGE", fmt.Sprintf("a video may be at most %d MB", s.maxVideo>>20))
	case errors.Is(err, media.ErrBadType):
		return nil, apperrors.New(415, "UNSUPPORTED_MEDIA_TYPE", "upload an MP4 or WebM video")
	case err != nil:
		return nil, err
	}
	old := vd.StorageKey
	vd.StorageKey, vd.MimeType, vd.SizeBytes, vd.Status = &key, &kind.Mime, &size, model.VideoReady
	vd.UpdatedAt = s.now().UTC()
	if err := s.repo.SaveVideo(ctx, vd); err != nil {
		_ = s.store.Delete(key)
		return nil, err
	}
	if old != nil && *old != key {
		_ = s.store.Delete(*old)
	}
	return &Lesson{LearningVideo: *vd}, nil
}

// --------------------------------------------------------------- playing ---

// Play is how to play one video.
type Play struct {
	VideoID   string     `json:"videoId"`
	Source    string     `json:"source"`
	URL       string     `json:"url"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	MimeType  string     `json:"mimeType,omitempty"`
	// PositionSeconds is where the student stopped last time.
	PositionSeconds int `json:"positionSeconds"`
}

// mayPlay reports whether a viewer may play a video of course c.
func (s *Service) mayPlay(ctx context.Context, schoolID string, c *model.LearningCourse, v Viewer, a *audience) (bool, error) {
	if a.staff {
		return true, nil
	}
	if c.Kind != model.CoursePremiumPro {
		return a.learner(), nil
	}
	if a.student == nil {
		return false, nil // a parent sees a Premium Pro course, does not play it
	}
	e, err := s.repo.ProEnrolmentOf(ctx, c.ID, v.UserID)
	if err != nil {
		return false, err
	}
	return e != nil && e.Status == model.ProApproved, nil
}

// Play returns a link to play the video. An uploaded file gets a link
// signed for this user and video for PlayLinkTTL; streamPath turns the
// token into a URL.
//
// A Premium Pro video plays only through PlayPro (the /v1/learning/pro
// route, kept out of the school's audit trail); the school route answers
// "not found" for it, and PlayPro for any other video.
func (s *Service) Play(ctx context.Context, schoolID, id string, v Viewer, streamPath func(token string) string, bind string) (*Play, error) {
	return s.play(ctx, schoolID, id, v, streamPath, bind, false)
}

// PlayPro plays a Premium Pro video for the student who may watch it.
func (s *Service) PlayPro(ctx context.Context, schoolID, id string, v Viewer, streamPath func(token string) string, bind string) (*Play, error) {
	return s.play(ctx, schoolID, id, v, streamPath, bind, true)
}

func (s *Service) play(ctx context.Context, schoolID, id string, v Viewer, streamPath func(token string) string, bind string, pro bool) (*Play, error) {
	vd, c, a, err := s.loadVideo(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	if schoolID != "" && (c.Kind == model.CoursePremiumPro) != pro {
		return nil, notFound("video")
	}
	if vd.Status != model.VideoReady {
		return nil, conflict("this video is not uploaded yet")
	}
	ok, err := s.mayPlay(ctx, schoolID, c, v, a)
	if err != nil {
		return nil, err
	}
	if !ok {
		if c.Kind == model.CoursePremiumPro && a.student != nil {
			return nil, apperrors.WithMessage(apperrors.ErrForbidden, "enrol, pay the course fee and wait for approval to watch")
		}
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "you cannot play this video")
	}
	p := &Play{VideoID: vd.ID, Source: vd.Source}
	if a.student != nil {
		pr, err := s.repo.Progress(ctx, schoolID, v.UserID, []string{vd.ID})
		if err != nil {
			return nil, err
		}
		p.PositionSeconds = pr[vd.ID].PositionSeconds
	}
	if vd.Source == model.VideoYouTube && vd.YouTubeID != nil {
		p.URL = "https://www.youtube-nocookie.com/embed/" + *vd.YouTubeID
		return p, nil
	}
	exp := s.now().Add(PlayLinkTTL).UTC()
	p.URL = streamPath(s.signer.Sign(media.Claims{VideoID: vd.ID, UserID: v.UserID, SchoolID: schoolID, Expires: exp.Unix(), Bind: bind}))
	p.ExpiresAt = &exp
	if vd.MimeType != nil {
		p.MimeType = *vd.MimeType
	}
	return p, nil
}

// Stream is an opened video file.
type Stream struct {
	Key      string
	MimeType string
	Modified time.Time
}

// OpenStream checks a play link and that its user may still watch the
// video (an account deactivated or an enrolment revoked stops playback at
// once), then returns the file to serve.
//
// bindCookie is the browser's play cookie: the link streams only with the
// cookie it was made for, so a link copied to another browser, device or
// person is "not found" even while it has not expired.
func (s *Service) OpenStream(ctx context.Context, token, bindCookie string) (*Stream, error) {
	cl, err := s.signer.Verify(token, s.now())
	if err != nil || !media.BindMatches(cl, bindCookie) {
		return nil, notFound("video")
	}
	role, ok, err := s.repo.ActiveUser(ctx, cl.SchoolID, cl.UserID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, notFound("video")
	}
	v := Viewer{UserID: cl.UserID, Role: role}
	vd, c, a, err := s.loadVideo(ctx, cl.SchoolID, cl.VideoID, v)
	if err != nil || vd.StorageKey == nil {
		return nil, notFound("video")
	}
	if ok, err := s.mayPlay(ctx, cl.SchoolID, c, v, a); err != nil || !ok {
		return nil, notFound("video")
	}
	mime := "video/mp4"
	if vd.MimeType != nil {
		mime = *vd.MimeType
	}
	return &Stream{Key: *vd.StorageKey, MimeType: mime, Modified: vd.UpdatedAt}, nil
}

// Store gives the handler the file store (to serve a stream).
func (s *Service) Store() *media.Store { return s.store }

// ProgressRequest records how far a student watched.
type ProgressRequest struct {
	PositionSeconds int  `json:"positionSeconds"`
	DurationSeconds int  `json:"durationSeconds,omitempty"`
	Completed       bool `json:"completed,omitempty"`
}

// RecordProgress saves a student's position on a video they may play. It
// is complete at CompleteAt of the length, or when the player says ended.
func (s *Service) RecordProgress(ctx context.Context, schoolID, id string, v Viewer, req ProgressRequest) (*model.LearningProgress, error) {
	return s.recordProgress(ctx, schoolID, id, v, req, false)
}

// RecordProgressPro saves progress on a Premium Pro video (its own route,
// like PlayPro).
func (s *Service) RecordProgressPro(ctx context.Context, schoolID, id string, v Viewer, req ProgressRequest) (*model.LearningProgress, error) {
	return s.recordProgress(ctx, schoolID, id, v, req, true)
}

func (s *Service) recordProgress(ctx context.Context, schoolID, id string, v Viewer, req ProgressRequest, pro bool) (*model.LearningProgress, error) {
	if v.Role != model.RoleStudent {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "only students record progress")
	}
	vd, c, a, err := s.loadVideo(ctx, schoolID, id, v)
	if err != nil {
		return nil, err
	}
	if (c.Kind == model.CoursePremiumPro) != pro {
		return nil, notFound("video")
	}
	ok, err := s.mayPlay(ctx, schoolID, c, v, a)
	if err != nil {
		return nil, err
	}
	if !ok || vd.Status != model.VideoReady {
		return nil, apperrors.WithMessage(apperrors.ErrForbidden, "you cannot play this video")
	}
	if req.PositionSeconds < 0 || req.PositionSeconds > 86400 || req.DurationSeconds < 0 || req.DurationSeconds > 86400 {
		return nil, bad("positionSeconds and durationSeconds must be 0 to 86400")
	}
	length := req.DurationSeconds
	if vd.DurationSeconds != nil && *vd.DurationSeconds > 0 {
		length = *vd.DurationSeconds
	}
	p := &model.LearningProgress{VideoID: vd.ID, StudentID: v.UserID, SchoolID: schoolID, PositionSeconds: req.PositionSeconds}
	// Done when played to the end: the position must reach CompleteAt of
	// the length. The player's "ended" flag counts only when the length is
	// unknown (a YouTube lesson).
	if (length > 0 && float64(req.PositionSeconds) >= CompleteAt*float64(length)) || (length == 0 && req.Completed) {
		now := s.now().UTC()
		p.CompletedAt = &now
	}
	if err := s.repo.SaveProgress(ctx, p); err != nil {
		return nil, err
	}
	if p.CompletedAt != nil {
		if _, err := s.certify(ctx, schoolID, c, v.UserID); err != nil {
			return nil, err
		}
	}
	got, err := s.repo.Progress(ctx, schoolID, v.UserID, []string{vd.ID})
	if err != nil {
		return nil, err
	}
	out := got[vd.ID]
	return &out, nil
}
