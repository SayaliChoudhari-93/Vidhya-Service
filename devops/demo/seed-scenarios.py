"""Test data for every case in the Green Valley demo (run by setup.sh after
seed-green-valley.py).

The school from seed-green-valley.py has people and a timetable; this adds
the cases a tester looks for, good and bad, so every screen has something
to show:

  attendance  the last 30 school days and today. Every division has a
              pattern (excellent, good, average, poor), and in every
              division some students are regulars and some are often away.
  leave       45 student leave requests: approved (past, today, future,
              long), pending with the class teacher, rejected, approved and
              then taken back, and leave on a Sunday. Teachers' leave
              with the heads of department and the principal.
  marks       a half-yearly examination in every subject of Classes 1 to
              12: toppers, good, average, below average and failing
              students; published for Classes 1 to 10, not yet for 11 and
              12; report card remarks.
  fees        paid in full, part paid, nothing paid, a reversed payment, a
              waiver and concessions.
  more        heads of department, teachers' attendance, complaints in
              every state, parent-teacher meetings, homework, profile
              change requests and family concerns.

Then it checks, through the API, that the rules hold (a teacher cannot
approve another class's leave, bad dates are refused, unpublished marks
stay hidden, ...) and prints PASS or FAIL for each, and writes the names of
the people in each case to demo-scenarios.txt beside this file.

Every name here is made up. Safe to run again: what is there is kept, only
today's attendance is added on a new day.

Environment: SEED_ADMIN_EMAIL, SEED_ADMIN_PASSWORD, DEMO_PASSWORD; optional
API_BASE.
"""
import datetime, hashlib, json, os, sys, time, urllib.error, urllib.request

B = os.environ.get("API_BASE", "http://127.0.0.1:8080/vidhyaservice")
PW = os.environ["DEMO_PASSWORD"]
YEAR = "2026-27"
HERE = os.path.dirname(os.path.abspath(__file__))
errors = 0
notes = []  # lines for demo-scenarios.txt


def call(m, p, body=None, tok=None, quiet=(), q=None, want_code=False):
    """One API call. Retries when rate limited; prints other errors.
    With want_code it returns (status, body) and prints nothing."""
    global errors
    url = B + p + (("&" if "?" in p else "?") + "&".join(f"{k}={v}" for k, v in q.items()) if q else "")
    data = json.dumps(body).encode() if body is not None else None
    for attempt in range(8):
        r = urllib.request.Request(url, method=m, data=data, headers={"Content-Type": "application/json", **({"Authorization": "Bearer " + tok} if tok else {})})
        try:
            with urllib.request.urlopen(r, timeout=600) as x:
                t = x.read()
                out = json.loads(t) if t else {}
                return (x.status, out) if want_code else out
        except urllib.error.HTTPError as e:
            if e.code == 429 or (e.code >= 502 and attempt < 3):
                time.sleep(float(e.headers.get("Retry-After") or 5))
                continue
            text = e.read()[:300].decode(errors="replace")
            if want_code:
                return e.code, text
            if e.code not in quiet:
                errors += 1
                print("  ! ", m, p, e.code, text[:200], file=sys.stderr)
            return None
        except urllib.error.URLError:
            time.sleep(3)
            if attempt == 7:
                raise
    return (0, None) if want_code else None


def all_pages(p, tok):
    out, off = [], 0
    while True:
        page = call("GET", p, None, tok, q={"limit": 200, "offset": off}) or []
        if isinstance(page, dict):
            page = page.get("items") or []
        out += page
        if len(page) < 200 or off > 20000:
            return out
        off += 200


def say(s):
    print(f"[{time.strftime('%H:%M:%S')}] {s}", flush=True)


def note(s):
    notes.append(s)


_tokens = {}


def login(email):
    if email not in _tokens:
        r = call("POST", "/v1/auth/login", {"email": email, "password": PW}, quiet=(401, 403))
        _tokens[email] = r and r.get("accessToken")
    return _tokens[email]


def h(*parts):
    """A number in [0, 1) that is the same on every run for the same parts."""
    return int(hashlib.sha256("|".join(map(str, parts)).encode()).hexdigest()[:12], 16) / 16 ** 12


def name(p):
    return f"{p.get('firstName', '')} {p.get('lastName', '')}".strip()


# ------------------------------------------------------------- the school ---
adm = call("POST", "/v1/auth/login", {"email": os.environ["SEED_ADMIN_EMAIL"], "password": os.environ["SEED_ADMIN_PASSWORD"]})
if not adm:
    sys.exit("Could not sign in as the platform admin")
A = adm["accessToken"]
sch = next((s for s in (call("GET", "/v1/schools", None, A) or []) if s.get("code") == "GVPS-DL"), None)
if not sch:
    sys.exit("The Green Valley school is not there: run seed-green-valley.py first")
S = "/v1/schools/" + sch["id"]
P = login("principal@gvps.test")
ACC = login("accounts@gvps.test")
if not P:
    sys.exit("Could not sign in as the principal")

today = datetime.date.today()
hols = {h_["date"][:10] for h_ in (call("GET", S + "/holidays", None, A) or [])}
yr = next((y for y in (call("GET", S + "/academic-years", None, A) or []) if y["name"] == YEAR), None)
y_start = (yr or {}).get("startDate", "2026-04-01")[:10]


def school_day(d):
    return d.weekday() < 5 and d.isoformat() not in hols and d.isoformat() >= y_start


