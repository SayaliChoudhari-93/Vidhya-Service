"""Grows the demo into a whole Green Valley Public School (run by setup.sh).

Nursery, LKG, UKG and Classes 1 to 12, three divisions each (4-A, 4-B, 4-C),
with subject teachers who are experts in their subjects, a clash-free
weekly timetable, students, their parents, a week of attendance, a unit
test, fees, the syllabus of every standard and video courses (lessons made
here with ffmpeg; YouTube links only if you pass DEMO_YOUTUBE_URLS).

Every name, phone number and email here is made up. Safe to run again: it
finds what is already there (by email, admission number, division, code)
and only adds what is missing. On a school made by seed-demo.py it keeps
its people and logins, and rebuilds the timetable and subject teachers of
the divisions it manages so that no teacher is in two places at once.

Environment: SEED_ADMIN_EMAIL, SEED_ADMIN_PASSWORD, DEMO_PASSWORD; optional
API_BASE, STUDENTS_PER_DIVISION (10), DEMO_VIDEO_DIR, DEMO_YOUTUBE_URLS
(comma separated, added to the fire-safety course).
"""
import datetime, json, os, random, shutil, subprocess, sys, time, urllib.error, urllib.request

B = os.environ.get("API_BASE", "http://127.0.0.1:8080/vidhyaservice")
PW = os.environ["DEMO_PASSWORD"]
PER_DIV = int(os.environ.get("STUDENTS_PER_DIVISION", "10"))
YEAR, Y_START, Y_END = "2026-27", "2026-04-01", "2027-03-31"
rng = random.Random(2026)  # the same school every run
errors = 0


def call(m, p, body=None, tok=None, raw=None, ctype="application/json", quiet=(), q=None):
    """One API call. Waits and retries when rate limited; prints other errors."""
    global errors
    url = B + p + (("&" if "?" in p else "?") + "&".join(f"{k}={v}" for k, v in q.items()) if q else "")
    data = raw if raw is not None else (json.dumps(body).encode() if body is not None else None)
    for attempt in range(8):
        r = urllib.request.Request(url, method=m, data=data, headers={"Content-Type": ctype, **({"Authorization": "Bearer " + tok} if tok else {})})
        try:
            with urllib.request.urlopen(r, timeout=600) as x:
                t = x.read()
                return json.loads(t) if t else {}
        except urllib.error.HTTPError as e:
            if e.code == 429 or (e.code >= 502 and attempt < 3):
                time.sleep(float(e.headers.get("Retry-After") or 5))
                continue
            if e.code not in quiet:
                errors += 1
                print("  ! ", m, p, e.code, e.read()[:200].decode(errors="replace"), file=sys.stderr)
            return None
        except urllib.error.URLError as e:
            time.sleep(3)
            if attempt == 7:
                raise
    return None


def all_pages(p, tok, key=None):
    """Every row of a list, page by page (lists return at most 200 a page)."""
    out, off, seen = [], 0, set()
    while True:
        page = call("GET", p, None, tok, q={"limit": 200, "offset": off}) or []
        if isinstance(page, dict):
            page = page.get(key or "items") or []
        first = json.dumps(page[:1])
        if first in seen:  # a list that ignores offset
            return out
        seen.add(first)
        out += page
        if len(page) < 200:
            return out
        off += 200


def say(s):
    print(f"[{time.strftime('%H:%M:%S')}] {s}", flush=True)


def login(email):
    r = call("POST", "/v1/auth/login", {"email": email, "password": PW}, quiet=(401, 403))
    return r and r.get("accessToken")


