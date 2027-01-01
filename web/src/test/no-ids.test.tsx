// A screen never shows an internal ID: a name, or a dash.
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { DataView } from "../components/DataView";

afterEach(cleanup);
const T = "07d2a9dc-a427-4caf-8586-81fc3c9b0ff3";

describe("no IDs on screen", () => {
  it("a class shows its class teacher's name from the API, under 'Class teacher'", () => {
    render(<DataView data={[{ id: "c1", name: "12", section: "C", academicYear: "2026-27", classTeacherId: T, classTeacherName: "Neha Bhide" }]} />);
    expect(screen.getByRole("columnheader", { name: /Class teacher/i })).toBeInTheDocument();
    expect(screen.getByText("Neha Bhide")).toBeInTheDocument();
    expect(document.body.textContent).not.toMatch(/07d2a9dc/);
  });

  it("an ID without a known name is a dash, never hex", () => {
    render(<DataView data={{ name: "12", organizerId: T, memberIds: [T] }} />);
    expect(document.body.textContent).not.toMatch(/[0-9a-f]{8}/);
  });

  it("an audit entry's details name people instead of IDs", () => {
    render(<DataView data={{ action: "SENSITIVE_READ", details: `{"studentIds":["${T}"]}` }} />);
    expect(document.body.textContent).not.toMatch(/07d2a9dc/);
  });
});
