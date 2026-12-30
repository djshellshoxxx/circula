// PER-014: one browser run of the dispute journey, with and without scripting: a completed trade is disputed, the
// other party responds, an administrator upholds it, and both parties see the outcome, the rationale and a notice.
// The trade is made here and reversed by the decision, so seeded balances and disputes are left as they were.
const path = require('path');
const { randomUUID } = require('crypto');
const { test, expect, STATE_DIR } = require('../fixtures');

for (const javaScriptEnabled of [true, false]) {
  test(`PER-014: dispute, response and decision are shown to both parties (scripting ${javaScriptEnabled ? 'on' : 'off'})`, async ({ browser, st }) => {
    const contexts = [];
    const signedIn = async (who) => {
      const context = await browser.newContext({ baseURL: st.base, javaScriptEnabled, storageState: path.join(STATE_DIR, `${who}.json`) });
      contexts.push(context);
      return context.newPage();
    };
    try {
      const alice = await signedIn('alice');
      const bob = await signedIn('bob');
      const admin = await signedIn('admin');
      const base = `/n/${st.slug}`;
      const submit = (page, name) => page.getByRole('button', { name, exact: true }).click();

      await alice.goto(`${base}/trades/new`);
      await alice.getByLabel('Who is the trade with?', { exact: true }).selectOption(st.bobId);
      await alice.getByLabel('Amount', { exact: true }).fill('0.01');
      await submit(alice, 'Review trade');
      await submit(alice, 'Send trade');
      await expect(alice).toHaveURL(new RegExp(`${base}/trades/[^/]+$`));
      const tradePath = new URL(alice.url()).pathname;
      await bob.goto(`${tradePath}/accept`);
      await submit(bob, 'Confirm and accept');
      await expect(bob).toHaveURL((url) => url.pathname === tradePath);

      const statement = `Nothing arrived ${randomUUID()}`;
      await alice.goto(`${tradePath}/dispute`);
      await alice.getByLabel('What went wrong?', { exact: true }).fill(statement);
      await submit(alice, 'Review dispute');
      await submit(alice, 'Open dispute');
      await expect(alice).toHaveURL(new RegExp(`${base}/disputes/[^/]+$`));
      const disputePath = new URL(alice.url()).pathname;

      const response = `It was left at the door ${randomUUID()}`;
      await bob.goto(disputePath);
      await expect(bob.locator('main')).toContainText(statement);
      await bob.getByLabel('Your response', { exact: true }).fill(response);
      await submit(bob, 'Send response');
      await expect(bob.locator('#flash')).toContainText('Your response was added');

      const rationale = `No proof of delivery ${randomUUID()}`;
      await admin.goto(disputePath);
      await expect(admin.locator('main')).toContainText(response);
      await submit(admin, 'Start review');
      await admin.getByLabel('Outcome', { exact: true }).selectOption('upheld');
      await admin.getByLabel('Rationale', { exact: true }).fill(rationale);
      await submit(admin, 'Review decision');
      await submit(admin, 'Record decision');
      await expect(admin).toHaveURL((url) => url.pathname === disputePath);

      for (const [who, page] of [['alice', alice], ['bob', bob], ['admin', admin]]) {
        await page.goto(disputePath);
        const main = page.locator('main');
        await expect(main, `${who}: outcome`).toContainText(/Upheld: a reversal of 0\.01 .+ has been posted\./);
        await expect(main, `${who}: rationale`).toContainText(rationale);
      }
      for (const [who, page] of [['alice', alice], ['bob', bob]]) {
        await page.goto(`${base}/inbox`);
        const notice = page.locator('main li').filter({ hasText: 'A dispute has a decision' }).filter({ has: page.locator(`a[href="${disputePath}"]`) });
        await expect(notice, `${who}: notice`).not.toHaveCount(0);
      }
    } finally {
      await Promise.all(contexts.map((c) => c.close()));
    }
  });
}
