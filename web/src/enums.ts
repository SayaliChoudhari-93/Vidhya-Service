// Allowed values the spec does not list as enums, copied from the Go model
// (src/model/*.go). The server still validates every value.
const STANDARD_NAMES = ["Nursery", "LKG", "UKG", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"];
const SECTIONS = "ABCDEFGHIJKLMNOPQRSTUVWXYZ".split("");

/** Last, this and next academic year ("2026-27"); a year starts in April (IST). */
export function academicYears(now = new Date()): string[] {
  const ist = new Date(now.getTime() + 330 * 60000);
  const y = ist.getUTCMonth() >= 3 ? ist.getUTCFullYear() : ist.getUTCFullYear() - 1;
  return [y - 1, y, y + 1].map((a) => `${a}-${String((a + 1) % 100).padStart(2, "0")}`);
}

export const ENUMS: Record<string, string[]> = {
  "ComplaintFileRequest.category": ["PHYSICAL_ABUSE", "MENTAL_ABUSE", "SEXUAL_ABUSE", "BULLYING", "OTHER"],
  "ComplaintUpdateRequest.status": ["OPEN", "IN_PROGRESS", "RESOLVED"],
  "FamilyconcernRaiseRequest.topic": ["ACADEMIC", "BEHAVIOUR", "HEALTH", "WELLBEING", "ATTENDANCE", "OTHER"],
  "FeesCollectRequest.mode": ["CASH", "UPI", "CARD", "CHEQUE", "NETBANKING", "DD"],
  "AttendanceBulkEntry.status": ["PRESENT", "ABSENT", "LATE", "HALF_DAY", "LEAVE"],
  "*.frequency": ["ONE_TIME", "MONTHLY", "BI_MONTHLY", "QUARTERLY", "HALF_YEARLY", "ANNUAL"],
  "*.requestType": ["GRIEVANCE", "ACCESS", "CORRECTION", "ERASURE", "NOMINATION"],
  "*.severity": ["LOW", "MEDIUM", "HIGH", "CRITICAL"],
  "*.response": ["ACCEPTED", "DECLINED"],
  "*.gender": ["MALE", "FEMALE", "OTHER"],
  // 0 is Sunday, as the server counts (0-6); the week starts on Monday.
  "*.dayOfWeek": ["1", "2", "3", "4", "5", "6", "0"],
  "*.examType": ["UNIT_TEST", "MID_TERM", "FINAL", "QUIZ"],
  "*.lateFeeType": ["NONE", "FLAT", "PER_DAY"],
  "OperationsTeacherAttendanceRequest.status": ["PRESENT", "ABSENT", "LATE", "HALF_DAY", "LEAVE"],
  // Where a concern or request can move to (it starts OPEN).
  "ChildprotectionUpdateRequest.status": ["REPORTED", "CLOSED"],
  "ComplianceConsentRequest.verification": ["IN_PERSON_ID_CHECK", "SIGNED_FORM", "DIGILOCKER", "SCHOOL_ISSUED_ACCOUNT"],
  "EmergencyRaiseRequest.kind": ["ACCIDENT", "MEDICAL", "FIRE", "SAFETY", "OTHER"],
  "FeesRecordPaymentRequest.mode": ["CASH", "UPI", "CARD", "CHEQUE", "NETBANKING", "DD", "ONLINE"],
  "LearningCourseRequest.kind": ["GENERAL", "SYLLABUS", "PREMIUM"],
  "LearningCourseRequest.status": ["DRAFT", "PUBLISHED", "ARCHIVED"],
  "*.userType": ["STUDENT", "TEACHER"],
  "*.role": ["ADMIN", "PRINCIPAL", "TEACHER", "ACCOUNTANT", "STAFF", "PARENT", "STUDENT"],
  "*.bloodGroup": ["A+", "A-", "B+", "B-", "AB+", "AB-", "O+", "O-"],
  "*.dobProof": ["BIRTH_CERTIFICATE", "HOSPITAL_RECORD", "ANGANWADI_RECORD", "PARENT_DECLARATION", "OTHER"],
  // Lists: shown as tick boxes.
  "*.paymentModes": ["CASH", "UPI", "CARD", "CHEQUE", "NETBANKING", "DD"],
  "*.disabledModules": ["FEES", "EXAMS", "ATTENDANCE", "TIMETABLE", "HOMEWORK", "ANNOUNCEMENTS", "LEAVE", "ACTIVITIES", "LEARNING"],
  // Standards: Nursery, LKG and UKG are -3, -2 and -1 (src/services/academic).
  "*.gradeLevel": ["-3", "-2", "-1", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"],
  "*.gradeLevels": ["-3", "-2", "-1", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"],
  // A division's standard and letter (src/util/formats.go): the server
  // refuses anything else, so the form offers only these (4-A, 10-B).
  "AcademicCreateClassRequest.name": STANDARD_NAMES,
  "AcademicUpdateClassRequest.name": STANDARD_NAMES,
  "AcademicCreateDivisionsRequest.name": STANDARD_NAMES,
  "*.section": SECTIONS,
  "LearningRecordPaymentRequest.mode": ["CASH", "UPI", "CARD", "CHEQUE", "BANK_TRANSFER"],
  "CalendarCreateYearRequest.name": academicYears(),
};

const DAY_NAMES = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
const STANDARDS: Record<string, string> = { "-3": "Nursery", "-2": "LKG", "-1": "UKG" };

/** How a choice reads: "MID_TERM" -> "Mid term", "3" (day) -> "Wednesday". */
export function choiceLabel(field: string, v: string): string {
  if (field === "dayOfWeek") return DAY_NAMES[Number(v)] ?? v;
  if (/^gradeLevels?$/.test(field)) return STANDARDS[v] ?? `Class ${v}`;
  if (field === "name" && /^\d{1,2}$/.test(v)) return `Class ${v}`;
  if (!/^[A-Z_]+$/.test(v)) return v;
  const t = v.toLowerCase().replace(/_/g, " ");
  return t.charAt(0).toUpperCase() + t.slice(1);
}

/** Suggestions for a free-text field (the person may still type another). */
export const SUGGEST: Record<string, string[]> = {
  language: ["en", "hi", "mr"],
};

/** Choices that depend on the operation, not only the form: a student and
 * a staff member leave for different reasons. */
export const OP_CHOICES: Record<string, Record<string, string[]>> = {
  "POST ~/students/{student_id}/exit": { reason: ["TC_ISSUED", "PASSED_OUT", "WITHDRAWN", "OTHER"] },
  "POST ~/users/{user_id}/exit": { reason: ["RESIGNED", "RETIRED", "CONTRACT_ENDED", "TERMINATED", "OTHER"] },
  // A request starts OPEN: the school moves it on from there.
  "POST ~/data-requests/{request_id}/status": { status: ["IN_PROGRESS", "RESOLVED", "REJECTED"] },
};

export function enumFor(schema: string | undefined, field: string): string[] | undefined {
  const s = (schema ?? "").replace("[]", "");
  return ENUMS[`${s}.${field}`] ?? ENUMS[`*.${field}`];
}

/** The choices of a list filter (?status=, ?kind= …): from its documented
 * "A, B or C", or the field's known values. Undefined: a free text box. */
export function queryChoices(name: string, description: string): string[] | undefined {
  const known = ENUMS[`*.${name}`];
  if (known) return known;
  const m = /^\s*([A-Z][A-Z0-9_]*(?:\s*,\s*[A-Z][A-Z0-9_]*)*(?:\s*,?\s+or\s+[A-Z][A-Z0-9_]*)?)\s*(?:[(.;:]|$)/.exec(description ?? "");
  if (!m) return undefined;
  const words = m[1].split(/\s*,\s*|\s+or\s+/).map((w) => w.trim()).filter(Boolean);
  return words.length >= 2 ? words : undefined;
}

/** Formats a free-text field must follow (the same rules as the server's
 * src/util/formats.go): the browser checks them before sending. */
export const FORMATS: Record<string, { pattern: string; title: string; numeric?: boolean }> = {
  rollNumber: { pattern: "0*[1-9][0-9]{0,2}", title: "A number from 1 to 999", numeric: true },
  admissionNumber: { pattern: "[A-Za-z0-9][A-Za-z0-9\\/\\-]{0,28}[A-Za-z0-9]|[A-Za-z0-9]", title: "Letters, digits, / and - (for example ADM-2026-014)" },
  firstName: { pattern: "[\\p{L}\\p{M} .'\\-]+", title: "Letters, spaces, . ' and - only" },
  lastName: { pattern: "[\\p{L}\\p{M} .'\\-]+", title: "Letters, spaces, . ' and - only" },
  // A result keeps at most 5 characters of the grade.
  grade: { pattern: ".{1,5}", title: "Up to 5 characters (for example A1 or B+)" },
  aadhaar: { pattern: "[0-9]{12}", title: "The 12 digits of the Aadhaar number", numeric: true },
};
