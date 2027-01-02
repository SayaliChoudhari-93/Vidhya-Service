# Learning: syllabus, courses and videos

The owner's brief, written down step by step, with the decisions taken where
the brief left a choice. Open questions are at the end.

## Step 1: the syllabus of each standard

- A standard is identified by its grade level: Nursery -3, LKG -2, UKG -1,
  then 1 to 12 (the same numbers the divisions use).
- The **principal** uploads the syllabus of a standard for an academic year:
  a title, an optional subject, the syllabus written out (up to 20,000
  characters) and optionally the PDF the board publishes (up to 20 MB).
  The principal edits or removes it.
- **Who reads it**

  | Role | Syllabus they see |
  |------|-------------------|
  | Principal | every standard of the school |
  | Teacher (any teacher, any subject) | every standard of the school |
  | Student | every standard of the school (the syllabus is open) |
  | Parent | every standard of the school |
  | Platform admin | read-only, any school |
  | Accountant, custom staff | none |

- Nobody sees another school's syllabus.

## Videos follow the standard; the syllabus is open

- **Videos** (every kind of course that has a standard: Syllabus, Premium,
  Premium Pro) follow the student's standard: a student sees the courses of
  their own standard and **every standard below it**, never a higher one. A
  Class 5 student sees Nursery, LKG, UKG and Classes 1 to 5; Class 6 and up
  are "not found", in the list, when opened and when played. A parent sees
  what their children see. Courses with no standard (For everyone, or a
  premium course for every standard) reach every student.
- **A course for several standards.** A course is tagged with one or more
  standards (for example Premium Pro "Robotics" for Class 5, 6 and 7), or
  none (every standard). The lowest tag decides who sees it: that standard
  and every higher one (Class 5 to 7: Class 5, 6, 7, 8…). The standard filter
  shows a course under each of its tags. The admin tags platform courses,
  the principal the school's, a class teacher only with the standards of
  their own divisions. Tags can be changed later.
- **Seeing a Premium Pro course is not watching it.** The videos play only
  for the student whose enrolment the platform admin approved after the
  payment; see "Play links cannot be shared" below.
- **The syllabus and its PDF are open** to everyone in the school who reads
  syllabi: every student and parent reads every standard's syllabus, like a
  published standard text. Another school's: never.
- **Filters, for every kind**: by standard, then by subject. A platform
  course carries a subject name (English, Mathematics…), set by the platform
  admin; the subject filter goes by name, so the school's English courses
  and the platform's English courses appear together.

## Step 2: four kinds of course

A course is a titled set of videos in order. Every course is one of four
kinds. Only kinds 1 and 2 are made by schools, and schools never charge
for a course. Kinds 3 and 4 come from the platform (Vidhya, the company).

| Kind | Example | Who sees it | How they get in |
|------|---------|-------------|-----------------|
| **1. For everyone** (`GENERAL`) | Fire safety, first aid, road safety | All students and staff of the school. If the platform admin made it, those of **every** school. | Free, no enrolment |
| **2. Syllabus** (`SYLLABUS`) | NCERT Class 7 Science, chapter by chapter | Students of that standard and of every higher standard (never a lower one), and the school's staff | Free, no enrolment |
| **3. Premium** (`PREMIUM`) | Vidhya's spoken English series | Only in schools that have the **Premium package** from the platform admin, while it lasts: all their students (of the course's standard, if it has one) and staff. Otherwise no one in the school sees it. | Free for the school's students while the package is on |
| **4. Premium Pro** (`PREMIUM_PRO`) | "AI and robotics", ₹100 | Students (of the course's standard, if it has one) and their parents, in every school. **Never the school's staff.** | The student enrols and the family pays the fee to the company; the **platform admin** checks the payment and approves. Then the videos play. |

**Premium Pro is the company's business, not the school's.** The principal,
teachers, accountant and every other school role cannot see these courses,
who enrolled, what was paid, the certificates or the audit entries. Only the
student, their parents and the platform admin can.

When this was introduced (changelog 047), every premium course a school had
made became a free syllabus course, and its old enrolments and fees stay as
history (**Former paid courses**), read-only.

## Step 3: who uploads

| Who | Can create and upload |
|-----|------------------------|
| Platform admin | Kinds 1, 3 and 4 for all schools, with or without a standard, and the fee of a Premium Pro course (at least ₹1). Schools cannot edit them. |
| Principal | Kinds 1 and 2, for any standard of the school; no price |
| Class teacher | Kind 2, only for the standards of the divisions they are class teacher of, and only edits courses they made |
| Subject teacher (not a class teacher) | Watches, does not upload (see open question 3) |

A course starts as a **draft**. Students see it only once it is published
and has at least one video ready.

### How a video gets in

1. The uploader adds a lesson to a course: title, description, order.
2. Then either:
   - **uploads the video file**: MP4 or WebM, up to 500 MB by default
     (`LEARNING_MAX_VIDEO_MB`). The server checks it really is a video,
     stores it on the server's disk (`MEDIA_DIR`, a Docker volume on the demo
     server) and never on a public URL; or
   - **gives a YouTube link** (kinds 1 and 2 only). A Premium or Premium Pro
     video cannot be a link: anyone who has a YouTube link can watch it, so it
     must be uploaded.
