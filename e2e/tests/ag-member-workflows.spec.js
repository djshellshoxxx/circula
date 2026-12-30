// Mission J: Complete end-to-end member, marketplace, governance, privacy,
// account recovery, and mobile accessibility workflows against a live Circula
// instance, verified directly against the real SQLite database via
// `circula verify-ledger`, `circula state-commit`, and `circula econ-reconcile`.
const fs = require('fs');
const os = require('os');
const path = require('path');
const { execFileSync } = require('child_process');
const { test, expect } = require('@playwright/test');
const { expectNoAxeViolations } = require('../fixtures');
const gs = require('../global-setup');

const { register, login, submit, SETUP_SECRET } = gs.helpers;
const SLUG = 'cedar';
const BASE = `/n/${SLUG}`;
const USERS = {
  founder: 'founder@example.org',
  maya: 'maya@example.org',
  sam: 'sam@example.org',
};

test.describe.configure({ mode: 'serial' });

let dir;
let dbPath;
let binPath;
let inst;
const signedIn = {};
let tradePath;

test.beforeAll(async ({ browser }) => {
  test.setTimeout(120_000);
  dir = fs.mkdtempSync(path.join(os.tmpdir(), 'circula-ag-e2e-'));
  dbPath = path.join(dir, 'circula.db');
  binPath = path.resolve(process.env.CIRCULA_BIN || path.join(__dirname, '..', '..', 'bin', 'circula'));
  inst = await gs.startInstance({}, { dir });

  // 1. Founder registers, signs in, and creates approval-mode network.
  const ctx = await browser.newContext({ baseURL: inst.base, bypassCSP: true });
  const p = await ctx.newPage();
  await register(p, USERS.founder);
  await login(p, USERS.founder);
  await p.goto('/setup');
  await p.getByLabel('Setup secret').fill(SETUP_SECRET);
  await p.getByLabel('Network name').fill('Cedar Commons');
  await p.getByLabel('Web address name').fill(SLUG);
  await p.getByLabel('Your display name in this network').fill('Founder Alex');
  await p.getByLabel('Credit unit name').fill('credit');
  await p.getByLabel('Default credit limit per member').fill('100.00');
  await p.getByLabel('Sign-up grant').fill('0.00');
  await p.getByLabel('How people join').selectOption('approval');
  await submit(p, 'Create network');
  await expect(p).toHaveURL(new RegExp(`${BASE}/$`));

  // Verify account recovery codes flow.
  await p.goto('/account/recovery-codes');
  await expect(p.locator('h1')).toHaveText('Recovery codes');
  await p.getByLabel('Current password').fill('correct horse battery staple');
  await submit(p, 'Make new recovery codes');
  await expect(p.locator('main')).toContainText(/code/i);

  signedIn.founder = await ctx.storageState();
  await ctx.close();
});

test.afterAll(async () => {
  if (inst) await inst.stop();
  if (dir) fs.rmSync(dir, { recursive: true, force: true });
});

async function asUser(browser, who, viewport) {
  const opts = { baseURL: inst.base, bypassCSP: true, storageState: signedIn[who] };
  if (viewport) opts.viewport = viewport;
  const ctx = await browser.newContext(opts);
  return { ctx, page: await ctx.newPage() };
}

test('Mission J.1: member registration, approval workflow, and reviewer grant', async ({ browser }) => {
  // Maya requests to join.
  const mayaCtx = await browser.newContext({ baseURL: inst.base, bypassCSP: true });
  const maya = await mayaCtx.newPage();
  await register(maya, USERS.maya);
  await login(maya, USERS.maya);
  await maya.goto(`${BASE}/join`);
  await maya.getByLabel('Your display name').fill('Maya Baker');
  await submit(maya, 'Request to join');
  await expect(maya.locator('h1')).toHaveText('Waiting for approval');
  signedIn.maya = await mayaCtx.storageState();
  await mayaCtx.close();

  // Sam requests to join.
  const samCtx = await browser.newContext({ baseURL: inst.base, bypassCSP: true });
  const sam = await samCtx.newPage();
  await register(sam, USERS.sam);
  await login(sam, USERS.sam);
  await sam.goto(`${BASE}/join`);
  await sam.getByLabel('Your display name').fill('Sam Carpenter');
  await submit(sam, 'Request to join');
  await expect(sam.locator('h1')).toHaveText('Waiting for approval');
  signedIn.sam = await samCtx.storageState();
  await samCtx.close();

  // Founder approves both and grants Sam the reviewer role.
  const { ctx: fCtx, page: founder } = await asUser(browser, 'founder');
  for (const name of ['Maya Baker', 'Sam Carpenter']) {
    await founder.goto(`${BASE}/admin/members?status=pending`);
    await founder.getByRole('link', { name: `Approve ${name}` }).click();
    await submit(founder, 'Approve');
    await expect(founder.locator('#flash')).toBeVisible();
  }
  await founder.goto(`${BASE}/admin/members?status=active`);
  await founder.getByRole('link', { name: 'Make dispute reviewer Sam Carpenter' }).click();
  await submit(founder, 'Make dispute reviewer');
  await expect(founder.locator('#flash')).toBeVisible();
  await fCtx.close();
});

