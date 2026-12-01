// UX-038/UX-045: shared join terms errors must reach the actual checkbox.
// A separate instance keeps terms publication from changing the shared seed.
const { test, expect } = require('@playwright/test');
const gs = require('../global-setup');
const { register, login, submit, SETUP_SECRET } = gs.helpers;

test('join terms correction preserves only consent to the displayed version', async ({ browser }) => {
  test.setTimeout(90_000);
  const inst = await gs.startInstance();
  const contexts = [];
  const slug = 'terms-correction';
  const network = `/n/${slug}`;
  const joinPath = `${network}/join`;
  const displayName = 'Jules Joiner';
  const firstTerms = 'Version one: placeholder terms for the join correction test.';
  const currentTerms = 'Version two: revised placeholder terms for this test.';
  try {
    const adminContext = await browser.newContext({ baseURL: inst.base });
    contexts.push(adminContext);
    const admin = await adminContext.newPage();
    await register(admin, 'terms-admin@example.org');
    await login(admin, 'terms-admin@example.org');
    await admin.goto('/setup');
    await admin.getByLabel('Setup secret').fill(SETUP_SECRET);
    await admin.getByLabel('Network name').fill('Terms Correction Circle');
    await admin.getByLabel('Web address name').fill(slug);
    await admin.getByLabel('Your display name in this network').fill('Terms Administrator');
    await admin.getByLabel('Credit unit name').fill('credit');
    await admin.getByLabel('Default credit limit per member').fill('100.00');
    await admin.getByLabel('Sign-up grant').fill('0.00');
    await admin.getByLabel('How people join').selectOption('open');
    await submit(admin, 'Create network');
    await expect(admin).toHaveURL((url) => url.pathname === `${network}/`);
    await admin.goto(`${network}/admin/terms`);
    await admin.getByLabel('Terms text').fill(firstTerms);
    await submit(admin, 'Publish new version');
    await expect(admin.locator('#flash')).toContainText('Published version 1.');

    const memberContext = await browser.newContext({ baseURL: inst.base });
    contexts.push(memberContext);
    const page = await memberContext.newPage();
    await register(page, 'terms-joiner@example.org');
    await login(page, 'terms-joiner@example.org');
    await page.goto(joinPath);
    const checkbox = page.getByRole('checkbox', { name: 'I have read and accept these terms', exact: true });
    const version = page.locator('input[name="terms_version"]');
    const name = page.getByLabel('Your display name', { exact: true });
    const join = async () => {
      const [response] = await Promise.all([
        page.waitForResponse((r) => r.request().method() === 'POST' && new URL(r.url()).pathname === joinPath),
        submit(page, 'Join'),
      ]);
      return response.status();
    };
    await name.fill(displayName);
    await expect(version).toHaveValue('1');
    await expect(checkbox).not.toBeChecked();
    expect(await join()).toBe(422);
    await expect(page.locator('#error-summary')).toBeFocused();
    await expect(checkbox).toHaveAttribute('id', 'f-terms_version');
    await expect(checkbox).toHaveAttribute('aria-invalid', 'true');
    await expect(checkbox).toHaveAttribute('aria-describedby', 'e-terms_version');
    await expect(page.locator('#e-terms_version')).toBeVisible();
    await page.keyboard.press('Tab');
    await expect(page.locator('#error-summary a[href="#f-terms_version"]')).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(checkbox).toBeFocused();
    await page.keyboard.press('Space');
    await expect(checkbox).toBeChecked();

    await name.fill('');
    expect(await join()).toBe(422);
    await expect(name).toHaveAttribute('aria-invalid', 'true');
    await expect(version).toHaveValue('1');
    await expect(checkbox).toBeChecked();
    await expect(checkbox).not.toHaveAttribute('aria-invalid', 'true');
    await name.fill(displayName);

    await admin.getByLabel('Terms text').fill(currentTerms);
    await submit(admin, 'Publish new version');
    await expect(admin.locator('#flash')).toContainText('Published version 2.');
    // The join page still carries the version the applicant actually accepted.
    await expect(version).toHaveValue('1');
    await expect(checkbox).toBeChecked();
    expect(await join()).toBe(422);
    await expect(version).toHaveValue('2');
    await expect(page.getByText(currentTerms, { exact: true })).toBeVisible();
    await expect(page.getByText(firstTerms, { exact: true })).toHaveCount(0);
    await expect(checkbox).not.toBeChecked();
    await expect(checkbox).toHaveAttribute('aria-invalid', 'true');
    await expect(page.locator('#e-terms_version')).toContainText('version 2');
    await expect(name).toHaveValue(displayName);
    await checkbox.check();
    expect(await join()).toBe(303);
    await expect(page).toHaveURL((url) => url.pathname === `${network}/`);
    await page.goto(`${network}/terms`);
    await expect(page.getByText('You accepted version 2.', { exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Accept these terms', exact: true })).toHaveCount(0);
    await admin.goto(`${network}/directory`);
    await expect(admin.getByRole('link', { name: displayName, exact: true })).toHaveCount(1);
    await admin.reload();
    await expect(admin.getByRole('link', { name: displayName, exact: true })).toHaveCount(1);
  } finally {
    await Promise.all(contexts.map((context) => context.close())).finally(() => inst.stop());
  }
});
