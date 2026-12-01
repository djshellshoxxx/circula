// UX-021, UX-022, UX-047: a replacement deleted in another tab remains correctable.
// Use announcements created here so the shared seeded announcement is preserved.
const { test, expect } = require('../fixtures');

test('stale announcement replacement has a reachable error and a safe retry', async ({ as, st }) => {
  const page = await as('admin');
  const otherTab = await page.context().newPage();
  const path = `/n/${st.slug}/admin/announcements`;
  const originalTitle = 'Announcement replacement browser regression';
  const title = 'Retained <b data-announcement-probe="title">title</b> & "quotes"';
  const body = 'Retained </textarea><i data-announcement-probe="body">message</i> & "quotes"';
  const replacementLabel = 'Replaces an earlier announcement';
  const errorText = `${replacementLabel}: must name a live announcement of this network. Check the value and try again.`;
  const publish = () => page.getByRole('button', { name: 'Publish announcement', exact: true }).click();
  const publishedRows = () => page.locator('main ul.rows > li')
    .filter({ has: page.getByText(title, { exact: true }) });
  const nextPost = () => page.waitForResponse((response) =>
    response.request().method() === 'POST' && new URL(response.url()).pathname === path);

  await page.goto(path);
  await page.getByLabel('Title', { exact: true }).fill(originalTitle);
  await page.getByLabel('Message', { exact: true }).fill('This announcement is removed in another tab.');
  await publish();
  await expect(page.locator('#flash')).toHaveText('Announcement published.');

  const replacement = page.getByLabel(replacementLabel, { exact: true });
  await replacement.selectOption({ label: originalTitle });
  const originalID = await replacement.inputValue();
  expect(originalID).not.toBe('');
  await page.getByLabel('Title', { exact: true }).fill(title);
  await page.getByLabel('Message', { exact: true }).fill(body);
  await page.getByLabel('Start in (days)', { exact: true }).fill('0');

  await otherTab.goto(path);
  await otherTab.getByRole('button', { name: `Delete announcement ${originalTitle}`, exact: true }).click();
  await expect(otherTab.locator('#flash')).toContainText('Announcement deleted.');
  // The original tab still submits the option it loaded before the deletion.
  await expect(replacement).toHaveValue(originalID);
  const [refusal] = await Promise.all([nextPost(), publish()]);
  expect(refusal.status()).toBe(422);

  const summary = page.locator('#error-summary');
  const summaryLink = summary.getByRole('link', { name: errorText, exact: true });
  await expect(summary).toBeFocused();
  await expect(summaryLink).toHaveAttribute('href', '#f-supersedes_id');
  await expect(replacement).toBeVisible();
  await expect(replacement).toHaveAttribute('aria-invalid', 'true');
  await expect(replacement).toHaveAttribute('aria-describedby', 'e-supersedes_id');
  await expect(page.locator('#e-supersedes_id')).toBeVisible();
  await expect(page.locator('#e-supersedes_id')).toContainText(errorText);
  await expect(page.getByLabel('Title', { exact: true })).toHaveValue(title);
  await expect(page.getByLabel('Message', { exact: true })).toHaveValue(body);
  await expect(page.getByLabel('Start in (days)', { exact: true })).toHaveValue('0');
  await expect(page.locator('[data-announcement-probe]')).toHaveCount(0);
  await expect(publishedRows()).toHaveCount(0);

  await page.keyboard.press('Tab');
  await expect(summaryLink).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(replacement).toBeFocused();
  await summaryLink.click();
  await expect(replacement).toBeFocused();
  await replacement.selectOption({ label: 'None' });
  const [retry] = await Promise.all([nextPost(), publish()]);
  expect(retry.status()).toBe(303);
  await expect(page.locator('#flash')).toHaveText('Announcement published.');
  await expect(publishedRows()).toHaveCount(1);
  await expect(publishedRows()).toContainText(body);
  await expect(page.locator('[data-announcement-probe]')).toHaveCount(0);
  await page.reload();
  await expect(publishedRows()).toHaveCount(1);

  await page.getByRole('button', { name: `Delete announcement ${title}`, exact: true }).click();
  await expect(publishedRows()).toHaveCount(0);
});
