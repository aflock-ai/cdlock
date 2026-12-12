// Bounds on the cdlock.dev analytics store: a per-address write limit on /cl/e
// and a retention window on every table (raw rows 30 days, then daily
// aggregates for 13 months). Ported from judge
// subtrees/rookery/site/functions/_lib/store.ts without the /dash dashboard
// readers, which cdlock.dev does not have. The tables are those of schema.sql
// (a copy of cilock.dev's), created on first use as well.

export const DAY_MS = 86400e3;
/**
 * Raw rows (IP, visitor id, user agent) are kept this long, and aggregated per
 * UTC day before they go (#13036; docs/design/planned/cilock-analytics-retention.md).
 * A row is deleted only once its whole day is aggregated, so it can outlive this
 * by up to a day.
 */
export const RAW_RETENTION_MS = 30 * DAY_MS;
/** Daily aggregate rows are kept 13 months. */
export const AGG_RETENTION_MS = 396 * DAY_MS;
/** UTC days aggregated per retention run; a backfill drains over several runs. */
export const AGG_MAX_DAYS = 10;

/** /cl/e writes accepted per client address per window. */
export const BEACON_LIMIT = 120;
export const BEACON_WINDOW_MS = 60_000;

/** Rows deleted per statement, statements per table per run, and run spacing. */
export const PRUNE_BATCH = 500;
export const PRUNE_MAX_BATCHES = 20;
export const PRUNE_EVERY_MS = 3600e3;
/**
 * Spacing after a run that stopped at its cap with expired rows left (#13036).
 * At the hourly spacing a run deletes at most PRUNE_BATCH * PRUNE_MAX_BATCHES
 * rows per table an hour, which a flood of writes outgrows; a backlog run comes
 * back this soon instead, so deletion keeps up while traffic does.
 */
export const PRUNE_BACKLOG_MS = 60e3;

/**
 * Tables this module owns. schema.sql carries the same statements
 * (measurement.test.mjs holds them equal) and they are also created on first
 * use. visits and events come only from schema.sql.
 */
export const STORE_SCHEMA = [
  `CREATE TABLE IF NOT EXISTS beacon_rate (k TEXT NOT NULL, win INTEGER NOT NULL, n INTEGER NOT NULL, PRIMARY KEY (k, win))`,
  `CREATE INDEX IF NOT EXISTS idx_beacon_rate_win ON beacon_rate(win)`,
  `CREATE TABLE IF NOT EXISTS readers (rid TEXT PRIMARY KEY, visitor_id TEXT NOT NULL, seen_at INTEGER NOT NULL)`,
  `CREATE INDEX IF NOT EXISTS idx_readers_seen ON readers(seen_at)`,
  `CREATE TABLE IF NOT EXISTS maintenance (job TEXT PRIMARY KEY, next_at INTEGER NOT NULL)`,
  `CREATE TABLE IF NOT EXISTS visits_daily (day INTEGER NOT NULL, path TEXT NOT NULL, country TEXT NOT NULL, network_class TEXT NOT NULL, bot_class TEXT NOT NULL, internal INTEGER NOT NULL, referer_host TEXT NOT NULL, loads INTEGER NOT NULL, returning_loads INTEGER NOT NULL, PRIMARY KEY (day, path, country, network_class, bot_class, internal, referer_host))`,
  `CREATE TABLE IF NOT EXISTS visitors_daily (day INTEGER NOT NULL, segment TEXT NOT NULL, network_class TEXT NOT NULL, country TEXT NOT NULL, visitors INTEGER NOT NULL, returning_visitors INTEGER NOT NULL, PRIMARY KEY (day, segment, network_class, country))`,
  `CREATE TABLE IF NOT EXISTS events_daily (day INTEGER NOT NULL, type TEXT NOT NULL, path TEXT NOT NULL, query TEXT NOT NULL, country TEXT NOT NULL, network_class TEXT NOT NULL, bot_class TEXT NOT NULL, internal INTEGER NOT NULL, n INTEGER NOT NULL, dwell_sum INTEGER NOT NULL, dwell_n INTEGER NOT NULL, scroll_sum INTEGER NOT NULL, scroll_n INTEGER NOT NULL, PRIMARY KEY (day, type, path, query, country, network_class, bot_class, internal))`,
  `CREATE TABLE IF NOT EXISTS staff_visitors (visitor_id TEXT PRIMARY KEY, seen_at INTEGER NOT NULL)`,
  `CREATE INDEX IF NOT EXISTS idx_staff_visitors_seen ON staff_visitors(seen_at)`,
];

