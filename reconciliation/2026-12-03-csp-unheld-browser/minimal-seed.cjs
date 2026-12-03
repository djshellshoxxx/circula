'use strict';
const fs = require('fs');
const path = require('path');
const source = process.env.CSP_QA_SOURCE;
const stateDir = path.join(source, 'e2e/.state');
const { chromium } = require(path.join(source, 'e2e/node_modules/@playwright/test'));
const { chromiumExecutable } = require(path.join(source, 'e2e/launch.js'));
// Importing these named properties is safe at the pinned revision. Never call the default export.
const { startInstance, helpers } = require(path.join(source, 'e2e/global-setup.js'));
const { register, login, SETUP_SECRET } = helpers;
const record = (event) => fs.appendFileSync(process.env.CSP_QA_EVIDENCE,
  JSON.stringify({ ...event, pid: process.pid }) + '\n', { mode: 0o600 });

module.exports = async function minimalSeed() {
  if (fs.existsSync(stateDir)) throw new Error('refusing to replace an existing e2e/.state');
  fs.mkdirSync(stateDir, { mode: 0o700 });
  fs.writeFileSync(path.join(stateDir, 'qa-owner'), process.env.CSP_QA_OWNER, { mode: 0o600 });
  let instance;
  let browser;
  let seedDeadline;
  let cleanupPromise;
  const cleanup = () => cleanupPromise ||= (async () => {
    clearTimeout(seedDeadline);
    try { if (browser) await browser.close(); } finally {
      try { if (instance) await instance.stop(); } finally {
        if (fs.existsSync(stateDir)) {
          if (fs.readFileSync(path.join(stateDir, 'qa-owner'), 'utf8') !== process.env.CSP_QA_OWNER)
            throw new Error('refusing to remove fixture state owned by another process');
          fs.rmSync(stateDir, { recursive: true, force: true });
        }
      }
    }
  })();
  // Form submission uses a navigation expectation so the minimal seed never races the next form.
  const submit = async (page, name) => {
    await Promise.all([
      page.waitForURL((url) => !['/register', '/login', '/setup', '/n/demo/join'].includes(url.pathname)),
      page.getByRole('button', { name, exact: true }).click(),
    ]);
  };
  try {
    record({ kind: 'seed', invokedExports: ['startInstance', 'helpers.register', 'helpers.login'], defaultExportInvoked: false });
    seedDeadline = setTimeout(() => {
      record({ kind: 'seed-timeout', milliseconds: 120_000 });
      cleanup().catch(() => {});
    }, 120_000);
    instance = await startInstance({}, { dir: process.env.CSP_QA_SERVER_DIR });
    browser = await chromium.launch({
      timeout: 30_000,
      executablePath: chromiumExecutable(),
      args: ['--no-sandbox', '--disable-gpu', '--disable-dev-shm-usage'],
    });
    const base = instance.base;
    const users = { admin: 'admin@example.org', alice: 'alice@example.org' };
    const slug = 'demo';
    const watch = (context) => {
      context.setDefaultTimeout(15_000);
      context.setDefaultNavigationTimeout(15_000);
      context.on('request', (request) => record({ kind: 'request', stage: 'seed', pathname: new URL(request.url()).pathname,
        method: request.method() }));
      context.on('response', (response) => record({ kind: 'seed-response', pathname: new URL(response.url()).pathname,
        method: response.request().method(), status: response.status() }));
    };
    const admin = await browser.newContext({ baseURL: base, bypassCSP: false });
    watch(admin);
    const page = await admin.newPage();
    await register(page, users.admin);
    await login(page, users.admin);
    await page.goto('/setup');
    await page.getByLabel('Setup secret').fill(SETUP_SECRET);
    await page.getByLabel('Network name').fill('Bounded CSP QA');
    await page.getByLabel('Web address name').fill(slug);
    await page.getByLabel('Your display name in this network').fill('Dana Admin');
    await page.getByLabel('Credit unit name').fill('credit');
    await page.getByLabel('Default credit limit per member').fill('100.00');
    await page.getByLabel('Sign-up grant').fill('0.00');
    await page.locator('#f-join_mode').selectOption('open');
    await submit(page, 'Create network');
    if (new URL(page.url()).pathname !== `/n/${slug}/`) throw new Error('network setup did not reach the dashboard');
    await admin.storageState({ path: path.join(stateDir, 'admin.json') });
    await admin.close();

    const alice = await browser.newContext({ baseURL: base, bypassCSP: false });
    watch(alice);
    const member = await alice.newPage();
    await register(member, users.alice);
    await login(member, users.alice);
    await member.goto(`/n/${slug}/join`);
    await member.getByLabel('Your display name', { exact: true }).fill('Alice Member');
    await submit(member, 'Join the network');
    if (new URL(member.url()).pathname !== `/n/${slug}/`) throw new Error('Alice did not reach the dashboard');
    await alice.storageState({ path: path.join(stateDir, 'alice.json') });
    await alice.close();
    fs.writeFileSync(path.join(stateDir, 'state.json'), JSON.stringify({ base, slug, users }), { mode: 0o600 });
    await browser.close();
    browser = null;
    clearTimeout(seedDeadline);
    return cleanup;
  } catch (error) {
    await cleanup();
    throw error;
  }
};
