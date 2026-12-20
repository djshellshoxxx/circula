const { test, expect } = require('../fixtures');
const { startInstance, helpers: { register, login, submit, SETUP_SECRET, SLUG } } = require('../global-setup');

// Use a private network so this test can spend the entire limit without
// changing the shared seed or relying on balances left by other tests.
test('QA-020: an exact-limit payment posts and one more minor unit is refused', async ({ browser }) => {
  const instance = await startInstance();
  const home = `/n/${SLUG}`;
  const pages = [];
  async function newPage() {
    const page = await browser.newPage({ baseURL: instance.base });
    pages.push(page);
    return page;
  }
  try {
    const payer = await newPage();
    const recipient = await newPage();
    await register(recipient, 'recipient@example.org');
    await login(recipient, 'recipient@example.org');
    await recipient.goto('/setup');
    await recipient.getByLabel('Setup secret').fill(SETUP_SECRET);
    await recipient.getByLabel('Network name').fill('Limit Circle');
    await recipient.getByLabel('Web address name').fill(SLUG);
    await recipient.getByLabel('Your display name in this network').fill('Recipient');
    await recipient.getByLabel('Credit unit name').fill('credit');
    await recipient.getByLabel('Default credit limit per member').fill('100.00');
    await recipient.getByLabel('Sign-up grant').fill('0.00');
    await submit(recipient, 'Create network');
    await recipient.goto(home + '/admin/invitations');
    await submit(recipient, 'Create invitation link');
    const invite = new URL((await recipient.locator('#flash code').innerText()).trim());
    await register(payer, 'payer@example.org');
    await login(payer, 'payer@example.org');
    await payer.goto(invite.pathname);
    await payer.getByLabel('Your display name').fill('Payer');
    await submit(payer, 'Join the network');

    async function review(amount) {
      await payer.goto(home + '/trades/new');
      await payer.getByLabel('Who is the trade with?').selectOption({ label: 'Recipient' });
      await payer.getByLabel('Amount').fill(amount);
      await submit(payer, 'Review trade');
    }
    await review('100.00');
    await submit(payer, 'Send trade');
    await recipient.goto(new URL(payer.url()).pathname + '/accept');
    await submit(recipient, 'Confirm and accept');
    await expect(recipient.locator('#flash')).toContainText('Trade completed.');

    await payer.goto(home);
    const balance = payer.getByRole('region', { name: 'Your balance', exact: true });
    await expect(balance).toContainText('In debt by 100.00 credits');
    await expect(balance).toContainText('No credit available right now');
    const before = await balance.innerText();

    await review('0.01');
    await expect(payer.locator('main')).toContainText('It will be refused if you send it.');
    await submit(payer, 'Send trade');
    await expect(payer.locator('#error-summary')).toContainText('This trade would take your available credit below zero.');
    await payer.goto(home);
    await expect(balance).toHaveText(before, { useInnerText: true });
  } finally {
    await Promise.all([...pages.map(page => page.close()), instance.stop()]);
  }
});