# --------------------------------------------------------------- names ---
# Marathi first names and surnames, so every screen reads like a school in
# Maharashtra: a person is always a proper name, never an ID.
# MUST is the school owner's list: every one of these surnames appears in the
# demo (the teachers get them first). Teachers have Maharashtrian surnames
# only; most families do too, and one in five is from another community
# (COMMUNITIES below).
BOYS = "Aarav Aditya Advait Aniket Arnav Atharva Chinmay Harshad Hrishikesh Ishaan Kaustubh Ketan Mandar Mihir Neeraj Nikhil Ninad Omkar Parth Pranav Prathamesh Rohit Rudra Ruturaj Sahil Sanket Sarthak Shlok Shreyas Shubham Siddhesh Soham Swapnil Tejas Varad Vedant Vihaan Yash Aaryan Kabir".split()
GIRLS = "Aarya Aditi Anaya Anushka Anvi Devyani Diya Gauri Isha Janhavi Ketaki Kimaya Madhura Manasi Mitali Mrunal Mrunmayi Mugdha Ovi Prajakta Pranali Radhika Riya Rucha Rujuta Rutuja Saanvi Sai Sakshi Sanika Shravani Shreya Shruti Snehal Swara Tanvi Tejaswini Urmila Vaishnavi Vedika".split()
MUST = "Kakade Choudhary Limbaker Sarode Kale Gore Gurav Kambale Patil Gaikwad Deshmukh Kulkarni Pawar Shinde Sardeshmukh Ghorpade Mulavekar Borkar Joshi Nimbalkar".split()
MORE_MARATHI = "Jadhav Bhosale Kadam Salunkhe Mane More Chavan Sawant Deshpande Gokhale Apte Phadke Karve Ranade Thorat Wagh Naik Mhatre Shirke Kolhe Dalvi Todkar Tavule Ambekar Bhide Sathe Khandekar Inamdar Datar Lele Paranjape Nikam Dhole Gadgil Bapat Shelar Jagtap Dhumal Kshirsagar Mohite Ghadge Kamble Waghmare Chougule Lokhande Bhonsle Rane Sawarkar".split()
LAST = MUST + MORE_MARATHI
# Families of every faith and region study here too. Each community has its
# own surnames and first names, so a Sikh family is Gurpreet Sandhu, not
# Ketaki Sandhu. (Many Maharashtrian Muslim, Christian, Jain and Buddhist
# families are counted here or in the Marathi lists above.)
COMMUNITIES = {
    "Muslim": ("Shaikh Pathan Sayyed Khan Ansari Qureshi Mulla Tamboli Bagwan Momin",
               "Ayaan Faizan Zaid Arham Rehan Aariz Imran Saif", "Aisha Zoya Sana Alina Inaya Mehreen Alisha Rida",
               "Irfan Salim Javed Rafiq Nasreen Shabana Rukhsar Farah"),
    "Christian": ("D'Souza Fernandes Pereira Rodrigues Gonsalves Lobo Dias Almeida Correia Mascarenhas",
                  "Joel Ryan Aaron Nathan Ethan Joshua Neil Kevin", "Alisha Sarah Riya Joanna Tanya Michelle Ruth Grace",
                  "Francis Anthony Joseph Peter Maria Lydia Agnes Sylvia"),
    "Sikh": ("Sandhu Gill Bedi Sodhi Grewal Bajwa Dhillon Chadha Sethi Arora",
             "Gurpreet Harjot Jaskaran Arjan Manveer Sukhman Tegbir Ekam", "Simran Harleen Jasleen Manreet Navneet Gurleen Ekamjot Prabhleen",
             "Harpreet Kulwinder Baljeet Amrik Manjeet Rupinder Paramjit Jaswinder"),
    "Jain": ("Shah Jain Lodha Bafna Kothari Chordia Bhandari Oswal Gandhi Munot",
             "Vardhman Parshva Rishabh Nemi Aagam Jinay Shlok Moksh", "Siddhi Riddhi Kashvi Jinal Mahi Diksha Palak Vidhi",
             "Rajendra Mahavir Ashok Prakash Sunanda Kusum Lata Chandana"),
    "Parsi": ("Irani Wadia Mistry Contractor Bharucha Daruwalla",
              "Cyrus Zubin Rustom Kaizad Jehan Farhad", "Zenobia Shirin Delnaz Anahita Tanaz Mahrukh",
              "Homi Jamshed Kersi Dinshaw Roshan Perin Khorshed Freny"),
    "South Indian": ("Iyer Nair Menon Reddy Rao Pillai Shetty Naidu",
                     "Karthik Arjun Vignesh Harish Pranav Sreeram Aditya Rohan", "Ananya Meenakshi Lakshmi Divya Nandini Kavya Sneha Keerthi",
                     "Venkat Suresh Ramesh Murali Padma Radha Usha Revathi"),
    "North Indian": ("Sharma Verma Gupta Mishra Tiwari Srivastava Agarwal Saxena",
                     "Aman Vivek Kunal Rahul Siddharth Dev Krish Ayush", "Priya Pooja Shreya Tanya Ira Tara Ritika Muskan",
                     "Rajesh Alok Deepak Manoj Geeta Rekha Shalini Neelam"),
}
COMMUNITIES = {k: tuple(x.split() for x in v) for k, v in COMMUNITIES.items()}
ADULT_M = "Sunil Prakash Sachin Rahul Mahesh Ganesh Santosh Vinayak Milind Sanjay Nitin Sandeep Ajit Dattatray Shrikant Ravindra Anil Vijay Umesh Prashant Mangesh Dilip Yogesh Avinash Rakesh Vikram".split()
ADULT_F = "Sunita Vaishali Pallavi Smita Madhuri Supriya Ashwini Manisha Sangeeta Rohini Anjali Varsha Swati Shubhangi Jyoti Archana Savita Vandana Meghana Kavita Rupali Deepali Sheetal Meera Anita Neha".split()
# The demo accounts people sign in with keep their emails; these are their names.
FIXED = {
    "principal@gvps.test": ("Meera", "Pawar"), "accounts@gvps.test": ("Rakesh", "Patil"),
    "anita@gvps.test": ("Anita", "Kulkarni"), "vikram@gvps.test": ("Vikram", "Ghorpade"), "parent@gvps.test": ("Sunil", "Kale"),
    "riya@gvps.test": ("Riya", "Kale"), "aarav@gvps.test": ("Aarav", "Deshmukh"), "ishaan@gvps.test": ("Ishaan", "Pawar"),
    "diya@gvps.test": ("Diya", "Sarode"), "kabir@gvps.test": ("Kabir", "Gaikwad"), "saanvi@gvps.test": ("Saanvi", "Joshi"),
    "vihaan@gvps.test": ("Vihaan", "Kakade"), "anaya@gvps.test": ("Anaya", "Borkar"),
}
PLACES = ["Rohini Sector 9", "Pitampura", "Shalimar Bagh", "Model Town", "Ashok Vihar", "Prashant Vihar", "Paschim Vihar", "Janakpuri", "Dwarka Sector 12", "Mayur Vihar Phase 1", "Laxmi Nagar", "Preet Vihar", "Saket", "Malviya Nagar", "Vasant Kunj", "Karol Bagh", "Rajouri Garden", "Punjabi Bagh"]
BLOOD = ["A+", "A+", "B+", "B+", "B+", "O+", "O+", "O+", "AB+", "A-", "B-", "O-"]

STANDARDS = [("Nursery", -3), ("LKG", -2), ("UKG", -1)] + [(str(g), g) for g in range(1, 13)]
SECTIONS = ["A", "B", "C"]
SUBJECTS = {  # name: code
    "English": "ENG", "Hindi": "HIN", "Mathematics": "MATH", "EVS": "EVS", "Art and Craft": "ART", "Rhymes and Music": "MUS",
    "Physical Education": "PE", "Science": "SCI", "Social Science": "SST", "Sanskrit": "SAN", "Computer": "COMP",
    "Physics": "PHY", "Chemistry": "CHEM", "Biology": "BIO", "Computer Science": "CS",
}