3. Editing a lesson's text, re-ordering and replacing the file are allowed;
   deleting a lesson deletes its file.

## Step 4: how a student watches

1. The student opens **Learning** and sees the shelves: *For everyone*,
   *My syllabus (Class 7)*, *Premium courses* (when the school has the
   package) and *Premium Pro*.
2. Opening a kind 1, 2 or 3 course shows the lessons and plays them straight
   away. A Premium Pro course shows **Enrol for ₹X** until it is approved.
3. To play, the app asks the server for a play link. The server checks the
   student may watch that video and returns a link that works for **that
   student and that video only, for two hours**. Each request on the link is
   checked again, so a revoked enrolment or a deactivated account stops
   playback at once. A copied link is useless to anyone else after it
   expires, and is never stored in the page.
4. Progress is saved as they watch. A lesson counts as done once 95 per
   cent of it has been played (a YouTube lesson when its player reports the
   end). The course shows "4 of 10 lessons done".
5. When every lesson of a course is done, the student gets a **certificate
   of completion** (any kind of course): an A4 PDF with their name, the
   course, the date completed (IST), the school and a serial number. It is
   issued once and listed on the student's Learning tab.

## Step 5: the Premium package (kind 3)

While a school has the package, its students and staff watch the Premium
courses free. It always has a **last day** (IST) and ends by itself after
it: every request checks the day, so no job has to switch it off. Progress
and certificates already earned stay.

### Prices (the platform admin only)

- **Price list.** One price for each plan, for every school: by default
  **₹20,000 for 1 year, ₹40,000 for 2 years and ₹50,000 for 3 years**. The
  admin changes it under *Courses for every school > Premium package > Price
  list*.
- **A school's own prices (concession).** For a school that asks (a
  government school, a small private school…), the admin sets its own
  price for any of the three plans, with a **reason**. A plan left empty
  costs the price list's amount. "Use the price list" removes them.
- The principal sees the school's price of each plan and, when it is lower,
  the list price struck through ("special price for your school"). The
  principal never sees the admin's reason, and no school role can change a
  price (403).
- An order keeps the amount it was placed at: changing a price later does
  not change an order already placed.

### Buying it (phase 1: UPI and reference; a merchant gateway is phase 2)

1. **The principal orders** under *Learning > Courses and videos > Premium
   package*: picks 1, 2 or 3 years. The amount is fixed then (the school's
   price of that plan). One order at a time may wait for payment or
   approval; a package may not run more than 5 years ahead.
2. **The principal pays** Vidhya's UPI ID (or opens a UPI app from the
   link) and types the UPI transaction reference (UTR). A reference is used
   once across all payments (package orders and Premium Pro). Before paying
   the principal may cancel the order.
3. **The platform admin checks** that the money arrived (*Courses for every
   school > Package orders*, "To check") and **approves**, or **refuses**
   with a reason the principal sees.
4. **On approval** the package runs from today, or from the day after its
   current end while it is still on (buying more years early loses nothing),
   for the years ordered. Approving twice is refused; the order and the
   package change in one transaction. The principals are told in the app.
5. **After the last day** the package ends by itself and the Premium
   courses disappear for the school.

The admin can still switch a school's package on until a day, or off, by
hand (for a trial, or a payment made outside the app).

