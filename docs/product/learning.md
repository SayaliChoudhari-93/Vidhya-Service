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
  | Student | only the standard they study in |
  | Parent | only the standards their own children study in |
  | Platform admin | read-only, any school |
  | Accountant, custom staff | none |

- Nobody sees another school's syllabus.

## Step 2: three kinds of course

A course is a titled set of videos in order. Every course is one of three
kinds:

| Kind | Example | Who sees it | Enrolment |
|------|---------|-------------|-----------|
| **1. For everyone** (`GENERAL`) | Fire safety, first aid, road safety | All students of the school. If the platform admin made it, all students of **every** school. | None |
| **2. Syllabus** (`SYLLABUS`) | NCERT Class 7 Science, chapter by chapter | Students of that one standard | None: they open it and watch |
| **3. Premium** (`PREMIUM`) | A teacher's in-depth series for Class 10 board exams | Students of that one standard see the title, description and list of lessons | **Required.** The student asks; the class teacher or the principal approves; the fee is paid (₹10 unless the principal sets another price). Only then do the videos play. |

## Step 3: who uploads

| Who | Can create and upload |
|-----|------------------------|
| Platform admin | Kind 1 courses for all schools (first aid, fire safety…). Schools cannot edit them. |
| Principal | All three kinds, for any standard of the school |
| Class teacher | Kind 2 and 3, only for the standards of the divisions they are class teacher of, and only edits courses they made |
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
   - **gives a YouTube link** (kinds 1 and 2 only). A premium video cannot be
     a link: anyone who has a YouTube link can watch it, so it must be uploaded.
3. Editing a lesson's text, re-ordering and replacing the file are allowed;
   deleting a lesson deletes its file.

## Step 4: how a student watches

1. The student opens **Learning** and sees three shelves: *For everyone*,
   *My syllabus (Class 7)*, *Premium*.
2. Opening a kind 1 or 2 course shows the lessons and plays them straight
   away. A premium course shows an **Ask to enrol** button until approved.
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

## Step 5: premium enrolment

1. The student presses **Ask to enrol**. The request goes to the principal
   and to the class teacher of the student's division (in-app notice).
2. Either of them approves or refuses (with a reason the student sees).
   The student is told.
3. Approval fixes the fee: the course's price at that moment (₹10 by
   default; only the principal sets a price, and general and syllabus
   courses are always free). The student sees **Fee to pay**; the lessons
   stay locked until it is paid.
4. Paying. With no online gateway (`LEARNING_PAYMENT_GATEWAY` empty, the
   default) the family pays at the office and the principal or the
   accountant presses **Record payment** (cash, UPI, card, cheque or bank
   transfer; a reference unless cash). A receipt number (`LC-YYYYMMDD-…`)
   is issued and the student and parents are told. With a gateway, the
   student or a parent presses **Pay**. (`demo` is a test gateway that
   succeeds at once, refused outside local and test.)
5. The principal or class teacher can later revoke access. A fee already
   paid stays paid, so approving again does not charge twice.
6. A student of another standard cannot ask; a student of another school
   cannot even see the course.

## Step 6: parents and teachers

- **Parents** see, per child: the child's courses, which premium courses
  they asked for and the answer, and lesson progress. They can play kind 1
  and 2 videos of the child's standard (to help with homework), not premium.
- **Teachers and the principal** see every course of the school and can play
  every video, premium included, to check the content. They see, per
  student, the progress on each course.

## The screens (web)

- **Learning > Courses and videos.** A student sees three shelves: For
  everyone, My syllabus (their standard) and Premium. Each card shows the
  kind, the standard, the number of lessons, the length and a progress bar.
  A course opens to the player and its lesson list; a locked premium lesson
  shows a lock, and "Ask to enrol" sends the request with an optional note.
  A parent sees the same shelves for the child chosen in the top bar,
  without enrolling. Staff filter by kind and standard, make a course (a
  teacher is offered only Syllabus and Premium), add lessons by upload
  (progress bar, the length read from the file) or YouTube link, replace a
  video, reorder, publish, unpublish and archive.
- **Learning > Courses and videos > Enrolments.** Waiting, approved,
  refused and withdrawn requests; Approve in one click, Refuse or Withdraw
  with a reason the student sees.
- **Learning > Syllabus.** Grouped by standard. Read the units in place or
  open the PDF (fetched with the session, never a token in a URL). The
  principal publishes, changes, attaches a PDF and removes.
- **People > Student profile > Learning.** Every course the student can
  see, their access and the lessons done.
- **Learning > Courses for every school** (admin only). General courses
  shown to every school's students.

## Security rules (all tested)

- Another school's courses, videos, syllabi, enrolments and progress are
  invisible (404), including by guessing IDs.
- A student of Class 6 gets 404 on a Class 7 syllabus or course.
- A premium video does not play without an approved enrolment: not by
  calling the play route, not with another student's play link, not with an
  expired or altered link.
- Platform-wide courses can be read by every school, edited only by the
  admin.
- Uploads are checked by content (not by file name), size-capped, and stored
  under server-chosen names.
- Every create, edit, upload, enrolment decision, revoke and payment is in
  the audit log.
- Only the principal changes a price (a teacher gets 403); only the
  principal and the accountant record a payment; only the student or their
  own parent pays online (anyone else gets 404).
- A certificate is read only by the student, their parents, their teachers
  and the principal of their school.

## Open questions for the owner

1. **Online payment gateway.** Built: pay at the office and record it,
   plus a test gateway. A real gateway (Razorpay, PayU…) needs a merchant
   account and its webhook; the `PayOnline` step is where it plugs in.
2. **Parent consent.** Should a parent also agree before a child's
   enrolment request reaches the school? Not built.
3. **Subject teachers uploading.** Today only the principal and class
   teachers upload. Subject teachers could upload for the subjects they
   teach in that standard.
4. **Storage size.** Built: `MEDIA_S3_URL` empty keeps files on the server's
   disk; set, new uploads go to S3 (encrypted, 5-minute presigned links) and
   older files keep playing from disk. Still open: re-encoding to several
   qualities for slow connections.
5. **YouTube downloads for the demo.** Downloading YouTube videos breaks
   YouTube's terms and usually the creator's copyright, so the demo uses
   short videos the seed generates itself, plus the option to add YouTube
   **links** to kind 1 and 2 courses.
6. **Quizzes and comments** on lessons are not built. Certificates are.