def stage_subjects(level):
    if level < 1:
        return ["English", "Hindi", "Mathematics", "Rhymes and Music"], 4
    if level <= 5:
        return ["English", "Hindi", "Mathematics", "EVS", "Art and Craft", "Physical Education"], 6
    if level <= 8:
        return ["English", "Hindi", "Mathematics", "Science", "Social Science", "Sanskrit", "Computer"], 6
    if level <= 10:
        return ["English", "Hindi", "Mathematics", "Science", "Social Science", "Computer"], 6
    return ["English", "Physics", "Chemistry", "Mathematics", "Biology", "Computer Science"], 6


def period_times(n):
    """8:00 start, 40-minute periods, a 20-minute break after period 3."""
    out, t = [], 8 * 60
    for p in range(n):
        if p == 3:
            t += 20
        out.append((f"{t // 60:02d}:{t % 60:02d}", f"{(t + 40) // 60:02d}:{(t + 40) % 60:02d}"))
        t += 40
    return out


# ------------------------------------------------------------- sign in ---
adm = call("POST", "/v1/auth/login", {"email": os.environ["SEED_ADMIN_EMAIL"], "password": os.environ["SEED_ADMIN_PASSWORD"]})
if not adm:
    sys.exit("Could not sign in as the platform admin")
A = adm["accessToken"]

say("School")
sch = next((s for s in (call("GET", "/v1/schools", None, A) or []) if s.get("code") == "GVPS-DL"), None)
if not sch:
    sch = call("POST", "/v1/schools", {"name": "Green Valley Public School", "code": "GVPS-DL", "address": "Sector 9, Rohini, Delhi"}, A)
if not sch:
    sys.exit("Could not find or create the school")
S = "/v1/schools/" + sch["id"]

years = call("GET", S + "/academic-years", None, A) or []
yr = next((y for y in years if y["name"] == YEAR), None) or call("POST", S + "/academic-years", {"name": YEAR, "startDate": Y_START, "endDate": Y_END, "isCurrent": True}, A)
call("POST", S + "/principals", {"email": "principal@gvps.test", "firstName": "Meera", "lastName": "Pawar", "phone": "+919810000001", "password": PW}, A, quiet=(409,))
call("POST", S + "/accountants", {"email": "accounts@gvps.test", "firstName": "Rakesh", "lastName": "Patil", "phone": "+919810000002", "password": PW}, A, quiet=(409,))

subjects = {s["code"]: s for s in all_pages(S + "/subjects", A)}
for name, code in SUBJECTS.items():
    if code not in subjects:
        subjects[code] = call("POST", S + "/subjects", {"name": name, "code": code}, A)
SUB = {name: subjects[code] for name, code in SUBJECTS.items()}

say("Divisions")
classes = {(c["name"], c["section"]): c for c in all_pages(S + "/classes", A) if c["academicYear"] == YEAR}
divs = []  # (std name, level, section, class)
for std, level in STANDARDS:
    for sec in SECTIONS:
        c = classes.get((std, sec)) or call("POST", S + "/classes", {"name": std, "section": sec, "academicYear": YEAR}, A)
        divs.append((std, level, sec, c))

# ------------------------------------------- teachers and the timetable ---
# Plan first, in memory: each division's week, then for every (division,
# subject) a teacher of that subject who is free at all its periods, adding
# a teacher only when none is. The plan is the same every run, so a second
# run finds the same teachers by email.
say("Planning a clash-free timetable")
existing_teachers = {t.get("email", "").lower(): t for t in all_pages(S + "/teachers", A)}
pool = []  # {email, first, last, subjects:set, busy:set, load}
for email, f, l, subs in (("anita@gvps.test", "Anita", "Kulkarni", {"Mathematics", "EVS"}), ("vikram@gvps.test", "Vikram", "Ghorpade", {"English", "Hindi"})):
    pool.append({"email": email, "first": f, "last": l, "subjects": set(subs), "busy": set(), "load": 0})
used_names = set(FIXED.values())


def new_teacher(subject):
    while True:
        female = rng.random() < 0.65
        f = rng.choice(ADULT_F if female else ADULT_M)
        l = rng.choice(LAST)
        if (f, l) not in used_names:
            used_names.add((f, l))
            break
    t = {"email": f"t{len(pool) + 1:03d}@gvps.test", "first": f, "last": l, "subjects": {subject}, "busy": set(), "load": 0}
    pool.append(t)
    return t


MAX_LOAD = 26  # periods a week
week = {}       # class id -> [(day, period, subject)]
alloc = {}      # (class id, subject) -> teacher
for i, (std, level, sec, c) in enumerate(divs):
    subs, n = stage_subjects(level)
    slots = []
    off = SECTIONS.index(sec) * 2 + level
    for day in range(1, 6):  # Monday to Friday
        for p in range(n):
            slots.append((day, p + 1, subs[(day + p + off) % len(subs)]))
    week[c["id"]] = slots
    for sj in subs:
        need = {(d, p) for d, p, s in slots if s == sj}
        free = [t for t in pool if sj in t["subjects"] and not (t["busy"] & need) and t["load"] + len(need) <= MAX_LOAD]
        t = min(free, key=lambda x: x["load"]) if free else new_teacher(sj)
        t["busy"] |= need
        t["load"] += len(need)
        alloc[(c["id"], sj)] = t

