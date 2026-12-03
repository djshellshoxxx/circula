'use strict';
const fs = require('fs');
const path = require('path');
const Module = require('module');
if (!process.env.CSP_QA_SOURCE) throw new Error('CSP_QA_SOURCE is required');
const source = fs.realpathSync(process.env.CSP_QA_SOURCE);
const fixturesPath = path.join(source, 'e2e/fixtures.js');
const pagesPath = path.join(source, 'e2e/pages.js');
const sweepPath = path.join(source, 'e2e/tests/csp-sweep.spec.js');
const originalLoad = Module._load;
const decorated = new WeakMap();
function record(event) {
  fs.appendFileSync(process.env.CSP_QA_EVIDENCE, JSON.stringify({ ...event, pid: process.pid }) + '\n', { mode: 0o600 });
}
function decorateFixtures(fixtures) {
  if (decorated.has(fixtures)) return decorated.get(fixtures);
  const test = fixtures.test.extend({
    browser: [async ({ browser }, use) => {
      record({ kind: 'browser', version: browser.version() });
      const proxy = new Proxy(browser, {
        get(target, key) {
          if (key === 'newContext') return async (options) => {
            if (options?.bypassCSP !== false) throw new Error('bounded QA requires explicit bypassCSP:false');
            record({ kind: 'context', bypassCSP: options.bypassCSP });
            const context = await target.newContext(options);
            const origin = new URL(options.baseURL).origin;
            context.on('request', (request) => record({ kind: 'request', stage: 'callback',
              pathname: new URL(request.url()).pathname, method: request.method() }));
            context.on('response', (response) => {
              const url = new URL(response.url());
              if (url.origin !== origin) return;
              if (['/session/extend', '/static/app.js', '/static/cdl-mark.svg'].includes(url.pathname)) {
                record({ kind: 'response', pathname: url.pathname, status: response.status(),
                  method: response.request().method(), contentType: response.headers()['content-type'] || '' });
              }
            });
            if (process.env.CSP_QA_CASE !== 'positive') {
              await context.route(new URL('/static/app.js', origin).href, async (route) => {
                record({ kind: 'injection', pathname: '/static/app.js', status: 500 });
                await route.fulfill({ status: 500, contentType: 'application/javascript',
                  body: '// Deliberate QA sensitivity fixture: local app.js HTTP 500.\n' });
              });
            }
            return context;
          };
          const value = Reflect.get(target, key, target);
          return typeof value === 'function' ? value.bind(target) : value;
        },
      });
      await use(proxy);
    }, { scope: 'worker' }],
  });
  const replacement = { ...fixtures, test };
  decorated.set(fixtures, replacement);
  return replacement;
}
Module._load = function qaLoad(request, parent, isMain) {
  const resolved = Module._resolveFilename(request, parent, isMain);
  if (resolved === pagesPath) return require('./unheld-pages.cjs');
  if (resolved === sweepPath && process.env.CSP_QA_CASE === 'original-app500') {
    if (require.cache[resolved]) return require.cache[resolved].exports;
    const loaded = new Module(resolved, parent);
    loaded.filename = resolved;
    loaded.paths = Module._nodeModulePaths(path.dirname(resolved));
    require.cache[resolved] = loaded;
    try {
      loaded._compile(fs.readFileSync(process.env.CSP_QA_ORIGINAL_SWEEP, 'utf8'), resolved);
      loaded.loaded = true;
      return loaded.exports;
    } catch (error) {
      delete require.cache[resolved];
      throw error;
    }
  }
  const result = originalLoad.call(this, request, parent, isMain);
  return resolved === fixturesPath ? decorateFixtures(result) : result;
};