Unlike Premium Pro, the package is the school's own business with Vidhya,
so every step (order, payment reference, cancel, the admin's approval or
refusal, the school's own prices) is in **the school's audit trail**.

## Step 6: Premium Pro enrolment and payment (kind 4)

Phase 1 has no payment gateway: the family pays the company by UPI and gives
the reference; the platform admin checks it against the company's account.

1. **Enrol.** The student presses **Enrol for ₹X**. The fee is fixed at that
   moment, so a later price change does not alter it. Status: *Fee to pay*.
2. **Pay.** The app shows the amount, the company's UPI ID and payee name
   (`LEARNING_PRO_UPI_ID`, `LEARNING_PRO_PAYEE_NAME`) and a link that opens a
   UPI app with the amount filled in. The student **or a parent** pays, types
   the UPI transaction reference (UTR) and presses **I have paid**. The
   reference is stored in capitals without spaces (6 to 40 letters, digits or
   dashes) and can be used only once. Status: *Paid, waiting for approval*.
   If no UPI ID is set, the app says payments are not set up yet (409
   `PAYMENT_NOT_SET_UP`). The `demo` gateway (local and test only) also
   offers a test payment that moves no money.
3. **Approve.** The platform admin opens **Courses for every school > Premium
   Pro enrolments**, checks the reference and the amount arrived, and
   approves. The lessons open at once. Or the admin refuses, with a reason
   (for example "Payment not received."). The student and parents are told
   in the app (never by the school's email outbox).
4. **Withdraw.** The admin can later withdraw an approved enrolment with a
   reason (for example after a refund). Playback stops at once, even a video
   already open. After a refusal or a withdrawal the student may enrol again,
   at the course's current fee, and pays again.
5. A parent sees their children's Premium Pro courses and enrolments and
   pays for them, but does not play the videos. A student of a lower
   standard does not see a course made for a higher one.

## Step 7: parents and teachers

- **Parents** see, per child: the child's courses and lesson progress, and
  on **Learning > Premium Pro** the child's Premium Pro enrolments, with the
  fee to pay. They can play kind 1, 2 and 3 videos the child may see
  (to help with homework), not Premium Pro.
- **Teachers and the principal** see every kind 1 and 2 course of the school
  (and kind 3 with the package) and can play every video, to check the
  content. They see, per student, the progress on those courses. Premium Pro
  courses, progress and certificates are left out of everything they see.

## The screens (web)

- **Learning > Courses and videos.** A student sees the shelves above. Each
  card shows the kind, the standard, the number of lessons, the length, the
  price (Premium Pro), "With the Premium package" (Premium) or "Free", and a
  progress bar. A course opens to the player and its lesson list; a locked
  lesson shows a lock. On a Premium Pro course the student enrols, then pays
  in the box shown on the course. A parent sees the same shelves for the
  child chosen in the top bar, and filters by standard (only their own
  standard and those below it are offered), then by subject. Staff filter
  by kind and standard, then by subject, make a
  course (a teacher is offered only Syllabus), add lessons by upload
  (progress bar, the length read from the file) or YouTube link, replace a
  video, reorder, publish, unpublish and archive. The principal sees the
  Premium package status.
- **Learning > Courses and videos > Premium package** (the principal, or
  the admin for the school). Whether the school has it and until when; the
  three plans at the school's price (a concession shown against the list
  price); the open order with the payment box and Cancel; every order with
  its status, reference and the days it covers, or the reason it was
  refused.
- **Learning > Courses and videos > Premium Pro** (students and parents).
  Their own enrolments: fee to pay (with the payment box), waiting, approved,
  refused or withdrawn with the reason.
- **Learning > Courses and videos > Former paid courses.** The school's old
  paid-course enrolments and fees, read-only.
- **Learning > Syllabus.** Grouped by standard. Read the units in place or
  open the PDF (fetched with the session, never a token in a URL). The
  principal publishes, changes, attaches a PDF and removes.
- **People > Student profile > Learning.** Every course the viewer may see
  for that student, their access and the lessons done, and certificates.
  School staff never see Premium Pro rows here.
- **Learning > Courses for every school** (platform admin only): *Courses*
  (General, Premium and Premium Pro, with the fee), *Premium Pro enrolments*
  (to check, not paid yet, approved, refused, withdrawn; Approve, Refuse and
  Withdraw), *Premium package* (the price list; each school with its prices,
  *Prices* for its own prices with a reason, and on until a day or off) and
  *Package orders* (to check, not paid yet, approved, refused, cancelled;
  Approve and Refuse).

## Play links cannot be shared

A video plays through a link made for one student, one video and two
hours, signed by the server (HMAC) so it cannot be altered or forged. On top
of that, the link is **bound to the browser** that asked for it: pressing
play sets a secret httpOnly cookie in that browser (scripts cannot read it,
it goes only to the video path, SameSite=Strict), and the link carries a hash
of it. Every request for the video bytes checks, in this order: the
signature and expiry, the cookie, that the account is still active, that the
student may still see the course, and for Premium Pro that the enrolment is
still approved. A copied link opened by a brother, a friend or on another
device has no cookie (or a different one) and gets "not found". A withdrawn
enrolment or a deactivated account stops even the payer's own link at once.

What this cannot stop: someone recording the screen, or a student handing
over their password (the planned single sign-in rule, a new sign-in ends the
old device's session, limits that). With files in S3, after all the checks
the browser is sent to an S3 address valid 5 minutes. That address cannot be
bound to the cookie. Phase 2 ideas: a visible watermark with the student's
name, and streaming in short encrypted chunks (HLS).

## Security rules (all tested)

- Another school's courses, videos, syllabi, enrolments and progress are
  invisible (404), including by guessing IDs.
- A student of Class 6 gets 404 on a Class 7 syllabus or course.
- A Premium Pro video does not play without an approved enrolment: not by
  calling the play route, not with another student's play link, not with an
  expired or altered link. A Premium Pro video plays only through
  `/v1/learning/pro/videos/{id}/play`; the school's play route answers 404
  for it, and the Premium Pro route 404 for any other video.
- **Premium Pro is hidden from the school.** Its routes live under
  `/v1/learning/pro…` with no school in the path, and their audit entries are
  stored without a school, so the principal's **Audit log** never lists them
  (not even a refused attempt). Notices about it are in-app only, so the
  school's notification outbox never holds them. The principal and teachers
  get 404 on a Premium Pro course, and its certificates and progress are left
  out of the student's learning, certificate list and PDF for every school
  role. A test reads the principal's audit log and notifications and checks
  no enrolment ID, course title or payment reference appears.
- Only a student enrols (for themself). Only the student or their own parent
  submits a payment, and only while it is due; anyone else gets 404. A
  reference is accepted once across all enrolments. Only the platform admin
  approves, refuses or withdraws, only from the right state (409 otherwise),
  and a refusal or withdrawal needs a reason.
- Only the platform admin sets Premium package prices (the price list and
  a school's own prices) and approves or refuses an order; only the
  principal (or the admin) orders, pays or cancels for their own school.
  Another school's order is 404; a teacher, accountant, student or parent
  gets 403. A package order is approved only once paid, and once.
- Only the platform admin sets a Premium package or a Premium Pro fee. A
  school course cannot have a price, and a school cannot make a Premium or
  Premium Pro course, and only Premium Pro has a price (database
  constraints back this up).
- Platform-wide courses can be read by every school they reach, edited only
  by the admin.
- Uploads are checked by content (not by file name), size-capped, and stored
  under server-chosen names.
- Every create, edit, upload, enrolment, payment and decision is in the
  audit log (Premium Pro ones in the platform's part of it).
- A certificate is read only by the student, their parents, their teachers
  and the principal of their school; a Premium Pro certificate only by the
  student and their parents.

## Open questions for the owner

1. **Online payment gateway: phase 2 (decided).** Phase 1 is what is built:
   the student enrols, pays by UPI and gives the reference, the admin
   approves and the course opens; the principal does the same for the
   school's Premium package. The payment screens are ready; a real
   gateway (the company's merchant UPI account, Razorpay, PayU…) and its
   webhook come in phase 2.
2. **Keeping payment records (decided: no).** A Premium Pro enrolment,
   with its fee and reference, is deleted with the student's data when it
   is purged a year after they leave. Nothing is kept longer.
3. **Parent consent (decided: not needed).** Premium Pro courses are
   educational, so the student enrols alone; a parent sees it and may pay.
4. **Refunds.** The admin withdraws with a reason; the money goes back
   outside the app. A refund record is not built.
5. **Subject teachers uploading.** Today only the principal and class
   teachers upload syllabus courses. Subject teachers could upload for the
   subjects they teach in that standard.
6. **Storage size.** Built: `MEDIA_S3_URL` empty keeps files on the server's
   disk; set, new uploads go to S3 (encrypted, 5-minute presigned links) and
   older files keep playing from disk. Still open: re-encoding to several
   qualities for slow connections.
7. **YouTube downloads for the demo.** Downloading YouTube videos breaks
   YouTube's terms and usually the creator's copyright, so the demo uses
   short videos the seed generates itself, plus the option to add YouTube
   **links** to kind 1 and 2 courses.
8. **Quizzes and comments** on lessons are not built. Certificates are.
