// Allowed values the spec does not list as enums, copied from the Go model
// (src/model/*.go). The server still validates every value.
export const ENUMS: Record<string, string[]> = {
  "ComplaintFileRequest.category": ["PHYSICAL_ABUSE", "MENTAL_ABUSE", "SEXUAL_ABUSE", "BULLYING", "OTHER"],
  "ComplaintUpdateRequest.status": ["OPEN", "IN_PROGRESS", "RESOLVED"],
  "FamilyconcernRaiseRequest.topic": ["ACADEMIC", "BEHAVIOUR", "HEALTH", "WELLBEING", "ATTENDANCE", "OTHER"],
  "FeesCollectRequest.mode": ["CASH", "UPI", "CARD", "CHEQUE", "NETBANKING", "DD"],
  "AttendanceBulkEntry.status": ["PRESENT", "ABSENT", "LATE", "HALF_DAY"],
  "*.frequency": ["ONE_TIME", "MONTHLY", "BI_MONTHLY", "QUARTERLY", "HALF_YEARLY", "ANNUAL"],
  "*.requestType": ["GRIEVANCE", "ACCESS", "CORRECTION", "ERASURE", "NOMINATION"],
  "*.severity": ["LOW", "MEDIUM", "HIGH", "CRITICAL"],
  "*.response": ["ACCEPTED", "DECLINED"],
  "*.gender": ["MALE", "FEMALE", "OTHER"],
  "*.dayOfWeek": ["1", "2", "3", "4", "5", "6", "7"],
};

export function enumFor(schema: string | undefined, field: string): string[] | undefined {
  const s = (schema ?? "").replace("[]", "");
  return ENUMS[`${s}.${field}`] ?? ENUMS[`*.${field}`];
}