test('Mission J.2: listing creation, discovery, price filter, reservation, settlement, and cancellation', async ({ browser }) => {
  // Maya verifies credit allowance and creates an offer listing.
  const { ctx: mCtx, page: maya } = await asUser(browser, 'maya');
  await maya.goto(`${BASE}/`);
  const mayaBal = maya.getByRole('region', { name: 'Your balance', exact: true });
  await expect(mayaBal).toContainText('0.00');
  await expect(mayaBal).toContainText('100.00');

  await maya.goto(`${BASE}/listings/new`);
  await maya.locator('input[name="title"]').fill('Sourdough bread loaf');
  await maya.locator('textarea[name="description"]').fill('Fresh weekly sourdough bake');
  await maya.locator('input[name="price"]').fill('12.50');
  await submit(maya, 'Publish listing');
  await expect(maya.locator('main')).toContainText('Sourdough bread loaf');
  await mCtx.close();

  // Sam discovers the listing via price filter, opens detail, and proposes a 12.50 payment.
  const { ctx: sCtx, page: sam } = await asUser(browser, 'sam');
  await sam.goto(`${BASE}/listings?min_price=10.00&max_price=15.00`);
  await expect(sam.locator('main')).toContainText('Sourdough bread loaf');
  await sam.getByRole('link', { name: /Sourdough bread loaf/i }).first().click();
  await expect(sam.locator('main')).toContainText('Fresh weekly sourdough bake');

  await sam.goto(`${BASE}/trades/new`);
  await sam.getByLabel('Who is the trade with?', { exact: true }).selectOption({ label: 'Maya Baker' });
  await sam.getByLabel('Amount', { exact: true }).fill('12.50');
  await sam.locator('input[name="note"], textarea[name="note"]').first().fill('Two sourdough loaves');
  await submit(sam, 'Review trade');
  await submit(sam, 'Send trade');
  await expect(sam).toHaveURL(new RegExp(`${BASE}/trades/[^/]+$`));
  tradePath = new URL(sam.url()).pathname;

  // Verify Sam's outgoing reservation reduces available credit from 100.00 to 87.50 before settlement.
  await sam.goto(`${BASE}/`);
  await expect(sam.getByRole('region', { name: 'Your balance', exact: true })).toContainText('87.50');
  await sCtx.close();

  // Maya accepts the trade -> atomic settlement (+12.50), then proposes & cancels a 5.00 trade.
  const { ctx: mCtx2, page: maya2 } = await asUser(browser, 'maya');
  await maya2.goto(`${tradePath}/accept`);
  await submit(maya2, 'Confirm and accept');
  await expect(maya2.locator('#flash')).toContainText('Trade completed.');

  await maya2.goto(`${BASE}/`);
  await expect(maya2.getByRole('region', { name: 'Your balance', exact: true })).toContainText('12.50');

  // Propose and cancel a 5.00 trade to verify cancellation leaves balance unchanged.
  await maya2.goto(`${BASE}/trades/new`);
  await maya2.getByLabel('Who is the trade with?', { exact: true }).selectOption({ label: 'Sam Carpenter' });
  await maya2.getByLabel('Amount', { exact: true }).fill('5.00');
  await submit(maya2, 'Review trade');
  await submit(maya2, 'Send trade');
  const cancelTradePath = new URL(maya2.url()).pathname;
  await maya2.goto(cancelTradePath);
  await maya2.getByRole('link', { name: 'Cancel this proposal' }).click();
  await maya2.locator('main form button[type="submit"]').first().click();
  await maya2.waitForLoadState('load');
  await maya2.goto(`${BASE}/`);
  await expect(maya2.getByRole('region', { name: 'Your balance', exact: true })).toContainText('12.50');
  await mCtx2.close();

  // Sam verifies exact zero-sum opposite balance (-12.50).
  const { ctx: sCtx2, page: sam2 } = await asUser(browser, 'sam');
  await sam2.goto(`${BASE}/`);
  await expect(sam2.getByRole('region', { name: 'Your balance', exact: true })).toContainText('In debt by 12.50 credits');
  await sCtx2.close();
});

