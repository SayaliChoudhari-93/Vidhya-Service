# Planned, last task before the demo is final: one session at a time

**Status: waiting.** The owner asked to do this as the last task, after the
other demo work. Nothing is built yet.

**Decided by the owner (2 Jan 2027): it applies to everyone.** Every role:
platform admin, principal, accountant, every teacher (class teachers and
heads of department included), custom staff roles, every student of every
class, and every parent. One account, one device at a time. It also stops a
student who paid for a Premium Pro course from sharing the account with a
brother, sister or friend.

## The problem

A principal signed in on two laptops in different places, and both worked
at the same time. A principal who leaves a laptop open and then works from
a phone leaves the laptop usable by anyone nearby.

Today each sign-in opens its own session, and any number can be open for
one account. An open session ends only after an hour without use, 12 hours
after sign-in, or on "sign out everywhere" or a password change.

## What to build

1. **A new sign-in ends the older session.** When a person in a listed role
   finishes a sign-in (password and, when required, the two-factor code),
   every older session of theirs ends at once.
   - Their access tokens stop at the next request (the session version
     rises), and their saved sessions are deleted.
   - Renewing a session never ends anything.
   - A wrong password, or a password without its code, ends nothing.
2. **The old device signs itself out and says why**, within about a minute
   even when idle: "You were signed out because your account signed in on
   another device (…, time). If this wasn't you, change your password."
3. **An email on every new sign-in**, with the device and the time.
4. **Tabs of one browser stay one session.**
5. **Which roles are limited is a setting**: `AUTH_SINGLE_SESSION_ROLES`,
   default **every role** (the owner's decision); the setting exists only so
   an operator can narrow it in an emergency, never by default.
6. **Play links end with the session.** A video play link made before the
   new sign-in stops at once (the link carries the session version and the
   stream checks it), so the old device cannot keep watching a Premium Pro
   video for up to two hours after being signed out.

## Files

**Backend**

- `sql/changelogs/051-single-session.sql` (new, the next free number): on `users`, why the last
  sessions ended, when, and on which device.
- `src/model/user.go`: those fields.
- `src/repository/user_repository.go`: `ReplaceSessions`. In one
  transaction it raises the session version, deletes saved sessions and
  records the reason.
- `src/services/auth/auth_service.go`: call it in `issueSession` (full
  sign-in only) for the listed roles, then send the sign-in email.
- `src/config/config.go` and the place that builds the auth service: the
  setting, with validation.
- `src/apperrors/errors.go`: the `SESSION_REPLACED` code.
- `src/web/middleware.go`: answer `SESSION_REPLACED`, with the device and
  time, when a token is out of date because of a new sign-in.
- `src/platform/notify/`: the "new sign-in" email.
- Audit log: "session ended by a new sign-in".

**Web app**

- `web/src/api/client.ts`: on `SESSION_REPLACED`, no refresh retry; sign out
  every tab and keep the reason.
- `web/src/components/SessionTimeout.tsx`: the reason "replaced", and a
  check every 60 seconds while the tab is visible and on focus.
- Sign-in page: the message.

**Tests and docs**

- `src/services/auth/auth_service_test.go` and `src/web/auth_http_test.go`:
  - a second sign-in ends the first;
  - a refresh does not;
  - a wrong password or a missing code does not;
  - every role is limited: admin, principal, accountant, teacher, custom
    staff, student, parent;
  - a play link from the old session stops streaming;
  - another school's users are unaffected.
- `src/web/backend_gaps_http_test.go`: it expects two devices side by side,
  so it needs updating.
- `web/src/test/session-refresh.test.ts`.
- `docs/api/openapi.yaml`, the Postman collection,
  `docs/architecture/security-review.md`, this file's feature line in
  `docs/FEATURES.md`, the README settings table, and
  `devops/demo/TESTING-THE-DEMO.md`.

## Notes

- The demo turns two-factor sign-in off (`APP_MFA_REQUIRED_ROLES=none` in
  `setup.sh`). Production requires it for principals. Two-factor stops a
  stolen password, not a laptop left open; this change covers the laptop.
- Last sign-in wins: someone with a stolen password would sign the
  person out, who then sees the message and gets the email.
- Students and parents: the "new sign-in" notice also goes in the app (a
  young student may have no email of their own; a parent then gets the
  student's notice too).
- Optional: a shorter idle sign-out for principals (for example 15 minutes).