say(f"Teachers: {len(pool)} for {len(divs)} divisions")
for k, t in enumerate(pool):
    have = existing_teachers.get(t["email"])
    if not have:
        have = call("POST", S + "/teachers", {"email": t["email"], "firstName": t["first"], "lastName": t["last"], "phone": f"+9198110{k + 1:05d}",
            "employeeNumber": f"GV-T-{k + 1:03d}", "password": PW}, A)
    if not have:
        continue
    t["userId"] = have["userId"]
    t["id"] = have["userId"]  # the expertise route takes the teacher's user ID
    # Add to the teacher's subjects; one still taught cannot be taken away.
    cur = {x["subjectId"] for x in (call("GET", S + f"/teachers/{t['id']}/expertise", None, A) or [])}
    want = cur | {SUB[s]["id"] for s in t["subjects"]}
    if want != cur:
        call("PUT", S + f"/teachers/{t['id']}/expertise", {"subjectIds": sorted(want)}, A)
    if (k + 1) % 20 == 0:
        say(f"  {k + 1} teachers")

say("Subject teachers, class teachers and timetable")
# Remove every period that is not in the plan first, so an old slot cannot
# clash; periods already as planned stay (a rerun changes nothing).
planned_ok = set()
for std, level, sec, c in divs:
    subs, n = stage_subjects(level)
    plan = {(d, p): (SUB[sj]["id"], alloc[(c["id"], sj)].get("userId")) for d, p, sj in week[c["id"]]}
    for slot in call("GET", S + f"/classes/{c['id']}/timetable", None, A) or []:
        key = (slot.get("dayOfWeek"), slot.get("periodNumber"))
        if plan.get(key) == (slot.get("subjectId"), slot.get("teacherId")) and (c["id"], key) not in planned_ok:
            planned_ok.add((c["id"], key))
        else:
            call("DELETE", S + f"/timetable/{slot['id']}", None, A, quiet=(404,))
class_teacher_of = set()
for i, (std, level, sec, c) in enumerate(divs):
    have = {x["subjectId"]: x for x in (call("GET", S + f"/classes/{c['id']}/subjects", None, A) or [])}
    subs, n = stage_subjects(level)
    for sj in subs:
        t = alloc[(c["id"], sj)]
        if "userId" not in t:
            continue
        cur = have.get(SUB[sj]["id"])
        if cur and cur.get("teacherId") == t["userId"]:
            continue
        if cur:
            call("DELETE", S + f"/classes/{c['id']}/subjects/{cur['id']}", None, A)
        call("POST", S + f"/classes/{c['id']}/subjects", {"subjectId": SUB[sj]["id"], "teacherId": t["userId"]}, A)
    # The class teacher: the teacher with most periods in the division who
    # is not already a class teacher.
    count = {}
    for d, p, sj in week[c["id"]]:
        t = alloc[(c["id"], sj)]
        count[t["email"]] = count.get(t["email"], 0) + 1
    for email in sorted(count, key=lambda e: -count[e]):
        t = next(x for x in pool if x["email"] == email)
        if email not in class_teacher_of and "userId" in t:
            class_teacher_of.add(email)
            if c.get("classTeacherId") != t["userId"]:
                call("PUT", S + f"/classes/{c['id']}", {"classTeacherId": t["userId"]}, A)
            c["classTeacherId"] = t["userId"]
            break
    times = period_times(n)
    for d, p, sj in week[c["id"]]:
        t = alloc[(c["id"], sj)]
        if "userId" in t and (c["id"], (d, p)) not in planned_ok:
            call("POST", S + "/timetable", {"classId": c["id"], "dayOfWeek": d, "periodNumber": p, "startTime": times[p - 1][0], "endTime": times[p - 1][1],
                "subjectId": SUB[sj]["id"], "teacherId": t["userId"]}, A)
    if (i + 1) % 9 == 0:
        say(f"  {i + 1}/{len(divs)} divisions")

# --------------------------------------------- students and their parents ---
say(f"Students ({PER_DIV} per division) and parents")
students = all_pages(S + "/students", A)
by_adm = {s.get("admissionNumber", "").upper(): s for s in students}
in_class = {}
for s in students:
    in_class.setdefault(s.get("classId"), []).append(s)
parents = {p.get("email", "").lower(): p for p in all_pages(S + "/parents", A)}
families = []  # {last, parent, kids:[level]}
seq, made = 100, 0
for std, level, sec, c in divs:
    rolls = [int(s["rollNumber"]) for s in in_class.get(c["id"], []) if str(s.get("rollNumber", "")).isdigit()]
    roll = max(rolls or [0])
    # Students this seed did not make (seed-demo.py's 5-A and 5-B) count
    # towards the division's number.
    others = sum(1 for s in in_class.get(c["id"], []) if not str(s.get("admissionNumber", "")).startswith("GV-2026-") or len(s["admissionNumber"]) != 12)
    for k in range(PER_DIV):
        seq += 1
        adm_no = f"GV-2026-{seq:04d}"
        girl = rng.random() < 0.48
        first = rng.choice(GIRLS if girl else BOYS)
        # About one child in eight has a brother or sister in another standard.
        fam = None
        if families and rng.random() < 0.12:
            cand = [f for f in families if len(f["kids"]) < 2 and level not in f["kids"]]
            fam = rng.choice(cand) if cand else None
        if not fam:
            fam = {"last": rng.choice(LAST), "kids": [], "id": len(families) + 1, "place": rng.choice(PLACES)}
            families.append(fam)
        fam["kids"].append(level)
        born = datetime.date(2022 - (level + 3), rng.randint(1, 12), rng.randint(1, 28)) if level < 1 else datetime.date(2020 - level, rng.randint(1, 12), rng.randint(1, 28))
        if adm_no in by_adm or k >= PER_DIV - others:
            continue
        pe = f"parent.{fam['last'].lower()}{fam['id']}@gvps.test"
        if pe not in parents:
            prng = random.Random(fam["id"])  # not the main sequence: a rerun draws the same names
            p = call("POST", S + "/parents", {"email": pe, "firstName": prng.choice(ADULT_M if prng.random() < 0.55 else ADULT_F), "lastName": fam["last"],
                "phone": f"+9198120{fam['id']:05d}", "password": PW}, A)
            if p:
                parents[pe] = p
        par = parents.get(pe)
        roll += 1
        st = call("POST", S + "/students", {"firstName": first, "lastName": fam["last"], "email": f"{first.lower()}.{fam['last'].lower()}{seq}@gvps.test",
            "phone": f"+9198130{seq:05d}", "admissionNumber": adm_no, "rollNumber": str(roll), "classId": c["id"],
            "gender": "FEMALE" if girl else "MALE", "dateOfBirth": born.isoformat(), "bloodGroup": rng.choice(BLOOD),
            "address": f"{rng.randint(1, 250)}, {fam['place']}, Delhi", "password": PW, **({"parentId": par["id"]} if par else {})}, A)
        if st:
            made += 1
            by_adm[adm_no] = st
            in_class.setdefault(c["id"], []).append(st)
            if par:
                call("POST", S + f"/parents/{par['id']}/children/{st['userId']}", None, A, quiet=(409,))
            if made % 50 == 0:
                say(f"  {made} students")
