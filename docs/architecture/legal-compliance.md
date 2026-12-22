# Indian law and Vidhya: compliance review and gaps (December 2026)

An engineering review of what Indian law requires of a school ERP that
holds children's data, what Vidhya already does, and what is missing. It
is not legal advice: have a lawyer confirm the items marked **(counsel)**
before the first paid school, especially the DPDP Rules dates, the
Delhi fee law and the decision on RTE fees (§8, item 2).

The tables show the status **after** the changes of December 2026
(changelog `029-legal-compliance.sql`); §8 lists every gap and what
closed it.

Status: ✅ met · 🟡 partly met · ❌ gap · ⚠️ a known risk the owner accepted · 📄 a process or document for the
school or the company, not code.

## 1. Constitution of India

| Provision | What it requires of us | Status |
|---|---|---|
| Art. 21, right to privacy (*K.S. Puttaswamy v. Union of India*, 2017) | Collect only what is needed, for a stated purpose, with safeguards and proportionate access | ✅ role-based access, division scoping, encryption, read audit, erasure after leaving |
| Art. 21 and the Aadhaar judgment (*Puttaswamy II*, 2018) | Aadhaar cannot be made mandatory for school admission | ✅ optional field; 🟡 nothing stops a school from asking for it as a condition: **the UI must say "optional", and admission must never require it** |
| Art. 14, 15(1) equality; Art. 15(4)-(5), 46 protective provisions | No discrimination or segregation by caste, religion or economic status | ✅ category hidden from teachers; ✅ rule **DATA-10** (`tools/rulecheck`): only the sensitive-profile and export handlers may use the sensitive service, so category can never drive division allotment, sorting or seating |
| Art. 21A, right to education | Free and compulsory education 6-14; see the RTE Act below | see §4 |
| Art. 30, minority institutions (*Pramati*, 2014) | RTE 25% quota does not apply to minority schools | ✅ settings `minorityInstitution`: a minority school cannot mark a student as admitted under the RTE quota |

## 2. Digital Personal Data Protection Act 2023 and DPDP Rules 2025

Most obligations apply from about **May 2027** (18 months after the Rules
were notified in November 2025) **(counsel: confirm the date)**. Until then
the IT Act SPDI Rules 2011 apply (§3). The school is the *Data Fiduciary*;
Vidhya (the company) is its *Data Processor*.

