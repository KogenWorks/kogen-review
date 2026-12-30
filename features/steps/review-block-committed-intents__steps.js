const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { AfterAll, BeforeAll, Given, Then, When } = require('@cucumber/cucumber');

let driverDir;
let driverBin;

BeforeAll({ timeout: 60000 }, function () {
  driverDir = fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-review-ci-driver-'));
  driverBin = path.join(driverDir, 'driver');
  execFileSync('go', ['build', '-o', driverBin, './features/steps/review-block-committed-intents__driver'], {
    stdio: 'pipe',
  });
});

AfterAll(function () {
  if (driverDir) {
    fs.rmSync(driverDir, { recursive: true, force: true });
  }
});

Given('review-block-committed-intents: a candidate scenario {string}', function (mode) {
  this.mode = mode;
});

When('review-block-committed-intents: review runs on the candidate', function () {
  const stdout = execFileSync(driverBin, [this.mode], { encoding: 'utf8' });
  this.result = JSON.parse(stdout);
});

Then('review-block-committed-intents: it stops with {string}', function (expected) {
  const actual = `${this.result.error_class}/${this.result.error_reason}`;
  assert.equal(actual, expected, `got ${actual}, want ${expected}; result=${JSON.stringify(this.result)}`);
});

Then('review-block-committed-intents: the blocking finding names {string}', function (expectedPath) {
  const blocking = (this.result.findings || []).filter((f) => f.severity === 'blocking');
  assert.ok(blocking.length > 0, `expected blocking finding, got ${JSON.stringify(this.result.findings)}`);
  const match = blocking.some((f) => f.path === expectedPath && String(f.message || '').includes(expectedPath));
  assert.ok(match, `expected blocking finding naming ${expectedPath}, got ${JSON.stringify(blocking)}`);
});

Then('review-block-committed-intents: no model request is sent', function () {
  assert.equal(this.result.requests, 0, `expected 0 model requests, got ${this.result.requests}`);
});

Then('review-block-committed-intents: no executor session is started', function () {
  assert.equal(this.result.starts, 0, `expected 0 executor starts, got ${this.result.starts}`);
});

Then('review-block-committed-intents: it returns verdict {string} with no blocking findings', function (expectedVerdict) {
  assert.equal(this.result.verdict, expectedVerdict, `got verdict ${this.result.verdict}, want ${expectedVerdict}; result=${JSON.stringify(this.result)}`);
  assert.equal(this.result.error_class, '', `unexpected error: ${this.result.error_class}/${this.result.error_reason}`);
  const blocking = (this.result.findings || []).filter((f) => f.severity === 'blocking');
  assert.equal(blocking.length, 0, `expected no blocking findings, got ${JSON.stringify(blocking)}`);
});
