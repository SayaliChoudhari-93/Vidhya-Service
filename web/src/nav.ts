// The navigation plan from the design boards ("Main navigation map"):
//   top bar = who and where you are; side menu = sections and pages;
//   tabs = views of one thing. Every API operation in the catalog is placed
//   on at least one tab (src/test/coverage.test.ts proves it), and a page
//   or tab is shown only to roles that may call at least one of its
//   operations, so the UI never shows a door the backend will refuse.
//
// Operation keys use "~" for /v1/schools/{school_id}.
import { allowed, op, type Role } from "./api/catalog";

export type View =
  | "dashboard" | "register" | "marks" | "counter" | "inbox" | "concerns" | "complaints" | "emergency"
  | "mfa" | "profile" | "myclasses" | "timetable" | "schooltimetable" | "monthly" | "examcalendar" | "trends"
  | "insights" | "orgchart" | "departments" | "rolepermissions"
  | "learning" | "learningplatform" | "enrolments" | "learningprogress" | "syllabus" | "promine" | "proadmin" | "premiumpackages" | "packagebuy" | "packageorders";

// pickers: which list fills a record on this tab, when not the usual one
// (the staff tab picks from STAFF users, not every account).
export interface Tab { id: string; label: string; ops: string[]; view?: View; roles?: Role[]; pickers?: Record<string, string> }
export interface Page {
  id: string; label: string; module?: string; tabs: Tab[];
  /** The page is about one record: tabs get this ID from a picker, the
   * parent's child switcher, or (student) the signed-in user. */
  record?: "student_id" | "class_id" | "exam_id" | "activity_id" | "meeting_id";
  roles?: Role[];
}
export interface Section { id: string; label: string; pages: Page[] }

const studentOps = (p: string) => [`GET ~/students/{student_id}/${p}`];

