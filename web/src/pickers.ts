// How the UI fills an ID in a path or a form: which list operation offers
// the choices, and how a row reads. A table row's "Select" button sets the
// ID for its resource, so the next action on the page needs no typing.
export interface Picker { list: string; id: (r: Row) => string; label: (r: Row) => string; rows?: (data: unknown) => Row[]; needs?: string[]; keep?: (r: Row) => boolean; byRole?: Record<string, Picker> }
export type Row = Record<string, unknown>;

const s = (v: unknown) => (v === undefined || v === null ? "" : String(v));
const name = (r: Row) => [s(r.firstName), s(r.lastName)].filter(Boolean).join(" ");
const cls = (r: Row) => [s(r.name), s(r.section)].filter(Boolean).join("-");
const DAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];

export const PICKERS: Record<string, Picker> = {
  school_id: { list: "GET /v1/schools", id: (r) => s(r.id), label: (r) => s(r.name) },
  class_id: { list: "GET ~/classes", id: (r) => s(r.id), label: (r) => cls(r), byRole: {
    TEACHER: { list: "GET ~/me/classes", id: (r) => s(r.classId), label: (r) => cls(r) + (r.isClassTeacher ? " (class teacher)" : "") },
    PARENT: { list: "GET ~/me/children", id: (r) => s(r.classId), label: (r) => `${s(r.className)} (${s(r.firstName)})` },
  } },
  student_id: { list: "GET ~/students", id: (r) => s(r.userId), label: (r) => `${name(r)} · ${s(r.admissionNumber)}` },
  // Only for listing: a meeting's invites are keyed by student.
  teacher_id: { list: "GET ~/teachers", id: (r) => s(r.userId ?? r.id), label: (r) => name(r) },
  subject_id: { list: "GET ~/subjects", id: (r) => s(r.id), label: (r) => s(r.name) },
  class_subject_id: { list: "GET ~/classes/{class_id}/subjects", id: (r) => s(r.id), label: (r) => s(r.subjectId), needs: ["class_id"] },
  // Classes, divisions and standard-wide exams store the year by name
  // ("2026-27"), not by ID: their "academicYear" field picks the name.
  year_name: { list: "GET ~/academic-years", id: (r) => s(r.name), label: (r) => s(r.name) },
  year_id: { list: "GET ~/academic-years", id: (r) => s(r.id), label: (r) => s(r.name) },
  term_id: { list: "GET ~/academic-years/{year_id}/terms", id: (r) => s(r.id), label: (r) => s(r.name), needs: ["year_id"] },
  exam_id: { list: "GET ~/classes/{class_id}/exams", id: (r) => s(r.id), label: (r) => `${s(r.name)} · ${s(r.examDate).slice(0, 10)}`, needs: ["class_id"] },
  result_id: { list: "GET ~/exams/{exam_id}/results", id: (r) => s(r.id), label: (r) => `${s(r.studentId)} · ${s(r.marksObtained)}`, needs: ["exam_id"] },
  band_id: { list: "GET ~/grading-bands", id: (r) => s(r.id), label: (r) => `${s(r.grade)} (${s(r.minPercentage)}–${s(r.maxPercentage)}%)` },
  holiday_id: { list: "GET ~/holidays", id: (r) => s(r.id), label: (r) => `${s(r.name)} · ${s(r.date).slice(0, 10)}` },
  announcement_id: { list: "GET ~/announcements", id: (r) => s(r.id), label: (r) => s(r.title) },
  homework_id: { list: "GET ~/classes/{class_id}/homework", id: (r) => s(r.id), label: (r) => s(r.title), needs: ["class_id"] },
  activity_id: { list: "GET ~/activities", id: (r) => s(r.id), label: (r) => s(r.title) },
  meeting_id: { list: "GET ~/meetings", id: (r) => s(r.id), label: (r) => `${s(r.title)} · ${s(r.startsAt).slice(0, 10)}`, byRole: {
    // A family sees only the meetings it is invited to.
    PARENT: { list: "GET ~/me/meetings", id: (r) => s(r.id), label: (r) => `${s(r.title)} · ${s(r.startsAt).slice(0, 10)}` },
    STUDENT: { list: "GET ~/me/meetings", id: (r) => s(r.id), label: (r) => `${s(r.title)} · ${s(r.startsAt).slice(0, 10)}` },
  } },
  leave_id: { list: "GET ~/leave-requests", id: (r) => s(r.id), label: (r) => `${s(r.userType)} · ${s(r.fromDate).slice(0, 10)} to ${s(r.toDate).slice(0, 10)} · ${s(r.status)}` },
  fee_item_id: { list: "GET ~/fee-items", id: (r) => s(r.id), label: (r) => s(r.name) },
  fee_plan_id: { list: "GET ~/fee-plans", id: (r) => s(r.id), label: (r) => s(r.name) },
  concession_type_id: { list: "GET ~/concession-types", id: (r) => s(r.id), label: (r) => s(r.name) },
  concession_id: { list: "GET ~/students/{student_id}/concessions", id: (r) => s(r.id), label: (r) => `${s(r.concessionTypeId)} · ${s(r.reason)}`, needs: ["student_id"] },
  student_fee_id: { list: "GET ~/students/{student_id}/fees", id: (r) => s(r.id), label: (r) => `${s(r.period || r.feeItemId)} · ₹${s(r.outstanding)}`, needs: ["student_id"] },
  payment_id: { list: "GET ~/payments", id: (r) => s(r.id), label: (r) => `${s(r.receiptNo)} · ₹${s(r.amount)}`, rows: (d) => ((d as { payments?: Row[] })?.payments ?? []) },
  staff_user_id: { list: "GET ~/staff", id: (r) => s(r.id), label: (r) => `${name(r)} · ${s(r.email)}` },
  user_id: { list: "GET ~/users", id: (r) => s(r.id), label: (r) => `${name(r)} · ${s(r.role)}` },
  // Who the server accepts: a child-protection officer is an active
  // principal or teacher; an activity is run by teachers, staff or the principal.
  // A custom role's permissions come from the fixed catalogue.
  permission_key: { list: "GET ~/custom-roles/permissions", id: (r) => s(r.key), label: (r) => `${s(r.area)}: ${s(r.description)}` },
  // Leave is recorded for students and teachers only.
  leave_user_id: { list: "GET ~/users", id: (r) => s(r.id), label: (r) => `${name(r)} · ${s(r.role)}`, keep: (r) => ["STUDENT", "TEACHER"].includes(s(r.role)) && r.isActive !== false },
  // Only staff "leave" from the staff leavers' form (students and parents
  // leave another way).
  staff_member_id: { list: "GET ~/users", id: (r) => s(r.id), label: (r) => `${name(r)} · ${s(r.role)}`, keep: (r) => ["PRINCIPAL", "TEACHER", "ACCOUNTANT", "STAFF"].includes(s(r.role)) },
  officer_id: { list: "GET ~/users", id: (r) => s(r.id), label: (r) => `${name(r)} · ${s(r.role)}`, keep: (r) => ["PRINCIPAL", "TEACHER"].includes(s(r.role)) && r.isActive !== false },
  in_charge_id: { list: "GET ~/users", id: (r) => s(r.id), label: (r) => `${name(r)} · ${s(r.role)}`, keep: (r) => ["PRINCIPAL", "TEACHER", "STAFF"].includes(s(r.role)) && r.isActive !== false },
  parent_id: { list: "GET ~/parents", id: (r) => s(r.id), label: (r) => name(r) + (Array.isArray(r.children) && r.children.length ? ` (${(r.children as Row[]).map((c) => s(c.name)).join(", ")})` : "") },
  slot_id: { list: "GET ~/timetable", id: (r) => s(r.id), label: (r) => `${s(r.className)} · ${DAYS[Number(r.dayOfWeek)] ?? s(r.dayOfWeek)} P${s(r.periodNumber)} · ${s(r.subjectName)}` },
  change_id: { list: "GET ~/profile-changes", id: (r) => s(r.id), label: (r) => `${s(r.requestedByName)} · ${s(r.field)} · ${s(r.status)}` },
  role_id: { list: "GET ~/custom-roles", id: (r) => s(r.id), label: (r) => s(r.name) },
  role: { list: "GET ~/role-permissions", id: (r) => s(r.role), label: (r) => s(r.role).charAt(0) + s(r.role).slice(1).toLowerCase() },
  assignment_id: { list: "GET ~/staff/{user_id}/assignments", id: (r) => s(r.id), label: (r) => `${s(r.customRoleId)} · from ${s(r.validFrom).slice(0, 10)}`, needs: ["user_id"] },
  notification_id: { list: "GET ~/me/notifications", id: (r) => s(r.id), label: (r) => s(r.title), rows: (d) => ((d as { notifications?: Row[] })?.notifications ?? []) },
  block_id: { list: "GET ~/students/{student_id}/parent-blocks", id: (r) => s(r.id), label: (r) => `${s(r.parentFirstName)} ${s(r.parentLastName)} · ${s(r.orderReference)}`, needs: ["student_id"] },
  attendance_id: { list: "GET ~/students/{student_id}/attendance", id: (r) => s(r.id), label: (r) => `${s(r.date).slice(0, 10)} · ${s(r.status)}`, needs: ["student_id"] },
  concern_id: { list: "GET ~/child-protection-concerns", id: (r) => s(r.id), label: (r) => `${s(r.studentName)} · ${s(r.status)}` },
  family_concern_id: { list: "GET ~/family-concerns", id: (r) => s(r.id), label: (r) => s(r.subject) },
  emergency_id: { list: "GET ~/emergencies", id: (r) => s(r.id), label: (r) => `${s(r.kind)} · ${s(r.location)} · ${s(r.status)}` },
  complaint_id: { list: "GET ~/complaints", id: (r) => s(r.id), label: (r) => `${s(r.category)} · ${s(r.studentName)} · ${s(r.status)}` },
  complaint_meeting_id: { list: "GET ~/complaints/{complaint_id}", id: (r) => s(r.id), label: (r) => `${s(r.startsAt).slice(0, 16).replace("T", " ")} · ${s(r.location)} · ${s(r.status)}`, rows: (d) => ((d as { meetings?: Row[] })?.meetings ?? []), needs: ["complaint_id"] },
  request_id: { list: "GET ~/data-requests", id: (r) => s(r.id), label: (r) => `${s(r.requestType)} · ${s(r.status)}` },
  incident_id: { list: "GET ~/security-incidents", id: (r) => s(r.id), label: (r) => s(r.title) },
  course_id: { list: "GET ~/learning/courses", id: (r) => s(r.id), label: (r) => [s(r.title), s(r.gradeName)].filter(Boolean).join(" · "),
    byRole: { ADMIN: { list: "GET /v1/learning/courses", id: (r) => s(r.id), label: (r) => s(r.title) } } },
  video_id: { list: "GET ~/learning/courses/{course_id}", needs: ["course_id"], id: (r) => s(r.id), label: (r) => `${s(r.position)}. ${s(r.title)}`,
    rows: (d) => ((d as { lessons?: Row[] })?.lessons ?? []) },
  enrolment_id: { list: "GET ~/learning/enrolments", id: (r) => s(r.id), label: (r) => `${s(r.studentName)} · ${s(r.courseTitle)} (${s(r.status).toLowerCase()})` },
  order_id: { list: "GET ~/premium-package/orders", id: (r) => s(r.id), label: (r) => `${s(r.years)} year(s) · ${s(r.status).toLowerCase()}` },
  certificate_id: { list: "GET ~/students/{student_id}/certificates", id: (r) => s(r.id), label: (r) => `${s(r.courseTitle)} · ${s(r.completedAt).slice(0, 10)}`, needs: ["student_id"] },
  syllabus_id: { list: "GET ~/syllabi", id: (r) => s(r.id), label: (r) => `${s(r.gradeName)}: ${s(r.title)}` },
};

