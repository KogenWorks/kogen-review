const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { After, Before, Given, Then, When } = require('@cucumber/cucumber');

const tag = '@kogen-review-scope-committed-intents';

Before({ tags: tag, timeout: 120000 }, function () {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-review-scope-driver-'));
  this.scopeIntents = { dir, driver: path.join(dir, 'driver') };
  execFileSync('go', ['build', '-o', this.scopeIntents.driver, './features/steps/kogen-review-scope-committed-intents__driver'], {
    stdio: 'pipe',
  });
});

After({ tags: tag }, function () {
  fs.rmSync(this.scopeIntents.dir, { recursive: true, force: true });
});

Given('scope-committed-intents: the Intent {string} has a candidate adding {string}', function (slug, added) {
  assert.equal(slug, 'is-even');
  this.scopeIntents.added = added;
});

When('scope-committed-intents: the {word} review runs', { timeout: 60000 }, function (reviewer) {
  const stdout = execFileSync(this.scopeIntents.driver, [reviewer, this.scopeIntents.added], { encoding: 'utf8' });
  this.scopeIntents.result = JSON.parse(stdout);
});

Then('scope-committed-intents: the candidate is approved after a model request', function () {
  const { result } = this.scopeIntents;
  assert.equal(result.verdict, 'approve', `got ${JSON.stringify(result)}, want approve`);
  assert.equal(result.error_class, '', `got ${JSON.stringify(result)}, want no error`);
  assert.equal(result.requests, 1, `got ${result.requests} model requests, want 1`);
});

Then('scope-committed-intents: the candidate reaches the executor without an intent path finding', function () {
  const { result } = this.scopeIntents;
  assert.equal(result.starts, 1, `got ${JSON.stringify(result)}, want 1 executor start`);
  assert.deepEqual(result.findings, [], `got ${JSON.stringify(result.findings)}, want no findings`);
});

Then('scope-committed-intents: the review blocks {string} before any reviewer runs', function (blockedPath) {
  const { result } = this.scopeIntents;
  assert.equal(`${result.error_class}/${result.error_reason}`, 'candidate/review_blocked', `got ${JSON.stringify(result)}`);
  assert.deepEqual(
    result.findings.map((finding) => [finding.severity, finding.path, finding.message]),
    [['blocking', blockedPath, `committed intent path ${blockedPath} must not be added or modified under .kogen/intents/`]],
  );
  assert.equal(result.requests, 0, `got ${result.requests} model requests, want 0`);
  assert.equal(result.starts, 0, `got ${result.starts} executor starts, want 0`);
});
