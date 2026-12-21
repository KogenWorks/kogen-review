'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');

const prefix = 'review-compares-screen-with-reference: ';
const driver = './features/steps/review-compares-screen-with-reference__driver';
const root = path.resolve(__dirname, '../..');
const buildTimeoutMs = 85000;
const fixtureTimeoutMs = 15000;

function runFixture(fixture) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'design-ref-driver-'));
  try {
    const binary = path.join(dir, 'fixture');
    const env = {...process.env, GIT_CONFIG_GLOBAL: '/dev/null', GIT_CONFIG_NOSYSTEM: '1'};
    for (const key of Object.keys(env)) {
      if (key.startsWith('GIT_') && key !== 'GIT_CONFIG_GLOBAL' && key !== 'GIT_CONFIG_NOSYSTEM') delete env[key];
    }
    const build = spawnSync('go', ['build', '-mod=readonly', '-o', binary, driver], {
      cwd: root, env, encoding: 'utf8', timeout: buildTimeoutMs,
    });
    assert.strictEqual(build.status, 0, `building Review fixture (${driver}): ${build.error || ''}\n${build.stdout}\n${build.stderr}`);
    const run = spawnSync(binary, [], {env, input: JSON.stringify(fixture), encoding: 'utf8', timeout: fixtureTimeoutMs});
    assert.strictEqual(run.status, 0, `running Review fixture (${driver}): ${run.error || ''}\n${run.stdout}\n${run.stderr}`);
    return JSON.parse(run.stdout);
  } finally {
    fs.rmSync(dir, {recursive: true, force: true});
  }
}

function assertRefusedNaming(res, fileName) {
  assert.ok(res.tree, 'fixture must identify the saved Git tree');
  assert.notStrictEqual(res.verdict, 'approve', `Review must not approve without a valid comparison row for ${fileName}`);
  assert.strictEqual(res.approved_tree, '', 'no tree should be approved on refusal');
  assert.strictEqual(res.stop, 'candidate/review_invalid', `repeated invalid approvals must end as candidate/review_invalid; got ${res.stop}`);
  assert.ok(
    Array.isArray(res.problems) && res.problems.some(p => p.includes(fileName)),
    `expected refusal feedback naming ${fileName}; got ${JSON.stringify(res.problems)}`
  );
}

function assertApprovedWithDifference(res, fileName, difference) {
  assert.ok(res.tree, 'fixture must identify the saved Git tree');
  assert.strictEqual(res.stop, '', `Review should approve without a stop; got ${res.stop} (${res.detail})`);
  assert.strictEqual(res.verdict, 'approve', 'Review should approve');
  assert.strictEqual(res.approved_tree, res.tree, 'approval must bind the saved tree');
  assert.ok(Array.isArray(res.comparison_rows), 'review record must retain comparison rows');
  const row = res.comparison_rows.find(r => r.file === fileName);
  assert.ok(row, `review record must contain a comparison row for ${fileName}`);
  assert.strictEqual(row.same, 'no', `comparison row for ${fileName} must record same as no`);
  assert.ok(
    Array.isArray(row.differences) && row.differences.includes(difference),
    `comparison row for ${fileName} must record the difference ${JSON.stringify(difference)}; got ${JSON.stringify(row.differences)}`
  );
}

function assertStoppedForExecutor(res, executorName) {
  assert.strictEqual(res.verdict, '', `Review must stop with no verdict; got ${JSON.stringify(res.verdict)}`);
  assert.strictEqual(res.approved_tree, '', 'no tree should be approved when executor cannot deliver images');
  assert.ok(res.stop, 'Review must return a stop error when executor cannot deliver images');
  assert.strictEqual(res.executor_starts, 0, 'Review must stop before starting an image-less executor session');
  assert.ok(res.detail.includes(executorName), `stop message must name executor ${executorName}; got ${JSON.stringify(res.detail)}`);
  assert.ok(res.detail.includes('kogen-design-reference'), `stop message must name kogen-design-reference; got ${JSON.stringify(res.detail)}`);
}

function assertUnchangedApproval(res) {
  assert.ok(res.tree, 'fixture must identify the saved Git tree');
  assert.strictEqual(res.stop, '', `Review should approve without a stop; got ${res.stop}`);
  assert.strictEqual(res.verdict, 'approve', 'Review should approve');
  assert.strictEqual(res.approved_tree, res.tree, 'approval must bind the saved tree');
  assert.deepStrictEqual(res.problems, [], 'no refusal problems expected');
  assert.deepStrictEqual(res.comparison_rows, [], 'review record without block must record no comparison rows');
}

