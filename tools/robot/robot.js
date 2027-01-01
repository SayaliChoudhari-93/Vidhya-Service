// Robot test of the web UI. For one role it visits every menu page and tab,
// fills each page's pickers, then opens every action form, fills every
// field with a sensible value and saves it. It reports, per tab: forms that
// saved, forms the server refused (with the message), forms the browser
// would not accept, HTTP errors, browser errors and any ID shown on screen.
//
// IT WRITES DATA (it creates classes, exams, meetings ...). Run it only
// against a local or throwaway copy, never the demo or a real school. It
// skips actions that delete, lock people out or alert families.
//
//   cd web && npx vite --port 3000      # the UI, proxied to a local API
//   ROLE=PRINCIPAL DEMO_PASSWORD=... node tools/robot/robot.js
//   ROLE=ADMIN ADMIN_EMAIL=... ADMIN_PASSWORD=... node tools/robot/robot.js
//
// Roles: ADMIN, PRINCIPAL, TEACHER, ACCOUNTANT, PARENT, STUDENT (the Green
// Valley demo accounts of devops/demo/seed-green-valley.py). The report is
// written to robot-<ROLE>.json (or OUT) and summarised on stdout.
const { chromium } = require("playwright");
const fs = require("fs");
const BASE = process.env.BASE || "http://localhost:3000";
if (!/^http:\/\/(localhost|127\.0\.0\.1)(:\d+)?$/.test(BASE) && process.env.ROBOT_WRITES_OK !== "1") {
  console.error(`refusing to run against ${BASE}: the robot writes data. Use a local copy, or set ROBOT_WRITES_OK=1 for a throwaway one.`);
  process.exit(2);
}
const PW = process.env.DEMO_PASSWORD;
const USERS = {
  ADMIN: [process.env.ADMIN_EMAIL, process.env.ADMIN_PASSWORD],
  PRINCIPAL: ["principal@gvps.test", PW],
  TEACHER: ["anita@gvps.test", PW],
  ACCOUNTANT: ["accounts@gvps.test", PW],
  PARENT: ["parent@gvps.test", PW],
  STUDENT: ["riya@gvps.test", PW],
};
const role = process.env.ROLE;
if (!USERS[role]) { console.error("ROLE must be one of " + Object.keys(USERS).join(", ")); process.exit(2); }
const [email, pw] = USERS[role];
if (!email || !pw) { console.error("set DEMO_PASSWORD (and ADMIN_EMAIL, ADMIN_PASSWORD for ADMIN)"); process.exit(2); }
// Never press these: they delete, lock people out, or alert real families.
const DANGER = /change school settings|update a school|onboard|create a school|delete|remove|deactivat|revoke|withdraw|emergency|sign out|reset|purge|lock|unlock|archive|close account|reverse|refund|erase|leave school|transfer certificate|notify famil|breach|block parent|court/i;
const SKIP_BTN = /sign out|download|print|export|refresh|mark all|^close$|^cancel$|copy|next|previous|reveal|show|hide|today|^\d+$|^[palh]$|present|absent|^late|half|^select$|^selected$|^continue$/i;
const day = (n) => { const d = new Date(Date.now() + 5.5 * 3600e3); d.setUTCDate(d.getUTCDate() + n); return d.toISOString().slice(0, 10); };
let seq = Date.now() % 100000;

