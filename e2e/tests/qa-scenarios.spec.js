// QA-017, QA-018, QA-019, QA-022, QA-023: real-browser end-to-end acceptance
// scenarios running against isolated private Circula instances so each test
// exercises full user flows without mutating the shared seeded database.
const { test, expect } = require('../fixtures');
const {
  startInstance,
  helpers: { register, login, submit, SETUP_SECRET, SLUG },
} = require('../global-setup');

async function bootstrapNetwork(browser, instance, { name = 'Scenario Circle', limit = '100.00' } = {}) {
  const home = `/n/${SLUG}`;
  const pages = [];
  const closePages = () => Promise.all(pages.map((p) => p.close().catch(() => {})));
  async function newPage() {
    const page = await browser.newPage({ baseURL: instance.base });
    pages.push(page);
    return page;
  }
  try {
    const admin = await newPage();
    await register(admin, 'founder@example.org');
    await login(admin, 'founder@example.org');
    await admin.goto('/setup');
    await admin.getByLabel('Setup secret').fill(SETUP_SECRET);
    await admin.getByLabel('Network name').fill(name);
    await admin.getByLabel('Web address name').fill(SLUG);
    await admin.getByLabel('Your display name in this network').fill('Founder');
    await admin.getByLabel('Credit unit name').fill('credit');
    await admin.getByLabel('Default credit limit per member').fill(limit);
    await admin.getByLabel('Sign-up grant').fill('0.00');
    await submit(admin, 'Create network');

    async function inviteAndJoin(email, displayName, { acceptTerms = false } = {}) {
      await admin.goto(`${home}/admin/invitations`);
      await submit(admin, 'Create invitation link');
      const invite = new URL((await admin.locator('#flash code').innerText()).trim());
      const member = await newPage();
      await register(member, email);
      await login(member, email);
      await member.goto(invite.pathname);
      await member.getByLabel('Your display name').fill(displayName);
      if (acceptTerms) {
        await member.getByLabel('I have read and accept these terms').check();
      }
      await submit(member, 'Join the network');
      return member;
    }

    return { admin, home, newPage, inviteAndJoin, closePages };
  } catch (err) {
    await closePages();
    throw err;
  }
}

test('QA-017: invite join with terms acceptance lands on network dashboard', async ({ browser }) => {
  const instance = await startInstance();
  let net;
  try {
    net = await bootstrapNetwork(browser, instance, { name: 'Terms Circle' });
    // Admin publishes network terms v1.
    await net.admin.goto(`${net.home}/admin/terms`);
    await net.admin.getByLabel('Terms text').fill('Version 1 community mutual-credit terms for members.');
    await submit(net.admin, 'Publish new version');
    await expect(net.admin.locator('#flash')).toBeVisible();

    // Admin creates an invitation link.
    await net.admin.goto(`${net.home}/admin/invitations`);
    await submit(net.admin, 'Create invitation link');
    const invite = new URL((await net.admin.locator('#flash code').innerText()).trim());

    // Invitee registers, opens invite, tries joining without ticking terms -> refused, then ticks terms -> succeeds.
    const cara = await net.newPage();
    await register(cara, 'cara@example.org');
    await login(cara, 'cara@example.org');
    await cara.goto(invite.pathname);
    await expect(cara.locator('main')).toContainText('Version 1 community mutual-credit terms');
    await cara.getByLabel('Your display name').fill('Cara Member');
    await submit(cara, 'Join the network');
    await expect(cara.locator('#error-summary')).toBeVisible();

    await cara.getByLabel('I have read and accept these terms').check();
    await submit(cara, 'Join the network');

    // Lands on the network dashboard with clean zero balance and appears in the directory.
    await expect(cara).toHaveURL(new RegExp(`${net.home}/?$`));
    const balance = cara.getByRole('region', { name: 'Your balance', exact: true });
    await expect(balance).toContainText('Level, zero credits');

    await net.admin.goto(`${net.home}/directory`);
    await expect(net.admin.locator('main')).toContainText('Cara Member');
  } finally {
    await Promise.all([net ? net.closePages() : Promise.resolve(), instance.stop()]);
  }
});

