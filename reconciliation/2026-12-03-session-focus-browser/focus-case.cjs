'use strict';
// Native child only. Imported safe helpers do not invoke default globalSetup.
const fs = require('fs');
const path = require('path');
const crypto = require('crypto');
const assert = require('assert/strict');
const source = process.env.FOCUS_SOURCE;
const record = (event) => fs.appendFileSync(process.env.FOCUS_EVENTS,
  JSON.stringify({ ...event, pid: process.pid }) + '\n', { mode: 0o600 });
const digest = (bytes) => crypto.createHash('sha256').update(bytes).digest('hex');
const { chromium } = require(path.join(source, 'e2e/node_modules/@playwright/test'));
const gs = require(path.join(source, 'e2e/global-setup.js'));
const { register, login, submit, SETUP_SECRET } = gs.helpers;
const FIXED_SHA = '8b3b297e4977067ed6bfcf5c37cf6884f84274e3e7747ef1f67976027ce56da3';
const ORIGINAL = '82020b74ba76e657af6a7c65616eb09e912fe52e167fb599874e7cdfa275be4d';
const APP = fs.readFileSync(path.join(source, 'internal/web/static/app.js'));
assert.equal(digest(APP), FIXED_SHA);
const needle = '    box.hidden = false;\n    clearTimeout(endTimer);';
assert.equal(APP.toString().split(needle).length, 2);
const oldApp = Buffer.from(APP.toString().replace(needle,
  '    box.hidden = false;\n    box.focus();\n    clearTimeout(endTimer);'));
assert.equal(digest(oldApp), ORIGINAL);
const slug = 'ux026-focus';
const network = `/n/${slug}`;
const formPath = `${network}/listings/new`;
const allowed = new Set(['/', '/register', '/login', '/setup', '/favicon.ico',
  '/static/app.js', '/static/style.css', '/static/cdl-mark.svg', network, network + '/', formPath]);