async function fill(dlg) {
  const info = [];
  const fields = dlg.locator("input:not([type=hidden]):not([type=checkbox]):not([type=radio]):not([type=file]), select, textarea");
  const n = await fields.count();
  for (let i = 0; i < n; i++) {
    const f = fields.nth(i);
    if (!(await f.isVisible().catch(() => false)) || !(await f.isEditable().catch(() => false))) continue;
    const meta = await f.evaluate((el) => {
      const lab = el.closest("label")?.querySelector("span")?.innerText || el.getAttribute("aria-label") || el.name || el.placeholder || "";
      return { tag: el.tagName, type: el.getAttribute("type") || "", lab: lab.trim(), val: el.value, pattern: el.getAttribute("pattern"), min: el.getAttribute("min"), max: el.getAttribute("max"), req: el.required, listOpts: el.tagName === "SELECT" ? [...el.options].map((o) => o.value).filter(Boolean) : [] };
    });
    const L = meta.lab.toLowerCase();
    seq++;
    try {
      if (meta.tag === "SELECT") {
        if (meta.val) continue;
        if (meta.listOpts.length) await f.selectOption(meta.listOpts[0]);
        else info.push(`picker "${meta.lab}" has no choices`);
        await dlg.page().waitForTimeout(300);
        continue;
      }
      if (meta.val && meta.type !== "date") continue;
      let v;
      if (meta.type === "email" || /e-?mail/.test(L)) v = `robot${seq}@gvps.test`;
      else if (meta.type === "tel" || /phone|mobile/.test(L)) v = `+91987${String(seq).padStart(7, "0").slice(-7)}`;
      else if (meta.type === "date") v = /birth|dob/.test(L) ? "2015-05-10" : /attendance|^date$/.test(L) ? day(0) : /end|until|to\b|till|last/.test(L) ? day(9) : day(3);
      else if (meta.type === "time") v = /end|to\b|till|finish/.test(L) ? "10:00" : "09:00";
      else if (meta.type === "datetime-local") v = day(4) + (/end|until|till|close/.test(L) ? "T13:30" : "T09:30");
      else if (meta.type === "month") v = day(0).slice(0, 7);
      else if (meta.type === "number") v = /slot/.test(L) ? "5" : /max/.test(L) ? "50" : /amount|price|fee|rupee|₹/.test(L) ? "500" : /mark|score/.test(L) ? "20" : /period/.test(L) ? "8" : /day/.test(L) ? "5" : meta.min && Number(meta.min) > 1 ? meta.min : "1";
      else if (meta.type === "password") v = "Robot-Pass-2027!x";
      else if (meta.type === "url") v = "https://example.com/robot";
      else if (/admission/.test(L)) v = `RB-2027-${String(seq).slice(-4)}`;
      else if (/roll/.test(L)) v = String(60 + (seq % 30));
      else if (/year/.test(L)) v = "2027-28";
      else if (/code/.test(L)) v = `RB${String(seq).slice(-3)}`;
      else if (/first name/.test(L)) v = "Ketaki";
      else if (/last name|surname/.test(L)) v = "Gokhale";
      else if (/name/.test(L)) v = `Robot ${meta.lab} ${String(seq).slice(-3)}`;
      else if (/reference|ref\b/.test(L)) v = `REF${seq}`;
      else if (/otp|code\b/.test(L)) v = "123456";
      else if (/aadhaar/.test(L)) v = "234567890123";
      else if (/^grade$/.test(L)) v = "A" + (seq % 9);
      else v = `Robot test: ${meta.lab || "text"} ${String(seq).slice(-3)}`;
      await f.fill(v);
      // A pattern the value breaks: try a few shapes before giving up.
      if (!(await f.evaluate((el) => el.checkValidity()))) {
        for (const alt of ["Ketaki", "A", "RB001", "2027-28", "12", "ABC123", `RB-2027-${String(seq).slice(-4)}`]) {
          await f.fill(alt);
          if (await f.evaluate((el) => el.checkValidity())) break;
        }
      }
    } catch (e) { info.push(`field "${meta.lab}": ${String(e).split("\n")[0].slice(0, 100)}`); }
  }
  // Tick-box groups (subjects, divisions): tick the first box of each.
  const groups = dlg.locator(".ticks");
  for (let i = 0; i < (await groups.count()); i++) {
    const box = groups.nth(i).locator("input[type=checkbox]").first();
    if ((await box.count()) && !(await box.isChecked())) await box.check().catch(() => {});
  }
  // Radio groups: pick the first.
  const radios = dlg.locator("input[type=radio]");
  if (await radios.count()) await radios.first().check().catch(() => {});
  return info;
}

