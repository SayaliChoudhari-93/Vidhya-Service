import { describe, expect, it } from "vitest";
import { orderKeys } from "../fieldOrder";
import { queryChoices } from "../enums";

describe("start before end", () => {
  it("puts each start right before its end, keeping the rest in place", () => {
    expect(orderKeys(["classId", "endsAt", "location", "startsAt", "title"])).toEqual(["classId", "location", "startsAt", "endsAt", "title"]);
    expect(orderKeys(["endTime", "periodNumber", "startTime"])).toEqual(["periodNumber", "startTime", "endTime"]);
    expect(orderKeys(["reason", "toDate", "fromDate"])).toEqual(["reason", "fromDate", "toDate"]);
    expect(orderKeys(["endDate", "registrationCloses", "registrationOpens", "startDate"])).toEqual(["registrationOpens", "registrationCloses", "startDate", "endDate"]);
    expect(orderKeys(["to", "status", "from"])).toEqual(["status", "from", "to"]);
    expect(orderKeys(["validTo", "validFrom"])).toEqual(["validFrom", "validTo"]);
  });
  it("leaves fields without a partner alone", () => {
    expect(orderKeys(["endorsement", "totalSeconds", "toClassId", "name"])).toEqual(["endorsement", "totalSeconds", "toClassId", "name"]);
  });
});

describe("list filters", () => {
  it("offers documented values as a drop-down", () => {
    expect(queryChoices("status", "SCHEDULED, CANCELLED or COMPLETED")).toEqual(["SCHEDULED", "CANCELLED", "COMPLETED"]);
    expect(queryChoices("kind", "GENERAL, SYLLABUS or PREMIUM")).toEqual(["GENERAL", "SYLLABUS", "PREMIUM"]);
    expect(queryChoices("from", "YYYY-MM-DD or RFC 3339")).toBeUndefined();
    expect(queryChoices("q", "name or admission number")).toBeUndefined();
  });
});
