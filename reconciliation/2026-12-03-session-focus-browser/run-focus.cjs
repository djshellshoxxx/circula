#!/usr/bin/env node
'use strict';
// Bounded standalone native Playwright driver. Does not build/install/download.
const fs = require('fs');
const path = require('path');
const crypto = require('crypto');
const assert = require('assert/strict');
const { execFileSync, spawn } = require('child_process');
const PIN = '15733e653554c9d189a1055d4699c44a05ab1b01';
const TREE = 'ebb6efd520d43aa0224870eb000a921f0b7c6974';
const MAIN_TREE = 'b0ab3d2a7c74dd771083ae2f57dffbf47e959028';
const FIXED_SHA = '8b3b297e4977067ed6bfcf5c37cf6884f84274e3e7747ef1f67976027ce56da3';
const EXPECTED = ['cmd/circula/password_denylist_test.go', 'e2e/tests/csp-sweep.spec.js',
  'e2e/tests/leave-confirm-correction.spec.js', 'e2e/tests/session-extend-csp.spec.js',
  'e2e/tests/terms-confirm-correction.spec.js', 'internal/web/leave_confirmation_test.go',
  'internal/web/messages/en.json', 'internal/web/money_control_acceptance_test.go',
  'internal/web/static/app.js', 'internal/web/templates/leave.html', 'internal/web/templates/terms.html',
  'internal/web/terms_next_test.go', 'internal/web/terms_rules_leave_catalog_test.go', 'scripts/test_app_messages.cjs'].sort();
