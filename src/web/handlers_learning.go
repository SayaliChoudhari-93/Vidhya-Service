package web

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"vidhya-service/src/app"
	"vidhya-service/src/apperrors"
	"vidhya-service/src/logger"
	"vidhya-service/src/model"
	"vidhya-service/src/platform/media"
	"vidhya-service/src/repository"
	"vidhya-service/src/services/learning"
	"vidhya-service/src/util"
)

// Audit actions of learning (the platform-wide ones carry no school).
const (
	ActionSyllabusCreated = "SYLLABUS_CREATED"
	ActionSyllabusUpdated = "SYLLABUS_UPDATED"
	ActionSyllabusDeleted = "SYLLABUS_DELETED"
	ActionSyllabusFile    = "SYLLABUS_FILE_UPLOADED"
	ActionCourseCreated   = "COURSE_CREATED"
	ActionCourseUpdated   = "COURSE_UPDATED"
	ActionVideoAdded      = "COURSE_VIDEO_ADDED"
	ActionVideoUpdated    = "COURSE_VIDEO_UPDATED"
	ActionVideoDeleted    = "COURSE_VIDEO_DELETED"
	ActionVideoUploaded   = "COURSE_VIDEO_UPLOADED"
)

// uploadRouteName marks the routes that take a file body: the global 1 MiB
// body limit skips them and the handler applies its own (BodyLimitMiddleware).
const uploadRouteName = "upload"

func learningViewer(r *http.Request) learning.Viewer {
	c := ClaimsFromContext(r.Context())
	return learning.Viewer{UserID: c.UserID, Role: c.Role}
}

func gradeQuery(r *http.Request) (*int, error) {
	v := strings.TrimSpace(r.URL.Query().Get("gradeLevel"))
	if v == "" {
		return nil, nil
	}
	g, err := strconv.Atoi(v)
	if err != nil {
		return nil, apperrors.WithMessage(apperrors.ErrInvalidPayload, "gradeLevel must be a number")
	}
	return &g, nil
}

// allowLongTransfer lifts the server's read and write deadlines for one
// request that moves a large file (an upload or a video stream).
func allowLongTransfer(w http.ResponseWriter, d time.Duration) {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(d))
	_ = rc.SetWriteDeadline(time.Now().Add(d))
}

// limitUpload caps an upload body at max (plus a little) and refuses a
// declared length above it before reading anything.
func limitUpload(w http.ResponseWriter, r *http.Request, max int64) error {
	if r.ContentLength > max {
		return apperrors.New(http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "file too large")
	}
	r.Body = http.MaxBytesReader(w, r.Body, max+1)
	return nil
}

// --------------------------------------------------------------- syllabi ---

