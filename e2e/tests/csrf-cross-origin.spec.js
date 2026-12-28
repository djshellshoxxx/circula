// SEC-004: a real browser posts a forged form from a page on another origin to the application, while a member is
// signed in. The application must refuse it and nothing must change.
//
// The attacker page is served from the same host on another port. That is a different origin but the same site, so
// SameSite=Lax cookies ARE sent with the post: only the server's own Origin and token checks stand in the way.
const http = require('http');
const { randomUUID } = require('crypto');
const { test, expect } = require('../fixtures');

async function attackerSite(html) {
  const server = http.createServer((req, res) => {
    res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
    res.end(html);
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  return server;
}

const esc = (s) => String(s).replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;');

function forgedPage(action, fields) {
  const inputs = Object.entries(fields).map(([k, v]) => `<input type="hidden" name="${esc(k)}" value="${esc(v)}">`).join('');
  return `<!doctype html><title>Attacker</title><form method="post" action="${esc(action)}">${inputs}</form>
<script>document.forms[0].submit()</script>`;
}

for (const { name, stolenToken } of [
  { name: 'without a token', stolenToken: false },
  { name: "even with the member's own token", stolenToken: true },
]) {
  test(`SEC-004: a cross-origin form post is refused ${name} and changes nothing`, async ({ as, st }) => {
    const victim = await as('alice');
    const listings = `/n/${st.slug}/listings?mine=1`;
    const title = `Forged listing ${randomUUID()}`;
    const fields = { type: 'offer', title, description: 'posted by another site', idem: randomUUID() };
    if (stolenToken) {
      await victim.goto(`/n/${st.slug}/listings/new`);
      fields.csrf = await victim.locator('form input[name="csrf"]').first().inputValue();
    }
    const target = `${st.base}/n/${st.slug}/listings/new`;
    const server = await attackerSite(forgedPage(target, fields));
    try {
      const origin = `http://127.0.0.1:${server.address().port}`;
      expect(origin).not.toBe(new URL(st.base).origin);
      const [response] = await Promise.all([
        victim.waitForResponse((r) => r.request().method() === 'POST' && r.url() === target),
        victim.goto(origin),
      ]);
      // The browser really sent a signed-in, cross-origin post; otherwise the refusal would prove nothing.
      const sent = await response.request().allHeaders();
      expect(sent.origin).toBe(origin);
      expect(sent.cookie || '').toContain('circula_session=');
      expect(response.status()).toBe(403);

      await victim.goto(listings);
      await expect(victim.locator('h1')).toHaveCount(1);
      await expect(victim.getByText(title)).toHaveCount(0);
    } finally {
      server.close();
    }
  });
}
