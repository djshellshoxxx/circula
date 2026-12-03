'use strict';
// Exact-spec adapter only. No source transforms, navigation, routing, seeding, or probes.
const fs = require('fs');
const path = require('path');
const Module = require('module');
const crypto = require('crypto');
const assert = require('assert/strict');
const source = fs.realpathSync(process.env.CONFIRM_QA_SOURCE);
const evidence = process.env.CONFIRM_QA_EVENTS;
const selected = new Map([
  ['e2e/tests/leave-confirm-correction.spec.js', 'a516aa0160001ff77f18f6a46d7019ad3470a57718f0c563f41dc0e5b3646750'],
  ['e2e/tests/terms-confirm-correction.spec.js', '09ca0c4604542d6b8bf49a623219a47734c6355a7f8b3eda7ee73972ac22febb'],
].map(([file, hash]) => [path.join(source, file), { file, hash }]));
const originalLoad = Module._load;
const decorated = new WeakMap();
let sequence = 0;
function record(event) {
  fs.appendFileSync(evidence, JSON.stringify({ ...event, pid: process.pid, sequence: ++sequence }) + '\n', { mode: 0o600 });
}
function decorate(base) {
  if (decorated.has(base)) return decorated.get(base);
  const test = base.test.extend({
    browser: [async ({ browser }, use) => {
      record({ kind: 'browser', version: browser.version() });
      const proxy = new Proxy(browser, {
        get(target, key) {
          if (key === 'newContext') return async (options) => {
            // The unchanged callbacks create their own contexts. Config.use cannot set these.
            const actualOptions = { ...options, bypassCSP: false };
            const context = await target.newContext(actualOptions);
            const origin = new URL(actualOptions.baseURL).origin;
            assert(/^http:\/\/127\.0\.0\.1:\d+$/.test(origin), 'fresh native loopback origin required');
            record({ kind: 'context', bypassCSP: actualOptions.bypassCSP, nativeCreated: true });
            context.on('request', (request) => {
              const url = new URL(request.url());
              record({ kind: 'request', pathname: url.pathname, method: request.method(),
                resourceType: request.resourceType(), sameOrigin: url.origin === origin });
            });
            context.on('response', (response) => {
              const url = new URL(response.url());
              const headers = response.headers();
              record({ kind: 'response', pathname: url.pathname, method: response.request().method(),
                status: response.status(), resourceType: response.request().resourceType(),
                sameOrigin: url.origin === origin,
                csp: headers['content-security-policy'] || '',
                cspReportOnly: headers['content-security-policy-report-only'] || '' });
            });
            return context;
          };
          const value = Reflect.get(target, key, target);
          return typeof value === 'function' ? value.bind(target) : value;
        },
      });
      await use(proxy);
    }, { scope: 'worker' }],
  });
  const replacement = { ...base, test };
  decorated.set(base, replacement);
  return replacement;
}
Module._load = function confirmationLoad(request, parent, isMain) {
  const resolved = Module._resolveFilename(request, parent, isMain);
  if (selected.has(resolved) && !require.cache[resolved]) {
    const intended = selected.get(resolved);
    const actual = crypto.createHash('sha256').update(fs.readFileSync(resolved)).digest('hex');
    record({ kind: 'callback-module', file: intended.file, sha256: actual });
    assert.equal(actual, intended.hash, 'exact unchanged callback module bytes');
  }
  const result = originalLoad.call(this, request, parent, isMain);
  // In particular, CLI/config/global-setup/helper imports receive their native exports.
  if (request === '@playwright/test' && selected.has(parent?.filename)) {
    record({ kind: 'adapter-export', file: selected.get(parent.filename).file });
    return decorate(result);
  }
  return result;
};