test('QA-018: listing to trade completion updates balances, history, and own audit logs', async ({ browser }) => {
  const instance = await startInstance();
  let net;
  try {
    net = await bootstrapNetwork(browser, instance, { name: 'Trade Circle' });
    const alice = await net.inviteAndJoin('alice@example.org', 'Alice Offerer');
    const bob = await net.inviteAndJoin('bob@example.org', 'Bob Buyer');

    // Alice publishes an offer listing.
    await alice.goto(`${net.home}/listings/new`);
    await alice.getByLabel('Title').fill('Tool sharpening');
    await alice.getByLabel('Description (optional)').fill('Sharpen garden shears and secateurs');
    await alice.getByLabel('Price (optional)').fill('12.50');
    await submit(alice, 'Publish listing');
    await expect(alice.locator('#flash')).toBeVisible();

    // Bob starts a trade directly from Alice's listing.
    await bob.goto(`${net.home}/listings`);
    await expect(bob.locator('main')).toContainText('Tool sharpening');
    await Promise.all([
      bob.waitForLoadState('load'),
      bob.getByRole('link', { name: 'Propose a trade about Tool sharpening' }).click(),
    ]);
    await bob.getByLabel('Amount', { exact: true }).fill('12.50');
    await submit(bob, 'Review trade');
    await submit(bob, 'Send trade');
    await expect(bob).toHaveURL(new RegExp(`${net.home}/trades/[^/]+$`));
    const tradePath = new URL(bob.url()).pathname;

    // Alice accepts the trade via the review-and-accept UI.
    await alice.goto(tradePath);
    await Promise.all([
      alice.waitForLoadState('load'),
      alice.getByRole('link', { name: 'Review and accept', exact: true }).click(),
    ]);
    await submit(alice, 'Confirm and accept');
    await expect(alice.locator('#flash')).toContainText('Trade completed.');

    // Verify equal-and-opposite balances on both dashboards.
    await alice.goto(net.home);
    await expect(alice.getByRole('region', { name: 'Your balance', exact: true })).toContainText('In credit by 12.50 credits');
    await bob.goto(net.home);
    await expect(bob.getByRole('region', { name: 'Your balance', exact: true })).toContainText('In debt by 12.50 credits');

    // Verify history rows for both parties.
    await alice.goto(`${net.home}/history`);
    await expect(alice.locator('main')).toContainText('You received 12.50 credits from Bob Buyer');
    await bob.goto(`${net.home}/history`);
    await expect(bob.locator('main')).toContainText('You paid Alice Offerer 12.50 credits');

    // Verify own audit log entries exist for both parties.
    await alice.goto(`${net.home}/audit`);
    await expect(alice.locator('main table tbody tr')).not.toHaveCount(0);
    await bob.goto(`${net.home}/audit`);
    await expect(bob.locator('main table tbody tr')).not.toHaveCount(0);
  } finally {
    await Promise.all([net ? net.closePages() : Promise.resolve(), instance.stop()]);
  }
});

test('QA-019: scripted proposal decline restores reserved credit with no posting', async ({ browser }) => {
  const instance = await startInstance();
  let net;
  try {
    net = await bootstrapNetwork(browser, instance, { name: 'Decline Circle', limit: '100.00' });
    const alice = await net.inviteAndJoin('alice@example.org', 'Alice Peer');
    const bob = await net.inviteAndJoin('bob@example.org', 'Bob Proposer');

    // Bob proposes an outgoing payment of 25.00 credits -> reserved rises to 25.00, available drops to 75.00.
    await bob.goto(`${net.home}/trades/new`);
    await bob.getByLabel('Who is the trade with?', { exact: true }).selectOption({ label: 'Alice Peer' });
    await bob.getByLabel('Amount', { exact: true }).fill('25.00');
    await submit(bob, 'Review trade');
    await submit(bob, 'Send trade');
    const tradePath = new URL(bob.url()).pathname;

    await bob.goto(net.home);
    const bobBalance = bob.getByRole('region', { name: 'Your balance', exact: true });
    await expect(bobBalance).toContainText('25.00 credits');
    await expect(bobBalance).toContainText('75.00 credits');

    // Alice declines the proposal.
    await alice.goto(tradePath);
    await Promise.all([
      alice.waitForLoadState('load'),
      alice.getByRole('link', { name: 'Decline', exact: true }).click(),
    ]);
    await submit(alice, 'Decline this trade');
    await expect(alice.locator('main')).toContainText('Declined');

    // Bob's credit reservation is restored and history records Declined with zero ledger posting.
    await bob.goto(net.home);
    await expect(bobBalance).toContainText('Level, zero credits');
    await expect(bobBalance).toContainText('100.00 credits');
    await bob.goto(`${net.home}/history`);
    await expect(bob.locator('main')).toContainText('Declined');
    await expect(bob.locator('main')).not.toContainText('Ledger reference');
  } finally {
    await Promise.all([net ? net.closePages() : Promise.resolve(), instance.stop()]);
  }
});