// handleListSyllabi handles GET .../syllabi?gradeLevel=&academicYear=:
// every standard for staff, the student's own, a parent's children's.
func handleListSyllabi(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		g, err := gradeQuery(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.LearningService.ListSyllabi(r.Context(), schoolID, learningViewer(r), g, r.URL.Query().Get("academicYear"))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleCreateSyllabus handles POST .../syllabi (principal).
func handleCreateSyllabus(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req learning.SyllabusRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.CreateSyllabus(r.Context(), schoolID, learningViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, ActionSyllabusCreated, "syllabus", out.ID)
		util.WriteCreated(w, out)
	}
}

// handleGetSyllabus handles GET .../syllabi/{syllabus_id}.
func handleGetSyllabus(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := own(r.Context(), a, schoolID, ref{repository.ResSyllabus, mux.Vars(r)["syllabus_id"]}); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.GetSyllabus(r.Context(), schoolID, mux.Vars(r)["syllabus_id"], learningViewer(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

// handleUpdateSyllabus handles PUT .../syllabi/{syllabus_id} (principal).
func handleUpdateSyllabus(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["syllabus_id"]
		if err := own(r.Context(), a, schoolID, ref{repository.ResSyllabus, id}); err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req learning.SyllabusRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.UpdateSyllabus(r.Context(), schoolID, id, learningViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, ActionSyllabusUpdated, "syllabus", id)
		util.WriteOK(w, out)
	}
}

// handleDeleteSyllabus handles DELETE .../syllabi/{syllabus_id} (principal).
func handleDeleteSyllabus(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["syllabus_id"]
		if err := own(r.Context(), a, schoolID, ref{repository.ResSyllabus, id}); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := a.LearningService.DeleteSyllabus(r.Context(), schoolID, id, learningViewer(r)); err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, ActionSyllabusDeleted, "syllabus", id)
		util.WriteNoContent(w)
	}
}

// handleUploadSyllabusFile handles PUT .../syllabi/{syllabus_id}/file: the
// raw PDF as the body (principal; at most 20 MB). X-File-Name names it.
func handleUploadSyllabusFile(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["syllabus_id"]
		if err := own(r.Context(), a, schoolID, ref{repository.ResSyllabus, id}); err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := limitUpload(w, r, learning.MaxSyllabusPDFBytes); err != nil {
			util.WriteError(w, r, err)
			return
		}
		allowLongTransfer(w, 10*time.Minute)
		out, err := a.LearningService.UploadSyllabusFile(r.Context(), schoolID, id, learningViewer(r), r.Header.Get("X-File-Name"), r.Body)
		if err != nil {
			util.WriteError(w, r, uploadError(err))
			return
		}
		recordAudit(r, a, ActionSyllabusFile, "syllabus", id)
		util.WriteOK(w, out)
	}
}

// uploadError turns a body cut off by MaxBytesReader into a 413.
func uploadError(err error) error {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return apperrors.New(http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "file too large")
	}
	return err
}

// handleSyllabusFile handles GET .../syllabi/{syllabus_id}/file: the PDF,
// for whoever may read the syllabus.
func handleSyllabusFile(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["syllabus_id"]
		if err := own(r.Context(), a, schoolID, ref{repository.ResSyllabus, id}); err != nil {
			util.WriteError(w, r, err)
			return
		}
		f, st, name, err := a.LearningService.OpenSyllabusFile(r.Context(), schoolID, id, learningViewer(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `inline; filename="`+name+`"`)
		w.Header().Set("Cache-Control", "private, no-store")
		http.ServeContent(w, r, "", st, f)
	}
}

// --------------------------------------------------------------- courses ---