const allowedPosts = new Set(['/register', '/login', '/setup']);
const titles = {
  delayed: 'delayed warning preserves focused editable draft through expiry',
  fixed: 'immediate fixed warning preserves default focus and editable draft through expiry',
};
let currentStage = 'native-launch';
function once(text, regexp, replacement, name) {
  assert.equal([...text.matchAll(new RegExp(regexp.source, 'g'))].length, 1, `exact one ${name}`);
  return text.replace(regexp, replacement);
}
async function caseRun(browser, kind, control) {
  const caseID = `${control ? 'original-control' : 'candidate'}-${kind}`;
  let instance;
  let context;
  let trafficFailure;
  let overlayCount = 0;
  let controlCount = 0;
  let appResponses = 0;
  let crossedWarning = false;
  let red = false;
  let testPhase = false;
  let expires;
  const responses = [];
  const failures = [];
  const badTraffic = (message) => { trafficFailure ||= message; };
  const checkTraffic = () => { assert.equal(trafficFailure, undefined, trafficFailure); };
  record({ kind: 'case-start', caseID, title: titles[kind], control });
  currentStage = `${caseID}:fixture`;
  try {
    instance = await gs.startInstance();
    context = await browser.newContext({ baseURL: instance.base, bypassCSP: false,
      serviceWorkers: 'block', acceptDownloads: false });
    record({ kind: 'context', caseID, nativeCreated: true, bypassCSP: false });
    const origin = new URL(instance.base).origin;
    // One dispatcher: every native request is checked before fetch/continue.
    await context.route('**/*', async (route) => {
      const request = route.request();
      const url = new URL(request.url());
      const resourceType = request.resourceType();
      const expectedType = url.pathname === '/static/app.js' ? resourceType === 'script' :
        url.pathname === '/static/style.css' ? resourceType === 'stylesheet' :
        url.pathname === '/static/cdl-mark.svg' ? resourceType === 'image' :
        url.pathname === '/favicon.ico' ? ['image', 'other'].includes(resourceType) : resourceType === 'document';
      const safe = url.origin === origin && allowed.has(url.pathname) && expectedType &&
        (request.method() === 'GET' || (request.method() === 'POST' && allowedPosts.has(url.pathname)));
      record({ kind: 'request', caseID, pathname: url.pathname, method: request.method(),
        resourceType: request.resourceType(), sameOrigin: url.origin === origin, allowed: safe });
      if (!safe) { badTraffic('request outside scoped native UI allowlist'); return route.abort(); }
      if (testPhase && url.pathname === formPath) {
        assert.equal(url.search, '');
        assert.equal(request.method(), 'GET');
        const response = await route.fetch({ maxRedirects: 0 });
        assert.equal(response.status(), 200);
        assert(response.headers()['content-security-policy']);
        let body = await response.text();
        assert.equal((body.match(/id="session-warning"/g) || []).length, 1);
        body = once(body, /data-expires="\d+"/, `data-expires="${expires}"`, 'expiry attribute');
        body = once(body, /data-extendable="(?:true|false)"/,
          `data-extendable="${kind === 'delayed'}"`, 'extendable attribute');
        overlayCount++;
        record({ kind: 'document-overlay', caseID, status: response.status(), cspPreserved: true,
          onlyChangedAttributes: ['data-expires', 'data-extendable'] });
        return route.fulfill({ response, body });
      }
      if (testPhase && url.pathname === '/static/app.js') {
        assert.equal(url.search, '');
        assert.equal(request.method(), 'GET');
        const response = await route.fetch({ maxRedirects: 0 });
        assert.equal(response.status(), 200);
        const nativeBytes = await response.body();
        assert.equal(digest(nativeBytes), FIXED_SHA, 'built real HTTP app.js must match frozen candidate');
        appResponses++;
        record({ kind: 'served-script', caseID, nativeSHA256: digest(nativeBytes),
          deliveredSHA256: control ? digest(oldApp) : digest(nativeBytes), originalControl: control });
        if (control) { controlCount++; return route.fulfill({ response, body: oldApp }); }
        return route.fulfill({ response, body: nativeBytes });
      }
      return route.continue();
    });
    context.on('response', (response) => {
      const url = new URL(response.url());
      const headers = response.headers();
      const event = { kind: 'response', caseID, pathname: url.pathname,
        method: response.request().method(), status: response.status(),
        resourceType: response.request().resourceType(), sameOrigin: url.origin === origin,
        csp: headers['content-security-policy'] || '' };
      responses.push(event);
      record(event);
      if (url.origin !== origin || !allowed.has(url.pathname)) badTraffic('response outside scoped native UI allowlist');
      if (event.status >= 400) badTraffic('unexpected HTTP error response');
    });
    const page = await context.newPage();
    page.setDefaultTimeout(10_000);
    page.setDefaultNavigationTimeout(20_000);
    page.on('pageerror', () => failures.push('native-page-error'));
    await register(page, `focus-${kind}@example.org`);
    await login(page, `focus-${kind}@example.org`);
    await page.goto('/setup');
    await page.getByLabel('Setup secret').fill(SETUP_SECRET);
    await page.getByLabel('Network name').fill('Focus Circle');
    await page.getByLabel('Web address name').fill(slug);
    await page.getByLabel('Your display name in this network').fill('Focus Administrator');
    await page.getByLabel('Credit unit name').fill('credit');
    await page.getByLabel('Default credit limit per member').fill('100.00');
    await page.getByLabel('Sign-up grant').fill('0.00');
    await page.getByLabel('How people join').selectOption('open');
    await submit(page, 'Create network');
    assert.equal(new URL(page.url()).pathname, network + '/', 'real setup must finish');
    checkTraffic();
    record({ kind: 'milestone', caseID, stage: 'real-native-fixture-ready' });
    currentStage = `${caseID}:clock-and-navigation`;

    // Virtual time changes only the browser; no server expiry/cookie/DB mutation.
    const installed = Date.UTC(2026, 11, 3, 12, 0);
    await page.clock.install({ time: new Date(installed) });
    await page.clock.pauseAt(new Date(installed + 1000));
    const clientNow = await page.evaluate(() => Date.now());
    assert.equal(clientNow, installed + 1000);
    const duration = kind === 'delayed' ? 180_000 : 30_000;
    expires = (clientNow + duration) / 1000;
    testPhase = true;
    const documentResponse = await page.goto(formPath);
    currentStage = `${caseID}:initial-form-and-warning`;
    assert.equal(documentResponse.status(), 200);
    assert(documentResponse.headers()['content-security-policy']);
    const box = page.locator('#session-warning');
    const draft = page.locator('#f-description');
    assert.equal(await draft.count(), 1, 'actual listing form textarea exists');
    assert.equal(await draft.evaluate((el) => el.tagName), 'TEXTAREA');
    assert.equal(await box.getAttribute('role'), 'alert');
    assert.equal(await page.locator('#error-summary, #flash').count(), 0, 'no post-submit focus target on clean GET');
    const urlBefore = page.url();
    const fixedMessage = await box.getAttribute(kind === 'delayed' ? 'data-extendable-message' : 'data-fixed-message');
    const expiryText = await box.getAttribute('data-expires-text');
    const endedMessage = await box.getAttribute('data-ended-message');
    assert(fixedMessage && expiryText && endedMessage);
    if (kind === 'delayed') assert.equal(await box.isHidden(), true, 'delayed warning initially hidden');
    else {
      assert.equal(await box.isVisible(), true);
      assert.equal(await page.evaluate(() => document.activeElement.id), '', 'immediate warning preserves default focus');
      assert.equal(await page.evaluate(() => document.activeElement.tagName), 'BODY');
      assert.equal(await page.locator('#session-extend').isHidden(), true);
    }
    const value = 'Unsent focus draft <kept> $&';
    currentStage = `${caseID}:editable-draft-and-timer`;
    await draft.fill(value);
    await draft.focus();
    await draft.evaluate((el) => el.setSelectionRange(el.value.length, el.value.length));
    assert.equal(await draft.evaluate((el) => document.activeElement === el), true, 'real textarea initially focused');
    if (kind === 'delayed') await page.clock.runFor(60_000);
    assert.equal(await box.isVisible(), true, 'actual timer shows session warning');
    assert.equal(await page.locator('#session-msg').textContent(), fixedMessage.replace('{time}', expiryText));
    assert.equal(await page.locator('#session-login').getAttribute('href'), '/login?next=' + encodeURIComponent(formPath));
    assert.equal(await page.locator('#session-extend').isHidden(), kind === 'fixed');
    assert.equal(await draft.inputValue(), value);
    assert.equal(page.url(), urlBefore);
    checkTraffic();
    crossedWarning = true;
    const focus = await page.evaluate(() => ({ id: document.activeElement.id, tag: document.activeElement.tagName }));
    currentStage = `${caseID}:warning-focus-assertion`;
    record({ kind: 'milestone', caseID, stage: 'warning-visible-before-focus-assertion',
      activeElementID: focus.id, activeElementTag: focus.tag, draftRetained: true });
    // RED must be this exact assertion with the actual warning as activeElement.
    try {
      assert.equal(await draft.evaluate((el) => document.activeElement === el), true,
        'UX026_WARNING_MUST_KEEP_EDITABLE_FOCUS');
    } catch (error) {
      if (!control || kind !== 'delayed' || error.name !== 'AssertionError' || error.code !== 'ERR_ASSERTION' ||
        error.operator !== 'strictEqual' || error.actual !== false || error.expected !== true ||
        !error.message.startsWith('UX026_WARNING_MUST_KEEP_EDITABLE_FOCUS') || focus.id !== 'session-warning') throw error;
      red = true;
      record({ kind: 'expected-focus-assertion-failure', caseID,
        assertion: 'UX026_WARNING_MUST_KEEP_EDITABLE_FOCUS', actualActiveElementID: focus.id });
    }
    if (!control) {
      currentStage = `${caseID}:typing-and-expiry`;
      assert.deepEqual(await draft.evaluate((el) => [el.selectionStart, el.selectionEnd]), [value.length, value.length]);
      await page.keyboard.type('!');
      assert.equal(await draft.inputValue(), value + '!', 'real keyboard continues typing in draft');
      await page.clock.runFor(kind === 'delayed' ? 120_000 : 30_000);
      assert.equal(await box.isVisible(), true);
      assert.equal(await page.locator('#session-msg').textContent(), endedMessage);
      assert.equal(await page.locator('#session-extend').isHidden(), true);
      assert.equal(await box.getAttribute('role'), 'alert');
      assert.equal(await draft.evaluate((el) => document.activeElement === el), true);
      assert.equal(await draft.inputValue(), value + '!');
      assert.equal(page.url(), urlBefore);
      assert.equal(await page.locator('#session-login').getAttribute('href'), '/login?next=' + encodeURIComponent(formPath));
      record({ kind: 'milestone', caseID, stage: 'expiry-preserved-editable-focus-draft-alert-login' });
    }
    assert.equal(control ? red : !red, true, 'control must actually fail at qualified focus assertion');
    currentStage = `${caseID}:final-traffic-and-assets`;
    assert.equal(overlayCount, 1);
    assert.equal(appResponses, 1);
    assert.equal(controlCount, control ? 1 : 0);
    checkTraffic();
    assert.equal(failures.length, 0);
    for (const asset of ['/static/app.js', '/static/style.css', '/static/cdl-mark.svg'])
      assert(responses.some((r) => r.pathname === asset && r.status === 200), `real asset 200: ${asset}`);
    record({ kind: 'case-complete', caseID, control, qualifiedRed: red, crossedWarning,
      passed: !control, pageErrors: failures.length, documentOverlayCount: overlayCount });
  } finally {
    try { if (context) await context.close(); }
    finally { if (instance) await instance.stop(); }
  }
}
(async () => {
  let browser;
  try {
    record({ kind: 'callback-module', sha256: digest(fs.readFileSync(__filename)) });
    browser = await chromium.launch({ executablePath: process.env.FOCUS_CHROMIUM, headless: true,
      args: ['--no-sandbox', '--disable-gpu', '--disable-dev-shm-usage'] });
    assert.match(browser.version(), /^153\./, 'native Chrome153 required');
    record({ kind: 'browser', version: browser.version() });
    await caseRun(browser, 'delayed', true);
    await caseRun(browser, 'delayed', false);
    await caseRun(browser, 'fixed', false);
    record({ kind: 'all-cases-complete', qualifiedRed: 1, passed: 2 });
  } catch (error) {
    // No raw stack/message: helpers can include private native server logs.
    const frame = String(error.stack || '').split('\n').map((line) =>
      line.match(/focus-case\.cjs:(\d+):(\d+)/)).find(Boolean);
    record({ kind: 'failure', code: typeof error.code === 'string' ? error.code : 'QA_FAILURE',
      name: error.name === 'AssertionError' ? 'AssertionError' : 'Error', stage: currentStage,
      callbackLine: frame ? Number(frame[1]) : null, callbackColumn: frame ? Number(frame[2]) : null });
    process.exitCode = 1;
  } finally { if (browser) await browser.close(); }
})();
