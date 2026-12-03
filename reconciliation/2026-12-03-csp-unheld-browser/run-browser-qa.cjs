#!/usr/bin/env node
'use strict';
const fs = require('fs');
const os = require('os');
const path = require('path');
const crypto = require('crypto');
const { execFileSync, spawn } = require('child_process');
const assert = require('assert/strict');
const PIN = '15733e653554c9d189a1055d4699c44a05ab1b01';
const PREPARED_TREE = '0377c533f1db4accae936554ff439d76a0f77edb';
const PROBE_PATH = '/static/csp-qa-response-probe';
const ALLOWED = ['cmd/circula/password_denylist_test.go', 'e2e/tests/csp-sweep.spec.js', 'e2e/tests/session-extend-csp.spec.js'];
const qa = __dirname;
const args = {};
for (let i = 2; i < process.argv.length; i += 2) {
  if (!['--source', '--binary', '--out', '--chromium'].includes(process.argv[i]) || !process.argv[i + 1])
    throw new Error('usage: run-browser-qa.cjs --source CHECKOUT --binary BINARY --out RESULT_DIR [--chromium BROWSER]');
  args[process.argv[i].slice(2)] = process.argv[i + 1];
}
for (const required of ['source', 'binary', 'out']) assert(args[required], `--${required} is required`);
assert.equal(process.platform, 'linux', 'this bounded driver targets Linux');
assert(!process.env.NODE_OPTIONS, 'run from a clean shell without NODE_OPTIONS');
const source = fs.realpathSync(args.source);
const binary = fs.realpathSync(args.binary);
const out = path.resolve(args.out);
assert(!fs.existsSync(out), 'result directory must be new');
const git = (...argv) => execFileSync('git', ['-C', source, ...argv], { encoding: 'utf8' });
const blob = (file) => git('show', `${PIN}:${file}`);
const sha = (value) => crypto.createHash('sha256').update(value).digest('hex');
assert.equal(git('rev-parse', 'HEAD').trim(), PIN, 'candidate HEAD must remain immutable main');
const changed = git('diff', '--name-only', PIN, '--').trim().split('\n').filter(Boolean).sort();
assert.deepEqual(changed, [...ALLOWED].sort(), 'candidate must change exactly the three reviewed test paths');
assert.equal(git('diff', '--cached', '--name-only').trim(), '', 'candidate must not have a staged overlay');
const originals = {};
for (const name of ['csp-sweep', 'session-extend-csp']) originals[name] = blob(`e2e/tests/${name}.spec.js`);
const expectedSweep = originals['csp-sweep'].replace(
  "      page.on('response', (response) => {\n",
  "      page.on('response', (response) => {\n" +
  "        if (new URL(response.url()).origin === origin && response.request().resourceType() !== 'document'\n" +
  "          && response.status() >= 400) failed.push(`${response.url()} HTTP ${response.status()}`);\n");
const expectedSession = originals['session-extend-csp'].replace(
  "    await page.locator('#session-extend').click();\n",
  "    const [extension] = await Promise.all([\n" +
  "      page.waitForResponse((response) =>\n" +
  "        response.url() === new URL('/session/extend', st.base).href && response.request().method() === 'POST'),\n" +
  "      page.locator('#session-extend').click(),\n" +
  "    ]);\n" +
  "    expect(extension.status(), 'the session extension POST succeeds').toBe(200);\n");
assert.notEqual(expectedSweep, originals['csp-sweep']);
assert.notEqual(expectedSession, originals['session-extend-csp']);
assert.equal(fs.readFileSync(path.join(source, 'e2e/tests/csp-sweep.spec.js'), 'utf8'), expectedSweep);
assert.equal(fs.readFileSync(path.join(source, 'e2e/tests/session-extend-csp.spec.js'), 'utf8'), expectedSession);
assert.equal(sha(fs.readFileSync(path.join(source, 'cmd/circula/password_denylist_test.go'))),
  'b87a5a18c65e41cae1e3e0d8a20c023f9d7d968f918e7db823876cafd5d50cc5', 'exact reviewed Windows test overlay');
for (const file of ['e2e/global-setup.js', 'e2e/fixtures.js', 'e2e/launch.js', 'e2e/package.json', 'e2e/package-lock.json'])
  assert.equal(fs.readFileSync(path.join(source, file), 'utf8'), blob(file), `unchanged dependency: ${file}`);
