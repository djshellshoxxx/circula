// UX-021, UX-022, UX-038: departure errors target the actual confirmation control.
// A separate instance keeps this irreversible membership change out of the shared seed.
const { test, expect } = require('@playwright/test');
const gs = require('../global-setup');
const { register, login, submit, SETUP_SECRET } = gs.helpers;

test('departure confirmation error supports keyboard correction and preserves export access', async ({ browser }) => {
  test.setTimeout(90_000);
  const instance = await gs.startInstance();
  const contexts = [];
  const slug = 'leave-correction';
  const network = `/n/${slug}`;
  const leavePath = `${network}/leave`;
  const networkName = 'Leave Correction Circle';
  try {
    const adminContext = await browser.newContext({ baseURL: instance.base });
    contexts.push(adminContext);
    const admin = await adminContext.newPage();
    await register(admin, 'leave-admin@example.org');
    await login(admin, 'leave-admin@example.org');
    await admin.goto('/setup');
    await admin.getByLabel('Setup secret').fill(SETUP_SECRET);
    await admin.getByLabel('Network name').fill(networkName);
    await admin.getByLabel('Web address name').fill(slug);
    await admin.getByLabel('Your display name in this network').fill('Leave Administrator');
    await admin.getByLabel('Credit unit name').fill('credit');
    await admin.getByLabel('Default credit limit per member').fill('100.00');
    await admin.getByLabel('Sign-up grant').fill('0.00');
    await admin.getByLabel('How people join').selectOption('open');
    await submit(admin, 'Create network');
    await expect(admin).toHaveURL((url) => url.pathname === `${network}/`);

    const memberContext = await browser.newContext({ baseURL: instance.base });
    contexts.push(memberContext);
    const page = await memberContext.newPage();
    await register(page, 'leaving-member@example.org');
    await login(page, 'leaving-member@example.org');
    await page.goto(`${network}/join`);
    await page.getByLabel('Your display name', { exact: true }).fill('Leaving Member');
    await submit(page, 'Join');
    await expect(page).toHaveURL((url) => url.pathname === `${network}/`);

    await page.goto(leavePath);
    const confirm = page.getByRole('checkbox', { name: `I understand and want to leave ${networkName}`, exact: true });
    const reason = page.getByLabel('Reason (optional)', { exact: true });
    const exportForm = page.locator(`form[action="${network}/export"]`);
    const leaveForm = page.locator(`form[action="${leavePath}"]`);
    await expect(page.locator('main form').nth(0)).toHaveAttribute('action', `${network}/export`);
    await expect(page.locator('main form').nth(1)).toHaveAttribute('action', leavePath);
    await expect(confirm).toHaveAttribute('id', 'f-confirm');
    await expect(page.locator('#f-confirm')).toHaveCount(1);
    await expect(confirm).not.toBeChecked();
    await expect(confirm).not.toHaveAttribute('aria-invalid', 'true');
    const exportToken = await exportForm.locator('input[name="csrf"]').inputValue();
    expect(exportToken).not.toBe('');
    await expect(leaveForm.locator('input[name="csrf"]')).toHaveValue(exportToken);
    const retainedReason = 'Leaving <strong>with my records</strong>.';
    await reason.fill(retainedReason);
    const leave = async () => {
      const [response] = await Promise.all([
        page.waitForResponse((r) => r.request().method() === 'POST' && new URL(r.url()).pathname === leavePath),
        page.getByRole('button', { name: 'Leave this network', exact: true }).click(),
      ]);
      return response.status();
    };

    expect(await leave()).toBe(422);
    await expect(page.locator('#error-summary')).toBeFocused();
    await expect(confirm).toHaveAttribute('aria-invalid', 'true');
    await expect(confirm).toHaveAttribute('aria-describedby', 'e-confirm');
    await expect(confirm).not.toBeChecked();
    await expect(page.locator('#e-confirm')).toHaveText('Error: Confirm: tick the box to leave this network.');
    await expect(reason).toHaveValue(retainedReason);
    await expect(page.locator('main strong').filter({ hasText: /^with my records$/ })).toHaveCount(0);
    await expect(exportForm.getByLabel('File format', { exact: true })).toHaveValue('csv');
    await expect(exportForm.getByRole('button', { name: 'Download my data', exact: true })).toBeEnabled();
    await expect(exportForm.locator('input[name="csrf"]')).toHaveValue(exportToken);
    await page.keyboard.press('Tab');
    await expect(page.locator('#error-summary a[href="#f-confirm"]')).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(confirm).toBeFocused();
    await page.keyboard.press('Space');
    await expect(confirm).toBeChecked();
    expect(await leave()).toBe(303);
    await expect(page).toHaveURL((url) => url.pathname === `${network}/history`);
    await expect(page.locator('#flash')).toContainText(`You have left ${networkName}.`);
    const departedNotice = page.getByRole('note').filter({ hasText: 'You have left this network.' });
    await expect(departedNotice).toBeVisible();
    await expect(departedNotice).toContainText('You have left this network. You can still read your history and download your data.');
  } finally {
    await Promise.all(contexts.map((context) => context.close())).finally(() => instance.stop());
  }
});
