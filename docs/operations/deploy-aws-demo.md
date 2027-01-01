# Put Vidhya on AWS for a demo: every click

This guide is for someone who has never used AWS. At the end you will
have Vidhya running at an `https://…` address you can open on any phone or
laptop, with a demo school full of **made-up** people to show.

**Time:** about 1 hour (most of it is waiting).
**Cost:** about ₹4 an hour while the server runs, roughly ₹100 for a full
day. Delete it afterwards (step 8) and the charges stop.

## The plan, in one picture

```
 Phone / laptop ──https──►  One AWS server (EC2, Ubuntu)
                            ├─ Caddy: the website + free HTTPS certificate
                            ├─ Vidhya API (the Go backend, from the Dockerfile)
                            └─ PostgreSQL database (on the same server)
```

For the demo the database runs **on the same server**. You do **not** need
to buy Aurora or RDS today: they cost more, take longer to set up and add
nothing to a demo. The appendix explains when and how to move to them.

| You need | Where it comes from |
|----------|---------------------|
| An AWS account | Step 1 (needs a debit/credit card and a phone) |
| A server | Step 3: one EC2 instance |
| The code | This GitHub repository (it is public, so no password is needed) |
| Everything else | `devops/demo/setup.sh` installs and starts it all with one command |

---

## Step 1. Create an AWS account (skip if you have one)

1. Open **https://aws.amazon.com** and click the orange **Create an AWS
   Account** button (top right).
2. **Root user email address:** your email. **AWS account name:** e.g.
   `vidhya-demo`. Click **Verify email address**, then type the code AWS
   emails you.
3. Choose a **root user password** (long; save it in a password manager).
4. **Contact information:** choose **Personal**, fill in your name, phone
   and address in India, tick the agreement, click **Continue**.
5. **Billing information:** enter your card. AWS charges about **₹2** to
   check the card and refunds it. Your bank may ask for an OTP.
6. **Confirm your identity:** choose **Text message (SMS)**, enter your
   mobile number, type the code you receive.
7. **Select a support plan:** choose **Basic support - Free**, click
   **Complete sign up**.
8. Click **Go to the AWS Management Console** and sign in as **Root user**
   with the email and password from above.

> Activation usually takes a few minutes. If you can't launch a server
> (step 3), wait for the email "Your AWS account is ready". It can
> occasionally take a few hours, so do this step first.

## Step 2. Two minutes of safety (do not skip)

**a. Turn on two-factor sign-in for the root user**

1. Click your account name (top right) → **Security credentials**.
2. Under **Multi-factor authentication (MFA)** click **Assign MFA device**.
3. Name: `phone`, choose **Authenticator app**, click **Next**. Scan the QR
   code with Google Authenticator or Microsoft Authenticator, type two codes
   in a row, then click **Add MFA**.

**b. Get an email before you spend money**

1. In the search box at the top, type **Budgets** and open **Budgets**
   (part of Billing and Cost Management).
2. Click **Create budget** → choose **Use a template (simplified)** →
   **Monthly cost budget**.
3. **Budgeted amount:** `10` (US dollars, about ₹850). **Email recipients:**
   your email. Click **Create budget**.

You will now get an email if the bill heads towards $10.

## Step 3. Create the server (EC2)

1. **Pick the region.** At the top right, next to your name, there is a
   region name (e.g. "N. Virginia"). Click it and choose **Asia Pacific
   (Mumbai) ap-south-1**: it is the closest to Delhi, so pages load faster.
