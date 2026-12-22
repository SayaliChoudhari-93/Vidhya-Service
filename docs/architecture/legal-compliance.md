# Indian law and Vidhya: compliance review and gaps (December 2026)

An engineering review of what Indian law requires of a school ERP that
holds children's data, what Vidhya already does, and what is missing. It
is not legal advice: have a lawyer confirm the items marked **(counsel)**
before the first paid school, especially the DPDP Rules dates and the
Delhi fee law.

Status: ✅ met · 🟡 partly met · ❌ gap · 📄 a process or document for the
school or the company, not code.

## 1. Constitution of India

| Provision | What it requires of us | Status |
|---|---|---|
| Art. 21, right to privacy (*K.S. Puttaswamy v. Union of India*, 2017) | Collect only what is needed, for a stated purpose, with safeguards and proportionate access | ✅ role-based access, division scoping, encryption, read audit, erasure after leaving |
| Art. 21 and the Aadhaar judgment (*Puttaswamy II*, 2018) | Aadhaar cannot be made mandatory for school admission | ✅ optional field; 🟡 nothing stops a school from asking for it as a condition: **the UI must say "optional", and admission must never require it** |
| Art. 14, 15(1) equality; Art. 15(4)-(5), 46 protective provisions | No discrimination or segregation by caste, religion or economic status | ✅ category hidden from teachers; ❌ nothing stops **division allotment or seating by category**: never offer category as a filter or sort in division lists |
| Art. 21A, right to education | Free and compulsory education 6-14; see the RTE Act below | see §4 |
| Art. 30, minority institutions (*Pramati*, 2014) | RTE 25% quota does not apply to minority schools | ❌ no per-school "minority institution" setting; RTE features should be switchable off per school |

## 2. Digital Personal Data Protection Act 2023 and DPDP Rules 2025

Most obligations apply from about **May 2027** (18 months after the Rules
were notified in November 2025) **(counsel: confirm the date)**. Until then
the IT Act SPDI Rules 2011 apply (§3). The school is the *Data Fiduciary*;
Vidhya (the company) is its *Data Processor*.

| Section / Rule | Requirement | Status |
|---|---|---|
| s.4, s.7 lawful basis | Consent, or a "legitimate use" | ✅ schoolwork runs on the school's legal duties; optional uses need consent (sensitive-data.md, R) |
| s.5 + Rule 3, **notice** | An itemised notice before collecting: what data, why, how to withdraw consent, how to complain, how to reach the Board. In English or any of the 22 Eighth Schedule languages | ❌ **no notice text or version in the app.** Needed: a per-school notice (English + Hindi at least), its version stored with every consent |
| s.6, **consent** | Free, specific, informed; **withdrawal as easy as giving**; a record of it | 🟡 consents are recorded, but **by staff, not by the parent**, with no link to the notice shown and no self-service withdrawal. Needed: parent self-service consent/withdrawal, with notice version, timestamp and who gave it |
| s.9 + Rule 10, **children** | *Verifiable* consent of a parent who is an identifiable adult; no tracking, behavioural monitoring or targeted advertising of children | 🟡 no record of **how** the parent was verified (e.g. known to the school at admission, DigiLocker token). ✅ no ads, no tracking, no third-party analytics |
| Rule 12 + Fourth Schedule, **exemption for schools** | Schools are exempt from s.9(1) and (3) for educational activities and child safety, to the extent needed | ✅ used as the basis for decision R; 📄 the school's notice must still describe this processing |
| s.8(4)-(5) + Rule 6, **security** | Encryption or masking, access control, logs to detect misuse, backups, and **logs kept at least 1 year** | ✅ encryption (Aadhaar, medical, MFA), RBAC, write and read audit, backups and restore drill; ✅ audit logs ≥ 1 year (1-10, default 3); ❌ **application logs kept only 30 days** (`aws.cfn.core.yml`, `RetentionInDays: 30`) |
| s.8(6) + Rule 7, **breach** | Tell every affected parent without delay, and the Data Protection Board immediately, with a full report **within 72 hours** | ❌ **no breach runbook, no way to email all affected families, no Board report template** |
| s.8(7) + Rule 8, **erasure** | Erase when the purpose is served unless a law requires keeping it | ✅ one year after leaving; the academic record is kept because school record law requires it |
| s.8(9)-(10) + Rule 14, **grievances** | Publish a contact for data questions; answer grievances **within 90 days** | ❌ **no grievance officer contact per school and no grievance request flow with a 90-day clock** |
| s.11, **right of access** | A summary of the data held, the processing, and everyone it was shared with | 🟡 `…/students/{id}/export` returns only consents and fees. Needed: a full export (profile, attendance, marks, activities, sensitive profile masked, list of processors) |
| s.12, **correction and erasure** | The parent can ask to correct or erase | ❌ no request flow (parents can edit only medical details); corrections go through the office informally |
| s.14, **nomination** | The person may nominate someone to act on death or incapacity | ❌ not supported (low priority for children; relevant for staff) |
| s.8(2), **processors** | A contract with every processor | 📄 a data processing agreement between each school and Vidhya, and Vidhya's with AWS (hosting, SES email) |
| s.16, **transfer abroad** | Allowed unless the country is notified as restricted | ✅ AWS Mumbai (`ap-south-1`); 📄 keep backups and SES in India and state it in the contract |
| s.33 + Schedule, **penalties** | Up to ₹250 crore for failing to protect data; up to ₹200 crore for breaking the children's rules | Reason to close the ❌ above before May 2027 |