export const SECTIONS: Section[] = [
  { id: "overview", label: "Overview", pages: [
    { id: "home", label: "Dashboard", tabs: [
      { id: "today", label: "Today", view: "dashboard", ops: [
        "GET ~/analytics/dashboard", "GET ~/alerts", "GET ~/me/children", "GET ~/me/classes",
        "GET ~/me/timetable", "GET ~/me/activities", "GET ~/me/meetings", "GET ~/announcements"] },
      { id: "trends", label: "Trends", view: "trends", ops: ["GET ~/analytics/trends"], roles: ["ADMIN", "PRINCIPAL", "STAFF"] },
    ] },
    { id: "school", label: "School at a glance", tabs: [
      { id: "insights", label: "Charts", view: "insights", ops: ["GET ~/analytics/insights"] },
      { id: "org-chart", label: "Organisation chart", view: "orgchart", ops: ["GET ~/org-chart"] },
    ] },
    { id: "platform", label: "Platform", tabs: [
      { id: "schools", label: "Schools", ops: ["GET /v1/schools", "POST /v1/schools", "GET ~", "PUT ~", "DELETE ~", "POST ~/activate"], roles: ["ADMIN"] },
      { id: "onboard", label: "Onboard a school", ops: ["POST /v1/onboarding/schools"] },
      { id: "health", label: "Health", ops: ["GET /v1/platform/health", "GET /metrics", "GET /health", "GET /livez", "GET /readyz", "GET /version"], roles: ["ADMIN"] },
    ] },
  ] },
  { id: "academics", label: "Academics", pages: [
    { id: "classes", label: "Classes and divisions", tabs: [
      { id: "divisions", label: "Divisions", ops: ["GET ~/grades", "GET ~/classes", "POST ~/classes", "POST ~/classes/divisions", "GET ~/classes/{class_id}", "PUT ~/classes/{class_id}", "DELETE ~/classes/{class_id}"], roles: ["ADMIN", "PRINCIPAL", "ACCOUNTANT", "STAFF"] },
      { id: "class-subjects", label: "Subjects and teachers", ops: ["GET ~/classes/{class_id}/subjects", "POST ~/classes/{class_id}/subjects", "DELETE ~/classes/{class_id}/subjects/{class_subject_id}"], roles: ["ADMIN", "PRINCIPAL", "STAFF"] },
      { id: "subjects", label: "Subjects", ops: ["GET ~/subjects", "POST ~/subjects", "PUT ~/subjects/{subject_id}", "DELETE ~/subjects/{subject_id}"], roles: ["ADMIN", "PRINCIPAL"] },
    ] },
    { id: "my-classes", label: "My classes", roles: ["ADMIN", "TEACHER", "STUDENT", "PARENT"], tabs: [
      { id: "classes", label: "My classes", view: "myclasses", ops: ["GET ~/me/classes", "GET ~/me/class", "GET ~/classes/{class_id}", "GET ~/classes/{class_id}/subjects", "GET ~/subjects", "GET ~/classes"] },
    ] },
    { id: "timetable", label: "Timetable", module: "TIMETABLE", tabs: [
      { id: "class", label: "Class timetable", view: "timetable", ops: ["GET ~/classes/{class_id}/timetable", "POST ~/timetable", "PUT ~/timetable/{slot_id}", "DELETE ~/timetable/{slot_id}"] },
      { id: "school", label: "Whole school", view: "schooltimetable", ops: ["GET ~/timetable"], roles: ["ADMIN", "PRINCIPAL", "STAFF"] },
      { id: "mine", label: "My timetable", ops: ["GET ~/me/timetable"] },
    ] },
    { id: "homework", label: "Homework", module: "HOMEWORK", tabs: [
      { id: "homework", label: "Homework", ops: ["GET ~/classes/{class_id}/homework", "POST ~/homework", "PUT ~/homework/{homework_id}", "DELETE ~/homework/{homework_id}"] },
    ] },
    { id: "calendar", label: "Calendar", tabs: [
      { id: "holidays", label: "Holidays", ops: ["GET ~/holidays", "POST ~/holidays", "PUT ~/holidays/{holiday_id}", "DELETE ~/holidays/{holiday_id}"] },
      { id: "years", label: "Academic years", ops: ["GET ~/academic-years", "POST ~/academic-years"] },
      { id: "terms", label: "Terms", ops: ["GET ~/academic-years/{year_id}/terms", "POST ~/academic-years/{year_id}/terms", "PUT ~/academic-years/{year_id}/terms/{term_id}", "DELETE ~/academic-years/{year_id}/terms/{term_id}"] },
    ] },
  ] },
  { id: "attendance", label: "Attendance", pages: [
    { id: "attendance", label: "Attendance", module: "ATTENDANCE", tabs: [
      { id: "register", label: "Mark a class", view: "register", ops: ["POST ~/attendance/bulk", "GET ~/classes/{class_id}/attendance"] },
      { id: "student", label: "One student", ops: ["GET ~/students/{student_id}/attendance/summary", "GET ~/students/{student_id}/attendance", "GET ~/students/{student_id}/attendance/export.csv", "POST ~/attendance", "DELETE ~/attendance/{attendance_id}"] },
      { id: "monthly", label: "Monthly register", view: "monthly", ops: ["GET ~/classes/{class_id}/attendance-register"] },
      { id: "staff", label: "Staff attendance", ops: ["GET ~/teacher-attendance", "POST ~/teacher-attendance"] },
    ] },
  ] },
  { id: "exams", label: "Exams", pages: [
    { id: "exams", label: "Exams", module: "EXAMS", tabs: [
      { id: "calendar", label: "Exam calendar", view: "examcalendar", ops: ["GET ~/exams"], roles: ["ADMIN", "PRINCIPAL"] },
      { id: "exams", label: "Exams", ops: ["GET ~/classes/{class_id}/exams", "POST ~/exams", "POST ~/exams/standard", "GET ~/exams/{exam_id}", "PUT ~/exams/{exam_id}", "DELETE ~/exams/{exam_id}"] },
      { id: "marks", label: "Enter marks", view: "marks", ops: ["GET ~/exams/{exam_id}/results", "POST ~/exams/{exam_id}/results/bulk", "POST ~/exams/{exam_id}/results", "PUT ~/exams/{exam_id}/results/{result_id}", "DELETE ~/exams/{exam_id}/results/{result_id}"] },
      { id: "publish", label: "Publish and finalise", ops: ["POST ~/exams/{exam_id}/publish", "POST ~/exams/{exam_id}/unpublish", "POST ~/exams/{exam_id}/finalise"] },
      { id: "report-cards", label: "Report cards", ops: ["GET ~/students/{student_id}/marksheet/report", "GET ~/students/{student_id}/marksheet", "GET ~/students/{student_id}/marksheet/pdf", "GET ~/students/{student_id}/marks/export.csv", "PUT ~/students/{student_id}/remarks"] },
      { id: "grading", label: "Grading bands", ops: ["GET ~/grading-bands", "POST ~/grading-bands", "PUT ~/grading-bands/{band_id}", "DELETE ~/grading-bands/{band_id}"] },
    ] },
  ] },
  { id: "learning", label: "Learning", pages: [
    { id: "courses", label: "Courses and videos", module: "LEARNING", tabs: [
      { id: "courses", label: "Courses", view: "learning", ops: [
        "GET ~/learning/courses", "POST ~/learning/courses", "GET ~/learning/courses/{course_id}", "PUT ~/learning/courses/{course_id}",
        "POST ~/learning/courses/{course_id}/videos", "PUT ~/learning/videos/{video_id}", "DELETE ~/learning/videos/{video_id}",
        "PUT ~/learning/videos/{video_id}/file", "POST ~/learning/videos/{video_id}/play", "POST ~/learning/videos/{video_id}/progress",
        "GET ~/learning/certificates/{certificate_id}/pdf", "GET ~/premium-package",
        "POST /v1/learning/pro/courses/{course_id}/enrolments", "POST /v1/learning/pro/videos/{video_id}/play", "POST /v1/learning/pro/videos/{video_id}/progress"] },
      // Premium Pro: the student and parents only (the school's staff have
      // no route to it, so the tab never shows for them).
      { id: "premium-pro", label: "Premium Pro", view: "promine", ops: [
        "GET /v1/learning/pro/my-enrolments", "POST /v1/learning/pro/enrolments/{enrolment_id}/payment"] },
      // The principal (or the admin for the school) orders and pays for
      // the school's Premium package.
      { id: "premium-package", label: "Premium package", view: "packagebuy", ops: [
        "GET ~/premium-package/orders", "POST ~/premium-package/orders", "POST ~/premium-package/orders/{order_id}/payment",
        "POST ~/premium-package/orders/{order_id}/cancel"] },
      { id: "enrolments", label: "Former paid courses", view: "enrolments", ops: ["GET ~/learning/enrolments"] },
    ] },
    { id: "syllabus", label: "Syllabus", module: "LEARNING", tabs: [
      { id: "syllabus", label: "Syllabus by standard", view: "syllabus", ops: [
        "GET ~/syllabi", "POST ~/syllabi", "GET ~/syllabi/{syllabus_id}", "PUT ~/syllabi/{syllabus_id}", "DELETE ~/syllabi/{syllabus_id}",
        "GET ~/syllabi/{syllabus_id}/file", "PUT ~/syllabi/{syllabus_id}/file"] },
    ] },
    { id: "all-schools", label: "Courses for every school", roles: ["ADMIN"], tabs: [
      { id: "courses", label: "Courses", view: "learningplatform", ops: [
        "GET /v1/learning/courses", "POST /v1/learning/courses", "GET /v1/learning/courses/{course_id}", "PUT /v1/learning/courses/{course_id}",
        "POST /v1/learning/courses/{course_id}/videos", "PUT /v1/learning/videos/{video_id}", "DELETE /v1/learning/videos/{video_id}",
        "PUT /v1/learning/videos/{video_id}/file", "POST /v1/learning/videos/{video_id}/play"] },
      { id: "premium-pro", label: "Premium Pro enrolments", view: "proadmin", ops: [
        "GET /v1/learning/pro-enrolments", "POST /v1/learning/pro-enrolments/{enrolment_id}/approve",
        "POST /v1/learning/pro-enrolments/{enrolment_id}/reject", "POST /v1/learning/pro-enrolments/{enrolment_id}/revoke"] },
      { id: "packages", label: "Premium package", view: "premiumpackages", ops: ["GET /v1/learning/premium-packages", "PUT ~/premium-package",
        "GET /v1/learning/premium-package-prices", "PUT /v1/learning/premium-package-prices", "PUT ~/premium-package/prices"] },
      { id: "package-orders", label: "Package orders", view: "packageorders", ops: ["GET /v1/learning/premium-package-orders",
        "POST /v1/learning/premium-package-orders/{order_id}/approve", "POST /v1/learning/premium-package-orders/{order_id}/reject"] },
    ] },
  ] },
  { id: "people", label: "People", pages: [
    { id: "students", label: "Students", tabs: [
      { id: "directory", label: "Directory", ops: ["GET ~/students", "GET ~/students/search", "POST ~/students", "POST ~/students/bulk-import", "POST ~/students/moves"] },
    ] },
    { id: "student", label: "Student profile", record: "student_id", tabs: [
      { id: "overview", label: "Overview", ops: ["GET ~/students/{student_id}", "PUT ~/students/{student_id}", "DELETE ~/students/{student_id}"] },
      { id: "attendance", label: "Attendance", ops: ["GET ~/students/{student_id}/attendance/summary", ...studentOps("attendance"), "GET ~/students/{student_id}/attendance/export.csv"] },
      { id: "marks", label: "Marks and report card", ops: ["GET ~/students/{student_id}/marksheet/report", "GET ~/students/{student_id}/marksheet", "GET ~/students/{student_id}/marksheet/pdf", "GET ~/students/{student_id}/marks/export.csv", "PUT ~/students/{student_id}/remarks"] },
      { id: "fees", label: "Fees and receipts", ops: ["GET ~/students/{student_id}/fees", "GET ~/students/{student_id}/payments", "GET ~/payments/{payment_id}/receipt", "GET ~/payments/{payment_id}/receipt.pdf", "GET ~/students/{student_id}/concessions", "POST ~/students/{student_id}/concessions", "DELETE ~/students/{student_id}/concessions/{concession_id}"] },
      { id: "activities", label: "Activities", ops: studentOps("activities") },
      { id: "meetings", label: "Meetings", ops: studentOps("meetings") },
      { id: "learning", label: "Learning", view: "learningprogress", ops: [...studentOps("learning"), ...studentOps("certificates"), "GET ~/learning/certificates/{certificate_id}/pdf"] },
      { id: "parents", label: "Parents", ops: ["GET ~/students/{student_id}/parents", "GET ~/students/{student_id}/parent-blocks", "POST ~/students/{student_id}/parent-blocks", "POST ~/students/{student_id}/parent-blocks/{block_id}/lift"] },
      { id: "sensitive", label: "Sensitive details", ops: ["GET ~/students/{student_id}/sensitive-profile", "PUT ~/students/{student_id}/sensitive-profile", "POST ~/students/{student_id}/aadhaar/reveal"] },
      { id: "consents", label: "Consents", ops: ["GET ~/students/{student_id}/consents", "GET ~/students/{student_id}/consents/history", "POST ~/students/{student_id}/consents/parent"] },
      { id: "history", label: "Leaving and data", ops: ["POST ~/students/{student_id}/exit", "DELETE ~/students/{student_id}/exit", "GET ~/students/{student_id}/export"] },
    ] },
    { id: "my-children", label: "My children", roles: ["PARENT"], tabs: [
      { id: "children", label: "My children", ops: ["GET ~/me/children", "GET ~/parents/{parent_id}/children"] },
    ] },
    { id: "teachers", label: "Teachers", tabs: [
      { id: "teachers", label: "Teachers", ops: ["GET ~/teachers", "POST ~/teachers", "GET ~/teachers/{teacher_id}", "PUT ~/teachers/{teacher_id}", "DELETE ~/teachers/{teacher_id}"] },
      { id: "expertise", label: "Subjects they teach", ops: ["GET ~/teachers/{teacher_id}/expertise", "PUT ~/teachers/{teacher_id}/expertise"] },
      { id: "police", label: "Police verification", ops: ["GET ~/police-verifications/missing", "PUT ~/users/{user_id}/police-verification"] },
      { id: "other-staff", label: "Principals and accountants", ops: ["POST ~/principals", "POST ~/accountants"] },
    ] },
    { id: "departments", label: "Departments", tabs: [
      { id: "departments", label: "Departments", view: "departments", ops: ["GET ~/departments", "PUT ~/subjects/{subject_id}/hod",
        "GET ~/departments/{subject_id}/teacher-attendance", "POST ~/departments/{subject_id}/teacher-attendance",
        "GET ~/departments/{subject_id}/leave-requests", "POST ~/departments/{subject_id}/leave-requests/{leave_id}/review"] },
    ] },
    { id: "parents", label: "Parents", tabs: [
      { id: "directory", label: "Directory", ops: ["GET ~/parents", "GET ~/parents/{parent_id}", "PUT ~/parents/{parent_id}"], roles: ["ADMIN", "PRINCIPAL", "STAFF"] },
      { id: "parents", label: "Parents and links", ops: ["POST ~/parents", "GET ~/parents/{parent_id}/children", "POST ~/parents/{parent_id}/children/{student_id}", "DELETE ~/parents/{parent_id}/children/{student_id}"], roles: ["ADMIN", "PRINCIPAL", "TEACHER"] },
    ] },
    { id: "admissions", label: "Admissions and leavers", tabs: [
      { id: "register", label: "Admission register", ops: ["GET ~/admission-register"] },
      { id: "promotions", label: "Promotions", ops: ["GET ~/promotions", "POST ~/promotions", "POST ~/promotions/bulk"] },
      { id: "leavers", label: "Leavers", pickers: { user_id: "staff_member_id" }, ops: ["GET ~/departures", "POST ~/users/{user_id}/exit", "DELETE ~/users/{user_id}/exit"] },
    ] },
  ] },
  { id: "fees", label: "Fees", pages: [
    { id: "collect", label: "Collect", module: "FEES", tabs: [
      { id: "counter", label: "Fee counter", view: "counter", ops: ["GET ~/students/search", "GET ~/students/{student_id}/fees", "POST ~/students/{student_id}/payments", "POST ~/student-fees/{student_fee_id}/payments"], roles: ["ADMIN", "PRINCIPAL", "ACCOUNTANT", "STAFF"] },
    ] },
    { id: "daybook", label: "Day book and receipts", module: "FEES", tabs: [
      { id: "daybook", label: "Day book", ops: ["GET ~/payments", "GET ~/payments/{payment_id}/receipt", "GET ~/payments/{payment_id}/receipt.pdf", "POST ~/payments/{payment_id}/reverse"], roles: ["ADMIN", "PRINCIPAL", "ACCOUNTANT"] },
      { id: "dues", label: "Dues", ops: ["GET ~/fees/outstanding", "POST ~/fees/late-fees/apply"] },
    ] },
    { id: "fee-setup", label: "Fee setup", module: "FEES", tabs: [
      { id: "items", label: "Fee items", ops: ["GET ~/fee-items", "POST ~/fee-items", "PUT ~/fee-items/{fee_item_id}", "DELETE ~/fee-items/{fee_item_id}"] },
      { id: "plans", label: "Fee plans", ops: ["GET ~/fee-plans", "POST ~/fee-plans", "POST ~/fee-plans/{fee_plan_id}/classes", "POST ~/fee-plans/{fee_plan_id}/generate", "DELETE ~/fee-plans/{fee_plan_id}", "GET ~/fees/unbilled-divisions"] },
      { id: "concessions", label: "Concessions", ops: ["GET ~/concession-types", "POST ~/concession-types", "DELETE ~/concession-types/{concession_type_id}"] },
      { id: "charge", label: "Charge and waive", ops: ["POST ~/student-fees", "POST ~/student-fees/{student_fee_id}/waive"] },
      { id: "policy", label: "Policy", ops: ["GET ~/fee-policy", "PUT ~/fee-policy"] },
      { id: "approval", label: "Approval and lock", ops: ["GET ~/fees/approvals/{year_id}", "POST ~/fees/approvals/{year_id}", "POST ~/fees/approvals/{year_id}/unlock"] },
    ] },
  ] },
  { id: "communication", label: "Communication", pages: [
    { id: "notifications", label: "Notifications", tabs: [
      { id: "inbox", label: "Inbox", view: "inbox", ops: ["GET ~/me/notifications", "GET ~/me/notifications/unread-count", "POST ~/me/notifications/{notification_id}/read", "POST ~/me/notifications/read-all"] },
    ] },
    { id: "announcements", label: "Announcements", module: "ANNOUNCEMENTS", tabs: [
      { id: "announcements", label: "Announcements", ops: ["GET ~/announcements", "POST ~/announcements", "PUT ~/announcements/{announcement_id}", "DELETE ~/announcements/{announcement_id}"] },
    ] },
    { id: "meetings", label: "Meetings", tabs: [
      { id: "meetings", label: "Meetings", ops: ["GET ~/meetings", "POST ~/meetings", "GET ~/meetings/{meeting_id}", "PUT ~/meetings/{meeting_id}", "POST ~/meetings/{meeting_id}/cancel", "PUT ~/meetings/{meeting_id}/outcome"] },
      { id: "mine", label: "My meetings", ops: ["GET ~/me/meetings", "GET ~/meetings/{meeting_id}", "POST ~/meetings/{meeting_id}/invites/{student_id}/response"], roles: ["ADMIN", "PARENT", "STUDENT"] },
    ] },
    { id: "family-concerns", label: "Family concerns", tabs: [
      { id: "concerns", label: "Conversations", view: "concerns", ops: ["GET ~/family-concerns", "GET ~/family-concerns/{family_concern_id}", "POST ~/students/{student_id}/family-concerns", "POST ~/family-concerns/{family_concern_id}/messages", "POST ~/family-concerns/{family_concern_id}/close"] },
    ] },
    { id: "activities", label: "Activities", module: "ACTIVITIES", tabs: [
      { id: "activities", label: "Activities", ops: ["GET ~/activities", "GET ~/activities/categories", "POST ~/activities", "GET ~/activities/{activity_id}", "PUT ~/activities/{activity_id}", "DELETE ~/activities/{activity_id}", "POST ~/activities/{activity_id}/publish", "POST ~/activities/{activity_id}/cancel", "PUT ~/activities/{activity_id}/in-charges"] },
      { id: "registrations", label: "Registrations", ops: ["GET ~/activities/{activity_id}/registrations", "POST ~/activities/{activity_id}/registrations", "DELETE ~/activities/{activity_id}/registrations/{student_id}"] },
      { id: "results", label: "Results", ops: ["GET ~/activities/{activity_id}/results", "PUT ~/activities/{activity_id}/results", "POST ~/activities/{activity_id}/complete"] },
      { id: "mine", label: "My activities", ops: ["GET ~/me/activities"] },
    ] },
    { id: "leave", label: "Leave", module: "LEAVE", tabs: [
      { id: "mine", label: "My leave", ops: ["GET ~/me/leave-requests", "POST ~/leave-requests"] },
      { id: "approvals", label: "Approvals", ops: ["GET ~/leave-requests", "POST ~/leave-requests/{leave_id}/review"] },
      { id: "class", label: "My class's leave", ops: ["GET ~/me/class-leave-requests", "POST ~/me/class-leave-requests/{leave_id}/review"] },
    ] },
  ] },
  { id: "safety", label: "Safety and privacy", pages: [
    { id: "emergency", label: "Emergency", tabs: [
      { id: "now", label: "Emergency", view: "emergency", ops: ["POST ~/emergencies", "GET ~/emergencies/people", "GET ~/emergencies", "GET ~/emergencies/{emergency_id}", "POST ~/emergencies/{emergency_id}/acknowledge", "POST ~/emergencies/{emergency_id}/people", "POST ~/emergencies/{emergency_id}/close"] },
    ] },
    { id: "complaints", label: "Complaint box", tabs: [
      { id: "box", label: "Complaint box", view: "complaints", ops: ["POST ~/complaints", "GET ~/complaints/people", "GET ~/me/complaints", "GET ~/complaints", "GET ~/complaints/summary", "GET ~/complaints/{complaint_id}", "POST ~/complaints/{complaint_id}/status", "POST ~/me/complaints/{complaint_id}/resolve", "GET ~/complaints/invitees", "POST ~/complaints/{complaint_id}/meetings", "POST ~/complaints/{complaint_id}/meetings/{complaint_meeting_id}/cancel"] },
    ] },
    { id: "child-protection", label: "Child protection", tabs: [
      { id: "concerns", label: "Concerns", ops: ["POST ~/child-protection-concerns", "GET ~/child-protection-concerns", "GET ~/child-protection-concerns/{concern_id}", "POST ~/child-protection-concerns/{concern_id}/status"] },
    ] },
    { id: "data-protection", label: "Data protection", tabs: [
      { id: "requests", label: "Requests and grievances", ops: ["GET ~/me/data-requests", "POST ~/data-requests", "GET ~/data-requests", "GET ~/data-requests/{request_id}", "POST ~/data-requests/{request_id}/status"] },
      { id: "consents", label: "Consents", ops: ["GET ~/consents/missing", "POST ~/consents"] },
      { id: "privacy", label: "Privacy notice", ops: ["GET ~/privacy-notice", "GET ~/privacy-notices", "POST ~/privacy-notices"] },
      { id: "retention", label: "Retention", ops: ["GET ~/retention-policy", "PUT ~/retention-policy"] },
      { id: "incidents", label: "Security incidents", ops: ["GET ~/security-incidents", "POST ~/security-incidents", "GET ~/security-incidents/{incident_id}", "PUT ~/security-incidents/{incident_id}", "POST ~/security-incidents/{incident_id}/notify-families"] },
    ] },
    { id: "audit", label: "Audit log", tabs: [
      { id: "log", label: "Audit log", ops: ["GET ~/audit-logs", "GET ~/audit-logs/verify"] },
    ] },
  ] },
  { id: "administration", label: "Administration", pages: [
    { id: "users", label: "Users and accounts", tabs: [
      { id: "users", label: "Accounts", ops: ["GET ~/users", "PUT ~/users/{user_id}", "POST ~/users/{user_id}/activate", "POST ~/users/{user_id}/deactivate", "POST ~/users/{user_id}/invite", "POST ~/users/{user_id}/unlock", "POST ~/users/{user_id}/mfa/reset"] },
      { id: "profile-changes", label: "Profile changes", ops: ["GET ~/profile-changes", "POST ~/profile-changes/{change_id}/approve", "POST ~/profile-changes/{change_id}/reject"] },
      { id: "emails", label: "Email log", ops: ["GET ~/notifications"] },
    ] },
    { id: "custom-roles", label: "Custom roles and staff", tabs: [
      { id: "roles", label: "Custom roles", ops: ["GET ~/custom-roles", "GET ~/custom-roles/permissions", "POST ~/custom-roles", "GET ~/custom-roles/{role_id}", "PUT ~/custom-roles/{role_id}"] },
      { id: "staff", label: "Staff and assignments", pickers: { user_id: "staff_user_id" }, ops: ["GET ~/staff", "POST ~/staff", "GET ~/staff/{user_id}/assignments", "POST ~/staff/{user_id}/assignments", "DELETE ~/staff/{user_id}/assignments/{assignment_id}"] },
    ] },
    { id: "role-permissions", label: "Role permissions", roles: ["ADMIN", "PRINCIPAL"], tabs: [
      { id: "roles", label: "Role permissions", view: "rolepermissions", ops: ["GET ~/role-permissions", "PUT ~/role-permissions/{role}", "POST ~/role-permissions/{role}/reset"] },
    ] },
    { id: "settings", label: "Settings and modules", tabs: [
      { id: "settings", label: "Settings", ops: ["GET ~/settings", "PUT ~/settings"], roles: ["ADMIN", "PRINCIPAL"] },
      { id: "school", label: "School profile", ops: ["GET ~", "PUT ~"], roles: ["ADMIN", "PRINCIPAL"] },
    ] },
  ] },
];

