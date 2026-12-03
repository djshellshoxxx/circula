#!/usr/bin/env node
'use strict';
// Bounded Linux driver. It never builds, downloads, runs npm, seeds a shared DB, or commits.
const fs = require('fs');
const path = require('path');
const crypto = require('crypto');
const assert = require('assert/strict');
const { execFileSync, spawn } = require('child_process');
const PIN = '15733e653554c9d189a1055d4699c44a05ab1b01';
const MAIN = 'b0ab3d2a7c74dd771083ae2f57dffbf47e959028';
const FINAL = 'ea9e4140380d13ebc1757984b7476627cd5a6990';
const MANIFEST_SHA = '6f32d6a4203e03a5752ca9f7442c4f88a51448ad90309297b28956a180581e79';
const EXPECTED = [
  { file: 'e2e/tests/leave-confirm-correction.spec.js',
    title: 'departure confirmation error supports keyboard correction and preserves export access',
    hash: 'a516aa0160001ff77f18f6a46d7019ad3470a57718f0c563f41dc0e5b3646750', path: '/n/leave-correction/leave' },
  { file: 'e2e/tests/terms-confirm-correction.spec.js',
    title: 'terms acceptance error supports keyboard correction and retains its safe destination',
    hash: '09ca0c4604542d6b8bf49a623219a47734c6355a7f8b3eda7ee73972ac22febb', path: '/n/terms-confirmation/terms' },
];
const qa = __dirname;
const options = {};
for (let i = 2; i < process.argv.length; i += 2) {
  const key = process.argv[i];
  assert(['--source', '--binary', '--out', '--chromium'].includes(key) && process.argv[i + 1],
    'usage: node run-confirmation-qa.cjs --source ABS_SOURCE --binary ABS_APP --out NEW_PUBLIC_OUT --chromium ABS_PINNED_CHROME');
  assert(!(key.slice(2) in options), 'duplicate argument');
  assert(path.isAbsolute(process.argv[i + 1]), 'all arguments must be absolute paths');
  options[key.slice(2)] = process.argv[i + 1];
}
for (const key of ['source', 'binary', 'out', 'chromium']) assert(options[key], `--${key} is required`);
assert.equal(process.platform, 'linux', 'bounded adapter requires Linux process groups');
assert(!process.env.NODE_OPTIONS, 'clean NODE_OPTIONS is required');
assert(!process.env.PW_TEST_REUSE_CONTEXT, 'no browser context reuse');
const source = fs.realpathSync(options.source);
const binary = fs.realpathSync(options.binary);
const chromium = fs.realpathSync(options.chromium);
const out = path.resolve(options.out);
assert(!out.startsWith(source + path.sep), 'public output must be outside the source checkout');
assert(!fs.existsSync(out), 'public output directory must be new');
assert(fs.statSync(path.dirname(out)).isDirectory(), 'output parent must exist');
for (const file of [binary, chromium]) {
  assert(fs.statSync(file).isFile(), 'native executable required');
  fs.accessSync(file, fs.constants.X_OK);
}
const sha = (value) => crypto.createHash('sha256').update(value).digest('hex');
const manifestBytes = fs.readFileSync(path.join(qa, 'implementation.json'));
assert.equal(sha(manifestBytes), MANIFEST_SHA, 'frozen implementation manifest');
const manifest = JSON.parse(manifestBytes);
const entries = manifest.whole_ten_path_prepared_entries;
assert.equal(Object.keys(entries).length, 10);
const gitEnv = { ...process.env, GIT_OPTIONAL_LOCKS: '0' };
for (const key of Object.keys(gitEnv)) if (key.startsWith('GIT_') && key !== 'GIT_OPTIONAL_LOCKS') delete gitEnv[key];
const git = (argv, env = gitEnv) => execFileSync('git', ['-C', source, ...argv], { env, maxBuffer: 32 * 1024 * 1024 });
const gt = (...argv) => git(argv).toString().trim();
assert.equal(gt('rev-parse', 'HEAD'), PIN);
assert.equal(gt('rev-parse', 'HEAD^{tree}'), MAIN);
assert.equal(gt('diff', '--cached', '--name-only'), '', 'real index must remain main');
assert(!fs.existsSync(path.join(source, 'e2e/.state')), 'refuse any pre-existing shared fixture state');
const packageInfo = JSON.parse(fs.readFileSync(path.join(source, 'e2e/node_modules/@playwright/test/package.json')));
assert.equal(packageInfo.version, '1.63.0', 'use exact npm ci from frozen lockfile');
const index = path.resolve(source, gt('rev-parse', '--git-path', 'index'));
const originalIndex = fs.readFileSync(index);
const owner = crypto.randomUUID();
const temporary = fs.mkdtempSync('/tmp/cf-');
fs.chmodSync(temporary, 0o700);
assert(Buffer.byteLength(path.join(temporary, 'tmp', 'org.chromium.Chromium.XXXXXX', 'SingletonSocket')) <= 80,
  'private Chromium singleton socket path must fit conservative 80-byte QA budget');