## 3. Information Technology Act 2000

| Provision | Requirement | Status |
|---|---|---|
| s.43A + SPDI Rules 2011 (until DPDP applies) | Health data and biometrics are *sensitive personal data*: written consent, a published privacy policy, a grievance officer, "reasonable security practices" (ISO 27001 or an approved equivalent) | ❌ no published privacy policy or grievance officer; 🟡 security controls are there, but no documented security programme (an ISMS) or audit |
| s.70B + **CERT-In Directions, 28 April 2022** | Report cyber incidents to CERT-In **within 6 hours**; keep **ICT logs for 180 days, in India**; sync clocks to NTP traceable to NIC/NPL; name a point of contact | ❌ **app logs 30 days**; ❌ **no 6-hour reporting runbook or named contact**; 🟡 clocks use the AWS time service (traceable to UTC, not NIC/NPL; **(counsel)**) |
| s.72A | Disclosing personal data in breach of contract is an offence | ✅ least-privilege access; 📄 staff confidentiality undertakings |
| Bharatiya Sakshya Adhiniyam 2023, s.63 (electronic evidence) | Records used as evidence need a certificate, and integrity helps | 🟡 audit log is append-only in the app but **not tamper-evident** (no hash chain or write-once copy) |

## 4. Education law

| Law | Requirement | Status |
|---|---|---|
| RTE Act 2009, s.12(1)(c) | 25% entry-level seats for EWS/DG children, **free**: no tuition or other fees (Delhi: books, uniform, writing material too) | ❌ **fees do not exempt RTE-quota students automatically**; an accountant must add a concession by hand, and a fee could be charged by mistake. Needed: RTE-quota students get a full exemption on every fee, enforced in the fees service |
| RTE s.13 | No capitation fee, no screening of child or parents | 📄 school practice; ✅ the app has no admission test or interview records |
| RTE s.14 | No denial of admission for want of proof of age | ✅ date of birth is optional |
| RTE s.5 | A Transfer Certificate must be issued **without delay** when a child leaves | ✅ exit records the TC; ❌ **nothing must ever block a TC for unpaid fees**: today nothing blocks it; keep it so when a TC document is added |
| RTE s.17 | No physical punishment or mental harassment | 📄 school practice; relevant if a discipline module is added |
| Delhi School Education Act & Rules 1973 | Admission and withdrawal register kept permanently; records produced for inspection | ✅ academic record kept after erasure; 🟡 no admission/withdrawal register report |
| Delhi School Education (Transparency in Fixation and Regulation of Fees) Act 2025 **(counsel)** | School-level fee committee; fees fixed for a block of years; no increase without approval | ❌ **fee plans can be changed at any time** with no record of approval. Needed: a fee version per year with an "approved on / by" record and a lock |
| Registration of Births and Deaths (Amendment) Act 2023 | The birth certificate is the single proof of date of birth for those born on or after 1 October 2023 | 🟡 nothing records which document proved the date of birth |
| CBSE Affiliation Bye-Laws 2018 (if affiliated) | Mandatory public disclosure of fees, staff and infrastructure | 📄 school website; the app could produce the fee part |

