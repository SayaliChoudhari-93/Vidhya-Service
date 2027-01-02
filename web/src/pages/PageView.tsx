// One side-menu page: its horizontal tabs, the record it is about (a
// student, a class…) and the tab's content. A hand-built view covers the
// main job; every other operation on the tab is still offered below it,
// so no API the role may call is left out.
import { EmergencyView } from "./Emergency";
import { Link, Navigate, useParams, useSearchParams } from "react-router-dom";
import { ChevronRight } from "lucide-react";
import { expand } from "../api/catalog";
import { NeedIds, OperationsTab } from "../components/OperationPanel";
import { PickerOverrides } from "../components/IdPicker";

const NONE: Record<string, string> = {};
import { Empty } from "../components/ui";
import { findPage, tabVisible, pageVisible, SECTIONS, type View } from "../nav";
import { metaFor } from "../pageMeta";
import { PageProvider, type Picked } from "../pageContext";
import { PICKERS } from "../pickers";
import { useSession } from "../session";
import { Dashboard } from "./Dashboard";
import { Register } from "./Register";
import { Marks } from "./Marks";
import { Counter } from "./Counter";
import { Inbox, Concerns, Complaints } from "./Comms";
import { Profile, TwoFactor } from "./Account";
import { MyClassesView } from "./Academics";
import { DepartmentsView, InsightsView, OrgChartView } from "./Organisation";
import { RolePermissionsView } from "./RolePermissions";
import { EnrolmentsView, LearningProgressView, LearningView, PlatformLearningView, PackageBuyView, PackageOrdersView, PremiumPackagesView, ProAdminView, ProMineView, SyllabusView } from "./Learning";
import { ClassTimetable, ExamCalendar, MonthlyRegister, SchoolTimetable, TrendsView } from "./SchoolViews";