say(f"  {made} new students, {len(parents)} parents in all")

# ------------------------------------------------------ Marathi names ---
# A server seeded before the names were Marathi is renamed in place: the
# demo accounts get their FIXED names; every other family (a parent and the
# children linked to them) gets one Marathi surname, and a first name not in
# the lists gets one that is. Names already Marathi are left alone, so a
# rerun changes nothing. Emails and passwords do not change.
say("Marathi names for everyone")
renamed = 0


def rename(path, cur, first, last):
    global renamed
    if (cur.get("firstName"), cur.get("lastName")) != (first, last):
        if call("PUT", path, {"firstName": first, "lastName": last}, A) is not None:
            cur["firstName"], cur["lastName"] = first, last
            renamed += 1


def pick(names, key, cur):
    return cur if cur in names else random.Random(key).choice(names)


for role in ("PRINCIPAL", "ACCOUNTANT"):
    for u in all_pages(S + f"/users?role={role}", A):
        if u.get("email", "").lower() in FIXED:
            rename(S + f"/users/{u['id']}", u, *FIXED[u["email"].lower()])
taken = set(FIXED.values())
# Teachers: Maharashtrian surnames only. The owner's surnames no fixed
# account has go first, one each, to the teachers in email order (t001,
# t002, ...), so each of them is in the demo and a rerun gives the same names.
need = [x for x in MUST if x not in {l for _, l in FIXED.values()}]
teachers = sorted(all_pages(S + "/teachers", A), key=lambda t: t.get("email", "").lower())
i = 0
for t in teachers:
    e = t.get("email", "").lower()
    if e in FIXED:
        rename(S + f"/teachers/{t['userId']}", t, *FIXED[e])
        continue
    f = t.get("firstName") if t.get("firstName") in ADULT_M + ADULT_F else None
    l = need[i] if i < len(need) else random.Random(t["userId"]).choice(LAST)
    i += 1
    k = 0
    while f is None or (f, l) in taken:
        r = random.Random(f"{t['userId']}/{k}")
        f = r.choice(ADULT_F if r.random() < 0.65 else ADULT_M)
        k += 1
    taken.add((f, l))
    rename(S + f"/teachers/{t['userId']}", t, f, l)


def family_surname(key):
    r = random.Random(f"family/{key}")
    x = r.random()
    if x < 0.5:
        return r.choice(MUST), None
    if x < 0.8:
        return r.choice(MORE_MARATHI), None
    c = COMMUNITIES[r.choice(sorted(COMMUNITIES))]
    return r.choice(c[0]), c


all_students = all_pages(S + "/students", A)
fam_of = {}
for st in all_students:
    fam_of.setdefault(st.get("parentId") or st["userId"], []).append(st)
for key, kids in fam_of.items():
    par = next((p for p in parents.values() if p.get("id") == key), None)
    fixed = [FIXED[x.get("email", "").lower()] for x in kids + ([par] if par else []) if x.get("email", "").lower() in FIXED]
    last, com = (fixed[0][1], None) if fixed else family_surname(key)
    boys, girls, adults = com[1:] if com else (BOYS, GIRLS, ADULT_M + ADULT_F)
    for st in kids:
        e = st.get("email", "").lower()
        first = FIXED[e][0] if e in FIXED else pick(girls if st.get("gender") == "FEMALE" else boys, st["userId"], st.get("firstName"))
        rename(S + f"/students/{st['userId']}", st, first, last)
    if par:
        e = par.get("email", "").lower()
        first = FIXED[e][0] if e in FIXED else pick(adults, key, par.get("firstName"))
        rename(S + f"/parents/{key}", par, first, last)
missing = set(MUST) - {t.get("lastName") for t in teachers} - {l for _, l in FIXED.values()}
if missing:
    say(f"  note: not enough teachers for surnames {sorted(missing)}")
say(f"  {renamed} names changed")

# ------------------------------------------- attendance, exam and fees ---
hols = {h["date"][:10] for h in (call("GET", S + "/holidays", None, A) or [])}
for name, date in (("Republic Day", "2027-01-26"), ("Christmas", "2026-12-25")):
    if date not in hols:
        hols.add(date)
        call("POST", S + "/holidays", {"name": name, "date": date}, A)

say("A week of attendance")
day, marked = datetime.date.today(), 0
while marked < 5:
    day -= datetime.timedelta(days=1)
    if day.weekday() >= 5 or day.isoformat() in hols or not (Y_START <= day.isoformat() <= Y_END):
        if day.isoformat() < Y_START:
            break
        continue
    for std, level, sec, c in divs:
        kids = in_class.get(c["id"], [])
        # A day already marked is left alone: marking it again would send
        # parents absence notices a second time.
        if kids and not call("GET", S + f"/classes/{c['id']}/attendance", None, A, q={"date": day.isoformat()}):
            call("POST", S + "/attendance/bulk", {"classId": c["id"], "date": day.isoformat(), "entries": [{"studentId": s["userId"],
                "status": rng.choices(["PRESENT", "ABSENT", "LATE", "HALF_DAY"], [92, 5, 2, 1])[0]} for s in kids]}, A)
    marked += 1

