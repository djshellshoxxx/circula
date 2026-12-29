// E2E tests for personal API token management (/account/tokens, UX-002 / API-066)
// and zero-dependency local inline SVG QR code for TOTP enrolment (UX-053 / SEC-007).
// Runs against an isolated instance so token creation/revocation and MFA enrolment
// never disturb the shared accessibility seed.
const { test, expect } = require('@playwright/test');
const { startInstance, helpers } = require('../global-setup');
const { expectNoAxeViolations } = require('../fixtures');

test.describe.configure({ mode: 'serial' });
test.setTimeout(180_000);

let instance;

test.beforeAll(async () => {
  test.setTimeout(180_000);
  instance = await startInstance();
});

test.afterAll(async () => {
  if (instance) await instance.stop();
});

async function newUserPage(browser, email, opts = {}) {
  const ctx = await browser.newContext({ baseURL: instance.base, ...opts });
  const page = await ctx.newPage();
  await helpers.register(page, email);
  await helpers.login(page, email);
  return { ctx, page };
}

test('API tokens: reachability, validation, one-time creation, revoke, and axe WCAG 2.2 AA (light & dark)', async ({ browser }) => {
  const { ctx, page } = await newUserPage(browser, 'tokens-a11y@example.org', { bypassCSP: true });
  try {
    // UX-002: reachable from Account Security via rendered link.
    await page.goto('/account/security');
    const tokensLink = page.locator('a[href="/account/tokens"]').first();
    await expect(tokensLink).toBeVisible();
    await Promise.all([page.waitForLoadState('load'), tokensLink.click()]);
    await expect(page).toHaveURL(/\/account\/tokens$/);
    await expect(page.locator('h1')).toHaveText('API tokens');
    await expectNoAxeViolations(page, 'api tokens list empty');

    // Validation error state: empty name + out-of-range expiry.
    await page.getByLabel('Name', { exact: true }).fill('');
    await page.getByLabel('Expires in (days)', { exact: true }).fill('0');
    await Promise.all([page.waitForLoadState('load'), page.getByRole('button', { name: 'Create API token', exact: true }).click()]);
    await expect(page.locator('#error-summary')).toBeVisible();
    await expectNoAxeViolations(page, 'api tokens validation error');

    // Happy path: create a read-only token and check one-time display.
    await page.getByLabel('Name', { exact: true }).fill('E2E integration script');
    await page.getByLabel('Expires in (days)', { exact: true }).fill('30');
    await Promise.all([page.waitForLoadState('load'), page.getByRole('button', { name: 'Create API token', exact: true }).click()]);
    await expect(page.locator('h1')).toHaveText('API token created');
    await expect(page.getByText('Copy this API token now.')).toBeVisible();
    const rawToken = (await page.locator('main code').first().innerText()).trim();
    expect(rawToken).toMatch(/^cir_[A-Za-z0-9_-]{16,}$/);
    await expectNoAxeViolations(page, 'api token created once');

    // Created bearer token authenticates against the JSON API.
    const apiBefore = await ctx.request.get('/api/v1/tokens', {
      headers: { Authorization: `Bearer ${rawToken}` },
    });
    expect(apiBefore.status()).toBe(200);

    // Return to /account/tokens: listed as Active and raw secret is NOT shown again.
    await Promise.all([page.waitForLoadState('load'), page.getByRole('link', { name: 'Back to API tokens', exact: true }).click()]);
    await expect(page).toHaveURL(/\/account\/tokens$/);
    await expect(page.locator('main')).toContainText('E2E integration script');
    await expect(page.locator('main')).toContainText('Active');
    expect(await page.content()).not.toContain(rawToken);
    await expectNoAxeViolations(page, 'api tokens list active');

    // Revoke token and verify it no longer works.
    await Promise.all([
      page.waitForLoadState('load'),
      page.getByRole('button', { name: /Revoke API token: E2E integration script/ }).click(),
    ]);
    await expect(page.locator('#flash')).toContainText('API token revoked.');
    await expect(page.locator('main')).toContainText('Revoked');
    const apiAfter = await ctx.request.get('/api/v1/tokens', {
      headers: { Authorization: `Bearer ${rawToken}` },
    });
    expect(apiAfter.status()).toBe(401);
  } finally {
    await ctx.close();
  }
});