// handleListCourses handles GET .../learning/courses?kind=&gradeLevel=:
// what the caller may see, platform courses included.
func handleListCourses(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		g, err := gradeQuery(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.LearningService.ListCourses(r.Context(), schoolID, learningViewer(r), learning.ListFilter{Kind: r.URL.Query().Get("kind"), GradeLevel: g})
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleCreateCourse handles POST .../learning/courses (principal; a class
// teacher for their own standard, SYLLABUS or PREMIUM).
func handleCreateCourse(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req learning.CourseRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.CreateCourse(r.Context(), schoolID, learningViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, ActionCourseCreated, "course", out.ID)
		util.WriteCreated(w, out)
	}
}

// handleGetCourse handles GET .../learning/courses/{course_id}: the course
// and its lessons, if the caller may see it (a platform course too).
func handleGetCourse(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.GetCourse(r.Context(), schoolID, mux.Vars(r)["course_id"], learningViewer(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

// handleUpdateCourse handles PUT .../learning/courses/{course_id}.
func handleUpdateCourse(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req learning.CourseRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.UpdateCourse(r.Context(), schoolID, mux.Vars(r)["course_id"], learningViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, ActionCourseUpdated, "course", out.ID)
		util.WriteOK(w, out)
	}
}

// handleAddVideo handles POST .../learning/courses/{course_id}/videos: a
// lesson (title; a YouTube link, or the file uploaded next).
func handleAddVideo(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req learning.VideoRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.AddVideo(r.Context(), schoolID, mux.Vars(r)["course_id"], learningViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, ActionVideoAdded, "course", out.CourseID)
		util.WriteCreated(w, out)
	}
}

// handleUpdateVideo handles PUT .../learning/videos/{video_id}.
func handleUpdateVideo(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req learning.VideoRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.UpdateVideo(r.Context(), schoolID, mux.Vars(r)["video_id"], learningViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, ActionVideoUpdated, "course", out.CourseID)
		util.WriteOK(w, out)
	}
}

// handleDeleteVideo handles DELETE .../learning/videos/{video_id}.
func handleDeleteVideo(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		courseID, err := a.LearningService.DeleteVideo(r.Context(), schoolID, mux.Vars(r)["video_id"], learningViewer(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, ActionVideoDeleted, "course", courseID)
		util.WriteNoContent(w)
	}
}

// handleUploadVideo handles PUT .../learning/videos/{video_id}/file: the
// raw MP4 or WebM as the body.
func handleUploadVideo(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if err := limitUpload(w, r, a.LearningService.MaxVideoBytes()); err != nil {
			util.WriteError(w, r, err)
			return
		}
		allowLongTransfer(w, time.Hour)
		out, err := a.LearningService.UploadVideo(r.Context(), schoolID, mux.Vars(r)["video_id"], learningViewer(r), r.Body)
		if err != nil {
			util.WriteError(w, r, uploadError(err))
			return
		}
		recordAudit(r, a, ActionVideoUploaded, "course", out.CourseID)
		util.WriteOK(w, out)
	}
}

// playCookieName is the httpOnly cookie that binds play links to the
// browser that asked for them (see playBinding).
const playCookieName = "vidhya_play"

// playBinding returns the BindHash to put in a play link, setting the
// browser's play cookie first when it has none. The cookie is httpOnly (no
// script reads it), SameSite=Strict, Secure in production and sent only to
// the stream path; so a copied link plays nowhere but in this browser.
func playBinding(w http.ResponseWriter, r *http.Request, a *app.App) string {
	if c, err := r.Cookie(playCookieName); err == nil && validPlayCookie(c.Value) {
		return media.BindHash(c.Value)
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "" // a link bound to nothing never plays
	}
	v := base64.RawURLEncoding.EncodeToString(raw)
	http.SetCookie(w, &http.Cookie{
		Name:     playCookieName,
		Value:    v,
		Path:     a.Config.Server.URLPrefix + "/v1/media/videos/",
		MaxAge:   int((learning.PlayLinkTTL + time.Hour).Seconds()),
		HttpOnly: true,
		Secure:   a.Config.IsProduction(),
		SameSite: http.SameSiteStrictMode,
	})
	return media.BindHash(v)
}

func validPlayCookie(v string) bool {
	b, err := base64.RawURLEncoding.DecodeString(v)
	return err == nil && len(b) == 32
}

func streamPath(a *app.App) func(string) string {
	return func(tok string) string { return a.Config.Server.URLPrefix + "/v1/media/videos/" + tok }
}

// handlePlayVideo handles POST .../learning/videos/{video_id}/play: a
// two-hour link to play the video, signed for the caller alone.
func handlePlayVideo(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.Play(r.Context(), schoolID, mux.Vars(r)["video_id"], learningViewer(r), streamPath(a), playBinding(w, r, a))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		util.WriteOK(w, out)
	}
}