async function withStore(db, fn) {
  try {
    return await fn();
  } catch (e) {
    if (!/no such table/i.test(String(e))) throw e;
    await db.batch(STORE_SCHEMA.map((s) => db.prepare(s)));
    return fn();
  }
}

/**
 * Counts one /cl/e write against the caller's address and says whether it is
 * within BEACON_LIMIT for the current window. The address is CF-Connecting-IP,
 * which Cloudflare's edge sets; no client-settable header is read. It is stored
 * only as a digest. A database error refuses the write.
 */
export async function beaconAllowed(db, req, now) {
  if (!db) return false;
  const ip = req.headers.get('cf-connecting-ip') || 'unknown';
  const digest = new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(ip)));
  const k = [...digest.slice(0, 16)].map((b) => b.toString(16).padStart(2, '0')).join('');
  const win = Math.floor(now / BEACON_WINDOW_MS);
  try {
    const row = await withStore(db, () => db.prepare(
      `INSERT INTO beacon_rate (k, win, n) VALUES (?, ?, 1)
       ON CONFLICT (k, win) DO UPDATE SET n = n + 1 RETURNING n`,
    ).bind(k, win).first());
    return Number(row?.n) >= 1 && Number(row?.n) <= BEACON_LIMIT;
  } catch (e) {
    console.log(`BEACON_RATE_ERR ${String(e)}`);
    return false;
  }
}

/**
 * Visitor ids counted as staff: any that opened /dash, from the raw
 * rows, plus staff_visitors, which keeps the flag once those rows are deleted.
 * staff_visitors never expires: it only ever holds ids that reached /dash behind
 * Cloudflare Access, and an expiry would turn a returning staff member external.
 * `internalPathSql` is beacon.js INTERNAL_PATH_SQL.
 */
export function internalVisitorsSql(internalPathSql) {
  return `(SELECT visitor_id FROM visits WHERE ${internalPathSql} AND visitor_id<>'' UNION SELECT visitor_id FROM staff_visitors)`;
}

/** The dashboard's staff flag for a `visits` or `events` row: a /dash path, or a staff visitor id. */
export function internalSql(internalPathSql) {
  return `(CASE WHEN ${internalPathSql} OR COALESCE(visitor_id,'') IN ${internalVisitorsSql(internalPathSql)} THEN 1 ELSE 0 END)`;
}

/** The dashboard's segments, as predicates on bot_class and the internal flag. */
export const SEGMENT_SQL = {
  all: '1',
  humans: `bot_class='human'`,
  bots: `bot_class<>'human'`,
  internal: `internal=1`,
  external: `bot_class='human' AND internal=0`,
};

/**
 * `inner` (a table or a parenthesised SELECT with a referer column) plus a
 * referer_host column: the host URL parsing gives (lowercase, no user info, no
 * port, brackets kept on an IPv6 literal, leading "www." dropped), '(direct)'
 * for no referer, and '(other)' for anything else: no scheme://host, a
 * non-numeric port, or a host outside [a-z0-9.-] (refused, not modelled). One step per
 * derived table keeps each expression small. The day aggregates store only this
 * host, never the referer's path, query or user info.
 */
export function withRefererHost(inner) {
  const pos = (c) => `CASE instr(rh1,'${c}') WHEN 0 THEN length(rh1) + 1 ELSE instr(rh1,'${c}') END`;
  return `(SELECT *, CASE WHEN COALESCE(referer,'') = '' THEN '(direct)'
                          WHEN rh4 IS NULL OR rh4 = '' THEN '(other)'
                          WHEN rh4 NOT LIKE '[%' AND rh4 GLOB '*[^a-z0-9.-]*' THEN '(other)'
                          WHEN rh4 LIKE 'www.%' THEN substr(rh4, 5) ELSE rh4 END AS referer_host
     FROM (SELECT *, CASE WHEN rh3 LIKE '[%' THEN substr(rh3, 1, instr(rh3,']'))
                          WHEN instr(rh3,':') = 0 THEN rh3
                          WHEN substr(rh3, instr(rh3,':') + 1) GLOB '*[^0-9]*' THEN NULL
                          ELSE substr(rh3, 1, instr(rh3,':') - 1) END AS rh4
     FROM (SELECT *, lower(CASE WHEN instr(rh2,'@') > 0 THEN replace(rh2, rtrim(rh2, replace(rh2,'@','')), '') ELSE rh2 END) AS rh3
     FROM (SELECT *, substr(rh1, 1, min(${pos('/')}, ${pos('?')}, ${pos('#')}, ${pos('\\')}) - 1) AS rh2
     FROM (SELECT *, CASE WHEN instr(referer,'://') > 0 THEN substr(referer, instr(referer,'://') + 3) END AS rh1
     FROM ${inner})))))`;
}