def school_days_before(d, n):
    out = []
    while len(out) < n and d.isoformat() > y_start:
        d -= datetime.timedelta(days=1)
        if school_day(d):
            out.append(d)
    return out[::-1]


def next_school_day(d, skip=0):
    while True:
        d += datetime.timedelta(days=1)
        if school_day(d):
            if skip == 0:
                return d
            skip -= 1


classes = sorted((c for c in all_pages(S + "/classes", A) if c.get("academicYear") == YEAR),
                 key=lambda c: (c.get("gradeLevel") if c.get("gradeLevel") is not None else 99, c.get("section", "")))
students = all_pages(S + "/students", A)
in_class = {}
for s in students:
    in_class.setdefault(s.get("classId"), []).append(s)
for k in in_class:
    in_class[k].sort(key=lambda s: int(s["rollNumber"]) if str(s.get("rollNumber", "")).isdigit() else 999)
teachers = {t["userId"]: t for t in all_pages(S + "/teachers", A)}
subjects = {s["code"]: s for s in all_pages(S + "/subjects", A)}
label = lambda c: (f"Class {c['name']}" if str(c["name"]).isdigit() else c["name"]) + (f"-{c['section']}" if c.get("section") else "")
std_of = lambda c: f"Class {c['name']}" if str(c["name"]).isdigit() else c["name"]
class_of = {c["id"]: c for c in classes}
stu = {s["userId"]: s for s in students}
say(f"{len(classes)} divisions, {len(students)} students, {len(teachers)} teachers")

# ------------------------------------------------------------- profiles ---
# Each division has an attendance pattern; the same every run. 5-A (the
# first demo class) stays good so its logins show a normal class.
PATTERNS = {"EXCELLENT": 0.985, "GOOD": 0.94, "AVERAGE": 0.86, "POOR": 0.72}
ORDER = ["EXCELLENT", "GOOD", "AVERAGE", "POOR", "GOOD", "EXCELLENT", "AVERAGE", "GOOD", "POOR"]
pattern = {c["id"]: ORDER[i % len(ORDER)] for i, c in enumerate(classes)}
for c in classes:
    if label(c) == "Class 5-A":
        pattern[c["id"]] = "GOOD"
# Each student has a level for marks, by roll number: the first is the
# topper, the last two struggle. Attendance follows it a little, and the
# second last student of every POOR division is often away.
LEVELS = ["TOPPER", "GOOD", "GOOD", "AVERAGE", "AVERAGE", "AVERAGE", "BELOW_AVERAGE", "BELOW_AVERAGE", "WEAK", "WEAK"]