test('Mission J.3: dispute filing, governance hub/proposals/reviewers/delegations, and privacy hub', async ({ browser }) => {
  // Sam submits a community governance proposal, views reviewers, and files a dispute on the settled trade.
  const { ctx: sCtx, page: sam } = await asUser(browser, 'sam');
  await sam.goto(`${BASE}/governance`);
  await expect(sam.locator('h1')).toHaveText('Governance');
  await expectNoAxeViolations(sam, 'governance hub (member)');

  await sam.goto(`${BASE}/governance/proposals`);
  await sam.locator('select[name="category"]').selectOption('community_rule');
  await sam.locator('input[name="title"]').fill('Expand weekly farmers market hours');
  await sam.locator('textarea[name="body"]').fill('Keep the Saturday mutual-credit stall open two hours longer.');
  await sam.locator('textarea[name="rationale"]').fill('Helps new members discover listings and settle genuine local trades.');
  await sam.locator('main form button[type="submit"]').first().click();
  await sam.waitForLoadState('load');
  await expect(sam.locator('main')).toContainText('Expand weekly farmers market hours');

  await sam.goto(`${BASE}/governance/reviewers`);
  await expect(sam.locator('h1')).toBeVisible();

  await sam.goto(`${tradePath}/dispute`);
  await sam.getByLabel('What went wrong?', { exact: true }).fill('One loaf was missing from the pickup basket.');
  await submit(sam, 'Review dispute');
  await submit(sam, 'Open dispute');
  await expect(sam).toHaveURL(new RegExp(`${BASE}/disputes/[^/]+$`));
  const disputePath = new URL(sam.url()).pathname;
  await sCtx.close();

  // Founder verifies delegations, break-glass accountability, review queue summary, and dispute detail.
  const { ctx: fCtx, page: founder } = await asUser(browser, 'founder');
  await founder.goto(`${BASE}/admin/delegations`);
  await expect(founder.locator('h1')).toBeVisible();
  await founder.goto(`${BASE}/admin/break-glass`);
  await expect(founder.locator('h1')).toBeVisible();
  await founder.goto(`${BASE}/review`);
  await expect(founder.locator('main')).toContainText('Dispute: Not delivered');
  await expect(founder.locator('main')).toContainText('Open, waiting for a reviewer');
  await founder.goto(disputePath);
  await expect(founder.locator('main')).toContainText('One loaf was missing from the pickup basket.');
  await fCtx.close();

  // Maya visits Privacy hub & checks data export controls.
  const { ctx: mCtx, page: maya } = await asUser(browser, 'maya');
  await maya.goto(`${BASE}/privacy`);
  await expect(maya.locator('h1')).toBeVisible();
  await expectNoAxeViolations(maya, 'privacy hub (member)');
  await mCtx.close();
});

let downloadedEvidencePath;
const SECRET_MSG_TEXT = 'Pickup ready at 5pm on the cedar porch';