say("Students on leave")
# A few students have approved leave covering today, so the principal's
# "Student attendance today" chart shows its purple "On leave" slice and
# the register shows LEAVE. One more request waits for the class teacher
# (Leave -> My class's leave). Rerunning adds nothing: a student who already
# has a request is skipped.
today = datetime.date.today()
asked = {l.get("userId") for l in all_pages(S + "/leave-requests", A)}
pick = random.Random(7)
kids_all = [k for _, _, _, c in divs for k in in_class.get(c["id"], [])]
on_leave = pick.sample(kids_all, min(9, len(kids_all)))
reasons = ["Family wedding", "Fever", "Travelling to native place", "Medical check-up", "Religious festival at home"]
for i, kid in enumerate(on_leave):
    if kid["userId"] in asked:
        continue
    lr = call("POST", S + "/leave-requests", {"userId": kid["userId"], "userType": "STUDENT", "fromDate": today.isoformat(),
        "toDate": (today + datetime.timedelta(days=1 + i % 2)).isoformat(), "reason": reasons[i % len(reasons)]}, A)
    if lr and i < len(on_leave) - 1:  # the last one stays pending
        call("POST", S + f"/leave-requests/{lr['id']}/review", {"status": "APPROVED"}, A)

say("Unit Test 1 (Mathematics) for Classes 1 to 12")
exams = all_pages(S + "/exams", A)
have_exam = {(e.get("classId"), e.get("name")) for e in exams}
for std, level, sec, c in divs:
    if level < 1 or (c["id"], "Unit Test 1 · Mathematics") in have_exam:
        continue
    ex = call("POST", S + "/exams", {"name": "Unit Test 1 · Mathematics", "classId": c["id"], "subjectId": SUB["Mathematics"]["id"], "examType": "UNIT_TEST",
        "examDate": "2026-12-10", "maxMarks": 50}, A)
    if ex:
        for s in in_class.get(c["id"], []):
            call("POST", S + f"/exams/{ex['id']}/results", {"studentId": s["userId"], "marksObtained": max(12, min(50, round(rng.gauss(36, 7))))}, A, quiet=(409,))

say("Fees by stage")
plans = all_pages(S + "/fee-plans", A)
items = {i["name"]: i for i in all_pages(S + "/fee-items", A)}
for label, levels, amount in (("Pre-primary", range(-3, 0), 2800), ("Primary (1 to 5)", range(1, 6), 3500), ("Middle (6 to 8)", range(6, 9), 4200),
                              ("Secondary (9 and 10)", range(9, 11), 5000), ("Senior secondary (11 and 12)", range(11, 13), 5800)):
    name = f"Tuition fee · {label}"
    fi = items.get(name) or call("POST", S + "/fee-items", {"name": name, "amount": amount, "academicYearId": yr["id"]}, A)
    if not fi or any(p.get("feeItemId") == fi["id"] for p in plans):
        continue
    ids = [c["id"] for std, level, sec, c in divs if level in levels and not (level == 5 and sec in ("A", "B"))]  # 5-A and 5-B have seed-demo.py's plan
    fp = call("POST", S + "/fee-plans", {"academicYearId": yr["id"], "amount": amount, "classIds": ids, "feeItemId": fi["id"], "frequency": "QUARTERLY"}, A)
    if fp:
        call("POST", S + f"/fee-plans/{fp['id']}/generate", None, A)


# --------------------------------------------------------- learning ---
P = login("principal@gvps.test")
ACC = login("accounts@gvps.test")
if not P:
    sys.exit("Could not sign in as the principal (principal@gvps.test)")

say("Syllabus of every standard")
TOPICS = {
    "English": ["Reading for meaning", "Grammar in use", "Writing: letters and stories", "Poetry"],
    "Hindi": ["पठन और समझ", "व्याकरण", "रचनात्मक लेखन", "कविता"],
    "Mathematics": ["Numbers and operations", "Fractions, decimals and percentages", "Geometry and measurement", "Data handling"],
    "EVS": ["My family and neighbourhood", "Plants and animals", "Food, water and shelter", "Keeping clean and safe"],
    "Science": ["Matter and materials", "Living things", "Force, motion and energy", "Our environment"],
    "Social Science": ["History: our past", "Geography: our earth", "Civics: how we are governed", "Economics in daily life"],
    "Physics": ["Units and measurement", "Laws of motion", "Work, energy and power", "Electricity and magnetism"],
    "Chemistry": ["Structure of the atom", "Chemical bonding", "Equilibrium", "Organic chemistry basics"],
    "Biology": ["The living world", "Cell structure and function", "Plant physiology", "Human physiology"],
}
have_syl = {(s["gradeLevel"], s.get("subjectId")) for s in all_pages(S + "/syllabi", P)}
for std, level in STANDARDS:
    subs, n = stage_subjects(level)
    for sj in subs:
        if sj not in TOPICS or (level, SUB[sj]["id"]) in have_syl:
            continue
        units = "\n".join(f"Unit {i + 1}: {t}" for i, t in enumerate(TOPICS[sj]))
        call("POST", S + "/syllabi", {"gradeLevel": level, "academicYear": YEAR, "subjectId": SUB[sj]["id"], "title": f"{sj} · {std if level < 1 else 'Class ' + std}",
            "content": f"Term 1 (April to September)\n{units}\n\nTerm 2 (October to March): revision, projects and the annual examination.\n(Demo syllabus.)"}, P)

