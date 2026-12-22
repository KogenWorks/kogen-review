'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');

const prefix = 'picture-differences-need-a-recorded-decision: ';
const driver = './features/steps/picture-differences-need-a-recorded-decision__driver';
const root = path.resolve(__dirname, '../..');

let binary;

// build compiles the driver once for all scenarios of this process.
function build(env) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'picture-differences-'));
  process.on('exit', () => fs.rmSync(dir, {recursive: true, force: true}));
  const file = path.join(dir, 'driver');
  const built = spawnSync('go', ['build', '-o', file, driver], {cwd: root, env, encoding: 'utf8', timeout: 80000});
  assert.strictEqual(built.status, 0, `go build ${driver}: ${built.error || ''}\n${built.stdout}${built.stderr}`);
  return file;
}

// review runs the script with the native and with an external reviewer.
function review(script) {
  const env = {...process.env, GIT_CONFIG_GLOBAL: '/dev/null', GIT_CONFIG_NOSYSTEM: '1'};
  for (const key of Object.keys(env)) {
    if (key.startsWith('GIT_') && !key.startsWith('GIT_CONFIG_')) delete env[key];
  }
  binary ||= build(env);
  return ['native', 'external'].map(mode => {
    const run = spawnSync(binary, [], {env, input: JSON.stringify({mode, ...script}), encoding: 'utf8', timeout: 12000});
    assert.strictEqual(run.status, 0, `${driver}: ${run.error || ''}\n${run.stdout}${run.stderr}`);
    return {mode, ...JSON.parse(run.stdout)};
  });
}

const oneSpace = text => text.split(/\s+/).join(' ');

function assertRefused(results, file, difference) {
  for (const r of results) {
    assert.notStrictEqual(r.verdict, 'approve', `${r.mode} review: the approval must be refused: got approve`);
    assert.ok(r.refusal.includes(file) && r.refusal.includes(difference), `${r.mode} review: the refusal must name ${file} and quote the difference: want ${difference}, got ${r.refusal} (stop ${r.stop})`);
  }
}

function assertWayOut(results) {
  for (const r of results) {
    for (const want of ['repair', 'changes', 'blocking finding']) {
      assert.ok(r.refusal.includes(want), `${r.mode} review: the refusal must say how to go on: want ${want}, got ${r.refusal}`);
    }
  }
}

function assertNotQuoted(results, difference) {
  for (const r of results) {
    assert.ok(!r.refusal.includes(difference), `${r.mode} review: the refusal must not quote the accepted difference: got ${r.refusal}`);
  }
}

function assertApproved(results) {
  for (const r of results) {
    assert.strictEqual(r.verdict, 'approve', `${r.mode} review: the approval must be accepted: got ${JSON.stringify(r.verdict)}, want approve; told ${r.refusal}, stop ${r.stop}`);
  }
}

function assertRecorded(results, file, same, difference) {
  for (const r of results) {
    const rows = (r.record.design_references || []).map(row => ({file: row.file, same: row.same, differences: row.differences.map(oneSpace)}));
    assert.deepStrictEqual(rows, [{file, same, differences: [difference]}], `${r.mode} review: the record must hold the row: got ${JSON.stringify(rows)}`);
  }
}

function assertProgress(results, line) {
  for (const r of results) {
    const got = r.progress.filter(l => l.includes('accepted difference'));
    assert.deepStrictEqual(got, [line], `${r.mode} review: the progress must have the accepted difference once: got ${JSON.stringify(got)}, want ${JSON.stringify([line])}`);
  }
}

function assertMaterial(results, text) {
  for (const r of results) {
    assert.ok(r.opening.includes(text), `${r.mode} review: the material must contain the instruction: want ${text}, got ${r.opening.split('\n').filter(l => l.includes('design_references')).join('\n')}`);
  }
}

