'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');

const prefix = 'repaired-screen-is-captured-and-compared: ';
const driver = './features/steps/repaired-screen-is-captured-and-compared__driver';
const root = path.resolve(__dirname, '../..');
const instruction = 'For each kogen-design-reference entry';

let binary;

// build compiles the driver once for all scenarios of this process.
function build(env) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'repaired-screen-'));
  process.on('exit', () => fs.rmSync(dir, {recursive: true, force: true}));
  const file = path.join(dir, 'driver');
  const built = spawnSync('go', ['build', '-o', file, driver], {cwd: root, env, encoding: 'utf8', timeout: 90000});
  assert.strictEqual(built.status, 0, `go build ${driver}: ${built.error || ''}\n${built.stdout}${built.stderr}`);
  return file;
}

function review(script) {
  const env = {...process.env, GIT_CONFIG_GLOBAL: '/dev/null', GIT_CONFIG_NOSYSTEM: '1'};
  for (const key of Object.keys(env)) {
    if (key.startsWith('GIT_') && !key.startsWith('GIT_CONFIG_')) delete env[key];
  }
  binary ||= build(env);
  const run = spawnSync(binary, [], {env, input: JSON.stringify(script), encoding: 'utf8', timeout: 15000});
  assert.strictEqual(run.status, 0, `${driver}: ${run.error || ''}\n${run.stdout}${run.stderr}`);
  return JSON.parse(run.stdout);
}

const edit = file => ({do: 'edit', path: file, text: 'repaired\n'});
const approve = (sha, tree) => ({do: 'approve', sha, tree});

// told is what the reviewer received at the start of the given round (0 is the opening).
function told(res, round) {
  assert.ok(res.told[round], `the reviewer must be asked again after round ${round}: got ${res.told.length - 1} answered rounds, stop ${JSON.stringify(res.stop)}, verdict ${JSON.stringify(res.verdict)}`);
  return res.told[round];
}

function assertNames(text, capture) {
  for (const key of ['path', 'sha256', 'tree']) {
    assert.ok(text.includes(capture[key]), `the text to the reviewer must contain the ${key} of the capture: want ${capture[key]}, got ${text}`);
  }
}

function assertRepeatsInstruction(text, res) {
  const opening = res.opening;
  const from = opening.indexOf(instruction);
  const to = opening.indexOf('\n', opening.indexOf(res.old.path, from));
  assert.ok(from >= 0 && to > from, 'the opening must hold the design-reference instruction and the old capture');
  let want = opening.slice(from, to);
  for (const key of ['path', 'sha256', 'tree']) want = want.replace(res.old[key], res.new[key]);
  assert.ok(text.includes(want), `the text to the reviewer must repeat the instruction with the new capture: want ${want}, got ${text}`);
}

function assertApproved(res) {
  assert.strictEqual(res.verdict, 'approve', `the review must end with approve: got ${JSON.stringify(res.verdict)}, stop ${JSON.stringify(res.stop)}`);
  assert.strictEqual(res.approved_tree, res.new.tree, 'the approved tree must be the edited, verified tree');
  assert.notStrictEqual(res.approved_tree, res.old.tree, 'the approved tree must differ from the first tree');
}

function assertRecordedRow(res) {
  assert.deepStrictEqual(res.record.design_references, [{
    file: 'a.png', reference_sha256: res.reference_sha256, capture_sha256: res.new.sha256, capture_tree: res.new.tree, same: 'yes', differences: [],
  }]);
}

// control judges recorded results without a review: good holds what each check must accept, and
// bad must fail because a text names the old capture.
function control(mode) {
  const old = {path: 'captures-1/a.png', sha256: 'aaaa', tree: 'tree-1'};
  const fresh = {path: 'captures-2/a.png', sha256: 'bbbb', tree: 'tree-2'};
  const text = c => `${instruction}, compare.\nKept acceptance captures:\n- name: a.png, path: ${c.path}, sha256: ${c.sha256}, tree: ${c.tree}\n`;
  const row = c => ({file: 'a.png', reference_sha256: 'cccc', capture_sha256: c.sha256, capture_tree: c.tree, same: 'yes', differences: []});
  const res = {reference_sha256: 'cccc', old, new: fresh, opening: text(old), verdict: 'approve', approved_tree: 'tree-2', record: {design_references: [row(fresh)]}};
  if (mode === 'bad') {
    assertNames(text(old), fresh);
    return;
  }
  assertNames(text(fresh), fresh);
  assertRepeatsInstruction(text(fresh), res);
  assertApproved(res);
  assertRecordedRow(res);
  assert.throws(() => assertRepeatsInstruction(text(old), res), /with the new capture/);
  assert.throws(() => assertApproved({...res, approved_tree: 'tree-1'}), /edited, verified tree/);
  assert.throws(() => assertRecordedRow({...res, record: {design_references: [row(old)]}}));
  console.log('repaired-screen observer accepted the new capture');
}