def level_of(s, kids):
    i = kids.index(s)
    return LEVELS[min(len(LEVELS) - 1, i * len(LEVELS) // max(1, len(kids)))]


def chronic(s, kids, c):
    return pattern[c["id"]] == "POOR" and len(kids) >= 3 and s is kids[-2]


note("ATTENDANCE PATTERN OF EACH DIVISION (last 30 school days)")
for p_ in PATTERNS:
    note(f"  {p_:9}: " + ", ".join(label(c) for c in classes if pattern[c["id"]] == p_))

# ---------------------------------------------------------- leave plan ---
# 45 student requests, chosen across the school. Attendance is marked
# after this plan is known, so a student on leave is marked absent and the
# register turns that into LEAVE.
past = school_days_before(today, 30)
pool = [s for c in classes for s in in_class.get(c["id"], []) if s.get("email", "") not in ("riya@gvps.test",)]
pool.sort(key=lambda s: h("leave", s["userId"]))
t0 = today if school_day(today) else next_school_day(today)
sunday = today + datetime.timedelta(days=(6 - today.weekday()) or 7)  # never a school day
CASES = (
    # (how many, case, from, to, reason, reviewer, final status)
    (10, "Approved by the class teacher, on leave today", t0 - datetime.timedelta(days=1), t0 + datetime.timedelta(days=1), "Fever", "CLASS_TEACHER", "APPROVED"),
    (6, "Approved by the principal, last week (LEAVE in the register)", past[-7] if len(past) >= 7 else t0, past[-5] if len(past) >= 5 else t0, "Family wedding", "PRINCIPAL", "APPROVED"),
    (5, "Approved, next week", next_school_day(t0, 4), next_school_day(t0, 5), "Travelling to native place", "CLASS_TEACHER", "APPROVED"),
    (2, "Long medical leave, approved (two weeks, started last week)", past[-4] if len(past) >= 4 else t0, t0 + datetime.timedelta(days=10), "Surgery and rest, doctor's letter given", "PRINCIPAL", "APPROVED"),
    (8, "Pending: waiting for the class teacher", next_school_day(t0, 1), next_school_day(t0, 2), "Religious festival at home", None, "PENDING"),
    (7, "Rejected", next_school_day(t0, 2), next_school_day(t0, 3), "Going to a cousin's birthday", "CLASS_TEACHER", "REJECTED"),
    (3, "Approved, then taken back (the days are absences again)", past[-3] if len(past) >= 3 else t0, past[-2] if len(past) >= 2 else t0, "Medical check-up", "PRINCIPAL", "TAKEN_BACK"),
    (4, "On a Sunday only (no school day, nothing in the register)", sunday, sunday, "Family function", "PRINCIPAL", "APPROVED"),
)
plan, k = [], 0
for n, case, f, t, reason, reviewer, final in CASES:
    for s in pool[k:k + n]:
        plan.append((s, case, f, t, reason, reviewer, final))
    k += n
leave_days = {}  # student -> set of days the plan makes LEAVE
for s, case, f, t, reason, reviewer, final in plan:
    if final == "APPROVED":
        d = f
        while d <= t:
            leave_days.setdefault(s["userId"], set()).add(d)
            d += datetime.timedelta(days=1)

# ----------------------------------------------------------- attendance ---
STATUS_WEIGHTS = [("ABSENT", 60), ("LATE", 25), ("HALF_DAY", 15)]


def status_for(s, kids, c, d):
    if d in leave_days.get(s["userId"], ()):
        return "ABSENT"  # the register records LEAVE
    rate = PATTERNS[pattern[c["id"]]]
    lvl = level_of(s, kids)
    rate += {"TOPPER": 0.02, "GOOD": 0.01, "AVERAGE": 0, "BELOW_AVERAGE": -0.03, "WEAK": -0.06}[lvl]
    if chronic(s, kids, c):
        rate = 0.45
        if d in past[-3:]:
            return "ABSENT"  # three days running: the family is alerted
    x = h("att", s["userId"], d)
    if x < min(rate, 0.999):
        return "PRESENT"
    y, acc = h("why", s["userId"], d) * 100, 0
    for st, w in STATUS_WEIGHTS:
        acc += w
        if y < acc:
            return st
    return "ABSENT"


say(f"Attendance: {len(past)} school days ({past[0] if past else '-'} to {past[-1] if past else '-'})")
marked = 0
for i, d in enumerate(past):
    for c in classes:
        kids = in_class.get(c["id"], [])
        if not kids:
            continue
        want = {s["userId"]: status_for(s, kids, c, d) for s in kids}
        have = {r.get("studentId"): r.get("status") for r in (call("GET", S + f"/classes/{c['id']}/attendance", None, A, q={"date": d.isoformat()}) or []) if not r.get("subjectId")}
        same = all(have.get(k_) == v or (v == "ABSENT" and have.get(k_) == "LEAVE") for k_, v in want.items())
        if not same:
            call("POST", S + "/attendance/bulk", {"classId": c["id"], "date": d.isoformat(), "entries": [{"studentId": k_, "status": v} for k_, v in want.items()]}, A)
            marked += 1
    if (i + 1) % 5 == 0:
        say(f"  {i + 1}/{len(past)} days")
say(f"  {marked} registers marked or corrected")

# --------------------------------------------------------- student leave ---
say(f"Student leave: {len(plan)} requests")
existing = {(l["userId"], l["fromDate"][:10], l["toDate"][:10]): l for l in all_pages(S + "/leave-requests", A)}
ct_token = {}


def class_teacher_token(s):
    c = class_of.get(s.get("classId"))
    t = teachers.get((c or {}).get("classTeacherId"))
    return t and login(t["email"]), t


note("")
note("STUDENT LEAVE (Leave > All leave requests as the principal; Leave > My class's leave as the class teacher)")
for s, case, f, t, reason, reviewer, final in plan:
    key = (s["userId"], f.isoformat(), t.isoformat())
    lr = existing.get(key)
    if not lr:
        # The family applies: the demo parent and Riya use their own logins.
        lr = call("POST", S + "/leave-requests", {"userId": s["userId"], "userType": "STUDENT", "fromDate": f.isoformat(), "toDate": t.isoformat(), "reason": reason}, A)
        if not lr:
            continue
        lr["status"] = "PENDING"
    tok, ct = class_teacher_token(s)
    if lr.get("status") == "PENDING" and final != "PENDING":
        status = "REJECTED" if final == "REJECTED" else "APPROVED"
        if reviewer == "CLASS_TEACHER" and tok:
            call("POST", S + f"/me/class-leave-requests/{lr['id']}/review", {"status": status}, tok)
        else:
            call("POST", S + f"/leave-requests/{lr['id']}/review", {"status": status}, P)
        if final == "TAKEN_BACK":
            call("POST", S + f"/leave-requests/{lr['id']}/review", {"status": "REJECTED"}, P)
    c = class_of.get(s.get("classId"), {})
    note(f"  {case:62} {name(s):24} {label(c) if c else '':14} {f} to {t}" + (f"  class teacher: {ct['email']}" if ct and final == "PENDING" else ""))

# The demo logins apply themselves: the parent for Riya, and Aarav himself.
riya = next((s for s in students if s.get("email") == "riya@gvps.test"), None)
aarav = next((s for s in students if s.get("email") == "aarav@gvps.test"), None)
par = login("parent@gvps.test")
mine = {(l["userId"], l.get("reason")) for l in all_pages(S + "/leave-requests", A)}
nd = next_school_day(t0, 6)
if riya and par and (riya["userId"], "Dentist appointment") not in mine:
    call("POST", S + "/leave-requests", {"userId": riya["userId"], "userType": "STUDENT", "fromDate": nd.isoformat(), "toDate": nd.isoformat(), "reason": "Dentist appointment"}, par)
at = login("aarav@gvps.test")
if aarav and at and (aarav["userId"], "Inter-school chess tournament") not in mine:
    call("POST", S + "/leave-requests", {"userId": aarav["userId"], "userType": "STUDENT", "fromDate": nd.isoformat(), "toDate": next_school_day(nd).isoformat(), "reason": "Inter-school chess tournament"}, at)
note("  Pending, applied by the parent (parent@gvps.test) for Riya Kale, and by Aarav Deshmukh (aarav@gvps.test) himself; class teacher of 5-A: " + (teachers.get((next((c for c in classes if label(c) == "Class 5-A"), {}) or {}).get("classTeacherId"), {}).get("email", "")))

# ------------------------------------------------------------- today ---
# Today: most divisions marked, a few not yet, so the principal's chart has
# every slice (present, late, half day, on leave, absent, not marked).
if school_day(today):
    say("Today's attendance")
    for i, c in enumerate(classes):
        kids = in_class.get(c["id"], [])
        if not kids or h("today-unmarked", c["id"], today) < 0.15:
            continue
        have = call("GET", S + f"/classes/{c['id']}/attendance", None, A, q={"date": today.isoformat()}) or []
        if [r for r in have if not r.get("subjectId") and r.get("markedBy") != None and r.get("remarks") != "Approved leave"]:
            continue
        call("POST", S + "/attendance/bulk", {"classId": c["id"], "date": today.isoformat(), "entries": [{"studentId": s["userId"], "status": status_for(s, kids, c, today)} for s in kids]}, A)
    note("")
    note(f"TODAY ({today}): most divisions are marked, about one in seven is not yet, so 'Not marked' shows too.")
else:
    note("")
    note(f"TODAY ({today}) is not a school day, so nothing is marked today; run setup.sh again on a school day to mark it.")

# --------------------------------------------- heads of department, staff ---
say("Heads of department and teachers' leave")
depts = {d["code"]: d for d in (call("GET", S + "/departments", None, A) or [])}
hod_of = {}
for code in ("MATH", "SCI", "ENG"):
    d = depts.get(code)
    if not d or not d.get("teachers"):
        continue
    cur = next((t for t in d["teachers"] if t.get("isHod")), None)
    if not cur:
        cur = sorted(d["teachers"], key=lambda t: t.get("employeeNumber", ""))[0]
        call("PUT", S + f"/subjects/{d['subjectId']}/hod", {"teacherId": cur["userId"]}, P)
    hod_of[code] = cur
note("")
note("HEADS OF DEPARTMENT: " + ", ".join(f"{c}: {t['name']} ({teachers.get(t['userId'], {}).get('email', '')})" for c, t in hod_of.items()) + "; other subjects have none (the principal decides).")

tleave = {(l["userId"], l.get("reason")) for l in all_pages(S + "/leave-requests", A) if l.get("userType") == "TEACHER"}
TCASES = (("MATH", "Approved by the head of Mathematics, on leave today", t0, t0, "Sick", "HOD", "APPROVED"),
          ("SCI", "Approved by the head of Science, next week", next_school_day(t0, 4), next_school_day(t0, 5), "Brother's wedding", "HOD", "APPROVED"),
          ("MATH", "Pending with the head of Mathematics", next_school_day(t0, 2), next_school_day(t0, 2), "Bank work", None, "PENDING"),
          ("ENG", "Pending with the head of English", next_school_day(t0, 3), next_school_day(t0, 3), "Child's school annual day", None, "PENDING"),
          ("SCI", "Rejected by the principal", next_school_day(t0, 1), next_school_day(t0, 1), "Personal work during exams", "PRINCIPAL", "REJECTED"),
          ("ART", "Pending with the principal (no head of Art)", next_school_day(t0, 2), next_school_day(t0, 3), "Art exhibition in Mumbai", None, "PENDING"))
teacher_on_leave_today, used = set(), set()
note("")
note("TEACHERS' LEAVE (Leave as the principal; Department > Leave as a head of department)")
for code, case, f, t, reason, rev, final in TCASES:
    d = depts.get(code)
    if not d:
        continue
    hod = hod_of.get(code, {}).get("userId")
    who = next((x for x in sorted(d["teachers"], key=lambda x: x.get("employeeNumber", ""), reverse=True) if x["userId"] != hod and x["userId"] not in used), None)
    if not who:
        continue
    used.add(who["userId"])
    if (who["userId"], reason) not in tleave:
        lr = call("POST", S + "/leave-requests", {"userId": who["userId"], "userType": "TEACHER", "fromDate": f.isoformat(), "toDate": t.isoformat(), "reason": reason}, login(teachers[who["userId"]]["email"]) or A)
        if lr and final != "PENDING":
            if rev == "HOD" and hod:
                call("POST", S + f"/departments/{d['subjectId']}/leave-requests/{lr['id']}/review", {"status": final}, login(teachers[hod]["email"]))
            else:
                call("POST", S + f"/leave-requests/{lr['id']}/review", {"status": final}, P)
    if final == "APPROVED" and f <= today <= t:
        teacher_on_leave_today.add(who["userId"])
    note(f"  {case:55} {who['name']}")

if school_day(today):
    say("Teachers' attendance today")
    have = {r.get("teacherUserId") for r in (call("GET", S + "/teacher-attendance", None, A, q={"date": today.isoformat()}) or [])}
    for tid in teachers:
        if tid in have:
            continue
        x = h("tatt", tid, today)
        st = "LEAVE" if tid in teacher_on_leave_today else "PRESENT" if x < 0.86 else "LATE" if x < 0.92 else "HALF_DAY" if x < 0.95 else "ABSENT"
        call("POST", S + "/teacher-attendance", {"teacherUserId": tid, "date": today.isoformat(), "status": st}, A, quiet=(409,))

# ------------------------------------------------------------- marks ---
say("Half-yearly examination: every subject of Classes 1 to 12")
SUBJ = {1: ["ENG", "HIN", "MATH", "EVS"], 6: ["ENG", "HIN", "MATH", "SCI", "SST"], 9: ["ENG", "HIN", "MATH", "SCI", "SST"], 11: ["ENG", "PHY", "CHEM", "MATH", "BIO"]}
BAND = {"TOPPER": (90, 99), "GOOD": (74, 89), "AVERAGE": (55, 73), "BELOW_AVERAGE": (36, 54), "WEAK": (12, 32)}
exams = all_pages(S + "/exams", A)
have_ex = {(e["classId"], e["subjectId"], e["name"]) for e in exams}
EXAM = "Half-yearly examination"
for g in range(1, 13):
    codes = SUBJ[max(k_ for k_ in SUBJ if k_ <= g)]
    for code in codes:
        sj = subjects.get(code)
        if not sj:
            continue
        divs = [c for c in classes if c.get("gradeLevel") == g]
        if divs and not all((c["id"], sj["id"], EXAM) in have_ex for c in divs):
            call("POST", S + "/exams/standard", {"name": EXAM, "academicYear": YEAR, "gradeLevel": g, "subjectId": sj["id"], "examType": "MID_TERM",
                "examDate": "2026-10-05", "maxMarks": 100}, A, quiet=(409,))
exams = [e for e in all_pages(S + "/exams", A) if e["name"] == EXAM]
code_of = {s["id"]: s["code"] for s in subjects.values()}
for i, e in enumerate(exams):
    c = class_of.get(e["classId"])
    kids = in_class.get(e["classId"], [])
    if not c or not kids:
        continue
    got = {r.get("studentId") for r in (call("GET", S + f"/exams/{e['id']}/results", None, A) or [])}
    rows = []
    for s in kids:
        if s["userId"] in got:
            continue
        lvl = level_of(s, kids)
        lo, hi = BAND[lvl]
        # Some students are stronger in one subject than another.
        tilt = (h("tilt", s["userId"], code_of.get(e["subjectId"])) - 0.5) * 16
        m = round(max(0, min(100, lo + (hi - lo) * h("marks", s["userId"], e["id"]) + tilt)))
        if chronic(s, kids, c) and code_of.get(e["subjectId"]) == "MATH":
            rows.append({"studentId": s["userId"], "marksObtained": 0, "remarks": "Absent on the day of the examination"})
        else:
            rows.append({"studentId": s["userId"], "marksObtained": m})
    if rows:
        call("POST", S + f"/exams/{e['id']}/results/bulk", {"results": rows}, A)
    if (c.get("gradeLevel") or 0) <= 10 and not e.get("publishedAt"):
        call("POST", S + f"/exams/{e['id']}/publish", None, A, quiet=(409, 400))
    if (i + 1) % 40 == 0:
        say(f"  {i + 1}/{len(exams)} papers")

say("Report card remarks")
REMARK = {"TOPPER": "Outstanding work this term. Keep it up!", "WEAK": "Needs regular practice at home; please meet the class teacher.",
          "BELOW_AVERAGE": "Can do better with more effort in class."}
for c in classes:
    if (c.get("gradeLevel") or 0) < 1:
        continue
    kids = in_class.get(c["id"], [])
    for s in kids[:1] + kids[-2:]:
        call("PUT", S + f"/students/{s['userId']}/remarks", {"remark": REMARK[level_of(s, kids)] if level_of(s, kids) in REMARK else "Steady progress."}, A, quiet=(409, 400))

note("")
note("MARKS (Half-yearly examination, out of 100): in every division the first roll numbers are toppers and good students,")
note("the middle are average, the last are below average or failing (under 33). Published for Classes 1 to 10;")
note("Classes 11 and 12 are entered but NOT published, so their students and parents do not see them yet.")
for c in classes:
    if label(c) in ("Class 5-A", "Class 8-B", "Class 10-C"):
        kids = in_class.get(c["id"], [])
        note(f"  {label(c)}: " + "; ".join(f"{name(s)} {level_of(s, kids).lower().replace('_', ' ')}" for s in kids))

# ------------------------------------------------------------- fees ---
say("Fees: paid, part paid, unpaid, reversed, waived, concessions")
ctypes = {t["code"]: t for t in (call("GET", S + "/concession-types", None, A) or [])}
for code, nm, pct in (("SIBLING", "Sibling discount", 10), ("STAFFWARD", "Staff ward", 50)):
    if code not in ctypes:
        ctypes[code] = call("POST", S + "/concession-types", {"code": code, "name": nm, "percent": pct}, P) or {}
fee_notes = {"PAID": [], "PART": [], "UNPAID": [], "REVERSED": [], "WAIVED": [], "CONCESSION": []}
for idx, s in enumerate(sorted(students, key=lambda s: h("fee", s["userId"]))):
    fees = sorted(call("GET", S + f"/students/{s['userId']}/fees", None, A) or [], key=lambda f: f.get("dueDate", ""))
    if not fees:
        continue
    x = h("fees", s["userId"])
    kind = "PAID" if x < 0.40 else "PART" if x < 0.60 else "UNPAID" if x < 0.90 else "ONE"
    if idx < 2:
        kind = "REVERSED"
    elif idx < 4:
        kind = "WAIVED"
    elif idx < 7:
        kind = "CONCESSION"
    due = [f for f in fees if f.get("outstanding", 0) > 0]
    paid_any = any(f.get("amountPaid", 0) > 0 for f in fees)
    if kind in ("PAID", "REVERSED") and due and not paid_any:
        first_two = due[:2]
        pay = call("POST", S + f"/students/{s['userId']}/payments", {"amount": sum(f["outstanding"] for f in first_two), "mode": "UPI" if x < 0.2 else "CASH",
                   "reference": f"DEMO-{idx:04d}", "studentFeeIds": [f["id"] for f in first_two], "note": "Quarters 1 and 2"}, ACC)
        if pay and kind == "REVERSED":
            pid = pay.get("id") or (pay.get("payment") or {}).get("id")
            if pid:
                call("POST", S + f"/payments/{pid}/reverse", {"reason": "Cheque bounced (demo)"}, P)
    elif kind == "PART" and due and not paid_any:
        call("POST", S + f"/students/{s['userId']}/payments", {"amount": round(due[0]["outstanding"] / 2), "mode": "CASH", "studentFeeIds": [due[0]["id"]], "note": "Half of quarter 1"}, ACC)
    elif kind == "ONE" and due and not paid_any:
        call("POST", S + f"/students/{s['userId']}/payments", {"amount": due[0]["outstanding"], "mode": "CARD", "reference": f"CARD-{idx:04d}", "studentFeeIds": [due[0]["id"]]}, ACC)
    elif kind == "WAIVED" and due and not any(f.get("status") == "WAIVED" for f in fees):
        call("POST", S + f"/student-fees/{due[-1]['id']}/waive", {"reason": "Family in financial difficulty (demo)"}, P)
    elif kind == "CONCESSION":
        have = call("GET", S + f"/students/{s['userId']}/concessions", None, A) or []
        ct = ctypes.get("SIBLING" if idx < 6 else "STAFFWARD")
        if not have and ct and ct.get("id"):
            call("POST", S + f"/students/{s['userId']}/concessions", {"concessionTypeId": ct["id"], "reason": "Demo"}, P, quiet=(409,))
    fee_notes.setdefault(kind if kind != "ONE" else "PART", []).append(name(s) + " (" + label(class_of.get(s.get("classId"), {"name": "?", "section": "?"})) + ")")
note("")
note("FEES (Fees > Outstanding as the accountant or principal; a student's Fees tab):")
for k_, label_ in (("PAID", "paid quarters 1 and 2"), ("PART", "part paid"), ("UNPAID", "nothing paid"), ("REVERSED", "paid, then the payment was reversed"),
                   ("WAIVED", "last quarter waived"), ("CONCESSION", "concession (sibling 10%, staff ward 50%)")):
    v = fee_notes.get(k_, [])
    note(f"  {label_:42} {len(v):4} students, e.g. " + ", ".join(v[:3]))

# -------------------------------------------- complaints, meetings, more ---
say("Complaints, meetings, homework, profile changes, family concerns")
five_a = next((c for c in classes if label(c) == "Class 5-A"), None)
ct5 = teachers.get((five_a or {}).get("classTeacherId"), {})
anita = ct5.get("email") and login(ct5["email"])
kids5 = in_class.get((five_a or {}).get("id"), [])
def rows(x):
    return (x.get("items") or []) if isinstance(x, dict) else (x or [])


# Each item is looked up by its text, so a second run adds only what is missing.
comp_text = {c_.get("description") for c_ in rows(call("GET", S + "/complaints", None, P))}


def complaint(body, tok, then=None):
    if body["description"] in comp_text or not tok:
        return
    c_ = call("POST", S + "/complaints", body, tok)
    if c_ and then:
        then(c_)


kid0 = (riya or (kids5[0] if kids5 else {})).get("userId")
if kid0:
    complaint({"category": "BULLYING", "description": "Riya says two older students tease her at the bus stop every day.", "studentId": kid0}, par)
    complaint({"category": "MISCONDUCT", "description": "A student damaged the science lab equipment and left.", "studentId": kids5[-1]["userId"] if kids5 else kid0}, anita,
              lambda c_: call("POST", S + f"/complaints/{c_['id']}/status", {"status": "IN_PROGRESS", "note": "Spoke to the lab assistant; meeting the student's parents."}, P))
    complaint({"category": "OTHER", "description": "The drinking water cooler on the second floor is not working.", "studentId": (aarav or {}).get("userId", kid0)}, at,
              lambda c_: call("POST", S + f"/complaints/{c_['id']}/status", {"status": "RESOLVED", "note": "The cooler is repaired."}, P))
    complaint({"category": "HARASSMENT", "description": "Rude comments in the staff room about my work (demo).", "aboutPrincipal": True}, ACC)
    complaint({"category": "OTHER", "description": "The school bus came 30 minutes late on Monday.", "studentId": kid0}, par,
              lambda c_: call("POST", S + f"/me/complaints/{c_['id']}/resolve", {"note": "The bus is on time now, thank you."}, par))
note("")
note("COMPLAINTS: open (parent, bullying), in progress (teacher, misconduct), resolved by the principal (Aarav, water cooler),")
note("  resolved by the parent who filed it (bus late), and one about the principal (accountant) that only the admin sees.")

meet_titles = {m.get("title") for m in rows(call("GET", S + "/meetings", None, A))}
if five_a and anita and kids5:
    d1, d2 = next_school_day(t0, 3), next_school_day(t0, 8)
    for title, ids, start, end, slot, mode, loc, agenda, after in (
            ("Term 1 parent-teacher meeting, 5-A", [s["userId"] for s in kids5], f"{d1}T10:00:00+05:30", f"{d1}T12:00:00+05:30", 10, "IN_PERSON", "Room 5-A",
             ["Half-yearly results", "Attendance", "Annual day"], "accept"),
            ("Extra maths support: weak students", [s["userId"] for s in kids5[-2:]], f"{d2}T14:00:00+05:30", f"{d2}T15:00:00+05:30", 15, "ONLINE",
             "https://meet.example.com/gv-5a-maths", ["Practice plan"], None),
            ("Sports day planning (cancelled)", [kids5[0]["userId"]], f"{d2}T16:00:00+05:30", f"{d2}T16:30:00+05:30", 30, "PHONE", "", [], "cancel")):
        if title in meet_titles:
            continue
        m = call("POST", S + "/meetings", {"title": title, "classId": five_a["id"], "studentIds": ids, "startsAt": start, "endsAt": end, "slotMinutes": slot,
                                           "mode": mode, "location": loc, "agenda": agenda}, anita)
        if m and after == "accept" and riya and riya["userId"] in ids:
            call("POST", S + f"/meetings/{m['id']}/invites/{riya['userId']}/response", {"response": "ACCEPTED", "note": "I will come at 10:30."}, par)
        if m and after == "cancel":
            call("POST", S + f"/meetings/{m['id']}/cancel", {"reason": "Sports day moved to February"}, anita)
note(f"MEETINGS (5-A, class teacher {ct5.get('email', '')}): an upcoming one that the parent accepted, one online for the two weakest students, one cancelled.")

hw_titles = {x.get("title") for x in rows(call("GET", S + f"/classes/{five_a['id']}/homework", None, A))} if five_a else set()
if five_a and anita:
    for title, code, due in (("Fractions worksheet, page 42", "MATH", next_school_day(t0)), ("Learn the poem 'Trees'", "ENG", next_school_day(t0, 2)),
                             ("EVS project: my neighbourhood", "EVS", next_school_day(t0, 6))):
        if title not in hw_titles and subjects.get(code):
            call("POST", S + "/homework", {"classId": five_a["id"], "subjectId": subjects[code]["id"], "title": title, "dueDate": due.isoformat(), "description": "Demo homework"}, anita, quiet=(403,))

pc_vals = {x.get("newValue") for x in rows(call("GET", S + "/profile-changes", None, P))}
if par and riya:
    for field, val, nt, kid, then, tok in (("PHONE", "+919820012345", "New mobile number", riya["userId"], None, par),
                                           ("ADDRESS", "12, Shivaji Nagar, Pune", "We moved house", riya["userId"], "approve", par),
                                           ("PHONE", "+910000000000", "Typo test", None, "reject", at)):
        if val in pc_vals or not tok:
            continue
        x = call("POST", S + "/me/profile-changes", {"field": field, "newValue": val, "note": nt, **({"studentUserId": kid} if kid else {})}, tok, quiet=(409,))
        if x and then:
            call("POST", S + f"/profile-changes/{x['id']}/{then}", {"note": "Address proof seen" if then == "approve" else "That number is not valid"}, P)
note("PROFILE CHANGES: the parent (parent@gvps.test) has a phone change pending and an address change approved; Aarav's bad number was rejected.")

fc_subj = {x.get("subject") for x in rows(call("GET", S + "/family-concerns", None, A))}
if anita and kids5 and "Marks in the half-yearly examination" not in fc_subj:
    weak = kids5[-1]
    call("POST", S + f"/students/{weak['userId']}/family-concerns", {"topic": "ACADEMIC", "subject": "Marks in the half-yearly examination",
         "message": f"{name(weak)} scored low in most subjects. Can we meet to plan extra practice?"}, anita)
if riya and par and "Asthma inhaler" not in fc_subj:
    f2 = call("POST", S + f"/students/{riya['userId']}/family-concerns", {"topic": "HEALTH", "subject": "Asthma inhaler", "message": "Riya carries an inhaler; please let her use it during PT."}, par)
    if f2 and anita:
        call("POST", S + f"/family-concerns/{f2['id']}/close", {"message": "Noted by the PT teacher. Closing."}, anita)
note("FAMILY CONCERNS: the class teacher raised one about the weakest student of 5-A; the parent raised one about Riya's inhaler (closed).")

# ----------------------------------------------------------- self-check ---
say("Checking the rules")
results = []


def check(what, ok):
    results.append((bool(ok), what))


ins = call("GET", S + "/analytics/insights", None, P) or {}
at_ = ins.get("attendanceToday") or {}
if school_day(today):
    check("Today: the principal's chart has students on leave (purple 'On leave')", at_.get("leave", 0) > 0)
    check("Today: some students are absent, late or on half day", at_.get("absent", 0) and (at_.get("late", 0) or at_.get("halfDay", 0)))
    check("Today: some divisions are not marked yet", at_.get("notMarked", 0) > 0)
check("Attendance by standard lists every standard", len(ins.get("byStandard") or []) >= 15)
rates = [d.get("rate", 0) for d in ins.get("attendanceByDivision") or [] if d.get("marked")]
check("Divisions differ: best above 95%, worst below 85%", rates and max(rates) > 95 and min(rates) < 85)

pend = next((s for s, case, f, t, r, rev, fin in plan if fin == "PENDING"), None)
if pend:
    tok, ct = class_teacher_token(pend)
    mine_ = call("GET", S + "/me/class-leave-requests", None, tok) or [] if tok else []
    mine_ = mine_.get("items", []) if isinstance(mine_, dict) else mine_
    check("The class teacher sees their student's pending leave", any(l.get("userId") == pend["userId"] for l in mine_))
    lid = next((l["id"] for l in all_pages(S + "/leave-requests", A) if l["userId"] == pend["userId"] and l["status"] == "PENDING"), None)
    other = next((t for t in teachers.values() if t["userId"] != (ct or {}).get("userId") and any(c.get("classTeacherId") == t["userId"] for c in classes)), None)
    if lid and other:
        code, _ = call("POST", S + f"/me/class-leave-requests/{lid}/review", {"status": "APPROVED"}, login(other["email"]), want_code=True)
        check("Another class's teacher cannot approve it (404)", code == 404)
        code, _ = call("POST", S + f"/leave-requests/{lid}/review", {"status": "APPROVED"}, login(other["email"]), want_code=True)
        check("A teacher cannot use the principal's approval (403)", code == 403)
    code, _ = call("POST", S + "/leave-requests", {"userId": pend["userId"], "userType": "STUDENT", "fromDate": "2027-01-10", "toDate": "2027-01-05"}, A, want_code=True)
    check("Leave ending before it starts is refused (400)", code == 400)
onl = next((s for s, case, f, t, r, rev, fin in plan if fin == "APPROVED" and f <= past[-6] <= t), None) if len(past) >= 6 else None
if onl:
    reg = call("GET", S + f"/classes/{onl['classId']}/attendance", None, A, q={"date": past[-6].isoformat()}) or []
    check("Approved past leave shows as LEAVE in the register", any(r.get("studentId") == onl["userId"] and r.get("status") == "LEAVE" for r in reg))
back = next((s for s, case, f, t, r, rev, fin in plan if fin == "TAKEN_BACK"), None)
if back and len(past) >= 3:
    reg = call("GET", S + f"/classes/{back['classId']}/attendance", None, A, q={"date": past[-3].isoformat()}) or []
    check("Leave taken back: the day is an absence again, not LEAVE", not any(r.get("studentId") == back["userId"] and r.get("status") == "LEAVE" for r in reg))

c11 = next((c for c in classes if c.get("gradeLevel") == 11), None)
c5 = five_a
if c11 and in_class.get(c11["id"]):
    s11 = in_class[c11["id"]][0]
    ms = call("GET", S + f"/students/{s11['userId']}/marksheet", None, A) or {}
    check("Class 11 marks are entered (the principal sees them)", EXAM in json.dumps(ms))
if riya and par:
    ms = call("GET", S + f"/students/{riya['userId']}/marksheet", None, par) or {}
    check("The parent sees Riya's published half-yearly marks", EXAM in json.dumps(ms))
    other_kid = next((s for s in students if s["userId"] != riya["userId"] and s.get("parentId") != riya.get("parentId")), None)
    if other_kid:
        code, _ = call("GET", S + f"/students/{other_kid['userId']}/marksheet", None, par, want_code=True)
        check("The parent cannot see another family's marks (403/404)", code in (403, 404))
if at and c11 and in_class.get(c11["id"]):
    code, _ = call("GET", S + f"/students/{in_class[c11['id']][0]['userId']}/marksheet", None, at, want_code=True)
    check("A student cannot see another student's marks (403/404)", code in (403, 404))
ex = next((e for e in exams if e.get("classId") == (c5 or {}).get("id")), None)
if ex and kids5:
    code, _ = call("POST", S + f"/exams/{ex['id']}/results", {"studentId": kids5[0]["userId"], "marksObtained": 150}, A, want_code=True)
    check("Marks above the maximum are refused", code in (400, 409, 422))
out = call("GET", S + "/fees/outstanding", None, ACC)
check("The accountant sees outstanding fees", bool(out))
paid_kid = next((s for s in students if any(f.get("status") == "PAID" for f in (call("GET", S + f"/students/{s['userId']}/fees", None, A) or []))), None) if fee_notes.get("PAID") else None
if paid_kid:
    f_ = next(f for f in call("GET", S + f"/students/{paid_kid['userId']}/fees", None, A) if f.get("status") == "PAID")
    code, _ = call("POST", S + f"/student-fees/{f_['id']}/payments", {"amount": 100, "mode": "CASH"}, ACC, want_code=True)
    check("Paying a fee that is already paid is refused (no overpayment)", code in (400, 409, 422))
if anita:
    code, _ = call("GET", S + "/fees/outstanding", None, anita, want_code=True)
    check("A teacher cannot see the school's outstanding fees (403)", code == 403)

note("")
note("SELF-CHECK")
for ok, what in results:
    note(f"  {'PASS' if ok else 'FAIL'}  {what}")
for ok, what in results:
    print(f"  {'PASS' if ok else 'FAIL'}  {what}")
try:
    with open(os.path.join(HERE, "demo-scenarios.txt"), "w") as fh:
        fh.write(f"Green Valley demo: who is in which test case (made {datetime.datetime.now():%d %b %Y %H:%M})\n")
        fh.write("Every login uses the demo password from .env (DEMO_PASSWORD).\n\n")
        fh.write("\n".join(notes) + "\n")
except OSError as e:
    print("  (could not write demo-scenarios.txt:", e, ")")
fails = sum(1 for ok, _ in results if not ok)
say(f"Done: {len(results) - fails} checks passed, {fails} failed, {errors} calls failed. The cases are listed in {os.path.join(HERE, 'demo-scenarios.txt')}")