// handleVideoProgress handles POST .../learning/videos/{video_id}/progress
// (student).
func handleVideoProgress(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		var req learning.ProgressRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.RecordProgress(r.Context(), schoolID, mux.Vars(r)["video_id"], learningViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

// handleStreamVideo handles GET /v1/media/videos/{token}: the video bytes
// (with ranges, for seeking). No bearer token: a <video> element cannot
// send one. The signed link names one user and one video, expires, and is
// bound to the browser's play cookie; the user's right to watch (an
// approved enrolment, for Premium Pro) is checked again on every request.
func handleStreamVideo(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie := ""
		if c, err := r.Cookie(playCookieName); err == nil {
			cookie = c.Value
		}
		st, err := a.LearningService.OpenStream(r.Context(), mux.Vars(r)["token"], cookie)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if media.IsRemote(st.Key) {
			// In S3: send the browser to a short-lived signed S3 address.
			// The user's right to watch was checked just above.
			u, err := a.LearningService.Store().RemoteURL(r.Context(), st.Key, st.MimeType, 5*time.Minute)
			if err != nil {
				logger.Log.ErrorCtx(r.Context(), "MEDIA_S3_SIGN_FAILED", "could not sign an S3 address for a video: %v", err)
				util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrNotFound, "video not found"))
				return
			}
			w.Header().Set("Cache-Control", "private, no-store")
			http.Redirect(w, r, u, http.StatusFound)
			return
		}
		f, mod, err := a.LearningService.Store().Open(r.Context(), st.Key)
		if err != nil {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrNotFound, "video not found"))
			return
		}
		defer f.Close()
		allowLongTransfer(w, 3*time.Hour)
		h := w.Header()
		h.Set("Content-Type", st.MimeType)
		h.Set("Content-Disposition", "inline")
		h.Set("Cache-Control", "private, no-store")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		http.ServeContent(w, r, "", mod, f)
	}
}

// ------------------------------------------------------------ enrolments ---

// handleListEnrolments handles GET .../learning/enrolments?status=: the
// enrolments of the school's former paid courses, kept as history.
func handleListEnrolments(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.LearningService.ListEnrolments(r.Context(), schoolID, learningViewer(r), r.URL.Query().Get("status"))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleStudentLearning handles GET .../students/{student_id}/learning: a
// student's courses and progress (their parents, teachers, the principal).
func handleStudentLearning(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// studentScope resolves the school and applies the usual student
		// rules: a teacher only for divisions they teach, a parent only for
		// their own child (not under a court-order block), a student self.
		schoolID, id, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.LearningService.StudentLearning(r.Context(), schoolID, id, learningViewer(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// ------------------------------------------------- platform (admin only) ---
// Courses for every school (first aid, fire safety): GENERAL, no school.

// handlePlatformCourses handles GET /v1/learning/courses.
func handlePlatformCourses(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := a.LearningService.ListCourses(r.Context(), "", learningViewer(r), learning.ListFilter{})
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, rows)
	}
}

// handleCreatePlatformCourse handles POST /v1/learning/courses.
func handleCreatePlatformCourse(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req learning.CourseRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.CreateCourse(r.Context(), "", learningViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, ActionCourseCreated, "course", out.ID)
		util.WriteCreated(w, out)
	}
}

// handleGetPlatformCourse handles GET /v1/learning/courses/{course_id}.
func handleGetPlatformCourse(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out, err := a.LearningService.GetCourse(r.Context(), "", mux.Vars(r)["course_id"], learningViewer(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		util.WriteOK(w, out)
	}
}

// handleUpdatePlatformCourse handles PUT /v1/learning/courses/{course_id}.
func handleUpdatePlatformCourse(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req learning.CourseRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.UpdateCourse(r.Context(), "", mux.Vars(r)["course_id"], learningViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, ActionCourseUpdated, "course", out.ID)
		util.WriteOK(w, out)
	}
}

// handleAddPlatformVideo handles POST /v1/learning/courses/{course_id}/videos.
func handleAddPlatformVideo(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req learning.VideoRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.AddVideo(r.Context(), "", mux.Vars(r)["course_id"], learningViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, ActionVideoAdded, "course", out.CourseID)
		util.WriteCreated(w, out)
	}
}

// handleUpdatePlatformVideo handles PUT /v1/learning/videos/{video_id}.
func handleUpdatePlatformVideo(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req learning.VideoRequest
		if err := util.DecodeJSON(r, &req); err != nil {
			util.WriteError(w, r, err)
			return
		}
		out, err := a.LearningService.UpdateVideo(r.Context(), "", mux.Vars(r)["video_id"], learningViewer(r), req)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, ActionVideoUpdated, "course", out.CourseID)
		util.WriteOK(w, out)
	}
}