if (require.main === module) {
  try {
    control(process.argv[3]);
  } catch (e) {
    console.log(e.message.split(':')[0]);
    process.exitCode = 1;
  }
} else {
  const {Given, When, Then} = require('@cucumber/cucumber');
  const timing = {timeout: 110000};

  const run = (world, mode, rounds) => {
    world.result = review({mode, folder: world.folder, rounds});
  };

  Given(prefix + 'a candidate with a design reference and a kept capture of {string}', function (name) {
    assert.strictEqual(name, 'a.png');
    this.folder = '';
  });

  Given(prefix + 'the path of the kept capture is longer than {int} characters', function (length) {
    this.folder = `${'screen'.repeat(10)}/`.repeat(Math.ceil(length / 60));
  });

  When(prefix + 'an external reviewer edits {string} and approves with a row for the old capture', timing, function (file) {
    run(this, 'external', [[edit(file), approve('old', 'old')]]);
  });

  When(prefix + 'an external reviewer edits {string}, approves with a row for the old capture and then approves with a row for the new capture', timing, function (file) {
    run(this, 'external', [[edit(file), approve('old', 'old')], [approve('new', 'new')]]);
  });

  When(prefix + 'an external reviewer edits {string}, approves with a row for the old capture and then approves with the SHA-256 of the old capture and the tree of the new one', timing, function (file) {
    run(this, 'external', [[edit(file), approve('old', 'old')], [approve('old', 'new')]]);
    this.refusal = 2;
  });

  When(prefix + 'a native reviewer edits {string}, approves with a row for the old capture, opens the new capture and approves with its row', timing, function (file) {
    run(this, 'native', [
      [edit(file), approve('old', 'old')],
      [{do: 'open', path: 'reference'}, {do: 'open', path: 'new'}],
      [approve('new', 'new')],
    ]);
  });

  When(prefix + 'a native reviewer edits {string} and requests a fresh verification', timing, function (file) {
    run(this, 'native', [[edit(file)], [{do: 'refresh'}]]);
    this.returned = 2;
  });

  When(prefix + 'an external reviewer approves the unedited candidate with a wrong capture SHA-256', timing, function () {
    run(this, 'external', [[approve('wrong', 'old')]]);
    this.refusal = 1;
  });

  When(prefix + 'an external reviewer approves the unedited candidate with a wrong capture tree', timing, function () {
    run(this, 'external', [[approve('old', 'wrong')]]);
    this.refusal = 1;
  });

  Then(prefix + 'the edited tree was verified {int} time before the reviewer was asked again', function (count) {
    const {verifications, text} = told(this.result, 1);
    assert.strictEqual(verifications, count, `verifications after the approval of the edited tree: got ${verifications}, want ${count}; the reviewer was told ${text}`);
  });

  Then(prefix + 'the text after that approval names the path, SHA-256 and tree of the new capture', function () {
    assert.ok(this.result.new.path, 'the edited tree must have been verified and captured');
    assertNames(told(this.result, 1).text, this.result.new);
  });

  Then(prefix + 'that text repeats the design-reference instruction of the opening with the new capture', function () {
    assertRepeatsInstruction(told(this.result, this.returned || 1).text, this.result);
  });

  Then(prefix + 'the review ends with approve on the edited tree', function () {
    assertApproved(this.result);
  });

  Then(prefix + 'the review record holds the row for the new capture', function () {
    assertRecordedRow(this.result);
  });

  Then(prefix + 'only the second approval is refused', function () {
    const refusals = [told(this.result, 1).refusals, told(this.result, 2).refusals];
    assert.deepStrictEqual(refusals, [0, 1], `refused approvals after each of the two: got ${refusals}, want 0,1`);
  });

  Then(prefix + 'the refusal names the path, SHA-256 and tree of the new capture', function () {
    assertNames(told(this.result, this.refusal).text, this.result.new);
  });

  Then(prefix + 'the refusal names the path, SHA-256 and tree of the kept capture', function () {
    const {refusals, text} = told(this.result, this.refusal);
    assert.strictEqual(refusals, 1, `refused approvals: got ${refusals}, want 1`);
    assertNames(text, this.result.old);
  });

  Then(prefix + 'the review did not end with the first approval', function () {
    told(this.result, 1);
  });

  Then(prefix + 'the answer to the request names the path, SHA-256 and tree of the new capture', function () {
    assert.ok(this.result.new.path, 'the requested verification must have run');
    assertNames(told(this.result, 2).text, this.result.new);
  });
}