/**
 * The statements that (re)build one UTC day's aggregate rows from its raw rows
 * and move the watermark to it. Run as one D1 batch, which is a transaction:
 * the day's rows are replaced, so a retried day gives the same rows.
 *
 * visitors_daily holds distinct visitors for every filter the dashboard offers
 * (segment x network or '*' x country or '*'), so a day's count is exact for
 * any filter; only the sum across days counts a returning visitor once a day.
 */
export function aggregateDay(db, day, internalPathSql) {
  const internal = internalSql(internalPathSql);
  const lo = day * DAY_MS;
  const hi = lo + DAY_MS;
  const dims = `COALESCE(country,''), COALESCE(network_class,''), COALESCE(bot_class,''), ${internal}`;
  const clear = (table) => db.prepare(`DELETE FROM ${table} WHERE day = ?`).bind(day);
  const segments = Object.keys(SEGMENT_SQL).map((k) => `SELECT '${k}' AS segment`).join(' UNION ALL ');
  const inSegment = `CASE s.segment ${Object.entries(SEGMENT_SQL).map(([k, p]) => `WHEN '${k}' THEN ${p}`).join(' ')} END`;
  return [
    clear('visits_daily'), clear('visitors_daily'), clear('events_daily'),
    db.prepare(`INSERT INTO staff_visitors (visitor_id, seen_at)
      SELECT visitor_id, MAX(ts) FROM visits
       WHERE ts >= ? AND ts < ? AND visitor_id IN ${internalVisitorsSql(internalPathSql)} GROUP BY visitor_id
      ON CONFLICT (visitor_id) DO UPDATE SET seen_at = MAX(seen_at, excluded.seen_at)`).bind(lo, hi),
    db.prepare(`INSERT INTO visits_daily (day, path, country, network_class, bot_class, internal, referer_host, loads, returning_loads)
      SELECT ?, COALESCE(path,''), ${dims}, referer_host, COUNT(*), SUM(CASE WHEN is_returning=1 THEN 1 ELSE 0 END)
        FROM ${withRefererHost('(SELECT * FROM visits WHERE ts >= ? AND ts < ?)')} GROUP BY 2, 3, 4, 5, 6, 7`).bind(day, lo, hi),
    db.prepare(`INSERT INTO visitors_daily (day, segment, network_class, country, visitors, returning_visitors)
      SELECT ?, s.segment, CASE WHEN w.wn THEN network_class ELSE '*' END, CASE WHEN w.wc THEN country ELSE '*' END,
             COUNT(DISTINCT vid), COUNT(DISTINCT CASE WHEN is_returning=1 THEN vid END)
        FROM (SELECT NULLIF(visitor_id,'') AS vid, is_returning, COALESCE(country,'') AS country,
                     COALESCE(network_class,'') AS network_class, COALESCE(bot_class,'') AS bot_class, ${internal} AS internal
                FROM visits WHERE ts >= ? AND ts < ?)
        JOIN (${segments}) s ON ${inSegment}
        CROSS JOIN (SELECT 0 AS wn, 0 AS wc UNION ALL SELECT 0, 1 UNION ALL SELECT 1, 0 UNION ALL SELECT 1, 1) w
       GROUP BY 2, 3, 4`).bind(day, lo, hi),
    db.prepare(`INSERT INTO events_daily (day, type, path, query, country, network_class, bot_class, internal, n, dwell_sum, dwell_n, scroll_sum, scroll_n)
      SELECT ?, COALESCE(type,''), COALESCE(path,''), COALESCE(query,''), ${dims},
             COUNT(*), COALESCE(SUM(dwell_ms),0), COUNT(dwell_ms), COALESCE(SUM(scroll),0), COUNT(scroll)
        FROM events WHERE ts >= ? AND ts < ? GROUP BY 2, 3, 4, 5, 6, 7, 8`).bind(day, lo, hi),
    db.prepare(`INSERT INTO maintenance (job, next_at) VALUES ('aggregated', ?)
      ON CONFLICT (job) DO UPDATE SET next_at = excluded.next_at`).bind(day),
  ];
}

/**
 * The last UTC day aggregated, or null before the first. The query names every
 * aggregate table, so a database from before #13036 gets them created (withStore)
 * before the dashboard reads them.
 */
async function aggregatedThrough(db) {
  const row = await withStore(db, () => db.prepare(
    `SELECT (SELECT next_at FROM maintenance WHERE job = 'aggregated') AS next_at,
            EXISTS (SELECT 1 FROM visits_daily) AS v, EXISTS (SELECT 1 FROM visitors_daily) AS p,
            EXISTS (SELECT 1 FROM events_daily) AS e, EXISTS (SELECT 1 FROM staff_visitors) AS s`,
  ).first());
  return row?.next_at == null ? null : Number(row.next_at);
}