// control judges recorded results without a review: good holds what each check must accept and
// refuse, and bad must fail because an approval with an unaccepted difference stands.
function control(mode) {
  const line = 'kogen: review 1: accepted difference from a.png: One.';
  const refused = [{mode: 'native', verdict: '', refusal: 'a.png: "Two."; repair it, or submit changes with a blocking finding that names it', stop: 'ended'}];
  const approved = [{
    mode: 'native', verdict: 'approve', refusal: '', stop: '', opening: 'Compare.\n', progress: ['kogen: review 1: approve, 0 blocking', line],
    record: {design_references: [{file: 'a.png', same: 'no', differences: ['One.']}]},
  }];
  if (mode === 'bad') {
    assertRefused(approved, 'a.png', 'Two.');
    return;
  }
  assertRefused(refused, 'a.png', 'Two.');
  assertWayOut(refused);
  assertNotQuoted(refused, 'One.');
  assertApproved(approved);
  assertRecorded(approved, 'a.png', 'no', 'One.');
  assertProgress(approved, line);
  assertMaterial(approved, 'Compare.');
  assert.throws(() => assertRefused(refused, 'a.png', 'One.'), /quote the difference/);
  assert.throws(() => assertWayOut([{...refused[0], refusal: 'a.png: "Two."'}]), /how to go on/);
  assert.throws(() => assertNotQuoted(refused, 'Two.'), /must not quote/);
  assert.throws(() => assertApproved(refused), /must be accepted/);
  assert.throws(() => assertRecorded([{...approved[0], record: {}}], 'a.png', 'no', 'One.'), /must hold the row/);
  assert.throws(() => assertProgress([{...approved[0], progress: [line, line]}], line), /once/);
  assert.throws(() => assertMaterial(approved, 'Judge.'), /must contain the instruction/);
  console.log('picture-differences observer accepted the refusal and the accepted difference');
}

if (require.main === module) {
  try {
    control(process.argv[3]);
  } catch (e) {
    console.log(e.message);
    process.exitCode = 1;
  }
} else {
  const {Given, When, Then} = require('@cucumber/cucumber');
  const timing = {timeout: 110000};

  Given(prefix + 'an approved Intent whose entry for {string} accepts nothing', function (file) {
    assert.strictEqual(file, 'a.png');
    this.script = {};
  });

  Given(prefix + 'an approved Intent whose entry for {string} accepts the difference {string}', function (file, difference) {
    assert.strictEqual(file, 'a.png');
    this.accepted = difference;
    this.script = {accepted_differences: [{difference}]};
  });

  Given(prefix + 'an approved Intent whose entry for {string} has the plain string {string} as accepted_differences', function (file, text) {
    assert.strictEqual(file, 'a.png');
    this.script = {accepted_differences: text};
  });

  When(prefix + 'a native and an external reviewer each approve with same "no" and the difference {string}', timing, function (difference) {
    this.results = review({...this.script, differences: [difference]});
  });

  When(prefix + 'a native and an external reviewer each approve with the differences {string} and {string}', timing, function (first, second) {
    this.results = review({...this.script, differences: [first, second]});
  });

  When(prefix + 'a native and an external reviewer each approve with that difference, with a line break in place of one space', timing, function () {
    this.results = review({...this.script, differences: [this.accepted.replace(' ', '\n')]});
  });

  When(prefix + 'a native and an external reviewer each approve with {int} differences of more than {int} characters each', timing, function (count, length) {
    this.differences = Array.from({length: count}, (_, i) => `Part ${i + 1} of the screen differs ${'and differs again '.repeat(Math.ceil(length / 18))}up to end ${i + 1}.`);
    this.results = review({...this.script, differences: this.differences});
  });

  When(prefix + 'a native and an external review of it start', timing, function () {
    this.results = review({...this.script, differences: ['The icon tile is missing.']});
  });

  Then(prefix + 'each approval is refused, naming {string} and quoting {string}', function (file, difference) {
    assertRefused(this.results, file, difference);
  });

  Then(prefix + 'each refusal says to repair it or to submit changes with a blocking finding', function () {
    assertWayOut(this.results);
  });

  Then(prefix + 'no refusal quotes {string}', function (difference) {
    assertNotQuoted(this.results, difference);
  });

  Then(prefix + 'each refusal quotes every one of these differences whole', function () {
    for (const difference of this.differences) assertRefused(this.results, 'a.png', difference);
  });

  Then(prefix + 'each review ends with approve', function () {
    assertApproved(this.results);
  });

  Then(prefix + 'each review record holds the row for {string} with same {string} and that difference', function (file, same) {
    assertRecorded(this.results, file, same, this.accepted);
  });

  Then(prefix + 'the progress of each review has one accepted difference, the line {string}', function (line) {
    assertProgress(this.results, line);
  });

  Then(prefix + 'the material of each review contains the text', function (text) {
    assertMaterial(this.results, text);
  });
}