/** The profile menu (top bar, right): the same for everyone. */
export const ACCOUNT: Page = { id: "account", label: "My account", tabs: [
  { id: "profile", label: "Profile and password", view: "profile", ops: ["GET /v1/auth/me", "POST /v1/auth/password/change", "POST /v1/auth/logout"] },
  { id: "two-factor", label: "Two-factor sign-in", view: "mfa", ops: ["GET /v1/auth/mfa/status", "POST /v1/auth/mfa/setup", "POST /v1/auth/mfa/enable", "POST /v1/auth/mfa/disable", "POST /v1/auth/mfa/recovery-codes"] },
  { id: "permissions", label: "My permissions", ops: ["GET ~/me/permissions", "GET ~/me/role-permissions"] },
  { id: "changes", label: "Change my details", ops: ["GET ~/me/profile-changes", "POST ~/me/profile-changes"] },
  { id: "leave", label: "My leave requests", ops: ["GET ~/me/leave-requests"] },
  { id: "data", label: "My data requests", ops: ["GET ~/me/data-requests", "POST ~/data-requests"] },
  { id: "privacy", label: "Privacy notice", ops: ["GET ~/privacy-notice"] },
  { id: "school", label: "My school", ops: ["GET ~", "GET ~/settings", "GET ~/grades", "GET ~/holidays", "GET ~/academic-years"] },
] };