fs.mkdirSync(out, { mode: 0o700 });
const objects = path.join(temporary, 'objects');
fs.mkdirSync(objects, { mode: 0o700 });
const privateGit = { ...gitEnv, GIT_INDEX_FILE: path.join(temporary, 'index'), GIT_OBJECT_DIRECTORY: objects,
  GIT_ALTERNATE_OBJECT_DIRECTORIES: path.resolve(source, gt('rev-parse', '--git-path', 'objects')) };
const privateGitCall = (...argv) => git(argv, privateGit);
const stampPaths = ['go.mod', 'go.sum', 'cmd/circula/main.go', 'e2e/global-setup.js', 'e2e/fixtures.js',
  'e2e/launch.js', 'e2e/package.json', 'e2e/package-lock.json'];
function sourceFingerprint() {
  assert.equal(gt('rev-parse', 'HEAD'), PIN);
  assert.equal(gt('diff', '--cached', '--name-only'), '');
  assert.deepEqual(fs.readFileSync(index), originalIndex, 'original index bytes must remain unchanged');
  const status = git(['status', '--porcelain=v1', '-z', '--untracked-files=all']).toString().split('\0').filter(Boolean).sort();
  assert(status.every((line) => line.startsWith(' M ') || line.startsWith('?? ')), 'only unstaged modified/new files allowed');
  assert.deepEqual(status.map((line) => line.slice(3)).sort(), Object.keys(entries).sort(),
    'exact ten-path changed/untracked union, including all three new source files');
  assert.equal(status.filter((line) => line.startsWith('?? ')).length, 3, 'three absent-main files remain untracked in real index');
  const actualEntries = {};
  for (const [file, expected] of Object.entries(entries)) {
    const dest = path.join(source, file);
    assert(!fs.lstatSync(dest).isSymbolicLink());
    const content = fs.readFileSync(dest);
    const actual = { mode: fs.statSync(dest).mode & 0o111 ? '100755' : '100644',
      blob: gt('hash-object', '--', file), bytes: content.length, sha256: sha(content) };
    assert.deepEqual(actual, expected, `exact ten-path entry ${file}`);
    actualEntries[file] = actual;
  }
  privateGitCall('read-tree', PIN);
  privateGitCall('-c', 'core.filemode=true', 'add', '-u', '--');
  privateGitCall('-c', 'core.filemode=true', 'add', '--', ...Object.keys(entries));
  const tree = privateGitCall('write-tree').toString().trim();
  assert.equal(tree, FINAL, 'entire tracked worktree plus new files must equal frozen prepared tree');
  const stamps = {};
  for (const file of stampPaths) {
    const content = fs.readFileSync(path.join(source, file));
    assert.deepEqual(content, git(['show', `${PIN}:${file}`]), `unchanged runtime/build dependency ${file}`);
    stamps[file] = sha(content);
  }
  assert(!fs.existsSync(path.join(source, 'e2e/.state')), 'no shared fixture state may be created');
  return { head: PIN, preparedTree: tree, realIndexSHA256: sha(originalIndex), statusIncludingUntracked: status,
    entries: actualEntries, mainRuntimeAndDependencyStamps: stamps, fixtureStateAbsent: true };
}
const reportPath = path.join(temporary, 'report.json');
const eventsPath = path.join(temporary, 'events.jsonl');
const rawLog = path.join(temporary, 'process.log');
fs.writeFileSync(eventsPath, '', { mode: 0o600 });
for (const dir of ['tmp', 'cache', 'config', 'runtime']) fs.mkdirSync(path.join(temporary, dir), { mode: 0o700 });
const summary = { schemaVersion: 1, claim: 'CORE-confirmation-regressions-20261203', accepted: false,
  sourceHead: PIN, preparedTree: FINAL, frozenImplementationSHA256: MANIFEST_SHA,
  binary: { sha256: sha(fs.readFileSync(binary)) }, chromium: { sha256: sha(fs.readFileSync(chromium)) },
  versions: { node: process.version, platform: process.platform, playwright: packageInfo.version },
  bounds: { selectedCallbacks: 2, workers: 1, retries: 0, repeatEach: 1, eachTestTimeoutMs: 90_000,
    globalTimeoutMs: 240_000, driverDeadlineMs: 270_000, killGraceMs: 10_000 },
  scope: { unchangedSourceCallbacks: true, nativeContextsBypassCSP: false, sharedGlobalSetup: false,
    freshInstancesPerCallback: true, axeScans: 0, cspAudit: false, inlineProbe: false, manualReview: false,
    extraHTTPOrBrowserProbes: false, productSourceChangesByDriver: false },
};
let active;
let interrupted = false;
let timedOut = false;
let interruptTimer;
let logFd;
let runnerExit;
let runnerStart;
function signalOwned(signal) {
  if (active) {
    try { process.kill(-active.pid, signal); } catch (error) { if (error.code !== 'ESRCH') throw error; }
  }
}
function onSignal() {
  interrupted = true;
  signalOwned('SIGTERM');
  interruptTimer ||= setTimeout(() => signalOwned('SIGKILL'), 10_000);
}
process.on('SIGINT', onSignal);
process.on('SIGTERM', onSignal);
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
async function cleanupProcesses() {
  signalOwned('SIGTERM');
  // Only the known detached runner group is addressed. No /proc or foreign processes.
  // Playwright owns native browser closure; hosted-runner teardown is the final orphan boundary.
  const groupExists = () => {
    if (!active) return false;
    try { process.kill(-active.pid, 0); return true; }
    catch (error) { if (error.code === 'ESRCH') return false; throw error; }
  };
  const end = Date.now() + 10_000;
  while (groupExists() && Date.now() < end) await pause(50);
  signalOwned('SIGKILL');
  const killEnd = Date.now() + 5_000;
  while (groupExists() && Date.now() < killEnd) await pause(50);
  const runnerGroupStillExists = groupExists();
  summary.processCleanup = { termAndKillSentToKnownRunnerGroup: !!active, runnerGroupID: active?.pid || null,
    runnerGroupStillExists, independentAllBrowserProcessAbsenceProved: false,
    orphanBoundary: 'Playwright teardown and hosted-runner post-job cleanup' };
  assert.equal(runnerGroupStillExists, false, 'known owned runner process group must be absent after bounded post-KILL cleanup');
}
function testsOf(report) {
  const tests = [];
  const visit = (suite) => {
    for (const spec of suite.specs || []) for (const test of spec.tests || []) tests.push({ file: spec.file, title: spec.title, ...test });
    for (const child of suite.suites || []) visit(child);
  };
  for (const suite of report.suites || []) visit(suite);
  return tests;
}
function publicText(text) {
  return String(text).replace(/\u001b\[[0-9;]*m/g, '').replaceAll(source, 'SOURCE_ROOT')
    .replaceAll(temporary, 'PRIVATE_TEMP').replaceAll(qa, 'QA_ROOT')
    .replace(/http:\/\/127\.0\.0\.1:\d+/g, 'http://127.0.0.1:PORT')
    .replace(/(https?:\/\/[^\s?"'<>]+)\?[^\s"'<>]*/g, '$1?[QUERY_REDACTED]')
    .replace(/((?:set-cookie|cookie|authorization)\s*:)[^\r\n]*/gi, '$1 [REDACTED]')
    .replaceAll('correct horse battery staple', '[PASSWORD]')
    .replaceAll('e2e-setup-secret-0123456789abcdef', '[SETUP_SECRET]');
}
function diagnosticText(text) {
  return publicText(text).replaceAll(binary, 'APP_BINARY').replaceAll(chromium, 'PINNED_CHROMIUM')
    .replace(/((?:csrf|token|secret|password)\s*[=:]\s*)[^\s,;<>"']+/gi, '$1[REDACTED]')
    .replace(/(\/[^\s?"'<>]*)\?[^\s"'<>]*/g, '$1?[QUERY_REDACTED]')
    .replace(/\b[A-Za-z0-9+\/_=-]{40,}\b/g, '[OPAQUE_VALUE_REDACTED]');
}
function publicError(error) {
  return diagnosticText(error?.stack || error?.message || String(error || '')).slice(0, 20_000);
}
function savePublicDiagnostics() {
  if (fs.existsSync(eventsPath)) {
    const events = fs.readFileSync(eventsPath, 'utf8').split('\n').filter(Boolean).map((line) => JSON.parse(line));
    fs.writeFileSync(path.join(out, 'browser-events.jsonl'), events.map((event) => JSON.stringify(event)).join('\n') + '\n');
  }
  if (fs.existsSync(reportPath)) {
    try {
      const report = JSON.parse(fs.readFileSync(reportPath, 'utf8'));
      const publicProjection = (value) => {
        if (typeof value === 'string') return diagnosticText(value);
        if (Array.isArray(value)) return value.map(publicProjection);
        if (value && typeof value === 'object') return Object.fromEntries(Object.entries(value)
          .filter(([key]) => key !== 'attachments').map(([key, child]) => [key, publicProjection(child)]));
        return value;
      };
      fs.writeFileSync(path.join(out, 'browser-report.json'), JSON.stringify(publicProjection(report), null, 2) + '\n');
    } catch (error) {
      summary.reportProjectionFailure = publicError(error);
      fs.writeFileSync(path.join(out, 'browser-report-truncated.log'), diagnosticText(fs.readFileSync(reportPath, 'utf8')));
    }
  }
  const metadata = [
    `bounded native runner started: ${runnerStart ? new Date(runnerStart).toISOString() : 'not started'}`,
    `runner exit: ${JSON.stringify(runnerExit || null)}`,
    `driver timed out: ${timedOut}; interrupted: ${interrupted}`,
    `raw runner log bytes before redaction: ${fs.existsSync(rawLog) ? fs.statSync(rawLog).size : 0}`,
    'Public output is derived by privacy redaction; private test artifacts are deleted.',
  ].join('\n') + '\n';
  fs.writeFileSync(path.join(out, 'browser-process.log'), metadata +
    (fs.existsSync(rawLog) ? diagnosticText(fs.readFileSync(rawLog, 'utf8')) : 'Runner did not produce a process log.\n'));
}
function validateReport(report, events) {
  assert.equal((report.errors || []).length, 0, 'no runner/global errors allowed');
  assert.equal(report.config?.workers, 1, 'actual runner worker bound');
  assert.equal(report.config?.globalTimeout, 240_000, 'actual runner global deadline');
  assert(!report.config?.globalSetup || report.config.globalSetup.length === 0, 'no shared globalSetup may be configured');
  const tests = testsOf(report);
  assert.equal(tests.length, 2, 'exactly two selected source callbacks');
  for (const expected of EXPECTED) {
    const matching = tests.filter((test) => test.title === expected.title &&
      (test.file === path.basename(expected.file) || test.file === expected.file || test.file === path.join(source, expected.file)));
    assert.equal(matching.length, 1, `exact selected test file/name: ${expected.file}`);
    const test = matching[0];
    assert.equal(test.expectedStatus, 'passed');
    assert.equal(test.status, 'expected');
    assert.equal(test.results.length, 1, 'no retries/repetitions');
    assert.equal(test.results[0].status, 'passed', 'source callback must pass');
    assert.equal(test.results[0].retry, 0);
    assert.equal((test.results[0].errors || []).length, 0);
  }
  assert.equal(report.stats?.expected, 2);
  assert.equal(report.stats?.unexpected, 0);
  assert.equal(report.stats?.skipped, 0);
  assert.equal(report.stats?.flaky, 0);
  const browsers = events.filter((event) => event.kind === 'browser');
  const workerPIDs = new Set(browsers.map((event) => event.pid));
  const versions = [...new Set(browsers.map((event) => event.version))];
  assert.equal(versions.length, 1, 'actual native browser.version must be observed');
  assert(versions[0], 'nonempty native browser version');
  const modules = events.filter((event) => event.kind === 'callback-module');
  assert(modules.length >= 2);
  assert(modules.every((event) => EXPECTED.some((selected) => selected.file === event.file && selected.hash === event.sha256)),
    'all actual loaded selected-module hashes must match exact unchanged callback bytes');
  const exports = events.filter((event) => event.kind === 'adapter-export');
  assert(exports.every((event) => EXPECTED.some((selected) => selected.file === event.file)));
  for (const expected of EXPECTED) {
    assert(modules.some((event) => workerPIDs.has(event.pid) && event.file === expected.file && event.sha256 === expected.hash),
      'exact source module must be observed loading in browser worker PID before callback execution');
    assert(exports.some((event) => workerPIDs.has(event.pid) && event.file === expected.file), 'exact-spec browser fixture decoration required');
  }
  const contexts = events.filter((event) => event.kind === 'context');
  assert.equal(contexts.length, 4, 'two unchanged callbacks each create exactly admin/member native contexts');
  assert(contexts.every((event) => workerPIDs.has(event.pid) && event.bypassCSP === false && event.nativeCreated === true));
  const allowed = new Set(['/', '/register', '/login', '/setup', '/favicon.ico',
    '/static/app.js', '/static/style.css', '/static/cdl-mark.svg']);
  for (const slug of ['leave-correction', 'terms-confirmation']) {
    for (const suffix of ['', '/', '/join', '/leave', '/export', '/history', '/admin/terms', '/terms', '/directory'])
      allowed.add(`/n/${slug}${suffix}`);
  }
  const requests = events.filter((event) => event.kind === 'request');
  const responses = events.filter((event) => event.kind === 'response');
  assert(requests.length > 0 && responses.length > 0);
  assert([...requests, ...responses].every((event) => event.sameOrigin === true && allowed.has(event.pathname)),
    'browser traffic must remain inside explicit fresh confirmation path allowlist');
  for (const selected of EXPECTED) {
    const posts = responses.filter((event) => event.pathname === selected.path && event.method === 'POST');
    assert.deepEqual(posts.map((event) => event.status), [422, 303], 'real error POST then corrected native POST redirect required');
    assert(posts.every((event) => event.resourceType === 'document' && event.csp), 'real POST documents must carry CSP headers');
  }
  for (const asset of ['/static/app.js', '/static/style.css', '/static/cdl-mark.svg']) {
    const actual = responses.filter((event) => event.pathname === asset);
    assert(actual.length && actual.every((event) => event.status === 200), `real asset HTTP 200 required: ${asset}`);
  }
  assert(responses.every((event) => event.status < 400 || (event.status === 422 &&
    event.method === 'POST' && EXPECTED.some((selected) => selected.path === event.pathname))), 'no other HTTP error response');
  summary.chromium.nativeVersion = versions[0];
  summary.observedTests = tests.map((test) => ({ file: test.file, title: test.title, status: test.results[0].status }));
  summary.callbackModuleBindings = modules.filter((event) => workerPIDs.has(event.pid));
  summary.nativeContextCount = contexts.length;
  summary.observedResponses = [...new Map(responses.map(({ pathname, method, status, resourceType, csp, cspReportOnly }) => {
    const value = { pathname, method, status, resourceType, csp, cspReportOnly };
    return [JSON.stringify(value), value];
  })).values()];
}
(async () => {
  let runPassed = false;
  try {
    summary.sourceBefore = sourceFingerprint();
    logFd = fs.openSync(rawLog, 'w', 0o600);
    const env = { ...process.env, CIRCULA_BIN: binary, CONFIRM_QA_SOURCE: source,
      CONFIRM_QA_OWNER: owner, CONFIRM_QA_EVENTS: eventsPath, CONFIRM_QA_JSON: reportPath,
      CONFIRM_QA_CHROMIUM: chromium, CONFIRM_QA_TEST_OUTPUT: path.join(temporary, 'test-output'),
      NODE_OPTIONS: `--require=${path.join(qa, 'confirmation-preload.cjs')}`,
      TMPDIR: path.join(temporary, 'tmp'), TMP: path.join(temporary, 'tmp'), TEMP: path.join(temporary, 'tmp'),
      XDG_CACHE_HOME: path.join(temporary, 'cache'),
      XDG_CONFIG_HOME: path.join(temporary, 'config'), XDG_RUNTIME_DIR: path.join(temporary, 'runtime'),
      PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD: '1', PW_TEST_DISABLE_ERROR_CONTEXT: '1' };
    // Avoid inherited runner filters/updates/reporters silently changing the bounded invocation.
    for (const key of Object.keys(env)) if (key.startsWith('PW_TEST_') && key !== 'PW_TEST_DISABLE_ERROR_CONTEXT') delete env[key];
    runnerStart = Date.now();
    active = spawn(process.execPath, [path.join(source, 'e2e/node_modules/@playwright/test/cli.js'),
      'test', '--config', path.join(qa, 'confirmation.playwright.config.cjs')],
    { cwd: source, env, detached: true, stdio: ['ignore', logFd, logFd] });
    let killTimer;
    const deadline = setTimeout(() => {
      timedOut = true;
      signalOwned('SIGTERM');
      killTimer = setTimeout(() => signalOwned('SIGKILL'), 10_000);
    }, 270_000);
    try {
      runnerExit = await new Promise((resolve, reject) => {
        active.once('error', reject);
        active.once('exit', (code, signal) => resolve({ code, signal }));
      });
    } finally { clearTimeout(deadline); clearTimeout(killTimer); }
    summary.elapsedMs = Date.now() - runnerStart;
    summary.runnerExit = runnerExit;
    assert(!timedOut && !interrupted, 'driver interrupted or exceeded 270s deadline');
    assert.equal(runnerExit.signal, null);
    assert.equal(runnerExit.code, 0, 'both selected source callbacks must pass');
    const report = JSON.parse(fs.readFileSync(reportPath, 'utf8'));
    const events = fs.readFileSync(eventsPath, 'utf8').split('\n').filter(Boolean).map((line) => JSON.parse(line));
    validateReport(report, events);
    runPassed = true;
  } catch (error) {
    summary.failure = publicError(error);
    process.exitCode = 1;
  } finally {
    try {
      await cleanupProcesses();
      summary.sourceAfter = sourceFingerprint();
      if (summary.sourceBefore) assert.deepEqual(summary.sourceAfter, summary.sourceBefore, 'before/after source proof must match');
      summary.sourceAndCleanupVerified = true;
    } catch (error) {
      summary.cleanupOrSourceFailure = publicError(error);
      process.exitCode = 1;
    }
    clearTimeout(interruptTimer);
    active = null;
    if (logFd !== undefined) fs.closeSync(logFd);
    try { savePublicDiagnostics(); } catch (error) {
      summary.publicDiagnosticsFailure = publicError(error);
      process.exitCode = 1;
    }
    try {
      fs.rmSync(temporary, { recursive: true, force: true });
      summary.privateTemporaryRemoved = !fs.existsSync(temporary);
    } catch (error) { summary.privateTemporaryRemovalFailure = publicError(error); process.exitCode = 1; }
    summary.accepted = runPassed && summary.sourceAndCleanupVerified === true && summary.privateTemporaryRemoved === true && !process.exitCode;
    const output = publicText(JSON.stringify(summary, null, 2)) + '\n';
    fs.writeFileSync(path.join(out, 'browser-qa-summary.json'), output);
    process.stdout.write(output);
  }
})();
