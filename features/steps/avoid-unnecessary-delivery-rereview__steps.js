const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const audrDriverSource = path.join('features', 'steps', 'avoid-unnecessary-delivery-rereview__driver', 'main.go');

After(function () {
  if (this.audrTempDir) {
    fs.rmSync(this.audrTempDir, { recursive: true, force: true });
    this.audrTempDir = null;
  }
});

Given(/^avoid-unnecessary-delivery-rereview: a review fixture containing build\/protected_edits_test\.go$/, function () {
  assert.ok(fs.existsSync(audrDriverSource), `missing driver source ${audrDriverSource}`);
  this.audrTempDir = fs.mkdtempSync(path.join(os.tmpdir(), 'avoid-unnecessary-delivery-rereview-'));
  this.audrBinary = path.join(this.audrTempDir, 'driver');
  execFileSync('go', ['build', '-o', this.audrBinary, audrDriverSource], { encoding: 'utf8' });
});

When(/^avoid-unnecessary-delivery-rereview: the reviewer edits build\/protected_edits_test\.go with write_file and is interrupted at the tool boundary$/, function () {
  const stdout = execFileSync(this.audrBinary, ['checkpoint-after-write'], { encoding: 'utf8' });
  this.audrResult = JSON.parse(stdout);
});

Then('avoid-unnecessary-delivery-rereview: the saved checkpoint records the edited tree as seen_tree', function () {
  const r = this.audrResult;
  assert.equal(r.matched, true, `expected saved seen_tree to match edited tree, got ${JSON.stringify(r)}`);
});

When(/^avoid-unnecessary-delivery-rereview: the reviewer edits build\/protected_edits_test\.go with write_file, resumes after interruption, and approves$/, function () {
  const stdout = execFileSync(this.audrBinary, ['resume-after-write'], { encoding: 'utf8' });
  this.audrResult = JSON.parse(stdout);
});

Then('avoid-unnecessary-delivery-rereview: the resumed review approves with zero repairs and no changed-after-delivery rejection', function () {
  const r = this.audrResult;
  assert.equal(r.verdict, 'approve', `expected approve, got ${JSON.stringify(r)}`);
  assert.equal(r.repairs, 0, `expected 0 repairs, got ${JSON.stringify(r)}`);
  assert.equal(r.delivery_rejection, false, `expected no delivery rejection, got ${JSON.stringify(r)}`);
});

When(/^avoid-unnecessary-delivery-rereview: an external edit modifies build\/protected_edits_test\.go after delivery before approval$/, function () {
  const stdout = execFileSync(this.audrBinary, ['external-edit'], { encoding: 'utf8' });
  this.audrResult = JSON.parse(stdout);
});

Then('avoid-unnecessary-delivery-rereview: the first approval is returned with the changed-after-delivery diff and one repair round', function () {
  const r = this.audrResult;
  assert.equal(r.verdict, 'approve', `expected final approve, got ${JSON.stringify(r)}`);
  assert.equal(r.repairs, 1, `expected 1 repair round, got ${JSON.stringify(r)}`);
  assert.equal(r.delivery_rejection, true, `expected delivery rejection, got ${JSON.stringify(r)}`);
  assert.equal(r.has_diff, true, `expected diff for build/protected_edits_test.go, got ${JSON.stringify(r)}`);
});