say("Lesson videos")
vdir = os.environ.get("DEMO_VIDEO_DIR", "/var/tmp/vidhya-demo-videos")
ffmpeg = shutil.which("ffmpeg")
font = next((f for f in ("/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf", "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf") if os.path.exists(f)), None)
PATTERNS = ["testsrc2", "smptehdbars", "mandelbrot", "rgbtestsrc", "testsrc", "cellauto"]
LESSON_SECONDS = 24


def make_video(n, text):
    """A short MP4 (24 s, 640x360) with the lesson's title, made by ffmpeg."""
    if not ffmpeg:
        return None
    os.makedirs(vdir, exist_ok=True)
    out = os.path.join(vdir, f"lesson-{n:02d}.mp4")
    if os.path.exists(out) and os.path.getsize(out) > 0:
        return out
    src = PATTERNS[n % len(PATTERNS)]
    vf = "scale=640:360,format=yuv420p"
    if font:
        safe = text.replace("\\", "").replace(":", " -").replace("'", "").replace("%", " percent")
        vf += (f",drawbox=y=ih-90:w=iw:h=90:color=black@0.6:t=fill,drawtext=fontfile={font}:text='{safe}':fontcolor=white:fontsize=26:x=(w-tw)/2:y=h-70,"
               f"drawtext=fontfile={font}:text='Green Valley Public School · demo lesson':fontcolor=white@0.8:fontsize=16:x=(w-tw)/2:y=h-32")
    cmd = [ffmpeg, "-y", "-loglevel", "error", "-f", "lavfi", "-i", f"{src}=size=640x360:rate=25", "-f", "lavfi", "-i", f"sine=frequency={330 + 55 * (n % 6)}:sample_rate=44100",
           "-t", str(LESSON_SECONDS), "-vf", vf, "-c:v", "libx264", "-preset", "veryfast", "-crf", "30", "-c:a", "aac", "-b:a", "64k", "-movflags", "+faststart", out]
    try:
        subprocess.run(cmd, check=True, timeout=180)
        return out
    except Exception as e:  # a missing codec or font: carry on without this video
        print("  ! ffmpeg:", e, file=sys.stderr)
        return None


if not ffmpeg:
    print("  ffmpeg is not installed: courses are made without uploaded lessons (sudo apt-get install -y ffmpeg, then run again).")

vid_n = [0]


def course(kind, title, desc, lessons, tok, base, level=None, subject=None, price=None):
    """Find or make a published course with uploaded lessons."""
    have = next((c for c in (call("GET", base + "/learning/courses", None, tok) or []) if c["title"] == title), None)
    if not have:
        body = {"kind": kind, "title": title, "description": desc}
        if level is not None:
            body["gradeLevel"] = level
        if subject:
            body["subjectId"] = SUB[subject]["id"]
        if price is not None:
            body["pricePaise"] = price
        have = call("POST", base + "/learning/courses", body, tok)
        if not have:
            return None
    full = call("GET", base + f"/learning/courses/{have['id']}", None, tok) or have
    got = {l["title"]: l for l in full.get("lessons") or []}
    for pos, (lt, ld) in enumerate(lessons, 1):
        vid_n[0] += 1
        l = got.get(lt) or call("POST", base + f"/learning/courses/{have['id']}/videos", {"title": lt, "description": ld, "position": pos, "durationSeconds": LESSON_SECONDS}, tok)
        if l and l.get("status") != "READY":
            f = make_video(vid_n[0], lt)
            if f:
                with open(f, "rb") as fh:
                    call("PUT", base + f"/learning/videos/{l['id']}/file", raw=fh.read(), tok=tok, ctype="video/mp4")
    yt = os.environ.get("DEMO_YOUTUBE_URLS", "") if kind in ("GENERAL", "SYLLABUS") and title.startswith("Fire safety") else ""
    for k, url in enumerate(u.strip() for u in yt.split(",") if u.strip()):
        if f"Watch more {k + 1}" not in got:
            call("POST", base + f"/learning/courses/{have['id']}/videos", {"title": f"Watch more {k + 1}", "youtubeUrl": url, "position": len(lessons) + k + 1}, tok)
    if have.get("status") != "PUBLISHED":
        call("PUT", base + f"/learning/courses/{have['id']}", {"status": "PUBLISHED"}, tok, quiet=(400,))
    return have


fire = course("GENERAL", "Fire safety at school", "What to do when the fire alarm rings, how to leave the building and where to gather.",
              [("When the alarm rings", "Stop, stay calm, listen to your teacher."), ("Leaving the building", "Walk, do not run; use the nearest safe exit."), ("At the assembly point", "Line up by division so everyone is counted.")], P, S)
course("GENERAL", "First aid basics", "Small cuts, nosebleeds and when to call an adult.",
       [("Cuts and grazes", "Clean, cover and tell an adult."), ("Nosebleeds", "Sit up, lean forward, pinch the soft part of the nose."), ("When to get help", "Who to call and what to say.")], P, S)
course("GENERAL", "Road safety", "Crossing the road and travelling to school safely.",
       [("Crossing the road", "Stop, look both ways, cross at the zebra crossing."), ("On the school bus", "Stay seated and keep hands inside.")], P, S)
course("GENERAL", "Cyber safety for students", "Strong passwords, kind words and asking an adult when something online feels wrong.",
       [("Passwords", "Long, secret and never shared."), ("Being kind online", "What to do about mean messages.")], A, "/v1")