// handleDeletePlatformVideo handles DELETE /v1/learning/videos/{video_id}.
func handleDeletePlatformVideo(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		courseID, err := a.LearningService.DeleteVideo(r.Context(), "", mux.Vars(r)["video_id"], learningViewer(r))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		recordAudit(r, a, ActionVideoDeleted, "course", courseID)
		util.WriteNoContent(w)
	}
}

// handleUploadPlatformVideo handles PUT /v1/learning/videos/{video_id}/file.
func handleUploadPlatformVideo(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := limitUpload(w, r, a.LearningService.MaxVideoBytes()); err != nil {
			util.WriteError(w, r, err)
			return
		}
		allowLongTransfer(w, time.Hour)
		out, err := a.LearningService.UploadVideo(r.Context(), "", mux.Vars(r)["video_id"], learningViewer(r), r.Body)
		if err != nil {
			util.WriteError(w, r, uploadError(err))
			return
		}
		recordAudit(r, a, ActionVideoUploaded, "course", out.CourseID)
		util.WriteOK(w, out)
	}
}

// handlePlayPlatformVideo handles POST /v1/learning/videos/{video_id}/play
// (the admin previews a platform video).
func handlePlayPlatformVideo(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out, err := a.LearningService.Play(r.Context(), "", mux.Vars(r)["video_id"], learningViewer(r), streamPath(a), playBinding(w, r, a))
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		util.WriteOK(w, out)
	}
}

// ------------------------------------------------- fees and certificates ---

// handleStudentCertificates handles GET .../students/{student_id}/certificates.
func handleStudentCertificates(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, id, err := studentScope(r, a)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		rows, err := a.LearningService.StudentCertificates(r.Context(), schoolID, id)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		if hideProFrom(ClaimsFromContext(r.Context()).Role) {
			kept := rows[:0]
			for _, c := range rows {
				if c.CourseKind != model.CoursePremiumPro {
					kept = append(kept, c)
				}
			}
			rows = kept
		}
		util.WriteOK(w, rows)
	}
}

// hideProFrom reports whether a role of the school must not see Premium Pro
// (the student's own business with the company): every role but the
// student, a parent and the platform admin.
func hideProFrom(role model.Role) bool {
	return role != model.RoleStudent && role != model.RoleParent && role != model.RoleAdmin
}

// handleCertificatePDF handles GET .../learning/certificates/{certificate_id}/pdf.
// Whoever may see the student (the student, their parents, their teachers,
// the principal, the admin) may download it; a Premium Pro certificate only
// the student, their parents and the admin.
func handleCertificatePDF(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		schoolID, err := resolveSchoolID(r)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		id := mux.Vars(r)["certificate_id"]
		if err := own(r.Context(), a, schoolID, ref{repository.ResLearningCertificate, id}); err != nil {
			util.WriteError(w, r, err)
			return
		}
		c, err := a.LearningService.LoadCertificate(r.Context(), schoolID, id)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		claims := ClaimsFromContext(r.Context())
		if c.CourseKind == model.CoursePremiumPro && hideProFrom(claims.Role) {
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrNotFound, "certificate not found"))
			return
		}
		if err := CanAccessStudent(r.Context(), a, claims, c.StudentID); err != nil {
			// Not found rather than forbidden: do not confirm it exists.
			util.WriteError(w, r, apperrors.WithMessage(apperrors.ErrNotFound, "certificate not found"))
			return
		}
		b, err := a.LearningService.CertificatePDF(r.Context(), c)
		if err != nil {
			util.WriteError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `attachment; filename="certificate-`+c.Serial+`.pdf"`)
		w.Header().Set("Cache-Control", "private, no-store")
		_, _ = w.Write(b)
	}
}
