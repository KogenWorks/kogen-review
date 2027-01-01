const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { AfterAll, BeforeAll, Given, Then, When } = require('@cucumber/cucumber');

let disallowIntentDriverDir;
let disallowIntentDriverBin;

BeforeAll({ timeout: 60000 }, function () {
  disallowIntentDriverDir = fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-review-disallow-driver-'));
  disallowIntentDriverBin = path.join(disallowIntentDriverDir, 'driver');
  execFileSync('go', ['build', '-o', disallowIntentDriverBin, './features/steps/kogen-review-disallow-intent-dir-in-diffs__driver'], {
    stdio: 'pipe',
  });
});

AfterAll(function () {
  if (disallowIntentDriverDir) {
    fs.rmSync(disallowIntentDriverDir, { recursive: true, force: true });
  }
});

Given('kogen-review-disallow-intent-dir-in-diffs: a candidate scenario {string}', function (mode) {
  this.disallowIntentMode = mode;
});

When('kogen-review-disallow-intent-dir-in-diffs: review runs on the candidate', function () {
  const stdout = execFileSync(disallowIntentDriverBin, [this.disallowIntentMode], { encoding: 'utf8' });
  this.disallowIntentResult = JSON.parse(stdout);
});

Then('kogen-review-disallow-intent-dir-in-diffs: it stops with {string}', function (expected) {
  const actual = `${this.disallowIntentResult.error_class}/${this.disallowIntentResult.error_reason}`;
  assert.equal(actual, expected, `got ${actual}, want ${expected}; result=${JSON.stringify(this.disallowIntentResult)}`);
});

Then('kogen-review-disallow-intent-dir-in-diffs: the blocking finding names {string}', function (expectedPath) {
  const blocking = (this.disallowIntentResult.findings || []).filter((f) => f.severity === 'blocking');
  assert.ok(blocking.length > 0, `expected blocking finding, got ${JSON.stringify(this.disallowIntentResult.findings)}`);
  const match = blocking.some((f) => f.path === expectedPath && String(f.message || '').includes(expectedPath));
  assert.ok(match, `expected blocking finding naming ${expectedPath}, got ${JSON.stringify(blocking)}`);
});

Then('kogen-review-disallow-intent-dir-in-diffs: no model request is sent', function () {
  assert.equal(this.disallowIntentResult.requests, 0, `expected 0 model requests, got ${this.disallowIntentResult.requests}`);
});

Then('kogen-review-disallow-intent-dir-in-diffs: no executor session is started', function () {
  assert.equal(this.disallowIntentResult.starts, 0, `expected 0 executor starts, got ${this.disallowIntentResult.starts}`);
});

Then('kogen-review-disallow-intent-dir-in-diffs: it returns verdict {string} with no blocking findings', function (expectedVerdict) {
  assert.equal(this.disallowIntentResult.verdict, expectedVerdict, `got verdict ${this.disallowIntentResult.verdict}, want ${expectedVerdict}; result=${JSON.stringify(this.disallowIntentResult)}`);
  assert.equal(this.disallowIntentResult.error_class, '', `unexpected error: ${this.disallowIntentResult.error_class}/${this.disallowIntentResult.error_reason}`);
  const blocking = (this.disallowIntentResult.findings || []).filter((f) => f.severity === 'blocking');
  assert.equal(blocking.length, 0, `expected no blocking findings, got ${JSON.stringify(blocking)}`);
});