## 5. Child protection

| Law | Requirement | Status |
|---|---|---|
| POCSO Act 2012, s.19-21 | Anyone who knows of sexual abuse of a child must report it to the police or the Special Juvenile Police Unit; failing to report is an offence. NCPCR's *Manual on Safety and Security of Children in Schools* (2021) asks for a child-protection policy, a committee and a complaint channel | ❌ **no confidential concern/incident reporting with restricted access and a reporting deadline**. ✅ the court-order block covers barred parents |
| POCSO s.23, JJ Act 2015 s.74 | The identity of a child victim, or a child in conflict with law, must never be disclosed | 🟡 no such records today; any incident or discipline module must be encrypted and visible only to the principal and the named child-protection officer |
| JJ Act 2015 s.75, s.82 | No cruelty or corporal punishment | 📄 school practice |
| NCPCR / Delhi DoE safety directions | Police verification of staff and transport workers | ❌ no field to record a staff member's police verification and its date |

## 6. Disability

| Law | Requirement | Status |
|---|---|---|
| RPwD Act 2016, s.16-17, s.31 | Inclusive education and reasonable accommodation for children with disabilities | 🟡 needs (e.g. extra exam time, a scribe) can sit only in medical notes; a structured "accommodations" field visible to the child's teachers would help |
| RPwD Act s.40-46 + Rules 2017, Rule 15 | Digital services must be accessible (Indian standard IS 17802, in line with WCAG 2.1 AA) | ❌ **not yet a requirement for the front end**: it must be built to IS 17802 / WCAG 2.1 AA |

## 7. Other laws (when features are added)

| Law | Applies when | Note |
|---|---|---|
| TRAI TCCCPR 2018 (DLT registration) | SMS to parents is added | Register the sender ID and templates on DLT |
| RBI payment aggregator rules, card tokenisation | Online fee payment is added | Use a licensed aggregator; never store card data |
| GST (education services exemption) and Income Tax s.80C | Fee receipts | ✅ receipts list fee items, so tuition is separate (needed for parents' 80C claims) |
| RTI Act 2005 | Government-aided schools | 📄 the school answers RTI; the export helps |

## 8. Gaps to close, in order

**Must have before the first paid school:**

1. **Logs for 180 days in India** (CERT-In): CloudWatch retention from 30 to at least 180 days in `ap-south-1`. *Small change.*
2. **RTE-quota students never charged fees**: automatic full exemption in the fees service, tested. *Medium.*
3. **Breach and incident runbook**: CERT-In within 6 hours, Data Protection Board within 72 hours, every affected family without delay. Add a "notify affected families" tool built on the existing email outbox. *Medium, plus a document.*
4. **Privacy notice and grievance officer per school**: notice text with versions (English and Hindi), a grievance contact on every school, and a grievance request flow with a 90-day clock. *Medium.*
5. **Parent self-service consent and withdrawal**, linked to the notice version, recording how the parent was verified. *Medium.*

**Should have by May 2027 (DPDP in full force):**

6. Full right-of-access export, and correction and erasure requests with a deadline.
7. Tamper-evident audit log (hash chain, or a daily write-once copy to S3 Object Lock).
8. Fee versions per year with an approval record and a lock (Delhi fee law, **(counsel)**).
9. A per-school "minority institution" setting that turns off RTE features.
10. A rule and a test that category can never be used to sort or allot divisions.

**When the related feature is built:**

11. Confidential POCSO / child-protection reporting (principal and the named officer only, encrypted, with reporting deadlines).
12. Police verification date for staff and transport workers.
13. Structured disability accommodations visible to the child's teachers.
14. Front end built to IS 17802 / WCAG 2.1 AA.

**Paperwork, not code (📄):** a data processing agreement with each
school; Vidhya's agreements with AWS; staff confidentiality undertakings;
a security programme (ISO 27001 or equivalent) and an external audit;
the school's child-protection policy.