function control(mode) {
  const tree = 'fixture-tree';
  const diff = 'Primary button is shifted left.';
  const refused = {tree, verdict: '', approved_tree: '', stop: 'candidate/review_invalid', detail: '', problems: ['design reference "a.png" has no comparison row'], comparison_rows: []};
  const approvedDiff = {
    tree, verdict: 'approve', approved_tree: tree, stop: '', detail: '', problems: [],
    comparison_rows: [{file: 'a.png', same: 'no', differences: [diff]}],
  };
  const stopped = {
    tree, verdict: '', approved_tree: '', stop: 'candidate/review_images_unsupported',
    detail: 'review: executor text-only-executor cannot deliver images required by the kogen-design-reference block',
    problems: [], executor_starts: 0, comparison_rows: [],
  };
  const unchanged = {tree, verdict: 'approve', approved_tree: tree, stop: '', detail: '', problems: [], comparison_rows: []};

  if (mode === 'good') {
    assertRefusedNaming(refused, 'a.png');
    assertApprovedWithDifference(approvedDiff, 'a.png', diff);
    assertStoppedForExecutor(stopped, 'text-only-executor');
    assertUnchangedApproval(unchanged);
    assert.throws(() => assertRefusedNaming({...refused, problems: ['missing row']}, 'a.png'), /naming a\.png/);
    assert.throws(() => assertApprovedWithDifference({...approvedDiff, comparison_rows: []}, 'a.png', diff), /comparison row for a\.png/);
    assert.throws(() => assertStoppedForExecutor({...stopped, verdict: 'approve'}, 'text-only-executor'), /no verdict/);
    console.log('design-reference observer accepted valid refusal, recorded difference, and executor stop');
  } else {
    assert.strictEqual(mode, 'bad');
    try {
      assertRefusedNaming(unchanged, 'a.png');
    } catch (e) {
      assert.strictEqual(e.code, 'ERR_ASSERTION');
      assert.match(e.message, /Review must not approve/);
      console.log('design-reference observer refused unverified approval');
      process.exitCode = 1;
      return;
    }
    assert.ok(false, 'observer incorrectly accepted unverified approval');
  }
}

if (require.main === module) {
  assert.strictEqual(process.argv[2], '--control');
  control(process.argv[3]);
} else {
  const {Given, When, Then} = require('@cucumber/cucumber');
  const timing = {timeout: buildTimeoutMs + fixtureTimeoutMs + 10000};

  Given(prefix + 'a saved candidate with a kogen-design-reference block naming {string} and a kept acceptance capture', function (fileName) {
    assert.strictEqual(fileName, 'a.png');
    this.hasBlock = true;
    this.difference = 'The primary button sits left of the heading instead of below it.';
  });

  Given(prefix + 'a saved candidate with no kogen-design-reference block', function () {
    this.hasBlock = false;
  });

  When(prefix + 'the reviewer submits an approval with no comparison row for {string}', timing, function (fileName) {
    assert.strictEqual(fileName, 'a.png');
    this.result = runFixture({has_block: this.hasBlock, mode: 'native', open_images: true, use_row: false});
  });

  When(prefix + 'the reviewer submits an approval whose capture hash differs from the recorded capture for {string}', timing, function (fileName) {
    assert.strictEqual(fileName, 'a.png');
    this.result = runFixture({
      has_block: this.hasBlock, mode: 'native', open_images: true, use_row: true,
      capture_hash_override: '0000000000000000000000000000000000000000000000000000000000000000',
      same: 'yes', differences: [],
    });
  });

  When(prefix + 'the reviewer opens both images and submits a complete comparison row for {string} with same no and one difference', timing, function (fileName) {
    assert.strictEqual(fileName, 'a.png');
    this.result = runFixture({
      has_block: this.hasBlock, mode: 'native', open_images: true, use_row: true,
      same: 'no', differences: [this.difference],
    });
  });

  When(prefix + 'an external executor {string} without image delivery reviews the candidate', timing, function (executorName) {
    this.result = runFixture({
      has_block: this.hasBlock, mode: 'external', executor_name: executorName, executor_images: false, use_row: false,
    });
  });

  When(prefix + 'the reviewer submits the same plain approval without comparison rows', timing, function () {
    this.result = runFixture({has_block: this.hasBlock, mode: 'native', open_images: false, use_row: false});
  });

  Then(prefix + 'Review refuses the approval with feedback naming {string}', function (fileName) {
    assertRefusedNaming(this.result, fileName);
  });

  Then(prefix + 'Review approves on the saved tree and records the difference for {string}', function (fileName) {
    assertApprovedWithDifference(this.result, fileName, this.difference);
  });

  Then(prefix + 'Review stops with a message naming {string} and no verdict', function (executorName) {
    assertStoppedForExecutor(this.result, executorName);
  });

  Then(prefix + 'Review approves on the saved tree with no comparison rows recorded', function () {
    assertUnchangedApproval(this.result);
  });
}