# Several subjects in several standards, so Courses and videos can be
# filtered by standard and then by subject.
for level, sj, title in ((5, "Mathematics", "Class 5 Mathematics: Fractions"), (7, "Science", "Class 7 Science: Heat and light"),
                         (10, "Mathematics", "Class 10 Mathematics: Quadratic equations"), (12, "Physics", "Class 12 Physics: Current electricity"),
                         (5, "English", "Class 5 English: Reading aloud"), (5, "EVS", "Class 5 EVS: Water and its sources"),
                         (7, "Mathematics", "Class 7 Mathematics: Integers"), (7, "English", "Class 7 English: Tenses"),
                         (10, "Science", "Class 10 Science: Chemical reactions"), (10, "English", "Class 10 English: Letter writing"),
                         (12, "Chemistry", "Class 12 Chemistry: Solutions"), (12, "Mathematics", "Class 12 Mathematics: Integrals")):
    course("SYLLABUS", title, f"Short lessons following the {sj} syllabus.", [("Introduction", "What we will learn."), ("Worked examples", "Step by step."), ("Practice", "Try these at home.")], P, S, level, sj)
# Premium and Premium Pro come from the platform (the admin), not the
# school. Premium plays free while the school has the Premium package;
# Premium Pro is paid by the family to the company, and the admin approves.
course("PREMIUM", "Spoken English with Vidhya", "Speak with confidence: one short lesson a week.",
       [("Introducing yourself", "Hello, my name is…"), ("Asking questions", "Who, what, where, when, why.")], A, "/v1")
robotics = course("PREMIUM_PRO", "AI and robotics", "Build and program simple robots, then teach them to see.",
                  [("What is a robot?", "Sensors, motors and a brain."), ("Your first program", "Move forward, turn, stop.")], A, "/v1", price=10000)
course("PREMIUM_PRO", "Board exam practice: Mathematics", "Timed practice papers with worked answers.",
       [("Paper 1 walkthrough", "Section A to E."), ("Common mistakes", "And how to avoid them.")], A, "/v1", 10, price=4900)
# The Premium package, bought the way a school buys it: the admin gives
# Green Valley its own 1-year price (a concession), the principal orders a
# year and pays by UPI with the reference, and the admin approves.
pkg = call("GET", S + "/premium-package", None, A) or {}
if not pkg.get("active"):
    call("PUT", S + "/premium-package/prices", {"price1yPaise": 1500000, "reason": "Demo: concession for a new school"}, A)
    order = pkg.get("openOrder") or call("POST", S + "/premium-package/orders", {"years": 1, "note": "Demo: one year"}, P) or {}
    if order.get("status") == "AWAITING_PAYMENT":
        ref = "UTR-GV-" + datetime.date.today().strftime("%Y%m%d")
        order = call("POST", S + f"/premium-package/orders/{order['id']}/payment", {"reference": ref}, P, quiet=(409,)) or order
    if order.get("status") == "PAYMENT_SUBMITTED":
        call("POST", f"/v1/learning/premium-package-orders/{order['id']}/approve", {}, A)
    if not (call("GET", S + "/premium-package", None, A) or {}).get("active"):
        # Payments not set up on this server: switch it on by hand.
        until = (datetime.date.today() + datetime.timedelta(days=365)).isoformat()
        call("PUT", S + "/premium-package", {"until": until, "note": "Demo: one year"}, A)

say("Premium Pro enrolments, and a certificate")
five_a = next(c for std, level, sec, c in divs if std == "5" and sec == "A")
kids5 = sorted(in_class.get(five_a["id"], []), key=lambda s: int(s["rollNumber"]) if str(s.get("rollNumber", "")).isdigit() else 999)
emails = []
for s in kids5[:3]:
    e = s.get("email") or (call("GET", S + f"/students/{s['userId']}", None, A) or {}).get("email")
    emails.append(e)
if emails and all(emails):
    # The first is approved and watches; the second has paid and waits for
    # the admin; the third has enrolled and not paid yet. The demo gateway
    # takes a test payment without a UPI reference.
    for k, e in enumerate(emails):
        tok = login(e)
        if not tok or not robotics:
            continue
        mine = next((x for x in call("GET", "/v1/learning/pro/my-enrolments", None, tok) or [] if x["courseId"] == robotics["id"]), None)
        if not mine:
            mine = call("POST", f"/v1/learning/pro/courses/{robotics['id']}/enrolments", {}, tok)
        if mine and k < 2 and mine.get("status") == "AWAITING_PAYMENT":
            mine = call("POST", f"/v1/learning/pro/enrolments/{mine['id']}/payment", {}, tok) or mine
        if mine and k == 0 and mine.get("status") == "PAYMENT_SUBMITTED":
            call("POST", f"/v1/learning/pro-enrolments/{mine['id']}/approve", {}, A)
    # The first student finishes the fire-safety course: a certificate.
    tok = login(emails[0])
    if tok and fire:
        full = call("GET", S + f"/learning/courses/{fire['id']}", None, tok) or {}
        for l in full.get("lessons") or []:
            if l.get("canPlay") and not l.get("completedAt"):
                call("POST", S + f"/learning/videos/{l['id']}/progress", {"positionSeconds": l.get("durationSeconds") or LESSON_SECONDS, "durationSeconds": l.get("durationSeconds") or LESSON_SECONDS, "completed": True}, tok)

call("POST", S + "/announcements", {"title": "Annual Sports Day on 15 January", "body": "All divisions take part. Parents are welcome from 9:00."}, A) if not any(
    a.get("title", "").startswith("Annual Sports Day") for a in (call("GET", S + "/announcements", None, A) or [])) else None

say(f"Done: {len(divs)} divisions, {len(pool)} teachers, {sum(len(v) for v in in_class.values())} students, {len(parents)} parents. {errors} calls failed.")
print(json.dumps({"school": sch["id"], "divisions": len(divs), "teachers": len(pool), "students": sum(len(v) for v in in_class.values()), "errors": errors}))
if errors:
    # Not done: setup.sh runs it again next time (it only adds what is missing).
    sys.exit(1)
