package model

import (
	"strings"
	"testing"
	"time"
)

func TestCatalogueIsClosedAndIncludesAreKnown(t *testing.T) {
	seen := map[Permission]bool{}
	for _, c := range Catalogue {
		if seen[c.Key] {
			t.Fatalf("duplicate permission %s", c.Key)
		}
		seen[c.Key] = true
		if c.Description == "" {
			t.Fatalf("%s has no description", c.Key)
		}
	}
	for _, c := range Catalogue {
		for _, inc := range c.Includes {
			if !seen[inc] {
				t.Fatalf("%s includes unknown %s", c.Key, inc)
			}
		}
	}
	for _, bad := range []Permission{"", "users.manage", "ADMIN", "students.directory "} {
		if KnownPermission(bad) {
			t.Fatalf("%q must not be a permission", bad)
		}
	}
	for _, retired := range []Permission{PermFeesCollect, PermMarksRecord, PermHomeworkManage} {
		if KnownPermission(retired) {
			t.Fatalf("%s is retired and must not be in the catalogue", retired)
		}
	}
}

// TestCatalogueHasNoRiskyPermission keeps the owner's rule: a custom role
// reads, marks attendance and handles complaints (trustees), nothing else.
// A new permission that writes must be added here on purpose.
func TestCatalogueHasNoRiskyPermission(t *testing.T) {
	writers := map[Permission]bool{PermAttendanceMark: true, PermTeachersAttendanceMark: true, PermComplaintsHandle: true}
	for _, c := range Catalogue {
		if c.Writes != writers[c.Key] {
			t.Fatalf("%s: writes=%v; only %v may change anything", c.Key, c.Writes, writers)
		}
		for _, word := range []string{"create", "delete", "manage", "collect", "waive", "record", "settings", "role"} {
			if strings.Contains(string(c.Key), word) {
				t.Fatalf("%s looks like a risky permission (%q)", c.Key, word)
			}
		}
		if c.Area == "" || (c.Scope != ScopeDivision && c.Scope != ScopeSchool) {
			t.Fatalf("%s needs an area and a scope", c.Key)
		}
	}
}

func TestExpandDropsRetiredPermissions(t *testing.T) {
	got := Expand([]Permission{PermFeesCollect, PermMarksRecord, PermHomeworkManage, PermFeesRead})
	if len(got) != 1 || got[0] != PermFeesRead {
		t.Fatalf("Expand = %v, want only fees.read", got)
	}
}

func TestExpandAddsIncludedPermissions(t *testing.T) {
	got := Expand([]Permission{PermAttendanceMark, PermStudentsProfile, PermAttendanceMark})
	want := []Permission{PermAttendanceMark, PermAttendanceRead, PermStudentsDirectory, PermStudentsProfile}
	if len(got) != len(want) {
		t.Fatalf("Expand = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Expand = %v, want %v", got, want)
		}
	}
	if len(Expand(nil)) != 0 {
		t.Fatal("Expand(nil) must be empty")
	}
}

func TestStaffRoleIsBuiltIn(t *testing.T) {
	if !RoleStaff.IsValid() {
		t.Fatal("STAFF must be a valid role")
	}
}

func TestAssignmentActiveOn(t *testing.T) {
	d := func(s string) time.Time { v, _ := time.Parse("2006-01-02", s); return v }
	until := d("2026-12-31")
	a := StaffAssignment{ValidFrom: d("2026-12-01"), ValidUntil: &until}
	for day, want := range map[string]bool{
		"2026-11-30": false, "2026-12-01": true, "2026-12-15": true, "2026-12-31": true, "2027-01-01": false,
	} {
		if got := a.ActiveOn(d(day).Add(15 * time.Hour)); got != want {
			t.Errorf("ActiveOn(%s) = %v, want %v", day, got, want)
		}
	}
	revoked := d("2026-12-10")
	a.RevokedAt = &revoked
	if a.ActiveOn(d("2026-12-15")) {
		t.Fatal("a revoked assignment is never active")
	}
}