const VIEWS: Record<View, { C: () => JSX.Element; covers: string[] }> = {
  dashboard: { C: Dashboard, covers: ["GET ~/analytics/dashboard", "GET ~/alerts", "GET ~/me/children", "GET ~/me/classes", "GET ~/me/timetable", "GET ~/me/activities", "GET ~/me/meetings", "GET ~/announcements", "GET ~/complaints/summary"] },
  register: { C: Register, covers: ["POST ~/attendance/bulk", "GET ~/classes/{class_id}/attendance"] },
  marks: { C: Marks, covers: ["GET ~/exams/{exam_id}/results", "POST ~/exams/{exam_id}/results/bulk"] },
  counter: { C: Counter, covers: ["GET ~/students/search", "GET ~/students/{student_id}/fees", "POST ~/students/{student_id}/payments"] },
  inbox: { C: Inbox, covers: ["GET ~/me/notifications", "GET ~/me/notifications/unread-count", "POST ~/me/notifications/{notification_id}/read", "POST ~/me/notifications/read-all"] },
  concerns: { C: Concerns, covers: ["GET ~/family-concerns", "GET ~/family-concerns/{family_concern_id}", "POST ~/students/{student_id}/family-concerns", "POST ~/family-concerns/{family_concern_id}/messages", "POST ~/family-concerns/{family_concern_id}/close"] },
  emergency: { C: EmergencyView, covers: ["POST ~/emergencies", "GET ~/emergencies/people", "GET ~/emergencies", "POST ~/emergencies/{emergency_id}/acknowledge", "POST ~/emergencies/{emergency_id}/people", "POST ~/emergencies/{emergency_id}/close"] },
  complaints: { C: Complaints, covers: ["POST ~/complaints", "GET ~/complaints/people", "GET ~/me/complaints", "GET ~/complaints", "GET ~/complaints/summary", "GET ~/complaints/{complaint_id}", "POST ~/complaints/{complaint_id}/status",
    "POST ~/me/complaints/{complaint_id}/resolve", "GET ~/complaints/invitees", "POST ~/complaints/{complaint_id}/meetings", "POST ~/complaints/{complaint_id}/meetings/{complaint_meeting_id}/cancel"] },
  mfa: { C: TwoFactor, covers: ["GET /v1/auth/mfa/status", "POST /v1/auth/mfa/setup", "POST /v1/auth/mfa/enable", "POST /v1/auth/mfa/disable", "POST /v1/auth/mfa/recovery-codes"] },
  profile: { C: Profile, covers: ["GET /v1/auth/me", "POST /v1/auth/password/change", "POST /v1/auth/logout"] },
  myclasses: { C: MyClassesView, covers: ["GET ~/me/classes", "GET ~/me/class", "GET ~/classes/{class_id}", "GET ~/classes/{class_id}/subjects"] },
  timetable: { C: ClassTimetable, covers: ["GET ~/classes/{class_id}/timetable", "POST ~/timetable", "PUT ~/timetable/{slot_id}", "DELETE ~/timetable/{slot_id}"] },
  schooltimetable: { C: SchoolTimetable, covers: ["GET ~/timetable"] },
  monthly: { C: MonthlyRegister, covers: ["GET ~/classes/{class_id}/attendance-register"] },
  examcalendar: { C: ExamCalendar, covers: ["GET ~/exams"] },
  trends: { C: TrendsView, covers: ["GET ~/analytics/trends"] },
  insights: { C: InsightsView, covers: ["GET ~/analytics/insights"] },
  orgchart: { C: OrgChartView, covers: ["GET ~/org-chart"] },
  rolepermissions: { C: RolePermissionsView, covers: ["GET ~/role-permissions", "PUT ~/role-permissions/{role}", "POST ~/role-permissions/{role}/reset"] },
  learning: { C: () => <LearningView />, covers: ["GET ~/learning/courses", "POST ~/learning/courses", "GET ~/learning/courses/{course_id}", "PUT ~/learning/courses/{course_id}",
    "POST ~/learning/courses/{course_id}/videos", "PUT ~/learning/videos/{video_id}", "DELETE ~/learning/videos/{video_id}",
    "PUT ~/learning/videos/{video_id}/file", "POST ~/learning/videos/{video_id}/play", "POST ~/learning/videos/{video_id}/progress",
    "GET ~/learning/certificates/{certificate_id}/pdf", "GET ~/premium-package",
    "POST /v1/learning/pro/courses/{course_id}/enrolments", "POST /v1/learning/pro/videos/{video_id}/play", "POST /v1/learning/pro/videos/{video_id}/progress"] },
  learningplatform: { C: PlatformLearningView, covers: ["GET /v1/learning/courses", "POST /v1/learning/courses", "GET /v1/learning/courses/{course_id}", "PUT /v1/learning/courses/{course_id}",
    "POST /v1/learning/courses/{course_id}/videos", "PUT /v1/learning/videos/{video_id}", "DELETE /v1/learning/videos/{video_id}", "PUT /v1/learning/videos/{video_id}/file", "POST /v1/learning/videos/{video_id}/play"] },
  enrolments: { C: EnrolmentsView, covers: ["GET ~/learning/enrolments"] },
  promine: { C: ProMineView, covers: ["GET /v1/learning/pro/my-enrolments", "POST /v1/learning/pro/enrolments/{enrolment_id}/payment"] },
  proadmin: { C: ProAdminView, covers: ["GET /v1/learning/pro-enrolments", "POST /v1/learning/pro-enrolments/{enrolment_id}/approve",
    "POST /v1/learning/pro-enrolments/{enrolment_id}/reject", "POST /v1/learning/pro-enrolments/{enrolment_id}/revoke"] },
  premiumpackages: { C: PremiumPackagesView, covers: ["GET /v1/learning/premium-packages", "PUT ~/premium-package",
    "GET /v1/learning/premium-package-prices", "PUT /v1/learning/premium-package-prices", "PUT ~/premium-package/prices"] },
  packageorders: { C: PackageOrdersView, covers: ["GET /v1/learning/premium-package-orders",
    "POST /v1/learning/premium-package-orders/{order_id}/approve", "POST /v1/learning/premium-package-orders/{order_id}/reject"] },
  packagebuy: { C: PackageBuyView, covers: ["GET ~/premium-package/orders", "POST ~/premium-package/orders",
    "POST ~/premium-package/orders/{order_id}/payment", "POST ~/premium-package/orders/{order_id}/cancel"] },
  learningprogress: { C: LearningProgressView, covers: ["GET ~/students/{student_id}/learning", "GET ~/students/{student_id}/certificates", "GET ~/learning/certificates/{certificate_id}/pdf"] },
  syllabus: { C: SyllabusView, covers: ["GET ~/syllabi", "POST ~/syllabi", "GET ~/syllabi/{syllabus_id}", "PUT ~/syllabi/{syllabus_id}", "DELETE ~/syllabi/{syllabus_id}", "GET ~/syllabi/{syllabus_id}/file", "PUT ~/syllabi/{syllabus_id}/file"] },
  departments: { C: DepartmentsView, covers: ["GET ~/departments", "PUT ~/subjects/{subject_id}/hod", "GET ~/departments/{subject_id}/teacher-attendance",
    "POST ~/departments/{subject_id}/teacher-attendance", "GET ~/departments/{subject_id}/leave-requests", "POST ~/departments/{subject_id}/leave-requests/{leave_id}/review"] },
};

