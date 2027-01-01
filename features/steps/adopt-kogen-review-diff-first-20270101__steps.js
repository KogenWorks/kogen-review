const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const path = require('node:path');
const { Given, When, Then } = require('@cucumber/cucumber');

const driverPkg = './features/steps/adopt-kogen-review-diff-first-20270101__driver';

function runDriver() {
  const out = execFileSync('go', ['run', driverPkg], {
    cwd: path.resolve(__dirname, '../..'),
    encoding: 'utf8',
    maxBuffer: 10 * 1024 * 1024,
  });
  return JSON.parse(out);
}

Given('a multi-file candidate repository with modified, deleted, and added UTF-8 files', function () {
  this.diffFirstReview = { prepared: true, data: null };
});

When('kogen-review constructs the default review material', function () {
  this.diffFirstReview.data = runDriver();
});

When('kogen-review constructs both default diff-first and explicit full-context review material', function () {
  this.diffFirstReview.data = runDriver();
});

Then('the payload includes the diffs for modified and deleted files', function () {
  const src = this.diffFirstReview.data.default_source;
  assert.ok(src.includes('diff --git a/modified_a.go b/modified_a.go'));
  assert.ok(src.includes('-	return "old-alpha"'));
  assert.ok(src.includes('+	return "new-alpha"'));
  assert.ok(src.includes('diff --git a/modified_b.go b/modified_b.go'));
  assert.ok(src.includes('-	return "old-beta"'));
  assert.ok(src.includes('+	return "new-beta"'));
  assert.ok(src.includes('diff --git a/deleted.go b/deleted.go'));
  assert.ok(src.includes('-	return "deleted-sentinel"'));
});

Then('the payload omits the full raw contents of the added files and points to the checkout', function () {
  const src = this.diffFirstReview.data.default_source;
  assert.ok(!src.includes('ADDED_ONE_BODY_SENTINEL'));
  assert.ok(!src.includes('ADDED_TWO_BODY_SENTINEL'));
  assert.ok(src.includes('added_one.go (added; mode 100644)'));
  assert.ok(src.includes('added_two.go (added; mode 100644)'));
  assert.ok(src.includes('read in checkout'));
});

Then('the catalog records every changed, deleted, and added path with its status, mode, object, size, and SHA-256', function () {
  const files = this.diffFirstReview.data.default_files;
  const byPath = new Map(files.map((f) => [f.path, f]));
  const expected = {
    'modified_a.go': 'changed',
    'modified_b.go': 'changed',
    'deleted.go': 'deleted',
    'added_one.go': 'added',
    'added_two.go': 'added',
  };
  for (const [filePath, status] of Object.entries(expected)) {
    const entry = byPath.get(filePath);
    assert.ok(entry, `missing catalog entry for ${filePath}`);
    assert.equal(entry.status, status);
    assert.ok(entry.mode);
    assert.ok(entry.git_object);
    assert.ok(entry.bytes > 0);
    assert.ok(entry.sha256);
  }
});

Then('every modified and deleted hunk remains present in the diff', function () {
  const src = this.diffFirstReview.data.default_source;
  assert.ok(src.includes('old-alpha'));
  assert.ok(src.includes('new-alpha'));
  assert.ok(src.includes('old-beta'));
  assert.ok(src.includes('new-beta'));
  assert.ok(src.includes('deleted-sentinel'));
});

Then('the diff-first source payload is strictly smaller than the full-context source payload', function () {
  const data = this.diffFirstReview.data;
  assert.ok(
    data.default_source_bytes < data.full_source_bytes,
    `expected default (${data.default_source_bytes}) < full (${data.full_source_bytes})`
  );
});

Then('the full-context payload includes the added file contents while the diff-first payload does not', function () {
  const data = this.diffFirstReview.data;
  assert.ok(data.full_context_source.includes('ADDED_ONE_BODY_SENTINEL'));
  assert.ok(data.full_context_source.includes('ADDED_TWO_BODY_SENTINEL'));
  assert.ok(!data.default_source.includes('ADDED_ONE_BODY_SENTINEL'));
  assert.ok(!data.default_source.includes('ADDED_TWO_BODY_SENTINEL'));
});