(async () => {
  const out = [];
  const b = await chromium.launch();
  const ctx = await b.newContext({ viewport: { width: 1440, height: 900 } });
  const p = await ctx.newPage(); p.setDefaultTimeout(4000);
  const http = [];
  p.on("response", async (r) => {
    const u = r.url();
    if (r.status() >= 400 && u.includes("/vidhyaservice/")) {
      let msg = ""; try { msg = JSON.stringify((await r.json()).error?.message ?? "").slice(0, 160); } catch {}
      http.push(`${r.status()} ${r.request().method()} ${u.replace(/.*vidhyaservice/, "").replace(/[0-9a-f-]{36}/g, ":id")} ${msg}`);
    }
  });
  p.on("console", (m) => { if (m.type() === "error" && !/Failed to load resource/.test(m.text())) http.push("console: " + m.text().slice(0, 200)); });
  p.on("pageerror", (e) => http.push("pageerror: " + String(e).slice(0, 200)));
  await p.goto(BASE + "/");
  await p.getByLabel("Email").fill(email); await p.getByLabel("Password").fill(pw);
  await p.getByRole("button", { name: "Sign in" }).click(); await p.waitForTimeout(5000);
  if (role === "ADMIN") {
    const sel = p.getByLabel("School", { exact: true });
    const opt = await sel.locator("option").filter({ hasText: "Green Valley" }).first().getAttribute("value");
    await sel.selectOption(opt); await p.waitForTimeout(1500);
  }
  const pages = [...new Set(await p.locator('nav[aria-label="Main menu"] a').evaluateAll((as) => as.map((a) => a.getAttribute("href"))))];
  pages.push("/account");
  const seen = new Set();
  for (const href of pages) {
    await p.goto(BASE + href); await p.waitForTimeout(1200);
    let tabs = await p.locator("nav.tabs a").evaluateAll((as) => as.map((a) => a.getAttribute("href")));
    if (!tabs.length) tabs = [href];
    for (const t of tabs) {
      const path = t.split("?")[0];
      if (seen.has(path)) continue; seen.add(path);
      http.length = 0;
      const rec = { role, path, page: [], forms: [] };
      try {
        await p.goto(BASE + t); await p.waitForTimeout(1500);
        // Fill every empty picker on the page with its first choice.
        for (let round = 0; round < 3; round++) {
          const sels = p.locator("main select"); let changed = false;
          for (let i = 0; i < (await sels.count()); i++) {
            const s = sels.nth(i);
            if (!(await s.isVisible().catch(() => false)) || (await s.inputValue().catch(() => "x"))) continue;
            const vals = await s.locator("option").evaluateAll((os) => os.map((o) => o.value).filter(Boolean));
            if (!vals.length) { rec.page.push(`picker "${await s.getAttribute("aria-label")}" has no choices`); continue; }
            await s.selectOption(vals[0]).catch(() => {}); changed = true; await p.waitForTimeout(900);
          }
          if (!changed) break;
        }
        const sel = p.getByRole("button", { name: "Select", exact: true }).first();
        if (await sel.count()) { await sel.click().catch(() => {}); await p.waitForTimeout(1000); }
        rec.page.push(...(await p.locator("main [role=alert]").allInnerTexts()).map((s) => "shown: " + s.replace(/\s+/g, " ").slice(0, 200)));
        const text = await p.locator("main").innerText().catch(() => "");
        if (/undefined|NaN|\[object Object\]/.test(text)) rec.page.push("text shows: " + (text.match(/.{0,40}(undefined|NaN|\[object Object\]).{0,20}/) || [""])[0].replace(/\s+/g, " "));
        if (/\b[0-9a-f]{8}-[0-9a-f]{4}-/.test(text.replace(/Reference for support: \S+/g, ""))) rec.page.push("an ID is shown");
        // Every action: a button that opens a form, or a menu item in a row's "..." menu.
        const labels = [...new Set((await p.locator("main button:visible").allInnerTexts()).map((s) => s.trim()).filter((s) => s && !SKIP_BTN.test(s)))].slice(0, 20);
        const rowMenu = p.locator("main button[aria-label*='ctions'], main button[aria-haspopup=menu]").first();
        const jobs = labels.filter((l) => !DANGER.test(l)).map((l) => ({ btn: l }));
        if (await rowMenu.count()) {
          await rowMenu.click().catch(() => {}); await p.waitForTimeout(400);
          const items = await p.locator("[role=menu] [role=menuitem]").allInnerTexts().catch(() => []);
          await p.keyboard.press("Escape");
          for (const it of items) if (!DANGER.test(it)) jobs.push({ menu: it.trim() });
        }
        for (const job of jobs) {
          const before = http.length;
          if (job.btn) {
            const btn = p.locator("main button:visible", { hasText: job.btn }).first();
            if (!(await btn.count())) continue;
            await btn.click({ timeout: 3000 }).catch(() => {});
          } else {
            const rm = p.locator("main button[aria-label*='ctions'], main button[aria-haspopup=menu]").first();
            if (!(await rm.count())) continue;
            await rm.click().catch(() => {}); await p.waitForTimeout(300);
            await p.locator("[role=menu] [role=menuitem]", { hasText: job.menu }).first().click().catch(() => {});
          }
          await p.waitForTimeout(800);
          const dlg = p.locator("[role=dialog][aria-modal=true]").last();
          const name = job.btn ?? "⋯ " + job.menu;
          if (!(await dlg.count())) {
            const newHttp = http.slice(before);
            if (newHttp.length) rec.forms.push({ action: name, result: "clicked", http: newHttp });
            if (!p.url().includes(path)) await p.goto(BASE + t).then(() => p.waitForTimeout(1000));
            continue;
          }
          const title = await dlg.getAttribute("aria-label");
          const notes = await fill(dlg);
          const submit = dlg.locator("button[type=submit]:visible, .modal-body .form-actions button.primary:visible").last();
          let result;
          if (!(await submit.count())) result = "no save button";
          else {
            await submit.click().catch(() => {});
            await p.waitForTimeout(1800);
            const still = await p.locator("[role=dialog][aria-modal=true]").count();
            if (!still) result = "saved";
            else {
              const invalid = await dlg.locator(":invalid").evaluateAll((els) => els.filter((e) => e.tagName !== "FORM" && e.tagName !== "FIELDSET").map((e) => (e.closest("label")?.querySelector("span")?.innerText || e.name || e.tagName) + (e.validationMessage ? ` (${e.validationMessage})` : ""))).catch(() => []);
              const alerts = (await dlg.locator("[role=alert]").allInnerTexts().catch(() => [])).map((s) => s.replace(/\s+/g, " ").slice(0, 220));
              result = alerts.length ? "refused: " + alerts.join(" | ") : invalid.length ? "browser would not accept: " + invalid.join(", ") : "still open, no message";
            }
          }
          rec.forms.push({ action: name, title, result, notes, http: http.slice(before) });
          if (await p.locator("[role=dialog][aria-modal=true]").count()) {
            await p.keyboard.press("Escape"); await p.waitForTimeout(300);
            if (await p.locator("[role=dialog][aria-modal=true]").count()) await p.locator("[role=dialog] [aria-label=Close]").last().click().catch(() => {});
          }
          if (!p.url().includes(path)) await p.goto(BASE + t).then(() => p.waitForTimeout(1000));
        }
      } catch (e) { rec.page.push("ROBOT: " + String(e).split("\n")[0].slice(0, 160)); }
      rec.http = [...new Set(http)];
      out.push(rec);
      const bad = rec.forms.filter((f) => f.result !== "saved").length;
      process.stdout.write(`${role} ${path}: forms=${rec.forms.length} notSaved=${bad} http=${rec.http.length} page=${rec.page.length}\n`);
    }
  }
  fs.writeFileSync(process.env.OUT || `robot-${role}.json`, JSON.stringify(out, null, 1));
  // The summary: everything that did not simply save.
  for (const r of out) {
    const bad = r.forms.filter((f) => f.result !== "saved");
    if (!bad.length && !r.page.length && !r.http.some((h) => /^5|console|pageerror/.test(h))) continue;
    console.log(`\n== ${r.path}`);
    for (const x of r.page) console.log("  page: " + x);
    for (const f of bad) console.log(`  ${f.action}: ${f.result}`);
    for (const h of r.http) if (/^5|console|pageerror/.test(h)) console.log("  " + h);
  }
  await b.close();
})();
