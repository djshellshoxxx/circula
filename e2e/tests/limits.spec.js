// QA-020: credit limit boundary in the browser. A member trades exactly up to the limit (accepted), then one
// further unit is refused with a clear message and the balance is unchanged (LED-5).
// The scenario owns a real temporary instance and its own accounts, so the shared seed is not touched.
const { test, expect } = require('@playwright/test');
const gs = require('../global-setup');
const { register, login, submit, SETUP_SECRET } = gs.helpers;

const SLUG = 'limit-circle';
const NET = `/n/${SLUG}`;

async function join(browser, inst, contexts, adminPage, login_, display) {
  await adminPage.goto(`${NET}/admin/invitations`);
  await adminPage.getByLabel('Valid for (days)').fill('7');
  await submit(adminPage, 'Create invitation link');
  const link = (await adminPage.locator('#flash code').innerText()).trim();
  const context = await browser.newContext({ baseURL: inst.base });
  contexts.push(context);
  const page = await context.newPage();
  await register(page, login_);
  await login(page, login_);
  await page.goto(new URL(link).pathname);
  await page.getByLabel('Your display name').fill(display);
  await submit(page, 'Join the network');
  return page;
}

async function availableToSpend(page) {
  await page.goto(`${NET}/`);
  return (await page.locator('main').innerText()).replace(/\s+/g, ' ');
}

test('QA-020 exact-limit trade is accepted, one unit over is refused and nothing changes', async ({ browser }) => {
  const inst = await gs.startInstance();
  const contexts = [];
  try {
    const adminContext = await browser.newContext({ baseURL: inst.base });
    contexts.push(adminContext);
    const admin = await adminContext.newPage();
    await register(admin, 'limit-admin@example.org');
    await login(admin, 'limit-admin@example.org');
    await admin.goto('/setup');
    await admin.getByLabel('Setup secret').fill(SETUP_SECRET);
    await admin.getByLabel('Network name').fill('Limit Circle');
    await admin.getByLabel('Web address name').fill(SLUG);
    await admin.getByLabel('Your display name in this network').fill('Limit Administrator');
    await admin.getByLabel('Credit unit name').fill('credit');
    await admin.getByLabel('Default credit limit per member').fill('100.00');
    await admin.getByLabel('Sign-up grant').fill('0.00');
    await submit(admin, 'Create network');
    await expect(admin).toHaveURL((url) => url.pathname === `${NET}/`);

    const payer = await join(browser, inst, contexts, admin, 'limit-payer@example.org', 'Limit Payer');
    const payee = await join(browser, inst, contexts, admin, 'limit-payee@example.org', 'Limit Payee');

    const propose = async (page, amount) => {
      await page.goto(`${NET}/trades/new`);
      await page.getByLabel('Who is the trade with?').selectOption({ label: 'Limit Payee' });
      await page.getByLabel('Amount').fill(amount);
      await submit(page, 'Review trade');
      if (await page.getByRole('button', { name: 'Send trade', exact: true }).count()) await submit(page, 'Send trade');
    };

    // Exactly the limit: the whole 100.00 of available credit is spent and the trade completes.
    await propose(payer, '100.00');
    const m = new URL(payer.url()).pathname.match(/\/trades\/([^/]+)$/);
    expect(m, 'the exact-limit proposal lands on its trade page, got ' + payer.url()).not.toBeNull();
    await payee.goto(`${NET}/trades/${m[1]}/accept`);
    await submit(payee, 'Confirm and accept');
    await payer.goto(`${NET}/trades/${m[1]}`);
    await expect(payer.locator('main')).toContainText('Completed');

    const before = await availableToSpend(payer);
    expect(before).toContain('Available to spend');
    expect(before).toMatch(/Available to spend\s*0\.00/);

    // One unit further (0.01, the smallest unit at two decimals) is refused with the catalogue message.
    await propose(payer, '0.01');
    const refusal = payer.locator('#error-summary');
    await expect(refusal).toContainText('This trade would take your available credit below zero');
    await expect(refusal).toContainText('Nothing changed.');
    expect(new URL(payer.url()).pathname).toBe(`${NET}/trades/new`);

    // Balance unchanged: still nothing available, and no new trade in the history.
    expect(await availableToSpend(payer)).toBe(before);
    await payer.goto(`${NET}/history`);
    await expect(payer.locator('main')).not.toContainText('0.01');
    await payee.goto(`${NET}/trades`);
    await expect(payee.locator('main')).toContainText('Nothing is waiting for you.');
  } finally {
    for (const c of contexts) await c.close().catch(() => {});
    await inst.stop();
  }
});