2. In the top search box type **EC2** and click **EC2**.
3. Click the orange **Launch instance** button.
4. Fill in the page from top to bottom:

   | Section | What to choose |
   |---------|----------------|
   | **Name and tags** → Name | `vidhya-demo` |
   | **Application and OS Images** | Click **Ubuntu**, then choose **Ubuntu Server 24.04 LTS (HVM), SSD Volume Type**. **Architecture: 64-bit (x86)**. Do not pick Arm: the Dockerfile builds for x86. |
   | **Instance type** | **t3.medium** (2 vCPU, 4 GiB memory). The free-tier `t2.micro`/`t3.micro` has too little memory to build the app. |
   | **Key pair (login)** | Click **Create new key pair** → name `vidhya-demo-key`, type **RSA**, format **.pem** → **Create key pair**. A file downloads: keep it safe. (You won't need it if you use the browser terminal in step 4.) |
   | **Network settings** | Leave **Create security group** selected, then tick all three boxes: **Allow SSH traffic from: Anywhere**, **Allow HTTPS traffic from the internet**, **Allow HTTP traffic from the internet**. |
   | **Configure storage** | Change `8` to **30** GiB, type **gp3**. |

5. Click **Launch instance** (orange, right side), then **View all instances**.
6. Wait until **Instance state** shows **Running** and **Status check** shows
   **checks passed** (e.g. 3/3). Click the refresh ⟳ button; it takes 1 to 2 minutes.
7. Click the instance and copy its **Public IPv4 address**, e.g.
   `13.201.5.77`. Your demo address will be that IP with dashes plus
   `.sslip.io`, e.g. **`https://13-201-5-77.sslip.io`**. (sslip.io is a free
   service that turns an IP into a name, so a free HTTPS certificate can be
   issued without buying a domain.)

> "SSH from Anywhere" is fine for today: Ubuntu servers on AWS accept only
> key logins, never passwords. Close it when you are done (step 8).

## Step 4. Open a terminal on the server (in your browser)

1. In **Instances**, tick `vidhya-demo` and click **Connect** (top).
2. Choose the **EC2 Instance Connect** tab. **Username:** `ubuntu`.
3. Click **Connect**. A black terminal opens in a new browser tab: you are
   now typing on the server.

> Paste with **Ctrl+Shift+V** (or right-click → Paste) in that terminal.

## Step 5. Get the code and start everything (one command)

Paste these lines into the terminal, one at a time, pressing Enter after each:

```bash
git clone -b claude/festive-fermat-2s6ci7 https://github.com/SayaliChoudhari-93/Vidhya-Service.git
cd Vidhya-Service/devops/demo
sudo bash setup.sh
```

> Once you have merged pull request #10 into `main`, use the same commands
> without `-b claude/festive-fermat-2s6ci7`.

What `setup.sh` does, so nothing is a mystery:

1. Installs Docker (about 1 minute).
2. Adds 2 GB of swap memory so the build doesn't run out of memory.
3. Creates `devops/demo/.env` with **new random passwords and secret keys**.
   This file stays on the server and only root can read it.
4. Builds and starts the four parts: database, database setup (Liquibase),
   API and website. **The first time takes 5 to 10 minutes;** lines will
   scroll past. That is normal.
5. Creates the demo school "Green Valley Public School" with 2 divisions,
   2 teachers, 8 students, a parent, fees, an exam with marks, a timetable,
   a week of attendance and an announcement. Everyone in it is fictional.
6. Grows it into the whole school (`seed-green-valley.py`, about 10
   minutes; it installs `ffmpeg` first to make the lesson videos):
   Nursery, LKG, UKG and Classes 1 to 12 with divisions A, B and C (45
   divisions), 61 subject teachers who are experts in their subjects, a
   weekly timetable where no teacher is in two places at once, 450 students
   and their parents (a few families have two children), a week of
   attendance, a maths unit test, fees for each stage, the syllabus of every
   standard and 11 video courses (safety, syllabus and three premium
   courses). It runs once; to run it again (it only adds what is missing),
   `sudo rm devops/demo/.seeded-green-valley` and run `setup.sh`. An
   existing demo keeps its people and logins. YouTube lessons are added
   only from links you give it: `DEMO_YOUTUBE_URLS=https://youtu.be/… sudo
   -E bash setup.sh`. No video is downloaded from YouTube.
7. Prints the address and the logins, e.g.:

```
All done.
  Open:      https://13-201-5-77.sslip.io
  Platform admin:  admin@vidhya.local / Adm-…
  Demo users (password for all: Demo-…-26)
    Principal   principal@gvps.test
    Accountant  accounts@gvps.test
    Teacher     anita@gvps.test
    Parent      parent@gvps.test
    Student     riya@gvps.test
```

**Write the passwords down.** To see them again later, run
`sudo cat ~/Vidhya-Service/devops/demo/.env`.

## Step 6. Open it

Open the `https://…sslip.io` address on your laptop or phone. The very first
visit can take up to a minute while the free certificate is issued. After
that it opens instantly, with the padlock 🔒.

## Step 7. A 10-minute demo for the family

| Sign in as | Show |
|------------|------|
| **Principal** `principal@gvps.test` | The dashboard (numbers, "Needs attention today"), the **Trends** tab, **Timetable** (the week grid: click an empty cell to add a period), **Attendance → Monthly register**, **Fees → Fee setup**. Press **Ctrl K** and type "riya" to jump to a student. |
| **Teacher** `anita@gvps.test` | Today's periods on the dashboard; **Attendance → Mark a class** (5-A is picked automatically). |
| **Parent** `parent@gvps.test` (on a phone) | Riya's card with the attendance ring and fees due; the bottom menu bar on mobile. |
| **Accountant** `accounts@gvps.test` | **Fees → Collect**: search "Riya" and take a payment, then print the receipt. |
| **Student** `riya@gvps.test` | My classes, timetable, report card. **Learning**: the price tags (Free, ₹10, ₹49), the certificate for *Fire safety at school* (download the PDF), and the *Spoken English club* she has paid for. |
| **Principal** again | **Academics → Divisions**: Nursery-A to 12-C. **Learning → Enrolments**: one request waiting (approve it), one fee due. Make a premium course and set its price. |
| **Student** of 5-A, roll 2 (find the email in **People → Students**) | The *Spoken English club* shows **Fee to pay**: press **Pay ₹10** (the demo's test payment) and the lessons open. |

Use **Sign out** from the round avatar (top right) between people.

## Step 8. When the demo is over: stop paying

**To delete everything (recommended after the demo):**

1. **EC2 → Instances**, tick `vidhya-demo`, then **Instance state →
   Terminate (delete) instance → Terminate**. The server, its disk and the
   demo data are gone and charges stop within minutes.
2. **EC2 → Security Groups**, delete the group named `launch-wizard-1` (or similar).
3. **EC2 → Key Pairs**, delete `vidhya-demo-key`.

**To pause it for a few days instead:** **Instance state → Stop instance**.
You pay only for the disk (about ₹220 a month). When you **Start** it again,
it usually gets a **new IP address**, so the old `sslip.io` link stops
working. To get the new link, run on the server:

```bash
cd ~/Vidhya-Service/devops/demo
NEW=$(curl -s https://checkip.amazonaws.com | tr . -).sslip.io
sudo sed -i "s#^SITE_ADDRESS=.*#SITE_ADDRESS=$NEW#; s#^APP_PUBLIC_URL=.*#APP_PUBLIC_URL=https://$NEW#; s#^APP_SERVER_ALLOWED_ORIGINS=.*#APP_SERVER_ALLOWED_ORIGINS=https://$NEW#" .env
sudo docker compose up -d
echo "New address: https://$NEW"
```

(Or attach an **Elastic IP** in EC2 → Elastic IPs → Allocate → Associate, so the address never changes.)

## If something goes wrong

| What you see | What to do |
|--------------|------------|
| Can't launch an instance: "account is being verified" | Wait for the "account is ready" email (step 1). |
| The address doesn't open at all | **EC2 → Instances → Security** tab → the security group must allow **80** and **443** from `0.0.0.0/0`. Fix with **Edit inbound rules → Add rule → HTTPS / HTTP, Anywhere-IPv4**. |
| Browser says the certificate is not valid, for more than 5 minutes | sslip.io sometimes hits the free certificate limit. Use plain HTTP for today: run the commands below, then open `http://<your IP>`. |
| `setup.sh` stopped with "Killed" or "out of memory" | The instance is too small: make sure it is **t3.medium** (Instance state → Stop, Actions → Instance settings → Change instance type, Start), then run `sudo bash setup.sh` again. |
| "The API did not start" | `sudo docker compose logs --tail 100 api migrate` shows why; send me the output. |
| A page says "an unexpected error occurred" after an update | The database may be behind the code. Bring it up to date and restart the API: `sudo docker compose run --rm migrate && sudo docker compose restart api`. `setup.sh` now does this on every run. |
| Anything else | Run `sudo docker compose ps` and `sudo docker compose logs --tail 100` in `~/Vidhya-Service/devops/demo` and send me the output. Running `sudo bash setup.sh` again is always safe. |

Plain HTTP fallback (only if HTTPS can't be issued):

```bash
cd ~/Vidhya-Service/devops/demo
IP=$(curl -s https://checkip.amazonaws.com)
sudo sed -i "s#^SITE_ADDRESS=.*#SITE_ADDRESS=:80#; s#^APP_PUBLIC_URL=.*#APP_PUBLIC_URL=http://$IP#; s#^APP_SERVER_ALLOWED_ORIGINS=.*#APP_SERVER_ALLOWED_ORIGINS=http://$IP#" .env
sudo docker compose up -d
```

To update the demo after new code is pushed:

```bash
cd ~/Vidhya-Service && git pull && cd devops/demo && sudo bash setup.sh
```

## Before real use (not for today)

This demo deliberately takes shortcuts that are **not acceptable for a
real school's data**. Use it only with the made-up people it creates.

- It runs in `APP_ENV=local` so that it needs no email server and no
  two-factor sign-in. A real deployment uses `APP_ENV=staging` or
  `production`, which require SMTP email, two-factor sign-in for admins,
  principals and teachers, and an encrypted database connection
  (`docs/engineering/RULES.md`).
- The database lives on the server's own disk, with no backups.
- Emails (invites, password resets) are written to the log, not sent.

## Appendix: Aurora / RDS, and the "real" staging setup

**Which database to buy, later:**

| Option | Monthly cost (Mumbai, roughly) | When |
|--------|-------------------------------|------|
| Postgres on the server (this guide) | included | Demos |
| **Amazon RDS for PostgreSQL**, `db.t4g.micro`, 20 GB | free for 12 months on a new account's free tier, then about ₹1,500 | A first staging with real backups |
| **Aurora PostgreSQL** (Serverless v2) | from about ₹5,000 | Production with many schools |

Creating RDS, when you get there: **RDS → Create database → Standard create
→ PostgreSQL → Templates: Free tier → DB instance identifier `vidhya-stage`
→ Credentials: Self managed, set a password → Connectivity: Connect to an
EC2 compute resource → choose `vidhya-demo` → Create database.** Then the
app needs `DB_HOST` (the RDS "Endpoint"), `DB_SSLMODE=require` and the
database password, and the `postgres` service is removed from the compose
file. Ask me and I'll make that change in the repository.

The repository also has the full production setup as CloudFormation
(`devops/aws/aws.cfn.core.yml` and `aws.cfn.app.yml`): containers on ECS
Fargate behind a load balancer, Aurora PostgreSQL, secrets in Secrets
Manager. That is the right next step for a real school; it takes a few
hours and a domain name, not a demo afternoon.

## Demo names

The demo school's people have Marathi names. A server seeded before that is
renamed in place by the Green Valley seed (emails and passwords stay the same):

```
cd ~/Vidhya-Service/devops/demo && sudo rm -f .seeded-green-valley && sudo bash setup.sh
```

