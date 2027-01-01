# Testing the Green Valley demo

`setup.sh` fills the demo with test cases (`seed-scenarios.py`) and checks
that the main rules hold. At the end of its output you see lines like:

```
  PASS  Today: the principal's chart has students on leave (purple 'On leave')
  PASS  Another class's teacher cannot approve it (404)
  ...
  Done: 19 checks passed, 0 failed, 0 calls failed.
```

If you see these PASS lines, the new build is deployed and the data is in.
The names of the people in each case are in `devops/demo/demo-scenarios.txt`
on the server (`cat ~/Vidhya-Service/devops/demo/demo-scenarios.txt`).
Every login uses the demo password from `.env`.

## Principal (principal@gvps.test)

**School at a glance → Charts**

- **Student attendance today:** every slice has a number: Present, Late, Half
  day, Absent, **On leave** (purple) and Not marked (about one division in
  seven is not marked yet).
- **Teacher attendance today:** present, late, half day, absent and one
  teacher on leave.
- **Attendance, last 30 days:** a full line for 30 school days.
- **Attendance by standard:** one bar per standard, Nursery to Class 12.
  - Pick a standard, for example Class 6: the card shows the standard's
    figure and its divisions.
  - Then pick a division: the standard's card is on the left, the
    division's on the right, with its place among the divisions.
  - Divisions differ on purpose: some are excellent (about 98%), some good,
    some average, some poor (about 70%). `demo-scenarios.txt` lists which.

**Leave → All leave requests:** 45 student requests and the teachers'.

| Case | What you should see |
|---|---|
| Approved, covering today | LEAVE in today's register and the purple slice |
| Approved last week | LEAVE in those days' registers |
| Approved next week | nothing in the register yet |
| Long medical leave | LEAVE on every school day of two weeks |
| Pending | waiting for the class teacher; you can approve or reject too |
| Rejected | no LEAVE anywhere |
| Approved, then taken back | those days are absences again, not LEAVE |
| On a Sunday only | approved, but the register has nothing (no school) |

**Also as the principal:**

- **Marks:**
  - The Half-yearly examination, out of 100, is in every subject of
    Classes 1 to 12.
  - In every division, the first roll numbers are toppers and good
    students, the middle ones are average, and the last ones are below
    average or failing (under 33).
  - The second-last student of a poor-attendance division was absent for
    Mathematics (0, remark "Absent").
  - Classes 1 to 10 are published. 11 and 12 are **not yet**, so try
    publishing one.
- **Fees:**
  - Outstanding: paid in full, part paid, nothing paid.
  - Two payments were reversed, two fees waived.
  - Sibling (10%) and staff-ward (50%) concessions.
- **Complaints:**
  - Open, in progress, resolved by you, and resolved by the parent who
    filed it.
  - The complaint about the principal is not in your list: only the admin
    sees it.
- **Profile changes:**
  - A phone change is pending: approve or reject it.
  - One address change was approved, one bad number rejected.
- **Departments:**
  - Mathematics, Science and English have a head; Art has none, so its
    teacher's leave waits for you.

## Class teacher

The class teachers with pending requests are listed in `demo-scenarios.txt`
(for example `t035@gvps.test`). The class teacher of 5-A is listed there too.

- **Leave → My class's leave:**
  - Their students' pending requests: approve one and it shows as LEAVE in
    the register.
  - They never see another class's requests.
- **Attendance register:** mark a student who has approved leave as
  Absent: it is saved as LEAVE.
- **The class teacher of 5-A:**
  - Three meetings: one the parent accepted, one online for the two
    weakest students, one cancelled.
  - Homework.
  - A family concern they raised about the weakest student.

## Head of department

For example, the head of Mathematics (listed in `demo-scenarios.txt`).

- **Department → Leave:** a teacher's request waits; another was approved
  for today.
- Approving leave for a teacher of another subject is not possible.

## Parent (parent@gvps.test, Riya Kale's father)

- **Riya's attendance:** a regular month.
- **Marks:** her published half-yearly marks (she is 5-A's topper).
- **Fees:** the fees and their status.
- **Leave:** a pending request he made for Riya (dentist).
- **Complaints:** one open (bullying at the bus stop), one he resolved himself.
- **Meetings:** the 5-A parent-teacher meeting, accepted.
- **Profile changes:** phone pending, address approved.
- **Family concerns:** the inhaler note, closed by the class teacher.
- **Other children's data:** not visible. Try opening another student's
  marks; it is refused.

## Student (aarav@gvps.test)

- **Leave:** his own pending request (chess tournament).
- **Complaints:** the water cooler complaint, resolved.
- **Profile changes:** his rejected phone change.
- **Marks:** his own published marks only.

## Accountant (accounts@gvps.test)

- **Fees → Outstanding:** who has paid, part paid or not paid.
- **Payments:** the list, with receipts.
- **Collecting:** paying more than is due is refused.

## Bad cases to try by hand

- **Leave that ends before it starts:** refused.
- **Marks above the maximum** (for example 150 out of 100): refused.
- **A teacher approving leave of another class:** not found.
- **A teacher opening Fees → Outstanding:** not allowed.
- **A parent or student opening another child's marks:** refused.

## Running it again

`sudo bash setup.sh` runs `seed-scenarios.py` every time. It adds only what
is missing, and on a new school day it marks that day's attendance, so the
"today" charts are never empty on a school day. To rebuild the whole school,
first remove the marker: `sudo rm -f .seeded-green-valley`.
