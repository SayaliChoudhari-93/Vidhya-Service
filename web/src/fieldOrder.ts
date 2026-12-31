// Start always comes before end: wherever the UI shows a pair of fields
// (a form, a table's columns, a record's details), the start (startsAt,
// startTime, fromDate, registrationOpens, validFrom …) is placed first and
// its end (endsAt, endTime, toDate, registrationCloses, validTo …) right
// after it. The API lists fields alphabetically, which put "ends" first.

/** The start field an end field pairs with, e.g. endsAt -> startsAt. */
export function startOf(k: string): string | undefined {
  const rules: [RegExp, string][] = [
    [/^ends(.*)$/, "starts$1"],
    [/^end(.*)$/, "start$1"],
    [/^(.*)Ends(.*)$/, "$1Starts$2"],
    [/^(.*)End(.*)$/, "$1Start$2"],
    [/^to([A-Z].*)$/, "from$1"],
    [/^(.*)To([A-Z].*)?$/, "$1From$2"],
    [/^(.*)Until$/, "$1From"],
    [/^(.*)Closes(.*)$/, "$1Opens$2"],
    [/^(.*)Close(.*)$/, "$1Open$2"],
    [/^(.*)Closed(.*)$/, "$1Opened$2"],
    [/^to$/, "from"],
  ];
  for (const [re, to] of rules) if (re.test(k)) { const s = k.replace(re, to); if (s !== k) return s; }
  return undefined;
}

/** The same keys, each end placed right after its start. */
export function orderKeys(keys: string[]): string[] {
  const have = new Set(keys);
  const endsOf = new Map<string, string[]>();
  const moved = new Set<string>();
  for (const k of keys) {
    const s = startOf(k);
    if (s && have.has(s) && s !== k) { endsOf.set(s, [...(endsOf.get(s) ?? []), k]); moved.add(k); }
  }
  const out: string[] = [];
  for (const k of keys) {
    if (moved.has(k)) continue;
    out.push(k);
    for (const e of endsOf.get(k) ?? []) out.push(e);
  }
  return out;
}

/** orderKeys for [key, value] pairs. */
export function orderEntries<T>(entries: [string, T][]): [string, T][] {
  const by = new Map(entries);
  return orderKeys(entries.map(([k]) => k)).map((k) => [k, by.get(k) as T]);
}