test('QA-022: policy credit limit reduction notice appears in member inbox before effect', async ({ browser }) => {
  const instance = await startInstance();
  let net;
  try {
    net = await bootstrapNetwork(browser, instance, { name: 'Policy Circle', limit: '100.00' });
    const member = await net.inviteAndJoin('member@example.org', 'Mira Member');

    // Admin schedules a default credit limit reduction from 100.00 to 50.00.
    await net.admin.goto(`${net.home}/admin/policy`);
    await net.admin.getByLabel('Default credit limit', { exact: true }).fill('50.00');
    await net.admin.getByLabel('Reason for the change', { exact: true }).fill('Seasonal limit adjustment');
    await submit(net.admin, 'Save new version');
    await expect(net.admin.locator('main')).toContainText('Scheduled');

    // Member receives an inbox notice before the effective date and sees the pending change in the policy log.
    await member.goto(`${net.home}/inbox`);
    await expect(member.locator('main')).toContainText('Rule change announced');
    await expect(member.locator('main')).toContainText('A change to the network rules takes effect');
    await member.goto(`${net.home}/policy`);
    await expect(member.locator('main')).toContainText('Seasonal limit adjustment');
  } finally {
    await Promise.all([net ? net.closePages() : Promise.resolve(), instance.stop()]);
  }
});

test('QA-023: member departure cancels open proposal and retains read-only history and export', async ({ browser }) => {
  const instance = await startInstance();
  let net;
  try {
    net = await bootstrapNetwork(browser, instance, { name: 'Departure Circle', limit: '100.00' });
    const alice = await net.inviteAndJoin('alice@example.org', 'Alice Stays');
    const bob = await net.inviteAndJoin('bob@example.org', 'Bob Leaves');

    // Complete one trade so Bob has posted history.
    await bob.goto(`${net.home}/trades/new`);
    await bob.getByLabel('Who is the trade with?', { exact: true }).selectOption({ label: 'Alice Stays' });
    await bob.getByLabel('Amount', { exact: true }).fill('5.00');
    await submit(bob, 'Review trade');
    await submit(bob, 'Send trade');
    const completedPath = new URL(bob.url()).pathname;
    await alice.goto(`${completedPath}/accept`);
    await submit(alice, 'Confirm and accept');

    // Open a second proposal before departure.
    await bob.goto(`${net.home}/trades/new`);
    await bob.getByLabel('Who is the trade with?', { exact: true }).selectOption({ label: 'Alice Stays' });
    await bob.getByLabel('Amount', { exact: true }).fill('10.00');
    await submit(bob, 'Review trade');
    await submit(bob, 'Send trade');
    const openProposalPath = new URL(bob.url()).pathname;

    // Bob visits Leave page, sees self-export offer, confirms, and departs.
    await bob.goto(`${net.home}/leave`);
    await expect(bob.locator('main')).toContainText('Download my data');
    await bob.getByLabel('I understand and want to leave Departure Circle').check();
    await submit(bob, 'Leave this network');

    // Bob's dashboard shows departed state with balance preserved unchanged.
    await bob.goto(net.home);
    await expect(bob.locator('main')).toContainText('left this network');
    await expect(bob.getByRole('region', { name: 'Your balance', exact: true })).toContainText('In debt by 5.00 credits');

    // Bob retains read-only history (privacy-preserving counterparty label after departure) and can download own export archive.
    await bob.goto(`${net.home}/history`);
    await expect(bob.locator('main')).toContainText('You paid another member 5.00 credits');
    await expect(bob.locator('main')).toContainText('Ledger reference 1');
    await expect(bob.locator('main')).toContainText('Cancelled');
    const [download] = await Promise.all([
      bob.waitForEvent('download'),
      bob.getByRole('button', { name: 'Download my transactions', exact: true }).click(),
    ]);
    expect(download.suggestedFilename()).toMatch(/\.zip$/);

    // Open proposal was cancelled and counterparty Alice received a notice.
    await alice.goto(openProposalPath);
    await expect(alice.locator('main')).toContainText('Cancelled');
    await alice.goto(`${net.home}/inbox`);
    await expect(alice.locator('main')).toContainText(/cancel|left/i);
  } finally {
    await Promise.all([net ? net.closePages() : Promise.resolve(), instance.stop()]);
  }
});
