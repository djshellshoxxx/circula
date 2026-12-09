// UX-021, UX-022, UX-038: existing-member terms errors target the acceptance checkbox.
// Terms publication uses an isolated instance and does not alter the shared seed.
const { test, expect } = require('@playwright/test');
const gs = require('../global-setup');
const { register, login, submit, SETUP_SECRET } = gs.helpers;

test('terms acceptance error supports keyboard correction and retains its safe destination', async ({ browser }) => {
  test.setTimeout(90_000);
  const instance = await gs.startInstance();
  const contexts = [];
  const slug = 'terms-confirmation';
  const network = `/n/${slug}`;
  const termsPath = `${network}/terms`;
  const destination = `${network}/directory`;
  const termsText = 'Read the <em>current</em> rules before trading.';
  try {
    const adminContext = await browser.newContext({ baseURL: instance.base });
    contexts.push(adminContext);
    const admin = await adminContext.newPage();
    await register(admin, 'terms-owner@example.org');
    await login(admin, 'terms-owner@example.org');
    await admin.goto('/setup');
    await admin.getByLabel('Setup secret').fill(SETUP_SECRET);
    await admin.getByLabel('Network name').fill('Terms Confirmation Circle');
    await admin.getByLabel('Web address name').fill(slug);
    await admin.getByLabel('Your display name in this network').fill('Terms Administrator');
    await admin.getByLabel('Credit unit name').fill('credit');
    await admin.getByLabel('Default credit limit per member').fill('100.00');
    await admin.getByLabel('Sign-up grant').fill('0.00');
    await admin.getByLabel('How people join').selectOption('open');
    await submit(admin, 'Create network');
    await expect(admin).toHaveURL((url) => url.pathname === `${network}/`);

    const memberContext = await browser.newContext({ baseURL: instance.base });
    contexts.push(memberContext);
    const page = await memberContext.newPage();
    await register(page, 'terms-member@example.org');
    await login(page, 'terms-member@example.org');
    await page.goto(`${network}/join`);
    await page.getByLabel('Your display name', { exact: true }).fill('Terms Member');
    await submit(page, 'Join');
    await expect(page).toHaveURL((url) => url.pathname === `${network}/`);
    await admin.goto(`${network}/admin/terms`);
    await admin.getByLabel('Terms text').fill(termsText);
    await submit(admin, 'Publish new version');
    await expect(admin.locator('#flash')).toContainText('Published version 1.');

    await page.goto(`${termsPath}?next=${encodeURIComponent(destination)}`);
    const accept = page.getByRole('checkbox', { name: 'I have read and accept version 1 of these terms', exact: true });
    const version = page.locator('input[name="version"]');
    const next = page.locator('input[name="next"]');
    await expect(accept).toHaveAttribute('id', 'f-accept');
    await expect(page.locator('#f-accept')).toHaveCount(1);
    await expect(accept).not.toBeChecked();
    await expect(accept).not.toHaveAttribute('aria-invalid', 'true');
    await expect(version).toHaveValue('1');
    await expect(next).toHaveValue(destination);
    const acceptTerms = async () => {
      const [response] = await Promise.all([
        page.waitForResponse((r) => r.request().method() === 'POST' && new URL(r.url()).pathname === termsPath),
        page.getByRole('button', { name: 'Accept these terms', exact: true }).click(),
      ]);
      return response.status();
    };

    expect(await acceptTerms()).toBe(422);
    await expect(page.locator('#error-summary')).toBeFocused();
    await expect(accept).toHaveAttribute('aria-invalid', 'true');
    await expect(accept).toHaveAttribute('aria-describedby', 'e-accept');
    await expect(page.locator('#e-accept')).toHaveText('Error: Accept: tick the box to accept these terms.');
    await expect(accept).not.toBeChecked();
    await expect(version).toHaveValue('1');
    await expect(next).toHaveValue(destination);
    await expect(page.getByText(termsText, { exact: true })).toBeVisible();
    await expect(page.locator('main em')).toHaveCount(0);
    await page.keyboard.press('Tab');
    await expect(page.locator('#error-summary a[href="#f-accept"]')).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(accept).toBeFocused();
    await page.keyboard.press('Space');
    await expect(accept).toBeChecked();
    expect(await acceptTerms()).toBe(303);
    await expect(page).toHaveURL((url) => url.pathname === destination);
    await expect(page.locator('#flash')).toHaveText('You accepted version 1 of the network terms.');
    await page.goto(termsPath);
    await expect(page.getByText('You accepted version 1.', { exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Accept these terms', exact: true })).toHaveCount(0);
  } finally {
    await Promise.all(contexts.map((context) => context.close())).finally(() => instance.stop());
  }
});
