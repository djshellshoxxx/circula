const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const { createRequire } = require('node:module');
const requireSource = createRequire(path.join(process.cwd(), 'e2e/package.json'));
const { chromium } = requireSource('@playwright/test');
const { chromiumExecutable } = require(path.join(process.cwd(), 'e2e/launch.js'));
const out = process.env.BROWSER_OUTPUT;
const cap = 2147483647;
const now = Date.UTC(2026, 11, 20, 12, 0);
const sourcePath = path.join(process.cwd(), 'internal/web/static/app.js');
const candidate = fs.readFileSync(sourcePath, 'utf8');
const baseline = fs.readFileSync(path.join(out, 'baseline-app.js'), 'utf8');
const states = [];
async function scenario(browser, script, remaining, extendable, label, red) {
  const context = await browser.newContext({ viewport: { width: 800, height: 600 } });
  const page = await context.newPage();
  const errors = [], requests = [];
  page.on('pageerror', e => errors.push(String(e)));
  page.on('request', r => requests.push(r.url()));
  await context.route('**/*', route => route.abort());
  try {
    await page.clock.install({ time: new Date(now - 60000) });
    await page.clock.pauseAt(new Date(now));
    await page.setContent(`<!doctype html><html lang="en"><title>Timer fixture</title><body>
      <label for="draft">Draft</label><input id="draft" value="Unsent draft &amp; safe">
      <input name="csrf" value="synthetic-csrf" type="hidden">
      <div id="session-warning" role="alert" hidden data-expires="${(now + remaining) / 1000}"
        data-extendable="${extendable}" data-expires-text="selected-zone expiry"
        data-extendable-message="Continue before {time}." data-fixed-message="Fixed session ends at {time}."
        data-ended-message="Session ended; draft retained." data-failed-message="Extension failed.">
        <span id="session-msg"></span><button id="session-extend">Stay signed in</button>
        <a id="session-login" href="/login">Sign in</a><button id="session-dismiss">Dismiss</button>
      </div></body></html>`);
    await page.locator('#draft').focus();
    await page.addScriptTag({ content: script });
    const snapshot = async phase => {
      const s = await page.evaluate(() => ({ hidden: document.getElementById('session-warning').hidden,
        text: document.getElementById('session-msg').textContent,
        draft: document.getElementById('draft').value, focused: document.activeElement.id }));
      assert.equal(s.draft, 'Unsent draft & safe');assert.equal(s.focused, 'draft');
      assert.deepEqual(errors, []);assert.deepEqual(requests, []);
      states.push({ label, phase, ...s });return s;
    };
    let until = remaining - 120000;
    while (until > cap) {
      await page.clock.runFor(cap);until -= cap;
      const s = await snapshot('capped');
      if (red) { assert.equal(s.hidden, false);return; }
      assert.equal(s.hidden, true);assert.equal(s.text, '');
    }
    assert.equal(red, false, 'RED scenario did not reach a capped timer');
    await page.clock.runFor(until - 1);
    assert.equal((await snapshot('before-warning')).hidden, true);
    await page.clock.runFor(1);
    const warning = await snapshot('warning');assert.equal(warning.hidden, false);
    assert.equal(await page.locator('#session-warning').isVisible(), true);
    assert.equal(warning.text, extendable ? 'Continue before selected-zone expiry.' : 'Fixed session ends at selected-zone expiry.');
    assert.equal(await page.locator('#session-extend').isVisible(), extendable);
    await page.screenshot({ path: path.join(out, label + '-warning.png') });
    await page.clock.runFor(119999);
    assert.equal((await snapshot('before-expiry')).text, warning.text);
    await page.clock.runFor(1);
    const expired = await snapshot('expired');assert.equal(expired.hidden, false);
    assert.equal(expired.text, 'Session ended; draft retained.');
    assert.equal(await page.locator('#session-extend').isVisible(), false);
    await page.screenshot({ path: path.join(out, label + '-expired.png') });
  } finally { await context.close(); }
}
(async () => {
  const executable = chromiumExecutable();
  assert.ok(fs.statSync(executable).isFile());
  const browser = await chromium.launch({ executablePath: executable, headless: true });
  try {
    const cases = [[30*86400000, true, '30day'], [90*86400000, false, '90day'], [cap+120000+353, true, 'boundary']];
    for (const [ms, ext, label] of cases) await scenario(browser, baseline, ms, ext, label+'-baseline', true);
    for (const [ms, ext, label] of cases) await scenario(browser, candidate, ms, ext, label, false);
    const result = { status: 'pass', browser: browser.version(), executable,
      playwright: requireSource('@playwright/test/package.json').version, node: process.version,
      candidate_sha256: crypto.createHash('sha256').update(candidate).digest('hex'),
      baseline_sha256: crypto.createHash('sha256').update(baseline).digest('hex'),
      baseline_cases: 3, candidate_cases: 3, states,
      bounds: 'Real Chromium DOM; synthetic contract fixture and controlled clock, not Go rendering, real elapsed days, device or authenticated application E2E.' };
    fs.writeFileSync(path.join(out, 'result.json'), JSON.stringify(result, null, 2));console.log(JSON.stringify(result));
  } finally { await browser.close(); }
})().catch(e => { console.error(e);process.exitCode = 1; });