/** Pages outside the shell (no sign-in yet). */
export const PUBLIC_OPS = [
  // A lesson video streams from its signed link (the <video> element opens it).
  "GET /v1/media/videos/{token}",
  "POST /v1/auth/login", "POST /v1/auth/mfa/verify", "POST /v1/auth/refresh",
  "POST /v1/auth/password-reset/request", "POST /v1/auth/password-reset/confirm",
];

/** Operations the UI deliberately does not call, with the reason. */
export const NOT_CALLED: Record<string, string> = {};

export interface Who { role: Role; permissions: string[]; disabledModules: string[]; blocked?: string[] }

export function tabVisible(t: Tab, w: Who): boolean {
  if (t.roles && !t.roles.includes(w.role)) return false;
  return t.ops.some((k) => allowed(op(k), w.role, w.permissions, w.blocked));
}

export function pageVisible(p: Page, w: Who): boolean {
  if (p.module && w.disabledModules.includes(p.module)) return false;
  if (p.roles && !p.roles.includes(w.role)) return false;
  return p.tabs.some((t) => tabVisible(t, w));
}

export function menuFor(w: Who): Section[] {
  return SECTIONS.map((s) => ({ ...s, pages: s.pages.filter((p) => pageVisible(p, w)).map((p) => ({ ...p, tabs: p.tabs.filter((t) => tabVisible(t, w)) })) }))
    .filter((s) => s.pages.length > 0);
}

export function findPage(sectionId: string, pageId: string): Page | undefined {
  if (sectionId === "account" && pageId === "account") return ACCOUNT;
  return SECTIONS.find((s) => s.id === sectionId)?.pages.find((p) => p.id === pageId);
}
