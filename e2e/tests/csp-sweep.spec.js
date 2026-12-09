// The pages stay inside the application's own Content-Security-Policy and load nothing from elsewhere.
// Every other spec runs with CSP bypassed (playwright.config.js, and axe needs it), so an inline style attribute, an
// inline script, a blocked image or a request to a third-party host would pass all of them. This sweep visits every
// page of the shared seed (pages.js) with the policy enforced and fails on any violation the browser reports, any
// request to another origin, and any failed request for a local asset (the stylesheet, the script, the CDL mark).
const path = require('path');
const { test, expect, STATE_DIR } = require('../fixtures');
const { PAGES } = require('../pages');

test('every page loads only local resources and breaks no CSP directive', async ({ browser, st }) => {
  test.setTimeout(240_000);
  const origin = new URL(st.base).origin;
  const contexts = {};
  const pageFor = async (who) => {
    const key = who || 'anonymous';
    if (!contexts[key]) {
      contexts[key] = await browser.newContext({
        baseURL: st.base,
        bypassCSP: false, // the config default is true; this check exists to run with the policy enforced
        storageState: who ? path.join(STATE_DIR, who + '.json') : undefined,
      });
      await contexts[key].addInitScript(() => {
        window.__cspViolations = [];
        document.addEventListener('securitypolicyviolation', (event) => {
          window.__cspViolations.push(`${event.violatedDirective} blocked ${event.blockedURI || 'inline'}`);
        });
      });
    }
    return contexts[key].newPage();
  };
  const problems = [];
  let markLoaded = false;
  try {
    // Guard against a false green: the policy really is enforced here (an inline script is refused).
    const probe = await pageFor(null);
    await probe.goto('/login');
    await expect(probe.addScriptTag({ content: 'window.__inlineScriptRan = true;' }), 'CSP is enforced in this context')
      .rejects.toThrow(/Content Security Policy/);
    await probe.close();

    for (const [name, who, pathOf] of PAGES) {
      const page = await pageFor(who);
      const foreign = [];
      const failed = [];
      page.on('request', (request) => {
        const url = new URL(request.url());
        if (/^https?:$/.test(url.protocol) && url.origin !== origin) foreign.push(request.url());
      });
      page.on('requestfailed', (request) => {
        if (new URL(request.url()).origin === origin && request.resourceType() !== 'document') failed.push(`${request.url()} ${request.failure()?.errorText}`);
      });
      page.on('response', (response) => {
        if (new URL(response.url()).origin === origin && response.request().resourceType() !== 'document'
          && response.status() >= 400) failed.push(`${response.url()} HTTP ${response.status()}`);
        if (new URL(response.url()).pathname === '/static/cdl-mark.svg' && response.status() === 200
          && /^image\/svg\+xml/.test(response.headers()['content-type'] || '')) markLoaded = true;
      });
      await page.goto(pathOf(st), { waitUntil: 'load' });
      const violations = await page.evaluate(() => window.__cspViolations);
      if (violations.length) problems.push(`${name}: CSP violations: ${violations.join('; ')}`);
      if (foreign.length) problems.push(`${name}: requests to another origin: ${foreign.join(', ')}`);
      if (failed.length) problems.push(`${name}: failed local requests: ${failed.join(', ')}`);
      await page.close();
    }
  } finally {
    for (const context of Object.values(contexts)) await context.close();
  }
  expect(markLoaded, 'the footer mark /static/cdl-mark.svg loads under the policy').toBe(true);
  expect(problems, 'pages that break the policy or load remote resources').toEqual([]);
});
