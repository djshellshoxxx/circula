'use strict';
const fs = require('fs');
const path = require('path');
const Module = require('module');
const crypto = require('crypto');
if (!process.env.CSP_QA_SOURCE) throw new Error('CSP_QA_SOURCE is required');
const source = fs.realpathSync(process.env.CSP_QA_SOURCE);
const fixturesPath = path.join(source, 'e2e/fixtures.js');
const pagesPath = path.join(source, 'e2e/pages.js');
const sweepPath = path.join(source, 'e2e/tests/csp-sweep.spec.js');
const sessionPath = path.join(source, 'e2e/tests/session-extend-csp.spec.js');
const originalLoad = Module._load;
const decorated = new WeakMap();
const PROBE_PATH = '/static/csp-qa-response-probe';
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
              if (['/session/extend', '/static/app.js', '/static/style.css', '/static/cdl-mark.svg', PROBE_PATH].includes(url.pathname)) {
                record({ kind: 'response', pathname: url.pathname, status: response.status(),
                  method: response.request().method(), resourceType: response.request().resourceType(),
                  contentType: response.headers()['content-type'] || '' });
              }
            });
            if (process.env.CSP_QA_CASE !== 'positive') {
              const probeURL = new URL(PROBE_PATH, origin).href;
              context.on('requestfinished', (request) => {
                if (request.url() === probeURL) record({ kind: 'probe-finished', pathname: PROBE_PATH,
                  method: request.method(), resourceType: request.resourceType() });
              });
              context.on('requestfailed', (request) => {
                if (request.url() === probeURL) record({ kind: 'probe-failed', pathname: PROBE_PATH,
                  method: request.method(), resourceType: request.resourceType(), errorText: request.failure()?.errorText || '' });
              });
              await context.route(probeURL, async (route) => {
                record({ kind: 'injection', pathname: PROBE_PATH, status: 500, resourceType: route.request().resourceType() });
                await route.fulfill({ status: 500, contentType: 'text/plain',
                  body: 'Deliberate QA response-status sensitivity probe.\n' });
              });
              const newPage = context.newPage.bind(context);
              context.newPage = async (...args) => {
                const page = await newPage(...args);
                const goto = page.goto.bind(page);
                page.goto = async (...navigation) => {
                  const response = await goto(...navigation);
                  // Complete a native same-origin fetch while the source callback's response listeners are active.
                  // Keep the original navigation result and the actual source callbacks/assertions unchanged.
                  const probe = await page.evaluate(async (pathname) => {
                    const result = await fetch(pathname);
                    const body = await result.text();
                    return { status: result.status, bodyLength: body.length };
                  }, PROBE_PATH);
                  record({ kind: 'probe-read', pathname: PROBE_PATH, ...probe });
                  return response;
                };
                return page;
              };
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
  if (resolved === sweepPath && process.env.CSP_QA_CASE === 'original-fetch500') {
    if (require.cache[resolved]) return require.cache[resolved].exports;
    const loaded = new Module(resolved, parent);
    loaded.filename = resolved;
    loaded.paths = Module._nodeModulePaths(path.dirname(resolved));
    require.cache[resolved] = loaded;
    try {
      const content = fs.readFileSync(process.env.CSP_QA_ORIGINAL_SWEEP, 'utf8');
      record({ kind: 'callback-module', file: 'e2e/tests/csp-sweep.spec.js', variant: 'original',
        sha256: crypto.createHash('sha256').update(content).digest('hex') });
      loaded._compile(content, resolved);
      loaded.loaded = true;
      return loaded.exports;
    } catch (error) {
      delete require.cache[resolved];
      throw error;
    }
  }
  if ([sweepPath, sessionPath].includes(resolved) && !require.cache[resolved]) {
    record({ kind: 'callback-module', file: path.relative(source, resolved), variant: 'prepared',
      sha256: crypto.createHash('sha256').update(fs.readFileSync(resolved)).digest('hex') });
  }
  const result = originalLoad.call(this, request, parent, isMain);
  return resolved === fixturesPath ? decorateFixtures(result) : result;
};