| Section / Rule | Requirement | Status |
|---|---|---|
| s.4, s.7 lawful basis | Consent, or a "legitimate use" | ✅ schoolwork runs on the school's legal duties; optional uses need consent (sensitive-data.md, R) |
| s.5 + Rule 3, **notice** | An itemised notice before collecting: what data, why, how to withdraw consent, how to complain, how to reach the Board. In English or any of the 22 Eighth Schedule languages | ✅ `POST …/privacy-notices`: versioned, English plus any of the 22 Eighth Schedule languages; `GET …/privacy-notice` for every family, with the grievance contact; the version is stored with every consent. 📄 the school writes the text |
| s.6, **consent** | Free, specific, informed; **withdrawal as easy as giving**; a record of it | ✅ `POST …/students/{id}/consents/parent`: the parent gives or withdraws in the app against the newest notice version; every change kept in `consent_history` (who, when, how, notice version) |
| s.9 + Rule 10, **children** | *Verifiable* consent of a parent who is an identifiable adult; no tracking, behavioural monitoring or targeted advertising of children | ✅ `verification` on every consent: SCHOOL_ISSUED_ACCOUNT (online), IN_PERSON_ID_CHECK, SIGNED_FORM or DIGILOCKER (office). ✅ no ads, no tracking, no third-party analytics |
| Rule 12 + Fourth Schedule, **exemption for schools** | Schools are exempt from s.9(1) and (3) for educational activities and child safety, to the extent needed | ✅ used as the basis for decision R; 📄 the school's notice must still describe this processing |
| s.8(4)-(5) + Rule 6, **security** | Encryption or masking, access control, logs to detect misuse, backups, and **logs kept at least 1 year** | ✅ encryption (Aadhaar, medical, MFA), RBAC, write and read audit, backups and restore drill; ✅ audit logs ≥ 1 year (1-10, default 3); ✅ application logs kept 180 days (`aws.cfn.core.yml`) |
| s.8(6) + Rule 7, **breach** | Tell every affected parent without delay, and the Data Protection Board immediately, with a full report **within 72 hours** | ✅ `…/security-incidents` with CERT-In (6 h) and Board (72 h) deadlines and overdue flags; cannot be closed until both reports are recorded; `…/notify-families` emails each affected family once. Runbook in §9 |
| s.8(7) + Rule 8, **erasure** | Erase when the purpose is served unless a law requires keeping it | ✅ one year after leaving; the academic record is kept because school record law requires it |
| s.8(9)-(10) + Rule 14, **grievances** | Publish a contact for data questions; answer grievances **within 90 days** | ✅ grievance officer in settings (required before a notice is published); `POST …/data-requests` (GRIEVANCE, ACCESS, CORRECTION, ERASURE, NOMINATION) due in 90 days, `overdue` flagged in the office queue |
| s.11, **right of access** | A summary of the data held, the processing, and everyone it was shared with | ✅ `…/students/{id}/export`, for the office and the child's parent: profile, attendance, marks, fees, consents and their history, requests, the sensitive profile (Aadhaar masked) and the list of processors |
| s.12, **correction and erasure** | The parent can ask to correct or erase | ✅ CORRECTION and ERASURE requests with the 90-day clock and a recorded answer |
| s.14, **nomination** | The person may nominate someone to act on death or incapacity | ✅ a NOMINATION request is recorded and answered by the office |
| s.8(2), **processors** | A contract with every processor | 📄 a data processing agreement between each school and Vidhya, and Vidhya's with AWS (hosting, SES email) |
| s.16, **transfer abroad** | Allowed unless the country is notified as restricted | ✅ AWS Mumbai (`ap-south-1`); 📄 keep backups and SES in India and state it in the contract |
| s.33 + Schedule, **penalties** | Up to ₹250 crore for failing to protect data; up to ₹200 crore for breaking the children's rules | Reason the gaps above were closed before May 2027 |

## 3. Information Technology Act 2000

| Provision | Requirement | Status |
|---|---|---|
| s.43A + SPDI Rules 2011 (until DPDP applies) | Health data and biometrics are *sensitive personal data*: written consent, a published privacy policy, a grievance officer, "reasonable security practices" (ISO 27001 or an approved equivalent) | ✅ privacy notice and grievance officer per school; 🟡 security controls are there, but no documented security programme (an ISMS) or audit 📄 |
| s.70B + **CERT-In Directions, 28 April 2022** | Report cyber incidents to CERT-In **within 6 hours**; keep **ICT logs for 180 days, in India**; sync clocks to NTP traceable to NIC/NPL; name a point of contact | ✅ app logs 180 days, and both CloudFormation stacks refuse any region but `ap-south-1`/`ap-south-2`; ✅ incident register with the 6-hour deadline, runbook §9; 📄 name the point of contact; 🟡 clocks use the AWS time service (traceable to UTC, not NIC/NPL; **(counsel)**) |
| s.72A | Disclosing personal data in breach of contract is an offence | ✅ least-privilege access; 📄 staff confidentiality undertakings |
| Bharatiya Sakshya Adhiniyam 2023, s.63 (electronic evidence) | Records used as evidence need a certificate, and integrity helps | ✅ every finished day of each school's audit log is sealed with a SHA-256 hash chained to the day before (`audit_seals`), the chain head also goes to the 180-day application log, and `GET …/audit-logs/verify` names any day changed since |

## 4. Education law