export function pickerFor(param: string, role?: string): Picker | undefined {
  const p = PICKERS[param];
  return (role && p?.byRole?.[role]) || p;
}

/** The path parameter a list's rows identify, e.g. GET ~/exams… -> exam_id. */
export function rowPicker(listKey: string): { param: string; picker: Picker } | undefined {
  for (const [param, p] of Object.entries(PICKERS)) {
    if (p.list === listKey) return { param, picker: p };
    for (const v of Object.values(p.byRole ?? {})) if (v.list === listKey) return { param, picker: v };
  }
  return undefined;
}

/** Body field "classId" / "studentUserId" -> path-style "class_id". */
// A field whose list depends on the form it is in ("userId" of an
// activity's in-charge is staff, not any user).
const FIELD_PICKERS: Record<string, string> = { "ActivityInChargeRequest.userId": "in_charge_id",
  "StaffRoleRequest.permissions": "permission_key", "OperationsLeaveRequestPayload.userId": "leave_user_id", "StaffRoleUpdate.permissions": "permission_key" };

export function fieldParam(field: string, schema?: string): string | undefined {
  const fixed = schema && FIELD_PICKERS[`${schema.replace("[]", "")}.${field}`];
  if (fixed) return fixed;
  // "role" is a built-in role (TEACHER, PARENT …), chosen from a fixed list;
  // a custom role is always "customRoleId".
  if (field === "role") return undefined;
  const base = field.replace(/Ids?$/, "").replace(/User$/, "");
  const alias: Record<string, string> = { studentUser: "student", subjectUser: "student", parentUser: "parent", teacherUser: "teacher",
    organizer: "teacher", classTeacher: "teacher", academicYear: "year", fromClass: "class", toClass: "class", feeItem: "fee_item",
    feePlan: "fee_plan", concessionType: "concession_type", studentFee: "student_fee", customRole: "role", inCharge: "in_charge",
    fromAcademicYear: "year", toAcademicYear: "year", holdBack: "student", childProtectionOfficer: "officer", approver: "user", reviewer: "user" };
  if (field === "academicYear") return "year_name";
  const b = alias[base] ?? base.replace(/[A-Z]/g, (m) => "_" + m.toLowerCase());
  const p = `${b}_id`;
  return PICKERS[p] ? p : undefined;
}

export function rowsOf(data: unknown, picker?: Picker): Row[] {
  if (picker?.rows) return picker.rows(data);
  if (Array.isArray(data)) return data as Row[];
  if (data && typeof data === "object") {
    for (const v of Object.values(data as Row)) if (Array.isArray(v) && v.length && typeof v[0] === "object") return v as Row[];
  }
  return [];
}
