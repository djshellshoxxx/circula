// UX-030 (WCAG 2.2.1): the "Stay signed in" button of the session-expiry warning must work under the
// application's real Content-Security-Policy. Every other spec runs with CSP bypassed (playwright.config.js turns
// bypassCSP on for every context, and axe needs it), so a policy that silently blocks the script's fetch() to
// /session/extend was never caught: with `default-src 'none'` and no `connect-src 'self'` the button always ended in
// the "could not extend" message and the member lost the session anyway.
//
// This spec opts out of the bypass for its own context, so the policy is enforced as a member's browser enforces it.
const path = require('path');
const { test, expect, STATE_DIR } = require('../fixtures');

test('UX-030: the session warning extends the session under the real CSP', async ({ browser, st }) => {
  const context = await browser.newContext({
    baseURL: st.base,
    bypassCSP: false, // the config default is true; this check exists to run with the policy enforced
    storageState: path.join(STATE_DIR, 'alice.json'),
  });
  try {
    // Record every CSP violation the page reports. An init script is not itself subject to the page's policy.
    await context.addInitScript(() => {
      window.__cspViolations = [];
      document.addEventListener('securitypolicyviolation', (event) => {
        window.__cspViolations.push(`${event.violatedDirective} blocked ${event.blockedURI}`);
      });
    });
    const page = await context.newPage();

    // Show the warning now rather than two minutes before a real expiry: move the expiry the server rendered to one
    // minute from now. Headers (including the policy) stay those of the real response.
    await page.route(new RegExp(`/n/${st.slug}/?$`), async (route) => {
      const response = await route.fetch();
      const soon = Math.floor(Date.now() / 1000) + 60;
      const body = (await response.text())
        .replace(/data-expires="\d+"/, `data-expires="${soon}"`)
        .replace(/data-extendable="false"/, 'data-extendable="true"');
      await route.fulfill({ response, body });
    });
    await page.goto(`/n/${st.slug}`);

    // Guard against a false green: the policy really is enforced in this context. page.evaluate is exempt from it, so
    // use an inline script element, which `script-src 'self'` must refuse (Playwright reports the refusal).
    await expect(page.addScriptTag({ content: 'window.__inlineScriptRan = true;' }), 'CSP is enforced in this context')
      .rejects.toThrow(/Content Security Policy/);
    await page.evaluate(() => { window.__cspViolations.length = 0; });

    const box = page.locator('#session-warning');
    await expect(box).toBeVisible();
    const failed = await box.getAttribute('data-failed-message');
    expect(failed, 'failure message is supplied by the server').toBeTruthy();

    await page.locator('#session-extend').click();
    // Wait for the outcome: the warning closes (extended) or the failure sentence replaces its text.
    await expect.poll(async () => (await box.isHidden()) || (await page.locator('#session-msg').textContent()) === failed,
      { message: 'the extension request settles' }).toBe(true);
    const violations = await page.evaluate(() => window.__cspViolations);
    expect(violations, 'CSP violations reported by the page').toEqual([]);
    await expect(box, 'a successful extension closes the warning').toBeHidden();
    await expect(page.locator('#session-msg')).not.toHaveText(failed);
  } finally {
    await context.close();
  }
});

test('UX-026: timer-triggered session warning announces without moving focus', async ({ browser, st }) => {
  const context = await browser.newContext({
    baseURL: st.base,
    bypassCSP: false,
    storageState: path.join(STATE_DIR, 'alice.json'),
  });
  try {
    const page = await context.newPage();
    await page.route(new RegExp(`/n/${st.slug}/?$`), async (route) => {
      const response = await route.fetch();
      const soon = Math.floor(Date.now() / 1000) + 125;
      const body = (await response.text())
        .replace(/data-expires="\d+"/, `data-expires="${soon}"`)
        .replace(/data-extendable="false"/, 'data-extendable="true"');
      await route.fulfill({ response, body });
    });
    await page.goto(`/n/${st.slug}`);

    const box = page.locator('#session-warning');
    const historyLink = page.getByRole('link', { name: 'Full history' });
    await historyLink.focus();
    await expect(historyLink).toBeFocused();
    await expect(box).toBeHidden();

    await expect(box).toHaveAttribute('role', 'alert');
    await expect(box).toBeVisible({ timeout: 8000 });
    await expect(historyLink, 'session warning timer must not steal focus').toBeFocused();
  } finally {
    await context.close();
  }
});

test('UX-030: a long idle session is warned only at the actual lead time', () => {
  const assert = require('node:assert/strict');
  const { readFileSync } = require('node:fs');
  const { runInNewContext } = require('node:vm');
  const path = require('node:path');
  const duration = 30 * 24 * 60 * 60 * 1000;
  const maxTimer = 2147483647;
  let now = 0, id = 0;
  const timers = new Map();
  const attrs = {
    'data-expires': String(duration / 1000), 'data-extendable': 'true',
    'data-expires-text': 'later', 'data-extendable-message': 'Ends at {time}',
    'data-fixed-message': 'Ends at {time}', 'data-ended-message': 'Session ended',
  };
  const box = { hidden: true, getAttribute: name => attrs[name] ?? null };
  const msg = { textContent: '' };
  const extend = { hidden: false, addEventListener() {} };
  const login = { setAttribute() {} };
  const nodes = { 'session-warning': box, 'session-msg': msg, 'session-extend': extend,
    'session-login': login, 'session-dismiss': { addEventListener() {} } };
  class FakeDate extends Date { static now() { return now; } }
  runInNewContext(readFileSync(path.join(__dirname, '../../internal/web/static/app.js'), 'utf8'), {
    document: { getElementById: key => nodes[key] ?? null },
    window: { location: { pathname: '/', search: '' } },
    Date: FakeDate,
    setTimeout(fn, delay) { assert.ok(delay >= 0 && delay <= maxTimer); timers.set(++id, { fn, due: now + delay }); return id; },
    clearTimeout(key) { timers.delete(key); },
  });
  const fireNext = () => {
    const [key, entry] = [...timers.entries()].sort((a, b) => a[1].due - b[1].due)[0];
    timers.delete(key);
    now = entry.due;
    entry.fn();
  };
  assert.equal(box.hidden, true);
  fireNext();
  assert.equal(now, maxTimer);
  assert.equal(box.hidden, true, 'timer clamp must not show an early warning');
  fireNext();
  assert.equal(now, duration - 120000);
  assert.equal(box.hidden, false);
  assert.equal(msg.textContent, 'Ends at later');
  fireNext();
  assert.equal(now, duration);
  assert.equal(extend.hidden, true);
  assert.equal(msg.textContent, 'Session ended');
});