| Law | Requirement | Status |
|---|---|---|
| RTE Act 2009, s.12(1)(c) | 25% entry-level seats for EWS/DG children, **free**: no tuition or other fees (Delhi: books, uniform, writing material too) | ⚠️ **kept as it is, by the owner's decision** (§8, item 2): RTE-quota students can be charged, e.g. a small amount; a concession covers any waiver. **(counsel)**: s.12(1)(c) says the seat is free |
| RTE s.13 | No capitation fee, no screening of child or parents | 📄 school practice; ✅ the app has no admission test or interview records |
| RTE s.14 | No denial of admission for want of proof of age | ✅ date of birth is optional |
| RTE s.5 | A Transfer Certificate must be issued **without delay** when a child leaves | ✅ exit records the TC and nothing blocks it for unpaid fees; keep it so when a TC document is added |
| RTE s.17 | No physical punishment or mental harassment | 📄 school practice; relevant if a discipline module is added |
| Delhi School Education Act & Rules 1973 | Admission and withdrawal register kept permanently; records produced for inspection | ✅ academic record kept after erasure; ✅ `GET …/admission-register`: every admission with date of birth, its proof, leaving date and TC number |
| Delhi School Education (Transparency in Fixation and Regulation of Fees) Act 2025 **(counsel)** | School-level fee committee; fees fixed for a block of years; no increase without approval | ✅ `POST …/fees/approvals/{year_id}` records who approved the year's fees and when, and locks fee items, plans and the policy of that year (409); only the platform admin unlocks, with a reason |
| Registration of Births and Deaths (Amendment) Act 2023 | The birth certificate is the single proof of date of birth for those born on or after 1 October 2023 | ✅ `dobProof` on the student (BIRTH_CERTIFICATE, HOSPITAL_RECORD, ANGANWADI_RECORD, PARENT_DECLARATION, OTHER), optional (RTE s.14), shown only where the date of birth is |
| CBSE Affiliation Bye-Laws 2018 (if affiliated) | Mandatory public disclosure of fees, staff and infrastructure | 📄 school website; the app could produce the fee part |

## 5. Child protection

| Law | Requirement | Status |
|---|---|---|
| POCSO Act 2012, s.19-21 | Anyone who knows of sexual abuse of a child must report it to the police or the Special Juvenile Police Unit; failing to report is an offence. NCPCR's *Manual on Safety and Security of Children in Schools* (2021) asks for a child-protection policy, a committee and a complaint channel | ✅ `POST …/child-protection-concerns`: any member of staff raises one and gets a receipt; encrypted; read only by the principal and the designated child-protection officer (settings), every read audited; police report due in 24 hours, flagged when late. ✅ the court-order block covers barred parents |
| POCSO s.23, JJ Act 2015 s.74 | The identity of a child victim, or a child in conflict with law, must never be disclosed | ✅ concerns are encrypted (AES-GCM bound to the row) and visible only to the principal and the named officer; kept after the child's other data is erased |
| JJ Act 2015 s.75, s.82 | No cruelty or corporal punishment | 📄 school practice |
| NCPCR / Delhi DoE safety directions | Police verification of staff and transport workers | ✅ `PUT …/users/{id}/police-verification` and `GET …/police-verifications/missing` (also those older than N years); transport workers with a STAFF role are covered |

## 6. Disability

| Law | Requirement | Status |
|---|---|---|
| RPwD Act 2016, s.16-17, s.31 | Inclusive education and reasonable accommodation for children with disabilities | ✅ `accommodations` in the sensitive profile: encrypted, recorded by the office or the parent, visible to every teacher of the child, not to the accountant |
| RPwD Act s.40-46 + Rules 2017, Rule 15 | Digital services must be accessible (Indian standard IS 17802, in line with WCAG 2.1 AA) | 📄 a written requirement for the front end, §10 |

## 7. Other laws (when features are added)

