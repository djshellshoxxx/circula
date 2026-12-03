// UX-021, UX-022, UX-038: refused forms retain the right values and correction targets.
// Each scenario owns a real temporary instance so closure cannot affect the shared seed.
const { test, expect } = require('@playwright/test');
const gs = require('../global-setup');
const { register, login, submit, SETUP_SECRET } = gs.helpers;

async function withCircle(browser, slug, check) {
  const instance = await gs.startInstance();
  let context;
  try {
    context = await browser.newContext({ baseURL: instance.base });
    const page = await context.newPage();
    const account = `${slug}@example.org`;
    await register(page, account);
    await login(page, account);
    await page.goto('/setup');
    await page.getByLabel('Setup secret').fill(SETUP_SECRET);
    await page.getByLabel('Network name').fill('Form Correction Circle');
    await page.getByLabel('Web address name').fill(slug);
    await page.getByLabel('Your display name in this network').fill('Form Administrator');
    await page.getByLabel('Credit unit name').fill('credit');
    await page.getByLabel('Default credit limit per member').fill('100.00');
    await page.getByLabel('Sign-up grant').fill('0.00');
    await submit(page, 'Create network');
    const network = `/n/${slug}`;
    await expect(page).toHaveURL((url) => url.pathname === `${network}/`);
    await check(page, network);
  } finally {
    try {
      if (context) await context.close();
    } finally {
      await instance.stop();
    }
  }
}

async function post(page, path, button) {
  const [response] = await Promise.all([
    page.waitForResponse((r) => r.request().method() === 'POST' && new URL(r.url()).pathname === path),
    page.getByRole('button', { name: button, exact: true }).click(),
  ]);
  return response.status();
}

test('network closure errors target their own form and invalid notice cannot announce closure', async ({ browser }) => {
  test.setTimeout(90_000);
  await withCircle(browser, 'closure-correction', async (page, network) => {
    const path = `${network}/admin/network`;
    await page.goto(path);
    const closingReason = page.getByLabel('Reason for closing', { exact: true });
    const pauseReason = page.getByLabel('Reason for pausing', { exact: true });
    const notice = page.getByLabel('Days of notice', { exact: true });
    await page.getByLabel('Type the network address name to confirm', { exact: true }).fill('closure-correction');
    await notice.fill('30');
    expect(await post(page, `${path}/close`, 'Announce the closure')).toBe(422);
    await expect(page.locator('#error-summary')).toBeFocused();
    await expect(closingReason).toHaveAttribute('aria-invalid', 'true');
    await expect(closingReason).toHaveAttribute('id', 'f-close_reason');
    await expect(pauseReason).not.toHaveAttribute('aria-invalid', 'true');
    await expect(pauseReason).toHaveValue('');
    await expect(page.locator('#f-close_reason')).toHaveCount(1);
    await expect(page.locator('#f-suspend_reason')).toHaveCount(1);
    await page.keyboard.press('Tab');
    await expect(page.locator('#error-summary a[href="#f-close_reason"]')).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(closingReason).toBeFocused();

    const reason = 'End this temporary test circle <strong>later</strong>.';
    await closingReason.fill(reason);
    await notice.fill('30x');
    expect(await post(page, `${path}/close`, 'Announce the closure')).toBe(422);
    await expect(notice).toHaveAttribute('aria-invalid', 'true');
    await expect(page.locator('#error-summary')).toContainText('Not saved. Fix the problems below. Nothing changed.');
    await expect(page.locator('#error-summary')).not.toContainText('Type the network address name exactly to confirm');
    await expect(page.locator('#e-notice_days')).toBeVisible();
    await expect(page.locator('#e-notice_days')).toHaveText('Error: Days of notice: enter a whole number.');
    await expect(closingReason).toHaveValue(reason);
    await expect(pauseReason).toHaveValue('');
    await expect(page.getByRole('button', { name: 'Cancel the closure', exact: true })).toHaveCount(0);
    await expect(page.locator('#error-summary')).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(page.locator('#error-summary a[href="#f-notice_days"]')).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(notice).toBeFocused();

    await notice.fill('30');
    expect(await post(page, `${path}/close`, 'Announce the closure')).toBe(303);
    await expect(page.locator('#flash')).toContainText('The closure date is announced.');
    await expect(page.locator('section[aria-labelledby="close-h"] > p').filter({ hasText: reason })).toBeVisible();
    await expect(page.locator('main strong').filter({ hasText: /^later$/ })).toHaveCount(0);
    expect(await post(page, `${path}/close/cancel`, 'Cancel the closure')).toBe(422);
    const cancelReason = page.getByLabel('Reason for cancelling', { exact: true });
    await expect(cancelReason).toHaveAttribute('aria-invalid', 'true');
    await expect(cancelReason).toHaveAttribute('id', 'f-cancel_reason');
    await expect(pauseReason).not.toHaveAttribute('aria-invalid', 'true');
    await cancelReason.fill('Keep the test circle open.');
    expect(await post(page, `${path}/close/cancel`, 'Cancel the closure')).toBe(303);
    await expect(page.locator('#flash')).toContainText('The closure is cancelled.');
    await expect(page.getByRole('button', { name: 'Announce the closure', exact: true })).toBeVisible();
  });
});

test('offer edit errors preserve the stored kind and allow keyboard correction', async ({ browser }) => {
  test.setTimeout(90_000);
  await withCircle(browser, 'listing-correction', async (page, network) => {
    const title = 'Offer form correction fixture';
    await page.goto(`${network}/listings/new`);
    await page.getByLabel('Offer: something I provide', { exact: true }).check();
    await page.getByLabel('Title', { exact: true }).fill(title);
    await page.getByLabel('Price (optional)', { exact: true }).fill('5.00');
    expect(await post(page, `${network}/listings/new`, 'Publish listing')).toBe(303);
    await page.getByRole('link', { name: `Edit ${title}`, exact: true }).click();
    await expect(page.locator('main form > p')).toHaveText('Kind: Offer');
    await expect(page.locator('main form input[name="type"]')).toHaveCount(0);
    const editPath = new URL(page.url()).pathname;
    const description = 'Retained <b>literal</b> description.';
    await page.getByLabel('Description (optional)', { exact: true }).fill(description);
    const price = page.getByLabel('Price (optional)', { exact: true });
    await price.fill('oops');
    expect(await post(page, editPath, 'Save')).toBe(422);
    await expect(page.locator('main form > p')).toHaveText('Kind: Offer');
    await expect(page.getByLabel('Title', { exact: true })).toHaveValue(title);
    await expect(page.getByLabel('Description (optional)', { exact: true })).toHaveValue(description);
    await expect(page.locator('#error-summary')).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(page.locator('#error-summary a[href="#f-price"]')).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(price).toBeFocused();
    await price.fill('6.00');
    expect(await post(page, editPath, 'Save')).toBe(303);
    await expect(page.locator('#flash')).toHaveText('Listing saved.');
    const listing = page.locator('main li').filter({ hasText: title });
    await expect(listing).toContainText('Offer:');
    await expect(listing).toContainText('6.00');
    await page.getByRole('link', { name: `Edit ${title}`, exact: true }).click();
    await expect(page.locator('main form > p')).toHaveText('Kind: Offer');
    await expect(price).toHaveValue('6.00');
    await expect(page.getByLabel('Description (optional)', { exact: true })).toHaveValue(description);
  });
});
