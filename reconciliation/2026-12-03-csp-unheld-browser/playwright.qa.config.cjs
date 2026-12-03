'use strict';
const path = require('path');
const source = process.env.CSP_QA_SOURCE;
if (!source) throw new Error('CSP_QA_SOURCE must identify the isolated candidate checkout');
const { defineConfig } = require(path.join(source, 'e2e/node_modules/@playwright/test'));
const { chromiumExecutable } = require(path.join(source, 'e2e/launch.js'));
module.exports = defineConfig({
  testDir: path.join(source, 'e2e/tests'),
  testMatch: process.env.CSP_QA_CASE === 'positive'
    ? ['csp-sweep.spec.js', 'session-extend-csp.spec.js'] : ['csp-sweep.spec.js'],
  globalSetup: require.resolve('./minimal-seed.cjs'),
  workers: 1,
  fullyParallel: false,
  retries: 0,
  repeatEach: 1,
  timeout: 120_000,
  globalTimeout: 250_000,
  reporter: [['list'], ['json', { outputFile: process.env.CSP_QA_JSON }]],
  outputDir: process.env.CSP_QA_TEST_OUTPUT,
  use: {
    headless: true,
    bypassCSP: false,
    launchOptions: {
      executablePath: chromiumExecutable(),
      args: ['--no-sandbox', '--disable-gpu', '--disable-dev-shm-usage'],
    },
    trace: 'off',
    screenshot: 'off',
    video: 'off',
  },
});