test('Mission J.4: live economics overview, audited sponsorship policy activation, and atomic debt-only Sponsorship Credit donation', async ({ browser }) => {
  // Maya inspects /economics (default-off posture & deterministic standing).
  const { ctx: mCtx, page: maya } = await asUser(browser, 'maya');
  await maya.goto(`${BASE}/economics`);
  await expect(maya.locator('h1')).toBeVisible();
  await expect(maya.locator('main')).toContainText(/Disabled \(default-off\)/i);
  await expectNoAxeViolations(maya, 'economics overview (member)');
  await mCtx.close();

  // Founder enables debt-only Sponsorship Credit via audited /admin/economics form.
  const { ctx: fCtx, page: founder } = await asUser(browser, 'founder');
  await founder.goto(`${BASE}/admin/economics`);
  await expect(founder.locator('h1')).toBeVisible();
  await expectNoAxeViolations(founder, 'admin economics controls');
  await founder.locator('#f-sponsorship_enabled').check();
  await founder.locator('#f-policy_reason').fill('Enable pilot debt-only Sponsorship Credit for Cedar Commons.');
  await submit(founder, 'Save Economic Policy');
  await expect(founder.locator('#flash')).toContainText(/saved|updated|policy/i);
  await fCtx.close();

  // Maya visits /sponsorship, sees Sam's 12.50 debt ceiling, and donates 2.50 credits toward Sam's debt!
  const { ctx: mCtx2, page: maya2 } = await asUser(browser, 'maya');
  await maya2.goto(`${BASE}/sponsorship`);
  await expect(maya2.locator('h1')).toBeVisible();
  await expect(maya2.locator('main')).toContainText('Sam Carpenter');
  await expect(maya2.locator('main')).toContainText('12.50');
  await expectNoAxeViolations(maya2, 'sponsorship credit (member)');
  const samOptVal = await maya2.locator('select[name="recipient_member_id"] option', { hasText: 'Sam Carpenter' }).first().getAttribute('value');
  expect(samOptVal).toBeTruthy();
  await maya2.locator('select[name="recipient_member_id"]').selectOption(samOptVal);
  await maya2.locator('input[name="amount"]').fill('2.50');
  await maya2.locator('input[name="reason"]').fill('Thank you for the community carpentry help');
  await submit(maya2, 'Donate Sponsorship Credit');
  await expect(maya2.locator('#flash')).toContainText(/2\.50/);

  // Verify Maya's live balance dropped from 12.50 -> 10.00.
  await maya2.goto(`${BASE}/`);
  await expect(maya2.getByRole('region', { name: 'Your balance', exact: true })).toContainText('10.00');
  await mCtx2.close();

  // Verify Sam's live debt decreased atomically from -12.50 -> -10.00 (strict zero-sum!).
  const { ctx: sCtx, page: sam } = await asUser(browser, 'sam');
  await sam.goto(`${BASE}/`);
  await expect(sam.getByRole('region', { name: 'Your balance', exact: true })).toContainText('In debt by 10.00 credits');
  await sCtx.close();
});

