"""Fills a fresh Vidhya demo with one school and FAKE people (run by setup.sh).

Reads SEED_ADMIN_EMAIL, SEED_ADMIN_PASSWORD and DEMO_PASSWORD from the
environment. Every name, phone and email here is made up.
"""
import json, os, sys, urllib.error, urllib.request

B = os.environ.get("API_BASE", "http://127.0.0.1:8080/vidhyaservice")
def call(m, p, body=None, tok=None):
    r = urllib.request.Request(B + p, method=m, data=json.dumps(body).encode() if body is not None else None,
        headers={"Content-Type": "application/json", **({"Authorization": "Bearer " + tok} if tok else {})})
    try:
        with urllib.request.urlopen(r) as x:
            t = x.read(); return json.loads(t) if t else None
    except urllib.error.HTTPError as e:
        print("ERR", m, p, e.code, e.read()[:300].decode(), file=sys.stderr); return None
login = call("POST", "/v1/auth/login", {"email": os.environ["SEED_ADMIN_EMAIL"], "password": os.environ["SEED_ADMIN_PASSWORD"]})
if not login: sys.exit("Could not sign in as the platform admin")
A = login["accessToken"]
sch = call("POST", "/v1/schools", {"name": "Green Valley Public School", "code": "GVPS-DL", "address": "Sector 9, Rohini, Delhi"}, A)
if not sch: sys.exit("Could not create the school")
S = "/v1/schools/" + sch["id"]
PW = os.environ["DEMO_PASSWORD"]
pr = call("POST", S + "/principals", {"email": "principal@gvps.test", "firstName": "Meera", "lastName": "Sardeshmukh", "phone": "+919810000001", "password": PW}, A)
call("POST", S + "/accountants", {"email": "accounts@gvps.test", "firstName": "Rakesh", "lastName": "Patil", "phone": "+919810000002", "password": PW}, A)
t1 = call("POST", S + "/teachers", {"email": "anita@gvps.test", "firstName": "Anita", "lastName": "Kulkarni", "phone": "+919810000003", "employeeNumber": "T-001", "password": PW}, A)
t2 = call("POST", S + "/teachers", {"email": "vikram@gvps.test", "firstName": "Vikram", "lastName": "Ghorpade", "phone": "+919810000004", "employeeNumber": "T-002", "password": PW}, A)
yr = call("POST", S + "/academic-years", {"name": "2026-27", "startDate": "2026-04-01", "endDate": "2027-03-31", "isCurrent": True}, A)
c5a = call("POST", S + "/classes", {"name": "5", "section": "A", "academicYear": "2026-27", "gradeLevel": 5, "classTeacherId": t1["userId"]}, A)
c5b = call("POST", S + "/classes", {"name": "5", "section": "B", "academicYear": "2026-27", "gradeLevel": 5, "classTeacherId": t2["userId"]}, A)
maths = call("POST", S + "/subjects", {"name": "Mathematics", "code": "MATH"}, A)
eng = call("POST", S + "/subjects", {"name": "English", "code": "ENG"}, A)
evs = call("POST", S + "/subjects", {"name": "EVS", "code": "EVS"}, A)
# Only an expert may teach a subject.
for t in (t1, t2):
    call("PUT", S + f"/teachers/{t['userId']}/expertise", {"subjectIds": [maths["id"], eng["id"], evs["id"]]}, A)
for c, t in ((c5a, t1), (c5b, t2)):
    for sj in (maths, eng, evs):
        call("POST", S + f"/classes/{c['id']}/subjects", {"subjectId": sj["id"], "teacherId": t["userId"]}, A)
parent = call("POST", S + "/parents", {"email": "parent@gvps.test", "firstName": "Sunil", "lastName": "Kale", "phone": "+919810000010", "password": PW}, A)
names = [("Riya", "Kale"), ("Aarav", "Deshmukh"), ("Ishaan", "Pawar"), ("Diya", "Sarode"), ("Kabir", "Gaikwad"), ("Saanvi", "Joshi"), ("Vihaan", "Kakade"), ("Anaya", "Borkar")]
studs = []
for i, (f, l) in enumerate(names):
    c = c5a if i < 6 else c5b
    st = call("POST", S + "/students", {"firstName": f, "lastName": l, "email": f.lower() + "@gvps.test", "phone": f"+91981000{100+i}", "admissionNumber": f"GV-2026-{i+1:03d}",
        "rollNumber": str(i + 1), "classId": c["id"], "gender": "FEMALE" if f in ("Riya", "Diya", "Saanvi", "Anaya") else "MALE", "dateOfBirth": "2016-0%d-1%d" % (i % 9 + 1, i % 9), "bloodGroup": "B+", "address": "Rohini, Delhi", "password": PW,
        **({"parentId": parent["id"]} if i == 0 else {})}, A)
    studs.append(st)
call("POST", S + f"/parents/{parent['id']}/children/{studs[0]['userId']}", None, A)
fi = call("POST", S + "/fee-items", {"name": "Tuition fee", "amount": 3500, "academicYearId": yr["id"]}, A)
fp = call("POST", S + "/fee-plans", {"academicYearId": yr["id"], "amount": 3500, "classIds": [c5a["id"], c5b["id"]], "feeItemId": fi["id"], "frequency": "QUARTERLY"}, A)
if fp: print("generate", call("POST", S + f"/fee-plans/{fp['id']}/generate", None, A))
ex = call("POST", S + "/exams", {"name": "Unit Test 1 · Mathematics", "classId": c5a["id"], "subjectId": maths["id"], "examType": "UNIT_TEST", "examDate": "2026-12-10", "maxMarks": 50}, A)
for i, s in enumerate(studs[:6]):
    call("POST", S + f"/exams/{ex['id']}/results", {"studentId": s["userId"], "marksObtained": [44, 38, 29, 47, 33, 41][i]}, A)
for d in range(1, 6):
    for p, sj in enumerate((maths, eng, evs)):
        call("POST", S + "/timetable", {"classId": c5a["id"], "dayOfWeek": d, "periodNumber": p + 1, "startTime": f"{8+p:02d}:00", "endTime": f"{8+p:02d}:40", "subjectId": sj["id"], "teacherId": t1["userId"]}, A)
# A week of attendance for 5-A, so the dashboards, register and trends show data.
import datetime
day = datetime.date.today()
marked = 0
while marked < 5:
    day -= datetime.timedelta(days=1)
    if day.weekday() >= 5:
        continue
    marks = ["PRESENT", "PRESENT", "ABSENT" if marked == 1 else "PRESENT", "LATE" if marked == 3 else "PRESENT", "PRESENT", "HALF_DAY" if marked == 2 else "PRESENT"]
    call("POST", S + "/attendance/bulk", {"classId": c5a["id"], "date": day.isoformat(),
        "entries": [{"studentId": st["userId"], "status": marks[i]} for i, st in enumerate(studs[:6])]}, A)
    marked += 1
call("POST", S + "/announcements", {"title": "Winter break from 25 December", "body": "School is closed from 25 Dec to 1 Jan. Classes resume on 2 Jan."}, A)
call("POST", S + "/holidays", {"name": "Christmas", "date": "2026-12-25"}, A)
print(json.dumps({"school": sch["id"], "class5a": c5a["id"], "exam": ex["id"], "riya": studs[0]["userId"], "parent": parent["id"]}))
