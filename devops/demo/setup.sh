#!/usr/bin/env bash
# One command to put the Vidhya demo on a fresh Ubuntu server (EC2).
#
#   cd ~/Vidhya-Service/devops/demo && sudo bash setup.sh
#
# Safe to run again: it keeps the passwords it made the first time and only
# rebuilds and restarts what changed. Step-by-step guide:
# docs/operations/deploy-aws-demo.md
set -euo pipefail
cd "$(dirname "$0")"

say() { printf '\n\033[1;32m==> %s\033[0m\n' "$*"; }

if [ "$(id -u)" -ne 0 ]; then echo "Run with sudo: sudo bash setup.sh"; exit 1; fi

# 1. Docker -------------------------------------------------------------------
if ! command -v docker >/dev/null 2>&1; then
  say "Installing Docker (takes about a minute)"
  curl -fsSL https://get.docker.com | sh
fi
docker compose version >/dev/null

# 2. Swap: building the app needs more memory than a small server has ------
if ! swapon --show | grep -q /swapfile; then
  say "Adding 2 GB of swap so the build does not run out of memory"
  if fallocate -l 2G /swapfile && chmod 600 /swapfile && mkswap /swapfile >/dev/null && swapon /swapfile; then
    grep -q '/swapfile' /etc/fstab || echo '/swapfile none swap sw 0 0' >> /etc/fstab
  else
    echo "(could not add swap; carrying on)"; rm -f /swapfile
  fi
fi

# 3. Settings and secrets (made once, kept in .env, readable only by root) --
if [ ! -f .env ]; then
  say "Creating settings and random secrets"
  IP=$(curl -fsS -H "X-aws-ec2-metadata-token: $(curl -fsS -X PUT http://169.254.169.254/latest/api/token -H 'X-aws-ec2-metadata-token-ttl-seconds: 60')" \
        http://169.254.169.254/latest/meta-data/public-ipv4 2>/dev/null || curl -fsS https://checkip.amazonaws.com)
  SITE="${SITE_ADDRESS:-$(echo "$IP" | tr . -).sslip.io}"
  rnd() { openssl rand -base64 48 | tr -dc 'A-Za-z0-9' | head -c "$1"; }
  cat > .env <<ENV
# Made by setup.sh. Keep this file secret; it is not in git.
SITE_ADDRESS=${SITE}
APP_ENV=local
APP_PUBLIC_URL=https://${SITE}
APP_SERVER_ALLOWED_ORIGINS=https://${SITE}
DB_NAME=vidhyadb
DB_USER=vidhya
DB_PASS=$(rnd 32)
JWT_SECRET=$(rnd 48)
MFA_ENCRYPTION_KEY=$(rnd 48)
PII_ENCRYPTION_KEY=$(rnd 48)
APP_MFA_REQUIRED_ROLES=none
MAIL_DRIVER=log
MAIL_FROM="Vidhya <no-reply@vidhya.local>"
LOG_FORMAT=JSON
LOG_LEVEL=INFO
SEED_ADMIN_ENABLED=true
SEED_ADMIN_EMAIL=admin@vidhya.local
SEED_ADMIN_PASSWORD=Adm-$(rnd 12)-9x
SEED_ADMIN_PHONE=+910000000000
DEMO_PASSWORD=Demo-$(rnd 6)-26
ENV
  chmod 600 .env
fi
set -a; . ./.env; set +a

# 4. Build and start ------------------------------------------------------------
say "Building and starting (first time: 5 to 10 minutes)"
docker compose ${COMPOSE_EXTRA:-} build
# Bring the database up to date on every run, before the new API starts.
# "up" alone does not run the migrate step again when its last run already
# succeeded, which would leave a new API on an old database.
docker compose ${COMPOSE_EXTRA:-} up -d postgres
if ! docker compose ${COMPOSE_EXTRA:-} run --rm migrate; then
  echo "The database update failed: see the log above. Nothing else was changed."
  exit 1
fi
docker compose ${COMPOSE_EXTRA:-} up -d
# A running API that did not change is not restarted by "up": restart it so
# it starts cleanly against the updated database.
docker compose ${COMPOSE_EXTRA:-} restart api

say "Waiting for the API"
for i in $(seq 1 90); do
  if curl -fsS http://127.0.0.1:8080/vidhyaservice/health >/dev/null 2>&1; then break; fi
  sleep 2
  if [ "$i" = 90 ]; then docker compose logs --tail 60 api migrate; echo "The API did not start: see the log above."; exit 1; fi
done

# 5. Demo school (once) -----------------------------------------------------------
if [ ! -f .seeded ]; then
  say "Creating the demo school, people, classes, fees, exam and timetable"
  python3 seed-demo.py && touch .seeded
fi

# 6. The whole Green Valley school (once; safe to run again) ------------------
if [ ! -f .seeded-green-valley ]; then
  if ! command -v ffmpeg >/dev/null 2>&1; then
    say "Installing ffmpeg to make the demo lesson videos"
    (apt-get update -qq && apt-get install -y -qq ffmpeg >/dev/null) || echo "(could not install ffmpeg; the courses are made without videos)"
  fi
  say "Growing the demo into the whole school: Nursery to Class 12, 3 divisions each (about 10 minutes)"
  if python3 seed-green-valley.py; then
    touch .seeded-green-valley
  else
    echo "(some of the Green Valley school could not be added: run setup.sh again to finish it)"
  fi
fi

# 7. Test data for every case (safe every run: adds only what is missing, and
#    today's attendance on a new school day) -----------------------------------
if [ -f .seeded-green-valley ]; then
  say "Adding test cases: leave, attendance, marks, fees, complaints, meetings (about 5 minutes)"
  python3 seed-scenarios.py || echo "(some test cases could not be added: run setup.sh again)"
fi

cat <<DONE

$(printf '\033[1;32m')All done.$(printf '\033[0m')

  Open:      https://${SITE_ADDRESS}
             (the first visit can take a minute while the HTTPS certificate is issued)

  Platform admin:  ${SEED_ADMIN_EMAIL} / ${SEED_ADMIN_PASSWORD}
  Demo users (password for all: ${DEMO_PASSWORD})
    Principal   principal@gvps.test
    Accountant  accounts@gvps.test
    Teacher     anita@gvps.test
    Parent      parent@gvps.test
    Student     riya@gvps.test
  The whole school (same password): 45 divisions (Nursery-A to 12-C),
    teachers t001@gvps.test to t061@gvps.test, 450 students and their
    parents (parent.<surname><n>@gvps.test): see People > Students.
    Learning: Riya has a certificate. Green Valley has the Premium
    package. Premium Pro "AI and robotics" (Rs. 100, paid to Vidhya):
    one student approved, one paid and waiting for the admin, one not
    paid yet (Courses for every school > Premium Pro enrolments).
  Test cases (leave, attendance, marks, fees, complaints, meetings) and
    who is in each: $(pwd)/demo-scenarios.txt; what to try, by login:
    devops/demo/TESTING-THE-DEMO.md

  These are also saved in $(pwd)/.env (root only).
DONE