test('Mission J.5: selective disclosure JSON export and zero-escrow X25519 forward-secret ephemeral messaging', async ({ browser }) => {
  // Maya generates & downloads a signed circula.disclosure.v1 JSON bundle.
  const { ctx: mCtx, page: maya } = await asUser(browser, 'maya');
  await maya.goto(`${BASE}/privacy/disclosure`);
  await expect(maya.locator('h1')).toBeVisible();
  await expect(maya.locator('main')).toContainText(/Delayed Activity Summary/i);
  await expectNoAxeViolations(maya, 'selective disclosure (member)');

  await maya.locator('select[name="purpose"]').selectOption('balance_attestation');
  await maya.locator('input[name="audience"]').fill('cedar-credit-union-2026');
  await maya.locator('input[name="fields"][value="balance"]').check();
  await maya.locator('input[name="fields"][value="effective_limit"]').check();
  await maya.locator('#f-consent').check();
  const [discDownload] = await Promise.all([
    maya.waitForEvent('download'),
    maya.getByRole('button', { name: 'Export signed disclosure bundle (JSON)' }).click(),
  ]);
  const discPath = path.join(dir, 'disclosure.json');
  await discDownload.saveAs(discPath);
  const discJSON = JSON.parse(fs.readFileSync(discPath, 'utf8'));
  expect(discJSON.schema_version || discJSON.bundle?.schema_version).toMatch(/circula\.disclosure\.v1/);
  await mCtx.close();

  // Sam generates a one-time X25519 keypair in memory (zero DB storage).
  const { ctx: sCtx, page: sam } = await asUser(browser, 'sam');
  await sam.goto(`${BASE}/privacy/messages`);
  await expect(sam.locator('h1')).toBeVisible();
  await expectNoAxeViolations(sam, 'ephemeral messages (member)');
  await submit(sam, 'Generate one-time X25519 key pair');
  const keyCodes = await sam.locator('[aria-labelledby="ag-msg-generated"] dd code').allTextContents();
  expect(keyCodes.length).toBe(2);
  const [samPubHex, samPrivHex] = keyCodes.map((s) => s.trim());
  expect(samPubHex).toMatch(/^[0-9a-f]{64}$/);
  expect(samPrivHex).toMatch(/^[0-9a-f]{64}$/);
  await sCtx.close();

  // Maya encrypts & sends an ephemeral 24h message to Sam's X25519 public key.
  const { ctx: mCtx2, page: maya2 } = await asUser(browser, 'maya');
  await maya2.goto(`${BASE}/privacy/messages`);
  const samRecipVal = await maya2.locator('select[name="recipient_member_id"] option', { hasText: 'Sam Carpenter' }).first().getAttribute('value');
  expect(samRecipVal).toBeTruthy();
  await maya2.locator('select[name="recipient_member_id"]').selectOption(samRecipVal);
  await maya2.locator('input[name="recipient_pubkey_hex"]').fill(samPubHex);
  await maya2.locator('textarea[name="plaintext"]').fill(SECRET_MSG_TEXT);
  await maya2.locator('select[name="ttl"]').selectOption('24h');
  await submit(maya2, 'Encrypt and send message');
  await expect(maya2.locator('#flash')).toContainText(/encrypted|sent/i);
  await mCtx2.close();

  // Sam reloads /privacy/messages, sees the encrypted envelope, and decrypts transiently in-memory.
  const { ctx: sCtx2, page: sam2 } = await asUser(browser, 'sam');
  await sam2.goto(`${BASE}/privacy/messages`);
  await expect(sam2.locator('main')).toContainText('Maya Baker');
  await expect(sam2.locator('main')).not.toContainText(SECRET_MSG_TEXT);
  const msgOptVal = await sam2.locator('select[name="message_id"] option:not([value=""])').first().getAttribute('value');
  expect(msgOptVal).toBeTruthy();
  await sam2.locator('select[name="message_id"]').selectOption(msgOptVal);
  await sam2.locator('input[name="private_key_hex"]').fill(samPrivHex);
  await submit(sam2, 'Decrypt message in memory');
  await expect(sam2.locator('[aria-labelledby="ag-msg-decrypted"]')).toContainText(SECRET_MSG_TEXT);
  await sCtx2.close();
});

test('Mission J.6: verifiable state integrity UI, RFC 6962 inclusion proof, evidence download, recovery accountability & API tokens', async ({ browser }) => {
  // Maya inspects /integrity, runs RFC 6962 inclusion proof for the settled trade, and downloads evidence.json.
  const { ctx: mCtx, page: maya } = await asUser(browser, 'maya');
  await maya.goto(`${BASE}/integrity`);
  await expect(maya.locator('h1')).toBeVisible();
  await expect(maya.locator('main')).toContainText('Status: Verified (0 anomalies)');
  await expect(maya.locator('main')).toContainText(/NOT provide prevention against a malicious operator/i);
  await expectNoAxeViolations(maya, 'verifiable state integrity (member)');

  const settledTxID = tradePath.split('/').pop();
  await maya.locator('#f-entry').fill(settledTxID);
  await maya.getByRole('button', { name: 'Compute inclusion proof' }).click();
  await maya.waitForLoadState('load');
  await expect(maya.locator('main')).toContainText('Inclusion proof status: Verified');

  const [evDownload] = await Promise.all([
    maya.waitForEvent('download'),
    maya.getByRole('link', { name: /Download evidence bundle/i }).click(),
  ]);
  downloadedEvidencePath = path.join(dir, 'circula-evidence.json');
  await evDownload.saveAs(downloadedEvidencePath);

  // Maya visits community-readable Operator Accountability & Recovery Quorum view.
  await maya.goto(`${BASE}/governance/accountability`);
  await expect(maya.locator('h1')).toBeVisible();
  await expectNoAxeViolations(maya, 'operator accountability (member)');
  await mCtx.close();

  // Founder visits admin recovery quorum diagnostics & #239 /account/tokens UI.
  const { ctx: fCtx, page: founder } = await asUser(browser, 'founder');
  await founder.goto(`${BASE}/admin/recovery-quorum`);
  await expect(founder.locator('h1')).toBeVisible();
  await expect(founder.locator('main')).not.toContainText('One loaf was missing');
  await expectNoAxeViolations(founder, 'admin recovery quorum diagnostics');

  await founder.goto('/account/tokens');
  await expect(founder.locator('h1')).toBeVisible();
  await expectNoAxeViolations(founder, 'account API tokens (#239)');
  await fCtx.close();
});

