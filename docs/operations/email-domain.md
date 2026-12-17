# Email sending domain

Every email Vidhya sends (invites, password resets, lockout alerts, 2FA
changes, announcements) comes **from the address in `MAIL_FROM`**. Parents
and teachers see that address, and their mail providers decide from its
domain whether the message is genuine or spam. Production refuses to start
if `MAIL_FROM` is missing, is not a valid address, or uses a domain that
cannot deliver mail (`.local`, `.test`, `example.com`, `localhost`, …).

## 1. Choose the address

Use a **subdomain of a domain you own**, kept only for system email, so its
reputation is separate from your staff mailboxes:

```bash
MAIL_FROM="Vidhya School ERP <no-reply@mail.yourcompany.in>"
```

- The part in quotes is the display name people see.
- Do not use Gmail, Outlook or other free-mail addresses: they cannot be
  authenticated for a third-party sender and will be marked as spam.
- The app logs the sending domain at start-up:
  `Email: driver=smtp sending domain=mail.yourcompany.in …`

## 2. Set up the provider (Amazon SES shown; others are similar)

1. In Amazon SES (region **ap-south-1 / Mumbai**, to keep data in India),
   go to **Verified identities → Create identity → Domain** and enter
   `mail.yourcompany.in`. Turn on **Easy DKIM**.
2. SES shows the DNS records to add (section 3). Once they are live, the
   identity turns **Verified**.
3. Request **production access** for SES (new accounts start in a sandbox
   that only sends to verified addresses).
4. Create **SMTP credentials** in SES and set:

```bash
MAIL_DRIVER=smtp
SMTP_HOST=email-smtp.ap-south-1.amazonaws.com
SMTP_PORT=587            # STARTTLS (465 = implicit TLS)
SMTP_USERNAME=<from SES>  # store in Secrets Manager / SSM, never in git
SMTP_PASSWORD=<from SES>
```

## 3. DNS records (ask whoever manages your domain's DNS)

| Purpose | Type | Name | Value |
|---|---|---|---|
| **DKIM** (signs every email) | CNAME ×3 | the three `…._domainkey.mail.yourcompany.in` names SES shows | the three `….dkim.amazonses.com` targets SES shows |
| **SPF** (who may send) | TXT | `mail.yourcompany.in` | `v=spf1 include:amazonses.com ~all` |
| **Custom MAIL FROM** (so SPF aligns; optional but recommended) | MX + TXT | e.g. `bounce.mail.yourcompany.in` | as shown by SES under *Custom MAIL FROM domain* |
| **DMARC** (policy + reports) | TXT | `_dmarc.mail.yourcompany.in` | `v=DMARC1; p=quarantine; rua=mailto:dmarc@yourcompany.in` |

Start DMARC with `p=none` for a week if you want to watch reports first,
then move to `p=quarantine` (or `p=reject`).

## 4. Check it

1. Deploy with the settings above and trigger a password reset for a test
   account.
2. In the received email, open "Show original" (Gmail) and confirm
   **SPF: PASS, DKIM: PASS, DMARC: PASS**.
3. Staff can see delivery status at
   `GET /v1/schools/{school_id}/notifications`.