assert(!fs.existsSync(path.join(source, 'e2e/.state')), 'candidate e2e/.state must not exist');
const playwrightPackage = require(path.join(source, 'e2e/node_modules/@playwright/test/package.json'));
assert.equal(playwrightPackage.version, '1.63.0', 'use npm ci from the pinned source lockfile');
function sourceFingerprint() {
  return { head: git('rev-parse', 'HEAD').trim(),
    changedPaths: git('diff', '--name-only', PIN, '--').trim().split('\n').filter(Boolean).sort(),
    files: Object.fromEntries(ALLOWED.map((file) => [file, sha(fs.readFileSync(path.join(source, file)))])),
    fixtureStateAbsent: !fs.existsSync(path.join(source, 'e2e/.state')) };
}
const beforeSource = sourceFingerprint();
const temporary = fs.mkdtempSync(path.join(os.tmpdir(), 'circula-csp-qa-'));
fs.chmodSync(temporary, 0o700);
fs.mkdirSync(out, { recursive: true });
const originalPath = path.join(temporary, 'original-csp-sweep.spec.js');
fs.writeFileSync(originalPath, originals['csp-sweep'], { mode: 0o600 });
let active;
let activeDone;
let interrupted = false;
let interruptDeadline;
const summary = {
  claim: 'CORE-CSP-unheld-real-browser-20261203', source: PIN, preparedTree: PREPARED_TREE,
  bounded: true, scope: require('./unheld-pages.cjs').PAGES.map(([name, who,, template]) => ({ name, who, template })),
  callbacks: { originalSweepSHA256: sha(originals['csp-sweep']), patchedSweepSHA256: sha(expectedSweep),
    originalSessionSHA256: sha(originals['session-extend-csp']), patchedSessionSHA256: sha(expectedSession) },
  versions: { node: process.version, platform: process.platform, playwright: playwrightPackage.version },
  sourceBefore: beforeSource,
  runs: [], accepted: false,
};
function killGroup(signal) {
  if (active) { try { process.kill(-active.pid, signal); } catch (error) { if (error.code !== 'ESRCH') throw error; } }
}
function onSignal() {
  interrupted = true;
  killGroup('SIGTERM');
  interruptDeadline ||= setTimeout(() => killGroup('SIGKILL'), 10_000);
}
process.on('SIGINT', onSignal);
process.on('SIGTERM', onSignal);
function casesOf(report) {
  const found = [];
  const visit = (suite) => {
    for (const spec of suite.specs || []) for (const test of spec.tests || []) found.push({ title: spec.title, file: spec.file, ...test });
    for (const child of suite.suites || []) visit(child);
  };
  for (const suite of report.suites || []) visit(suite);
  return found;
}
function publicText(value) {
  return value.replaceAll(source, 'CANDIDATE_ROOT').replaceAll(temporary, 'QA_TEMP').replaceAll(qa, 'QA_ROOT')
    .replace(/http:\/\/127\.0\.0\.1:\d+/g, 'http://127.0.0.1:PORT')
    .replace(/((?:set-cookie|cookie):)[^\r\n]*/gi, '$1 [REDACTED]')
    .replaceAll('e2e-setup-secret-0123456789abcdef', '[SETUP_SECRET]');
}
async function runCase(name) {
  const folder = path.join(temporary, name);
  fs.mkdirSync(folder, { mode: 0o700 });
  const owner = crypto.randomUUID();
  const evidencePath = path.join(folder, 'evidence.jsonl');
  fs.writeFileSync(evidencePath, '', { mode: 0o600 });
  const serverDir = path.join(folder, 'server');
  fs.mkdirSync(serverDir, { mode: 0o700 });
  const reportPath = path.join(folder, 'report.json');
  const env = { ...process.env, CSP_QA_SOURCE: source, CIRCULA_BIN: binary,
    CSP_QA_CASE: name, CSP_QA_OWNER: owner, CSP_QA_SERVER_DIR: serverDir,
    CSP_QA_JSON: reportPath, CSP_QA_EVIDENCE: evidencePath,
    CSP_QA_TEST_OUTPUT: path.join(folder, 'test-output'), CSP_QA_ORIGINAL_SWEEP: originalPath,
    NODE_OPTIONS: `--require=${path.join(qa, 'preload.cjs')}`,
    ...(args.chromium ? { CHROMIUM_PATH: fs.realpathSync(args.chromium) } : {}) };
  const cli = path.join(source, 'e2e/node_modules/@playwright/test/cli.js');
  const logPath = path.join(folder, 'process.log');
  const log = fs.openSync(logPath, 'w', 0o600);
  const started = Date.now();
  summary.activeCase = name;
  let timedOut = false;
  let termination;
  try {
    active = spawn(process.execPath, [cli, 'test', '--config', path.join(qa, 'playwright.qa.config.cjs')],
      { cwd: source, env, detached: true, stdio: ['ignore', log, log] });
    activeDone = new Promise((resolve, reject) => { active.once('error', reject); active.once('exit', (code, signal) => resolve({ code, signal })); });
    const deadline = setTimeout(() => {
      timedOut = true;
      killGroup('SIGTERM');
      termination = setTimeout(() => killGroup('SIGKILL'), 10_000);
    }, 290_000);
    let result;
    try { result = await activeDone; } finally { clearTimeout(deadline); }
    // Also kill an orphaned server if the CLI exited without its global teardown.
    killGroup('SIGTERM');
    if (termination) clearTimeout(termination);
    assert(!timedOut, `${name}: phase exceeded 290s deadline`);
    assert(!interrupted, `${name}: interrupted`);
    assert.equal(result.signal, null, `${name}: signal exit is never an expected assertion`);
    assert(fs.existsSync(reportPath), `${name}: missing JSON report`);
    const report = JSON.parse(fs.readFileSync(reportPath, 'utf8'));
    assert.equal((report.errors || []).length, 0, `${name}: global setup/runner errors are not accepted`);
    const tests = casesOf(report);
    const events = fs.readFileSync(evidencePath, 'utf8').trim().split('\n').filter(Boolean).map((line) => JSON.parse(line));
    assert(!events.some((event) => event.kind === 'seed-timeout'), `${name}: minimal seed exceeded 120s`);
    const seed = events.filter((event) => event.kind === 'seed');
    assert.equal(seed.length, 1);
    assert.equal(seed[0].defaultExportInvoked, false);
    const requests = events.filter((event) => event.kind === 'request');
    const allowedPaths = new Set(['/', '/login', '/register', '/setup', '/n/demo', '/n/demo/', '/n/demo/join',
      '/account/password', '/account/sessions', '/account/time-zone', '/session/extend',
      '/static/app.js', '/static/style.css', '/static/cdl-mark.svg', '/favicon.ico', PROBE_PATH]);
    assert(requests.length > 0 && requests.every((event) => allowedPaths.has(event.pathname)),
      `${name}: a request escaped the explicit unheld path allowlist`);
    const versions = [...new Set(events.filter((event) => event.kind === 'browser').map((event) => event.version))];
    assert.equal(versions.length, 1, `${name}: missing or inconsistent native browser version`);
    const browserWorkerPIDs = new Set(events.filter((event) => event.kind === 'browser').map((event) => event.pid));
    const callbackModules = events.filter((event) => event.kind === 'callback-module');
    const selectedModules = [{ file: 'e2e/tests/csp-sweep.spec.js',
      variant: name === 'original-fetch500' ? 'original' : 'prepared',
      sha256: name === 'original-fetch500' ? sha(originals['csp-sweep']) : sha(expectedSweep) },
    ...(name === 'positive' ? [{ file: 'e2e/tests/session-extend-csp.spec.js', variant: 'prepared', sha256: sha(expectedSession) }] : [])];
    assert(callbackModules.length > 0 && callbackModules.every((event) => selectedModules.some((selected) =>
      event.file === selected.file && event.variant === selected.variant && event.sha256 === selected.sha256)),
    `${name}: every observed callback-module selection must match its exact intended source bytes`);
    for (const selected of selectedModules) assert(callbackModules.some((event) => browserWorkerPIDs.has(event.pid) &&
      event.file === selected.file && event.variant === selected.variant && event.sha256 === selected.sha256),
    `${name}: selected callback source bytes must be observed loading in a native browser worker PID`);
    const contexts = events.filter((event) => event.kind === 'context');
    assert(contexts.length > 0 && contexts.every((event) => event.bypassCSP === false));
    const injected = events.filter((event) => event.kind === 'injection');
    const responses = events.filter((event) => event.kind === 'response');
    const probeResponses = responses.filter((event) => event.pathname === PROBE_PATH);
    const probeFinished = events.filter((event) => event.kind === 'probe-finished');
    const probeFailed = events.filter((event) => event.kind === 'probe-failed');
    const probeRead = events.filter((event) => event.kind === 'probe-read');
    for (const asset of ['/static/app.js', '/static/style.css', '/static/cdl-mark.svg']) {
      const observed = responses.filter((event) => event.pathname === asset);
      assert(observed.length > 0 && observed.every((event) => event.status === 200), `${name}: real asset ${asset} must remain HTTP 200`);
    }
    assert(responses.some((event) => event.pathname === '/static/cdl-mark.svg' && event.status === 200 && /^image\/svg\+xml/.test(event.contentType)), `${name}: footer SVG must load normally`);
    const expectedCount = name === 'positive' ? 2 : 1;
    assert.equal(tests.length, expectedCount, `${name}: exact bounded test count`);
    for (const test of tests) assert.equal(test.results.length, 1, `${name}: no retries or repeated runs`);
    if (name === 'patched-fetch500') {
      assert.equal(result.code, 1, 'sensitivity must fail with the expected assertion');
      assert.equal(tests[0].results[0].status, 'failed');
      const errors = tests[0].results[0].errors || [];
      assert.equal(errors.length, 1, 'exactly the final sweep assertion must fail');
      const message = errors[0].message.replace(/\u001b\[[0-9;]*m/g, '');
      assert(message.includes('pages that break the policy or load remote resources') &&
        message.includes('toEqual') && message.includes(`${PROBE_PATH} HTTP 500`) &&
        !message.includes('Timeout') && !message.includes('CSP violations:') &&
        !message.includes('requests to another origin:') && !message.includes('net::ERR'),
      'expected semantic assertion only about completed fetch HTTP 500, not an arbitrary exit or transport/CSP failure');
    } else {
      assert.equal(result.code, 0, `${name}: expected pass`);
      assert(tests.every((test) => test.results[0].status === 'passed'), `${name}: every selected callback passes`);
    }
    if (name === 'positive') {
      assert.equal(injected.length, 0);
      assert.equal(probeResponses.length + probeFinished.length + probeFailed.length + probeRead.length, 0);
      assert(!requests.some((event) => event.pathname === PROBE_PATH), 'positive callbacks must not request the QA probe');
      assert(responses.some((event) => event.pathname === '/session/extend' && event.method === 'POST' && event.status === 200), 'real session extension POST 200 is required');
    } else {
      const expectedProbes = summary.scope.length + 1; // Every bounded page plus the callback's original inline-script probe page.
      assert.equal(injected.length, expectedProbes, 'one native fetch probe for each original goto');
      assert(injected.every((event) => event.pathname === PROBE_PATH && event.status === 500 && event.resourceType === 'fetch'));
      assert.equal(probeResponses.length, expectedProbes);
      assert(probeResponses.every((event) => event.status === 500 && event.method === 'GET' && event.resourceType === 'fetch' && /^text\/plain/.test(event.contentType)));
      assert.equal(probeFinished.length, expectedProbes, 'HTTP 500 probe requests must finish successfully at transport level');
      assert(probeFinished.every((event) => event.method === 'GET' && event.resourceType === 'fetch'));
      assert.equal(probeFailed.length, 0, 'no probe transport failures may substitute for the response-status sensitivity control');
      assert.equal(probeRead.length, expectedProbes, 'every native fetch body must be consumed before the source callback resumes');
      assert(probeRead.every((event) => event.status === 500 && event.bodyLength > 0));
    }
    summary.runs.push({ name, exitCode: result.code, milliseconds: Date.now() - started, chromiumVersion: versions[0],
      contextCount: contexts.length, injectedProbe500Count: injected.length,
      callbackModuleBindings: callbackModules.filter((event) => browserWorkerPIDs.has(event.pid)),
      probe500ResponseCount: probeResponses.length, probeFinishedCount: probeFinished.length,
      probeTransportFailureCount: probeFailed.length, probeBodyReadCount: probeRead.length,
      outcome: name === 'original-fetch500' ? 'expected semantic miss: original sweep passes despite a completed native fetch HTTP 500'
        : name === 'patched-fetch500' ? 'expected semantic assertion failure: final sweep assertion identifies QA probe HTTP 500'
        : 'both patched callbacks pass; actual session extension POST 200 observed',
      tests: tests.map((test) => ({ title: test.title, status: test.results[0].status })),
      observedRequests: [...new Map(requests.map(({ stage, pathname, method }) =>
        [JSON.stringify({ stage, pathname, method }), { stage, pathname, method }])).values()],
      observedSeedResponses: [...new Map(events.filter((event) => event.kind === 'seed-response')
        .map(({ pathname, method, status }) => [JSON.stringify({ pathname, method, status }), { pathname, method, status }])).values()],
      observedResponses: [...new Map(responses.map(({ pathname, status, method, resourceType, contentType }) =>
        [JSON.stringify({ pathname, status, method, resourceType, contentType }), { pathname, status, method, resourceType, contentType }])).values()],
    });
    delete summary.activeCase;
  } finally {
    killGroup('SIGKILL');
    active = null;
    clearTimeout(interruptDeadline);
    fs.closeSync(log);
    // Retain bounded public diagnostics on success and failure; never copy the private server/state/output trees.
    const copyErrors = [];
    for (const [input, extension] of [[reportPath, 'json'], [logPath, 'log'], [evidencePath, 'jsonl']]) {
      try { if (fs.existsSync(input)) {
        let content = fs.readFileSync(input, 'utf8');
        if (extension === 'json') {
          try {
            const report = JSON.parse(content);
            const stripAttachments = (value) => {
              if (!value || typeof value !== 'object') return;
              delete value.attachments;
              for (const child of Object.values(value)) {
                if (Array.isArray(child)) child.forEach(stripAttachments);
                else stripAttachments(child);
              }
            };
            stripAttachments(report);
            content = JSON.stringify(report, null, 2) + '\n';
          } catch (_) { /* Preserve truncated JSON verbatim as public diagnostic text; validation already rejected it. */ }
        }
        fs.writeFileSync(path.join(out, `${name}.${extension}`), publicText(content));
      } } catch (error) { copyErrors.push(`${extension}: ${error.message}`); }
    }
    const stateDir = path.join(source, 'e2e/.state');
    if (fs.existsSync(stateDir)) {
      assert.equal(fs.readFileSync(path.join(stateDir, 'qa-owner'), 'utf8'), owner, 'only remove owned fixture state');
      fs.rmSync(stateDir, { recursive: true, force: true });
    }
    assert.equal(copyErrors.length, 0, `public diagnostic copy failed: ${copyErrors.join('; ')}`);
  }
}
(async () => {
  try {
    for (const name of ['positive', 'original-fetch500', 'patched-fetch500']) await runCase(name);
    summary.sourceAfter = sourceFingerprint();
    assert.deepEqual(summary.sourceAfter, summary.sourceBefore, 'source and absent fixture state must match the pre-run proof');
    assert.equal(fs.readFileSync(path.join(source, 'e2e/tests/csp-sweep.spec.js'), 'utf8'), expectedSweep);
    assert.equal(fs.readFileSync(path.join(source, 'e2e/tests/session-extend-csp.spec.js'), 'utf8'), expectedSession);
    for (const file of ['e2e/global-setup.js', 'e2e/fixtures.js', 'e2e/launch.js', 'e2e/package.json', 'e2e/package-lock.json'])
      assert.equal(fs.readFileSync(path.join(source, file), 'utf8'), blob(file), `final unchanged dependency: ${file}`);
    summary.sourceAndCleanupVerified = true;
    summary.accepted = true;
  } catch (error) {
    summary.failedCase = summary.activeCase || null;
    summary.failure = String(error.message).slice(0, 2500);
    process.exitCode = 1;
  } finally {
    killGroup('SIGKILL');
    fs.rmSync(temporary, { recursive: true, force: true });
    const publicSummary = publicText(JSON.stringify(summary, null, 2) + '\n');
    fs.writeFileSync(path.join(out, 'browser-qa-summary.json'), publicSummary);
    process.stdout.write(publicSummary);
  }
})();