test('Mission J.7: mobile viewport (390x844) accessibility & zero overflow + offline CLI & zero-plaintext SQLite verification', async ({ browser }) => {
  const { ctx: mCtx, page: maya } = await asUser(browser, 'maya', { width: 390, height: 844 });
  for (const p of [
    `${BASE}/`,
    `${BASE}/listings`,
    `${BASE}/governance`,
    `${BASE}/privacy`,
    `${BASE}/economics`,
    `${BASE}/sponsorship`,
    `${BASE}/privacy/disclosure`,
    `${BASE}/privacy/messages`,
    `${BASE}/integrity`,
    `${BASE}/governance/accountability`,
  ]) {
    await maya.goto(p);
    await expect(maya.locator('h1')).toHaveCount(1);
    const overflow = await maya.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    expect(overflow, `mobile horizontal overflow on ${p}`).toBeLessThanOrEqual(1);
    await expectNoAxeViolations(maya, `mobile ${p}`);
  }
  await mCtx.close();

  // Stop server cleanly so SQLite WAL is checkpointed and .lock is released before offline CLI verification.
  await inst.stop();
  inst = null;

  // Verify ZERO plaintext leakage of ephemeral encrypted message anywhere in the raw SQLite file!
  const rawDBBytes = fs.readFileSync(dbPath);
  expect(rawDBBytes.includes(Buffer.from(SECRET_MSG_TEXT, 'utf8'))).toBe(false);

  // Verify REAL persisted economic state, cryptographic StateCommitment, offline evidence, and economic reconciliation via CLI!
  const env = {
    ...process.env,
    CIRCULA_DATABASE: dbPath,
    CIRCULA_BACKUP_REQUIRE_ENCRYPTION: 'false', // synthetic e2e data only (OPS-019)
    CIRCULA_BACKUP_ALLOW_PLAINTEXT_SYNTHETIC: 'true',
  };
  const verifyOut = execFileSync(binPath, ['verify-ledger', '-network', SLUG], { env, encoding: 'utf8' });
  expect(verifyOut).toMatch(/ok|passed|0 finding|verified/i);

  const commitRaw = execFileSync(binPath, ['state-commit', '-network', SLUG, '-json'], { env, encoding: 'utf8' });
  const commitJSON = JSON.parse(commitRaw);
  expect(Array.isArray(commitJSON.reports)).toBe(true);
  expect(commitJSON.reports.length).toBe(1);
  const rep = commitJSON.reports[0];
  expect(rep.commitment.commitment_hash).toMatch(/^[0-9a-f]{64}$/);
  expect(rep.commitment.entry_count).toBeGreaterThanOrEqual(4);
  expect(rep.anomalies ?? []).toEqual([]);

  const offlineVerifyOut = execFileSync(binPath, ['state-verify-offline', '-in', downloadedEvidencePath, '-json'], { env, encoding: 'utf8' });
  const offlineVerifyJSON = JSON.parse(offlineVerifyOut);
  expect(offlineVerifyJSON.ok).toBe(true);
  expect(offlineVerifyJSON.failures ?? []).toEqual([]);

  const econRaw = execFileSync(binPath, ['econ-reconcile', '-network', SLUG, '-json'], { env, encoding: 'utf8' });
  const econJSON = JSON.parse(econRaw);
  expect(econJSON.ok).toBe(true);
  expect(econJSON.zero_sum_ok).toBe(true);
  expect(econJSON.balances_sum_exact).toBe('0');
  expect(econJSON.entries_sum_exact).toBe('0');
  expect(econJSON.sponsorship_count).toBe(1);
});
