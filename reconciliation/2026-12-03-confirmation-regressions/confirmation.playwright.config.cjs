'use strict';
const path = require('path');
const assert = require('assert/strict');
const source = process.env.CONFIRM_QA_SOURCE;
assert(source && path.isAbsolute(source));
assert(process.env.CONFIRM_QA_CHROMIUM && path.isAbsolute(process.env.CONFIRM_QA_CHROMIUM));
const { defineConfig } = require(path.join(source, 'e2e/node_modules/@playwright/test'));
module.exports = defineConfig({
  testDir: path.join(source, 'e2e/tests'),
  testMatch: ['leave-confirm-correction.spec.js', 'terms-confirm-correction.spec.js'],
  // Deliberately no globalSetup; each unchanged callback owns its fresh instance.
  workers: 1,
  fullyParallel: false,
  retries: 0,
  repeatEach: 1,
  timeout: 90_000,
  globalTimeout: 240_000,
  reporter: [['json', { outputFile: process.env.CONFIRM_QA_JSON }]],
  outputDir: process.env.CONFIRM_QA_TEST_OUTPUT,
  preserveOutput: 'never',
  use: {
    headless: true,
    bypassCSP: false,
    launchOptions: {
      executablePath: process.env.CONFIRM_QA_CHROMIUM,
      args: ['--no-sandbox', '--disable-gpu', '--disable-dev-shm-usage'],
    },
    trace: 'off',
    screenshot: 'off',
    video: 'off',
  },
});