| Law | Applies when | Note |
|---|---|---|
| TRAI TCCCPR 2018 (DLT registration) | SMS to parents is added | Register the sender ID and templates on DLT |
| RBI payment aggregator rules, card tokenisation | Online fee payment is added | Use a licensed aggregator; never store card data |
| GST (education services exemption) and Income Tax s.80C | Fee receipts | ✅ receipts list fee items, so tuition is separate (needed for parents' 80C claims) |
| RTI Act 2005 | Government-aided schools | 📄 the school answers RTI; the export helps |

## 8. Gaps and what closed them

| # | Gap | Done in |
|---|---|---|
| 1 | Logs for 180 days in India (CERT-In) | ✅ `aws.cfn.core.yml` 180 days; both stacks refuse regions outside India |
| 2 | RTE-quota students never charged fees | ⚠️ **Not built, by the owner's decision**: the school may charge RTE-quota students a small amount, so fees for them stay as they are and any waiver is a concession. **(counsel)**: RTE s.12(1)(c) and the Delhi RTE rules make the seat free (tuition, and in Delhi books, uniform and writing material); a charge can be challenged and the school's RTE reimbursement claim refused. Get written advice before charging |
| 3 | Breach and incident runbook | ✅ incident register with deadlines, family notification by email, runbook §9 |
| 4 | Privacy notice and grievance officer per school | ✅ versioned notice in 23 languages, grievance officer in settings, grievance requests with a 90-day clock |
| 5 | Parent self-service consent and withdrawal | ✅ in the app, tied to the notice version and how the parent was verified, with full history |
| 6 | Full export; correction and erasure requests | ✅ full export for the parent; data requests with a 90-day clock |
| 7 | Tamper-evident audit log | ✅ daily SHA-256 hash chain, chain head in the application log, verify endpoint |
| 8 | Fee approval record and lock (Delhi fee law, **(counsel)**) | ✅ approval per academic year locks its fee items, plans and policy |
| 9 | Minority institution setting | ✅ `minorityInstitution`: no RTE-quota admissions recorded |
| 10 | Category never sorts or allots divisions | ✅ rulecheck DATA-10 with a test |
| 11 | Confidential POCSO reporting | ✅ child-protection concerns |
| 12 | Police verification of staff | ✅ date and reference per staff member, report of who is missing |
| 13 | Disability accommodations | ✅ structured, encrypted field for the child's teachers |
| 14 | Accessible front end | 📄 requirement written in §10; to be met when the front end is built |

Also: the date-of-birth proof (§4) and the admission and withdrawal register (§4).

**Paperwork, not code (📄):** a data processing agreement with each
school; Vidhya's agreements with AWS; staff confidentiality undertakings;
a security programme (ISO 27001 or equivalent) and an external audit;
the school's child-protection policy and named officer; the text of each
school's privacy notice; the CERT-In point of contact.

## 9. Runbook: a personal data breach or cyber incident

Times run from when the school or Vidhya **becomes aware** of it.

1. **At once:** the principal (or Vidhya's on-call engineer, for a platform
   incident) records it with `POST …/security-incidents` (title, severity,
   what data, `detectedAt`). The response shows `certInDueBy` (6 hours)
   and `boardDueBy` (72 hours).
2. **Contain:** revoke the leaked credentials (deactivate the user, which
   ends their sessions), rotate keys, block the source. Do not delete logs:
   they are evidence, and `GET …/audit-logs/verify` shows whether the audit
   log was touched.
3. **Within 6 hours:** report to CERT-In (incident@cert-in.org.in, form on
   cert-in.org.in) and record `certInReportedAt` and the reference.
4. **Without delay:** tell the affected families with
   `POST …/security-incidents/{id}/notify-families` (by student, class or
   the whole school): what happened, what data, what the school is doing,
   what the family can do, and the grievance officer. Families with no email
   (`withoutContact`) are phoned or written to by the office.
5. **Immediately, then a full report within 72 hours:** tell the Data
   Protection Board (once the DPDP Rules apply; **(counsel)** on the form),
   then record `boardReportedAt` and the reference.
6. **Close** the incident (`status: CLOSED`) only when both reports are
   recorded; the app refuses otherwise. Write a short post-mortem.

## 10. Requirement: an accessible front end (RPwD Act 2016)

Every screen of the web and mobile apps must meet **IS 17802 (Parts 1 and
2)**, which follows **WCAG 2.1 level AA**, before release. In particular:

- Every action works with the keyboard alone, with a visible focus.
- Every image, icon button and chart has a text alternative; charts also
  have a table view.
- Text contrast at least 4.5:1 (3:1 for large text); nothing conveyed by
  colour alone (e.g. absent shown in red **and** marked "A").
- Text resizes to 200% without loss; layouts work at 320 px wide.
- Forms have labels, say which fields are required, and explain errors in
  words; time limits (e.g. sign-in codes) can be extended.
- Screen readers (NVDA, TalkBack, VoiceOver) read every screen in a sensible
  order; the app's language is set (e.g. `lang="hi"` for Hindi text).
- PDFs (report cards, receipts) are tagged, or offered as accessible HTML.

Test with axe or Lighthouse in CI and by hand with a screen reader before
each release; publish an accessibility statement with a contact.