/** Operations a hand-built view covers (used by the coverage test too). */
export function covered(view: View): string[] {
  return VIEWS[view].covers.map(expand);
}

export function PageView() {
  const { section = "overview", page: pageId = "home", tab: tabId } = useParams();
  const [search] = useSearchParams();
  const s = useSession();
  const page = findPage(section, pageId);
  if (!page || !s.user) return <Empty>Page not found.</Empty>;
  const who = { role: s.user.role, permissions: s.permissions, disabledModules: s.disabledModules, blocked: s.blocked };
  if (section !== "account" && !pageVisible(page, who)) return <Empty>This page is not available to you{s.disabledModules.length ? ", or the school has switched it off" : ""}.</Empty>;
  const tabs = page.tabs.filter((t) => tabVisible(t, who));
  const tab = tabs.find((t) => t.id === tabId) ?? tabs[0];
  if (!tab) return <Empty>Nothing here for your role.</Empty>;
  if (!tabId && tabs.length > 0 && section !== "overview") return <Navigate to={`/${section}/${pageId}/${tab.id}${search.toString() ? "?" + search.toString() : ""}`} replace />;

  // IDs given in the link (?student_id=…&label=…), e.g. from the top-bar search.
  const initial: Record<string, Picked> = {};
  for (const k of Object.keys(PICKERS)) {
    const v = search.get(k);
    if (v) initial[k] = { id: v, label: search.get("label") ?? v };
  }
  const view = tab.view ? VIEWS[tab.view] : undefined;
  const rest = view ? tab.ops.filter((k) => !view.covers.includes(k)) : tab.ops;
  const meta = metaFor(section, pageId);
  const Icon = meta.icon;
  const fixedRecord = page.record === "student_id" && (s.user.role === "PARENT" || s.user.role === "STUDENT");

  return (
    <PageProvider key={`${section}/${pageId}/${search.toString()}/${s.childId}`} initial={initial}>
      <PickerOverrides.Provider value={tab.pickers ?? NONE}>
      {section !== "overview" && (
        <nav className="crumbs" aria-label="Breadcrumb">
          <span>{section === "account" ? "Account" : SECTIONS.find((x) => x.id === section)?.label}</span><ChevronRight size={13} aria-hidden />
          <Link to={`/${section}/${pageId}`}>{page.label}</Link>
          {tabs.length > 1 && <><ChevronRight size={13} aria-hidden /><span aria-current="page">{tab.label}</span></>}
        </nav>
      )}
      {!(section === "overview" && pageId === "home") && (
        <div className="page-head">
          <div className="title">
            <span className="page-icon" aria-hidden><Icon size={22} /></span>
            <div>
              <h1>{page.label}</h1>
              <div className="sub">
                {s.user.role === "PARENT" && page.record === "student_id"
                  ? <>About {s.children.find((c) => c.studentUserId === s.childId)?.firstName ?? "your child"} · change in the top bar</>
                  : meta.blurb}
              </div>
            </div>
          </div>
        </div>
      )}
      {tabs.length > 1 && (
        <nav className="tabs" aria-label={`${page.label} tabs`}>
          {tabs.map((t) => <Link key={t.id} to={`/${section}/${pageId}/${t.id}${search.toString() ? "?" + search.toString() : ""}`} className={t.id === tab.id ? "active" : ""} aria-current={t.id === tab.id ? "page" : undefined}>{t.label}</Link>)}
        </nav>
      )}
      {page.record && !fixedRecord && <div className="record-bar"><NeedIds names={[page.record]} /></div>}
      {view && <view.C />}
      {rest.length > 0 && (view ? <details className="card more-ops"><summary><strong>More on this tab</strong><span className="caption"> · every other action here</span></summary><div style={{ marginTop: 14 }}><OperationsTab keys={rest} /></div></details> : <OperationsTab keys={rest} />)}
      </PickerOverrides.Provider>
    </PageProvider>
  );
}
