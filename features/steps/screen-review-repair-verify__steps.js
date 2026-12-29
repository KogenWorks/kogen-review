const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const driverSource = path.join('features', 'steps', 'screen-review-repair-verify__driver', 'main.go');

After(function () {
  if (this.srTempDir) {
    fs.rmSync(this.srTempDir, { recursive: true, force: true });
    this.srTempDir = null;
  }
});

Given('screen-review-repair-verify: a screen review fixture with a design reference and executable screen script', function () {
  assert.ok(fs.existsSync(driverSource), `missing driver source ${driverSource}`);
  this.srTempDir = fs.mkdtempSync(path.join(os.tmpdir(), 'screen-review-repair-verify-'));
  this.srBinary = path.join(this.srTempDir, 'driver');
  execFileSync('go', ['build', '-o', this.srBinary, driverSource], { encoding: 'utf8' });
});

When('screen-review-repair-verify: the reviewer edits the candidate and answers changes on each turn', function () {
  const stdout = execFileSync(this.srBinary, ['screen-repair'], { encoding: 'utf8' });
  this.srResult = JSON.parse(stdout);
});

Then('screen-review-repair-verify: the repair is verified once and the second changes blocks with review_blocked', function () {
  const r = this.srResult;
  assert.equal(r.verifies, 1, `expected 1 verification call, got ${JSON.stringify(r)}`);
  assert.equal(r.requests, 2, `expected 2 review requests, got ${JSON.stringify(r)}`);
  assert.equal(r.repairs, 1, `expected 1 repair round, got ${JSON.stringify(r)}`);
  assert.equal(r.repaired_calls, 1, `expected 1 Env.Repaired call, got ${JSON.stringify(r)}`);
  assert.equal(r.error, 'candidate/review_blocked', `expected candidate/review_blocked, got ${JSON.stringify(r)}`);
  assert.equal(r.has_returned_repair, true, `expected Session.ReturnedRepair to exist, got ${JSON.stringify(r)}`);
});