test('API tokens: full create and revoke flow works with JavaScript disabled and strict CSP', async ({ browser }) => {
  const { ctx, page } = await newUserPage(browser, 'tokens-nojs@example.org', {
    javaScriptEnabled: false,
    bypassCSP: false,
  });
  try {
    await page.goto('/account/tokens');
    await page.getByLabel('Name', { exact: true }).fill('No-JS script');
    await page.getByLabel('Expires in (days)', { exact: true }).fill('14');
    await Promise.all([page.waitForLoadState('load'), page.getByRole('button', { name: 'Create API token', exact: true }).click()]);
    await expect(page.locator('h1')).toHaveText('API token created');
    const rawToken = (await page.locator('main code').first().innerText()).trim();
    expect(rawToken).toMatch(/^cir_/);

    await Promise.all([page.waitForLoadState('load'), page.getByRole('link', { name: 'Back to API tokens', exact: true }).click()]);
    expect(await page.content()).not.toContain(rawToken);
    await Promise.all([
      page.waitForLoadState('load'),
      page.getByRole('button', { name: /Revoke API token: No-JS script/ }).click(),
    ]);
    await expect(page.locator('#flash')).toContainText('API token revoked.');
  } finally {
    await ctx.close();
  }
});

test('MFA enrolment: inline SVG QR code renders under strict CSP and passes axe WCAG 2.2 AA (light & dark)', async ({ browser }) => {
  // First verify zero CSP violations with CSP enforced.
  const strict = await newUserPage(browser, 'mfa-qr-csp@example.org', { bypassCSP: false });
  try {
    await strict.ctx.addInitScript(() => {
      window.__cspViolations = [];
      document.addEventListener('securitypolicyviolation', (e) => {
        window.__cspViolations.push(`${e.violatedDirective} blocked ${e.blockedURI || 'inline'}`);
      });
    });
    await strict.page.goto('/account/security/mfa/enrol');
    await strict.page.getByLabel('Password', { exact: true }).fill(helpers.PASSWORD);
    await Promise.all([
      strict.page.waitForLoadState('load'),
      strict.page.getByRole('button', { name: 'Start setup', exact: true }).click(),
    ]);
    const svg = strict.page.locator('svg.qr-code');
    await expect(svg).toBeVisible();
    await expect(svg).toHaveAttribute('role', 'img');
    await expect(svg.locator('rect[fill="#ffffff"]')).toHaveCount(1);
    await expect(svg.locator('path[fill="#000000"]')).toHaveCount(1);
    const box = await svg.boundingBox();
    expect(box && box.width > 50 && box.height > 50, 'QR SVG has visible dimensions').toBe(true);
    // Text setup key and otpauth:// URI fallback remain present.
    await expect(strict.page.locator('main code').first()).toBeVisible();
    await expect(strict.page.locator('main')).toContainText('otpauth://totp/');
    const violations = await strict.page.evaluate(() => window.__cspViolations || []);
    expect(violations, 'CSP violations on MFA enrolment with QR').toEqual([]);
  } finally {
    await strict.ctx.close();
  }

  // Now verify axe-core WCAG 2.2 AA in light & dark schemes on the QR enrolment screen.
  const a11y = await newUserPage(browser, 'mfa-qr-a11y@example.org', { bypassCSP: true });
  try {
    await a11y.page.goto('/account/security/mfa/enrol');
    await a11y.page.getByLabel('Password', { exact: true }).fill(helpers.PASSWORD);
    await Promise.all([
      a11y.page.waitForLoadState('load'),
      a11y.page.getByRole('button', { name: 'Start setup', exact: true }).click(),
    ]);
    await expect(a11y.page.locator('svg.qr-code')).toBeVisible();
    await expectNoAxeViolations(a11y.page, 'mfa enrolment with qr');
  } finally {
    await a11y.ctx.close();
  }
});
