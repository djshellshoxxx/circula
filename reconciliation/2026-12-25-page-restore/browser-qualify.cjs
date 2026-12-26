'use strict';
// Synthetic presentation-only fixture. No application server or authentication.
const fs = require('node:fs');
const path = require('node:path');
const http = require('node:http');
const crypto = require('node:crypto');
const { createRequire } = require('node:module');
const [sourceArg, outputArg] = process.argv.slice(2);
if (!sourceArg || !outputArg) throw new Error('usage: node browser-qualify.cjs SOURCE OUTPUT');
const folder = __dirname;
const out = path.resolve(outputArg);
fs.mkdirSync(out, { recursive: true });
const request = JSON.parse(fs.readFileSync(path.join(folder, 'browser-request.json')));
if (request.candidate_file !== 'app.js') throw new Error('unexpected candidate path');
const sha256 = value => crypto.createHash('sha256').update(value).digest('hex');
function pinned(name, expected) {
  const bytes = fs.readFileSync(name);
  if (!expected || sha256(bytes) !== expected) throw new Error('source pin mismatch: ' + name);
  return bytes;
}
const source = path.resolve(sourceArg);
const packageBytes = pinned(path.join(source, 'e2e/package-lock.json'), request.package_lock_sha256);
pinned(path.join(source, 'e2e/package.json'), request.package_json_sha256);
const projectRequire = createRequire(path.join(source, 'e2e/package.json'));
const packageVersion = projectRequire('@playwright/test/package.json').version;
if (packageVersion !== '1.63.0') throw new Error('exact project Playwright 1.63.0 required');
const { chromium } = projectRequire('@playwright/test');
const scripts = {
  baseline: pinned(path.join(folder, 'browser-baseline-app.js'), request.baseline_sha256),
  candidate: pinned(path.join(folder, request.candidate_file), request.candidate_sha256),
};
const serverRequests = [];
const epoch = Math.floor(Date.now() / 1000) * 1000;
const cases = [
  { name: 'expired', initial: 0, restored: 240000, baseline: 'hidden', candidate: 'ended' },
  { name: 'warning-window', initial: 0, restored: 90000, baseline: 'hidden', candidate: 'warning' },
  { name: 'future-clears-stale-warning', initial: 90000, restored: 0, baseline: 'warning', candidate: 'hidden' },
];
const state = { status: 'NOTPASS', scope: 'Synthetic native BFCache presentation only; no Go, authentication, device matrix or full UX-030 acceptance.', epoch, packageVersion, packageLockSHA256: sha256(packageBytes), cases: [] };
const json = (file, value) => fs.writeFileSync(path.join(out, file), JSON.stringify(value, null, 2) + '\n');
const server = http.createServer((req, res) => {
  serverRequests.push({ method: req.method, url: req.url });
  const u = new URL(req.url, 'http://127.0.0.1');
  const key = u.searchParams.get('key');
  const kind = u.searchParams.get('kind');
  const fixture = cases.find(c => c.name === u.searchParams.get('case'));
  if (req.method !== 'GET') { res.writeHead(405); res.end(); return; }
  if (u.pathname === '/app.js' && scripts[kind]) {
    res.writeHead(200, { 'Content-Type': 'text/javascript; charset=utf-8', 'Cache-Control': 'public, max-age=600' });
    res.end(scripts[kind]); return;
  }
  if (u.pathname === '/favicon.ico') { res.writeHead(204); res.end(); return; }
  if (!fixture || !scripts[kind] || !/^(baseline|candidate)-[a-z-]+$/.test(key || '')) { res.writeHead(404); res.end(); return; }
  const nonce = crypto.randomBytes(18).toString('base64');
  res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8', 'Cache-Control': 'public, max-age=600', 'Content-Security-Policy': "default-src 'self'; script-src 'self' 'nonce-" + nonce + "'; img-src 'none'; connect-src 'none'" });
  if (u.pathname === '/b') {
    res.end(`<!doctype html><meta charset="utf-8"><title>B</title><script nonce="${nonce}">localStorage.setItem(${JSON.stringify(key)}, ${epoch + fixture.restored}); window.clockMoved = true;</script><p>History destination B</p>`); return;
  }
  if (u.pathname !== '/a') { res.end('Unknown synthetic page'); return; }
  res.end(`<!doctype html><html lang="en"><meta charset="utf-8"><title>A</title>
<script nonce="${nonce}">
window.fixtureInstance = Math.random().toString(36).slice(2);
window.nativePageEvents = [];
window.addEventListener('pageshow', function(e) { nativePageEvents.push({type:e.type,persisted:e.persisted,trusted:e.isTrusted,realPerformance:performance.now(),visibility:document.visibilityState}); });
window.addEventListener('pagehide', function(e) { nativePageEvents.push({type:e.type,persisted:e.persisted,trusted:e.isTrusted,realPerformance:performance.now(),visibility:document.visibilityState}); });
if (localStorage.getItem(${JSON.stringify(key)}) === null) localStorage.setItem(${JSON.stringify(key)}, ${epoch + fixture.initial});
Date.now = function() { return Number(localStorage.getItem(${JSON.stringify(key)})); };
</script>
<body><main id="main"><label for="draft">Unsent draft</label><textarea id="draft"></textarea>
<aside id="session-warning" hidden data-expires="${(epoch + 180000) / 1000}" data-extendable="true" data-expires-text="12:34" data-extendable-message="Session ends at {time}. Extend it." data-fixed-message="Session ends at {time}." data-ended-message="Your session has ended." data-failed-message="Unable to extend.">
<p id="session-msg"></p><button type="button" id="session-extend">Extend</button><a id="session-login" href="/login">Sign in</a><button type="button" id="session-dismiss">Dismiss</button></aside></main>
<script src="/app.js?kind=${kind}"></script></body></html>`);
});
function snapshot(page) {
  return page.evaluate(() => {
    const box = document.getElementById('session-warning');
    const extend = document.getElementById('session-extend');
    const rect = box.getBoundingClientRect();
    return { instance: window.fixtureInstance, events: window.nativePageEvents, realPerformance: performance.now(), now: Date.now(), expires: Number(box.dataset.expires) * 1000, hidden: box.hidden, visible: !box.hidden && rect.width > 0 && rect.height > 0 && getComputedStyle(box).visibility !== 'hidden', message: document.getElementById('session-msg').textContent, extendHidden: extend.hidden, draft: document.getElementById('draft').value, focus: document.activeElement.id, loadingBusy: document.getElementById('main').getAttribute('aria-busy'), url: location.href };
  });
}
function presentation(s, wanted) {
  if (wanted === 'hidden') return s.hidden && !s.visible;
  if (wanted === 'ended') return !s.hidden && s.visible && s.extendHidden && s.message === 'Your session has ended.';
  return !s.hidden && s.visible && !s.extendHidden && s.message === 'Session ends at 12:34. Extend it.';
}
let browser;
let activeContext;
async function main() {
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  const origin = 'http://127.0.0.1:' + server.address().port;
  const executablePath = process.env.CIRCULA_CHROMIUM_PATH || '/usr/bin/chromium';
  // No sandbox bypass and no interception/CDP cache controls. Preserve defaults
  // except Playwright's explicit BFCache disabling switch.
  browser = await chromium.launch({ executablePath, headless: true, chromiumSandbox: true, ignoreDefaultArgs: ['--disable-back-forward-cache'], timeout: 20000 });
  state.browserVersion = browser.version();
  state.executablePath = executablePath;
  for (const fixture of cases) for (const kind of ['baseline', 'candidate']) {
    const result = { name: fixture.name, kind, expected: fixture[kind], requests: [], pageErrors: [], console: [], status: 'NOTPASS' };
    state.cases.push(result);
    const context = activeContext = await browser.newContext();
    const page = await context.newPage();
    page.on('request', r => result.requests.push({ method: r.method(), url: r.url(), resourceType: r.resourceType() }));
    page.on('pageerror', e => result.pageErrors.push(String(e)));
    page.on('console', m => result.console.push({ type: m.type(), text: m.text() }));
    const key = kind + '-' + fixture.name;
    const query = new URLSearchParams({ kind, key, case: fixture.name }).toString();
    const a = origin + '/a?' + query;
    const b = origin + '/b?' + query;
    try {
      await page.goto(a, { waitUntil: 'load', timeout: 15000 });
      await page.waitForFunction(() => nativePageEvents.some(e => e.type === 'pageshow' && e.trusted), null, { timeout: 5000 });
      await page.locator('#draft').fill('Retained unsent draft: ' + key);
      await page.locator('#draft').focus();
      result.before = await snapshot(page);
      if (!presentation(result.before, fixture.initial ? 'warning' : 'hidden')) throw new Error('unexpected initial presentation');
      if (result.before.focus !== 'draft') throw new Error('draft was not focused before navigation');
      // Real document navigation followed by native history traversal.
      // No pageshow dispatch, Playwright clock, route, reload or timer forcing.
      await page.evaluate(url => { location.href = url; }, b);
      await page.waitForURL(b, { waitUntil: 'load', timeout: 15000 });
      await page.waitForFunction(() => window.clockMoved === true, null, { timeout: 5000 });
      result.bClock = await page.evaluate(key => Number(localStorage.getItem(key)), key);
      await page.goBack({ waitUntil: 'commit', timeout: 15000 });
      await page.waitForFunction(expected => location.href === expected, a, { timeout: 10000 });
      await page.waitForFunction(() => Array.isArray(window.nativePageEvents) && nativePageEvents.some(e => e.type === 'pageshow'), null, { timeout: 5000 });
      // Give restored handlers one rendering turn; elapsed real time is logged.
      await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
      result.after = await snapshot(page);
      const events = result.after.events;
      const shows = events.filter(e => e.type === 'pageshow');
      const nativeRestore = shows.length >= 2 && shows.at(-1).persisted === true && shows.at(-1).trusted === true && events.some(e => e.type === 'pagehide' && e.persisted && e.trusted) && result.after.instance === result.before.instance;
      result.nativeBFCache = nativeRestore;
      if (!nativeRestore) { result.status = 'NATIVE_BFCACHE_UNSUPPORTED_NOTPASS'; continue; }
      if (result.after.now !== epoch + fixture.restored) throw new Error('synthetic clock shift missing');
      if (result.after.draft !== result.before.draft || result.after.focus !== 'draft') throw new Error('draft or focus not retained');
      if (result.after.loadingBusy !== null) throw new Error('restored page remains busy');
      if (!presentation(result.after, fixture[kind])) throw new Error('restored presentation mismatch');
      if (result.pageErrors.length) throw new Error('page JavaScript errors');
      if (result.requests.some(r => !r.url.startsWith(origin + '/') || r.method !== 'GET' || !['/a', '/b', '/app.js', '/favicon.ico'].includes(new URL(r.url).pathname))) throw new Error('unexpected browser request');
      result.status = kind === 'baseline' ? 'EXPECTED_BASELINE_RED' : 'CANDIDATE_GREEN';
    } catch (error) {
      result.error = String(error.stack || error); result.status = 'NOTPASS';
      try { result.failureURL = page.url(); }
      catch (urlError) { result.failureURLError = String(urlError); }
      let captureTimer;
      try {
        result.failureSnapshot = await Promise.race([
          snapshot(page),
          new Promise((_, reject) => { captureTimer = setTimeout(() => reject(new Error('failure snapshot timed out')), 2000); }),
        ]);
      } catch (snapshotError) { result.failureSnapshotError = String(snapshotError); }
      finally { clearTimeout(captureTimer); }
    }
    finally { await context.close(); activeContext = undefined; json('cases.json', state.cases); }
  }
  state.status = state.cases.length === 6 && state.cases.every(c => ['EXPECTED_BASELINE_RED', 'CANDIDATE_GREEN'].includes(c.status)) ? 'PASS' : 'NOTPASS';
}
const deadline = setTimeout(() => { state.timeout = true; process.kill(process.pid, 'SIGTERM'); }, 180000);
process.on('SIGTERM', async () => { try { if (activeContext) await activeContext.close(); if (browser) await browser.close(); } finally { json('result.json', state); json('server-requests.json', serverRequests); server.close(); process.exit(124); } });
main().catch(error => { state.error = String(error.stack || error); state.status = 'NATIVE_ADMISSION_BLOCKED_NOTPASS'; }).finally(async () => {
  clearTimeout(deadline);
  if (activeContext) await activeContext.close().catch(() => {});
  if (browser) await browser.close().catch(() => {});
  await new Promise(resolve => server.close(resolve));
  json('result.json', state); json('server-requests.json', serverRequests);
  process.stdout.write(JSON.stringify(state) + '\n');
  process.exitCode = state.status === 'PASS' ? 0 : 1;
});