const opt = {};
for (let i = 2; i < process.argv.length; i += 2) {
  const key = process.argv[i];
  assert(['--source', '--binary', '--out', '--chromium'].includes(key) && process.argv[i + 1],
    'usage: CIRCULA_BIN=ABS node run-focus.cjs --source ABS --out NEW_JSON_ABS --chromium PINNED_ABS');
  assert(!opt[key.slice(2)] && path.isAbsolute(process.argv[i + 1]));
  opt[key.slice(2)] = process.argv[i + 1];
}
opt.binary ||= process.env.CIRCULA_BIN;
for (const key of ['source', 'binary', 'out', 'chromium']) assert(opt[key] && path.isAbsolute(opt[key]));
assert.equal(process.platform, 'linux');
assert(!process.env.NODE_OPTIONS, 'inherited NODE_OPTIONS forbidden');
const source = fs.realpathSync(opt.source);
const binary = fs.realpathSync(opt.binary);
const chromium = fs.realpathSync(opt.chromium);
const out = path.resolve(opt.out);
assert(!out.startsWith(source + path.sep) && out !== source);
assert(!fs.existsSync(out), 'new evidence JSON required');
assert(fs.statSync(path.dirname(out)).isDirectory());
for (const executable of [binary, chromium]) { assert(fs.statSync(executable).isFile()); fs.accessSync(executable, fs.constants.X_OK); }
const sha = (bytes) => crypto.createHash('sha256').update(bytes).digest('hex');
const hashFile = (file) => sha(fs.readFileSync(file));
const qa = __dirname;
const callback = path.join(qa, 'focus-case.cjs');
const gitEnv = { ...process.env, GIT_OPTIONAL_LOCKS: '0' };
for (const key of Object.keys(gitEnv)) if (key.startsWith('GIT_') && key !== 'GIT_OPTIONAL_LOCKS') delete gitEnv[key];
const git = (args, env = gitEnv) => execFileSync('git', ['-C', source, ...args], { env, maxBuffer: 32 * 1024 * 1024 });
const gt = (...args) => git(args).toString().trim();
const packageInfo = JSON.parse(fs.readFileSync(path.join(source, 'e2e/node_modules/@playwright/test/package.json')));
assert.equal(packageInfo.version, '1.63.0');
const chromeOutput = execFileSync(chromium, ['--version'], { timeout: 10_000, encoding: 'utf8' }).trim();
const chromeVersion = chromeOutput.match(/\b(153\.\d+\.\d+\.\d+)\b/)?.[1];
assert(chromeVersion, 'explicit pinned executable must report Chrome153');
const indexPath = path.resolve(source, gt('rev-parse', '--git-path', 'index'));
const originalIndex = fs.readFileSync(indexPath);
let temp;
try {
temp = fs.mkdtempSync('/tmp/uf-');
fs.chmodSync(temp, 0o700);
assert(Buffer.byteLength(path.join(temp, 'tmp', 'org.chromium.Chromium.XXXXXX', 'SingletonSocket')) <= 80);
for (const dir of ['objects', 'tmp', 'cache', 'config', 'runtime']) fs.mkdirSync(path.join(temp, dir), { mode: 0o700 });
const privateGit = { ...gitEnv, GIT_INDEX_FILE: path.join(temp, 'index'),
  GIT_OBJECT_DIRECTORY: path.join(temp, 'objects'),
  GIT_ALTERNATE_OBJECT_DIRECTORIES: path.resolve(source, gt('rev-parse', '--git-path', 'objects')) };
const stamps = ['go.mod', 'go.sum', 'cmd/circula/main.go', 'e2e/global-setup.js', 'e2e/fixtures.js',
  'e2e/launch.js', 'e2e/package.json', 'e2e/package-lock.json'];
function fingerprint() {
  assert.equal(gt('rev-parse', 'HEAD'), PIN);
  assert.equal(gt('rev-parse', 'HEAD^{tree}'), MAIN_TREE);
  assert.equal(gt('diff', '--cached', '--name-only'), '');
  assert.deepEqual(fs.readFileSync(indexPath), originalIndex, 'real index bytes unchanged');
  assert(!fs.existsSync(path.join(source, 'e2e/.state')), 'shared fixture state forbidden');
  const status = git(['status', '--porcelain=v1', '-z', '--untracked-files=all']).toString().split('\0').filter(Boolean).sort();
  assert(status.every((line) => line.startsWith(' M ') || line.startsWith('?? ')));
  assert.deepEqual(status.map((line) => line.slice(3)).sort(), EXPECTED, 'exact fourteen changed/untracked paths');
  const entries = {};
  for (const file of EXPECTED) {
    const absolute = path.join(source, file);
    assert(!fs.lstatSync(absolute).isSymbolicLink());
    entries[file] = { bytes: fs.statSync(absolute).size, sha256: hashFile(absolute),
      mode: fs.statSync(absolute).mode & 0o111 ? '100755' : '100644' };
  }
  assert.equal(entries['internal/web/static/app.js'].sha256, FIXED_SHA);
  git(['read-tree', PIN], privateGit);
  git(['-c', 'core.filemode=true', 'add', '-u', '--'], privateGit);
  git(['-c', 'core.filemode=true', 'add', '--', ...EXPECTED], privateGit);
  assert.equal(git(['write-tree'], privateGit).toString().trim(), TREE, 'whole candidate tree frozen');
  const runtime = {};
  for (const file of stamps) {
    const bytes = fs.readFileSync(path.join(source, file));
    assert.deepEqual(bytes, git(['show', `${PIN}:${file}`]), `unchanged dependency/helper ${file}`);
    runtime[file] = sha(bytes);
  }
  assert.equal(runtime['e2e/global-setup.js'], '862d418fedda3f28c5fb11cbd372e80612d7578054950ac2527e54234ab24e65');
  assert.equal(runtime['e2e/package-lock.json'], '609fc797f2fa9f6b3381c63ad04410e09e3c54acc58e6f411fee6d6273e2adbb');
  return { head: PIN, tree: TREE, indexSHA256: sha(originalIndex), status, entries, runtime,
    callbackSHA256: hashFile(callback), driverSHA256: hashFile(__filename), binarySHA256: hashFile(binary),
    chromiumSHA256: hashFile(chromium) };
}
const eventsFile = path.join(temp, 'events.jsonl');
const privateLog = path.join(temp, 'private-process.log');
fs.writeFileSync(eventsFile, '', { mode: 0o600 });
const result = { schemaVersion: 1, claim: 'CORE-UX026-native-browser-focus-20261203', accepted: false,
  sourceHead: PIN, preparedTree: TREE, playwright: packageInfo.version, chromeExecutableVersion: chromeVersion,
  binarySHA256: hashFile(binary), chromiumSHA256: hashFile(chromium),
  driverSHA256: hashFile(__filename), callbackSHA256: hashFile(callback),
  scope: { qaOnly: true, standaloneNativePlaywright: true, realGoHTTP: true, globalSetupInvoked: false,
    sharedSeedInvoked: false, heldRoutesInvoked: false, bypassCSP: false,
    originalControl: 'only original app.js bytes over actual candidate HTTP asset response',
    syntheticTime: 'paused browser clock only; exact document expiry/extendable attributes overlaid',
    screenReaderManualOrWholeUX026Acceptance: false },
  bounds: { callbacks: 3, instances: 3, retries: 0, workers: 1, deadlineMs: 240_000, termGraceMs: 10_000, killAbsenceMs: 5_000 },
  diagnostics: { rawProcessLogPublished: false, rawReportsPublished: false,
    rawSafeEvents: true, eventFields: 'whitelisted path/method/status/CSP, hashes, scalar milestones; no bodies/query/cookies' } };
let child;
let logFD;
let timedOut = false;
let interrupted = false;
let signalTimer;
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
function signal(signalName) {
  if (!child?.pid) return;
  try { process.kill(-child.pid, signalName); } catch (error) { if (error.code !== 'ESRCH') throw error; }
}
function groupExists() {
  if (!child?.pid) return false;
  try { process.kill(-child.pid, 0); return true; } catch (error) { if (error.code === 'ESRCH') return false; throw error; }
}
function interrupt() { interrupted = true; signal('SIGTERM'); signalTimer ||= setTimeout(() => signal('SIGKILL'), 10_000); }
process.on('SIGINT', interrupt);
process.on('SIGTERM', interrupt);
async function cleanup() {
  signal('SIGTERM');
  const end = Date.now() + 10_000;
  while (groupExists() && Date.now() < end) await pause(50);
  signal('SIGKILL');
  const killedEnd = Date.now() + 5_000;
  while (groupExists() && Date.now() < killedEnd) await pause(50);
  result.cleanup = { ownKnownPGID: child?.pid || null, knownGroupStillExists: groupExists(),
    independentAllBrowserProcessAbsenceProved: false,
    orphanBoundary: 'Playwright browser.close and hosted job cleanup' };
  assert.equal(result.cleanup.knownGroupStillExists, false);
}
function safeFailure(error) {
  // Do not publish helper stacks/logs. Only code/name plus bounded known assertion text.
  const message = error.name === 'AssertionError' ? String(error.message).split('\n')[0].slice(0, 160) : 'native QA driver failure';
  return { code: typeof error.code === 'string' ? error.code : 'QA_FAILURE', name: error.name, message };
}
function validate(events) {
  assert.equal(events.filter((e) => e.kind === 'failure').length, 0);
  assert.equal(events.filter((e) => e.kind === 'callback-module' && e.sha256 === result.callbackSHA256).length, 1);
  const browsers = events.filter((e) => e.kind === 'browser');
  assert.equal(browsers.length, 1);
  assert.equal(browsers[0].version, chromeVersion);
  const contexts = events.filter((e) => e.kind === 'context');
  assert.equal(contexts.length, 3);
  assert(contexts.every((e) => e.bypassCSP === false && e.nativeCreated === true));
  const completed = events.filter((e) => e.kind === 'case-complete');
  assert.equal(completed.length, 3);
  assert.deepEqual(completed.map((e) => [e.caseID, e.passed, e.qualifiedRed]), [
    ['original-control-delayed', false, true], ['candidate-delayed', true, false], ['candidate-fixed', true, false] ]);
  assert.equal(events.filter((e) => e.kind === 'expected-focus-assertion-failure' &&
    e.assertion === 'UX026_WARNING_MUST_KEEP_EDITABLE_FOCUS' && e.actualActiveElementID === 'session-warning').length, 1);
  assert.equal(events.filter((e) => e.kind === 'all-cases-complete').length, 1);
  assert.equal(events.filter((e) => e.kind === 'document-overlay').length, 3);
  assert.equal(events.filter((e) => e.kind === 'served-script').length, 3);
  assert(events.filter((e) => e.kind === 'request').every((e) => e.allowed === true && e.sameOrigin === true));
  result.nativeBrowserVersion = browsers[0].version;
  result.caseResults = completed;
}
(async () => {
  let passed = false;
  try {
    result.before = fingerprint();
    const env = { ...process.env, FOCUS_SOURCE: source, FOCUS_CHROMIUM: chromium, FOCUS_EVENTS: eventsFile,
      CIRCULA_BIN: binary, TMPDIR: path.join(temp, 'tmp'), TMP: path.join(temp, 'tmp'), TEMP: path.join(temp, 'tmp'),
      XDG_CACHE_HOME: path.join(temp, 'cache'), XDG_CONFIG_HOME: path.join(temp, 'config'), XDG_RUNTIME_DIR: path.join(temp, 'runtime'),
      PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD: '1' };
    // HOME is deliberately inherited; only owned temp/XDG paths are overridden.
    for (const key of Object.keys(env)) if (key.startsWith('PW_TEST_')) delete env[key];
    logFD = fs.openSync(privateLog, 'w', 0o600);
    child = spawn(process.execPath, [callback], { cwd: source, env, detached: true, stdio: ['ignore', logFD, logFD] });
    let killTimer;
    const deadline = setTimeout(() => { timedOut = true; signal('SIGTERM'); killTimer = setTimeout(() => signal('SIGKILL'), 10_000); }, 240_000);
    try {
      result.exit = await new Promise((resolve, reject) => {
        child.once('error', reject); child.once('exit', (code, exitSignal) => resolve({ code, signal: exitSignal }));
      });
    } finally { clearTimeout(deadline); clearTimeout(killTimer); }
    assert(!timedOut && !interrupted, 'native child exceeded bound or interrupted');
    assert.equal(result.exit.signal, null);
    assert.equal(result.exit.code, 0, 'native child callbacks rejected; inspect safe event stages');
    const events = fs.readFileSync(eventsFile, 'utf8').split('\n').filter(Boolean).map(JSON.parse);
    validate(events);
    passed = true;
  } catch (error) { result.failure = safeFailure(error); process.exitCode = 1; }
  finally {
    try {
      await cleanup();
      result.after = fingerprint();
      assert.deepEqual(result.after, result.before, 'source/runtime/QA inputs must remain unchanged');
      result.sourceUnchanged = true;
    } catch (error) { result.finalizationFailure = safeFailure(error); process.exitCode = 1; }
    clearTimeout(signalTimer);
    if (logFD !== undefined) fs.closeSync(logFD);
    try {
      const events = fs.readFileSync(eventsFile);
      // Exact safe raw structured bytes; no lossy projection or secret-bearing process log.
      // Embed these exact bytes so the outer controller can retain the raw-safe
      // event identity after removing this private execution directory.
      result.rawSafeEventsJSONL = events.toString('utf8');
      result.eventsSHA256 = sha(events);
      result.eventsBytes = events.length;
    } catch (error) { result.evidenceFailure = safeFailure(error); process.exitCode = 1; }
    try {
      fs.rmSync(temp, { recursive: true, force: true });
      result.privateTemporaryRemoved = !fs.existsSync(temp);
    } catch (error) { result.removalFailure = safeFailure(error); process.exitCode = 1; }
    result.timedOut = timedOut;
    result.interrupted = interrupted;
    result.accepted = passed && result.sourceUnchanged === true && result.privateTemporaryRemoved === true && !process.exitCode;
    const bytes = Buffer.from(JSON.stringify(result, null, 2) + '\n');
    fs.writeFileSync(out, bytes, { mode: 0o600 });
    process.stdout.write(JSON.stringify({ accepted: result.accepted, eventsSHA256: result.eventsSHA256,
      summarySHA256: sha(bytes), failure: result.failure || result.finalizationFailure || null }) + '\n');
  }
})();
} catch (error) {
  // Synchronous preflight failures after ownership acquisition also remove it.
  if (temp) fs.rmSync(temp, { recursive: true, force: true });
  throw error;
}