/**
 * The retention job. At most one run per PRUNE_EVERY_MS across every isolate:
 * a run starts only by moving maintenance.next_at forward, and only one caller
 * can move it.
 *
 * It first aggregates, oldest first, each UTC day that ended before the raw
 * cutoff and is not yet aggregated (at most `maxDays`), then deletes raw visits
 * and events only before the end of the last aggregated day, so no raw row goes
 * before its day's aggregate is written. The first runs after deploy backfill
 * the days already held this way before deleting any of them.
 *
 * Each table is deleted in batches of `batch` rows by indexed column, at most
 * `maxBatches` per table, so a backlog drains over several runs. A run that
 * stops at any cap hands the slot back after PRUNE_BACKLOG_MS rather than
 * PRUNE_EVERY_MS. Returns the rows deleted, or -1 when another run holds the slot.
 */
export async function pruneExpired(
  db, now, internalPathSql,
  { batch = PRUNE_BATCH, maxBatches = PRUNE_MAX_BATCHES, maxDays = AGG_MAX_DAYS } = {},
) {
  const claim = await withStore(db, () => db.prepare(
    `INSERT INTO maintenance (job, next_at) VALUES ('retention', ?)
     ON CONFLICT (job) DO UPDATE SET next_at = excluded.next_at WHERE maintenance.next_at <= ?`,
  ).bind(now + PRUNE_EVERY_MS, now).run());
  if (claim.meta.changes !== 1) return -1;
  let backlog = false;

  const rawCutoffDay = Math.floor((now - RAW_RETENTION_MS) / DAY_MS);
  let done = await aggregatedThrough(db);
  for (let i = 0; ; i++) {
    const from = done === null ? 0 : (done + 1) * DAY_MS;
    const next = await db.prepare(
      `SELECT MIN(m) AS m FROM (SELECT MIN(ts) AS m FROM visits WHERE ts >= ? UNION ALL SELECT MIN(ts) FROM events WHERE ts >= ?)`,
    ).bind(from, from).first();
    if (next?.m == null) break;
    const day = Math.floor(Number(next.m) / DAY_MS);
    if (day >= rawCutoffDay) break;
    if (i === maxDays) { backlog = true; break; }
    await withStore(db, () => db.batch(aggregateDay(db, day, internalPathSql)));
    done = day;
  }
  const rawUntil = done === null ? 0 : Math.min((done + 1) * DAY_MS, rawCutoffDay * DAY_MS);
  const aggUntil = Math.floor((now - AGG_RETENTION_MS) / DAY_MS);

  const targets = [
    ['visits', 'ts', rawUntil],
    ['events', 'ts', rawUntil],
    ['readers', 'seen_at', now - RAW_RETENTION_MS],
    ['beacon_rate', 'win', Math.floor(now / BEACON_WINDOW_MS) - 1],
    ['visits_daily', 'day', aggUntil],
    ['visitors_daily', 'day', aggUntil],
    ['events_daily', 'day', aggUntil],
  ];
  let deleted = 0;
  for (const [table, column, cutoff] of targets) {
    for (let i = 0; i < maxBatches; i++) {
      const r = await db.prepare(
        `DELETE FROM ${table} WHERE rowid IN (SELECT rowid FROM ${table} WHERE ${column} < ? LIMIT ?)`,
      ).bind(cutoff, batch).run();
      deleted += r.meta.changes;
      if (r.meta.changes < batch) break;
      if (i === maxBatches - 1) backlog = true;
    }
  }
  if (backlog) {
    await db.prepare(`UPDATE maintenance SET next_at = ? WHERE job = 'retention'`).bind(now + PRUNE_BACKLOG_MS).run();
    nextPruneCheck = Math.min(nextPruneCheck, now + PRUNE_BACKLOG_MS);
  }
  return deleted;
}

let nextPruneCheck = 0;

/**
 * Starts the retention job from a request, at most once an hour per isolate,
 * or once per PRUNE_BACKLOG_MS while a run stops at a cap: pruneExpired lowers
 * nextPruneCheck to that deadline before it resolves. Never throws.
 */
export function maybePrune(db, now, internalPathSql) {
  if (!db || now < nextPruneCheck) return null;
  nextPruneCheck = now + PRUNE_EVERY_MS;
  return pruneExpired(db, now, internalPathSql).then(
    (n) => { if (n > 0) console.log(`RETENTION_PRUNED ${n}`); },
    (e) => console.log(`RETENTION_ERR ${String(e)}`),
  );
}
