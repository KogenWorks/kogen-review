'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');

const slug = 'repaired-candidate-is-verified-before-citations';
const prefix = `${slug}: `;
const root = path.resolve(__dirname, '../..');
const source = path.join(__dirname, `${slug}__driver`, 'driver_test.go.txt');
const driver = 'TestRepairedCandidateDriver';

let built;

function goEnv(extra) {
  const env = {...process.env, ...extra};
  for (const key of Object.keys(env)) if (key.startsWith('GIT_')) delete env[key];
  return Object.assign(env, {GIT_CONFIG_GLOBAL: '/dev/null', GIT_CONFIG_NOSYSTEM: '1'});
}

// build compiles the contract test package with the driver laid over it, once per process.
function build() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rcv-'));
  process.on('exit', () => fs.rmSync(dir, {recursive: true, force: true}));
  const overlay = path.join(dir, 'overlay.json');
  fs.writeFileSync(overlay, JSON.stringify({Replace: {[path.join(root, 'contract', 'zz_repaired_candidate_driver_test.go')]: source}}));
  const binary = path.join(dir, 'contract.test');
  const run = spawnSync('go', ['test', '-c', '-overlay', overlay, '-o', binary, './contract'], {cwd: root, env: goEnv(), encoding: 'utf8', timeout: 100000});
  assert.strictEqual(run.status, 0, `go test -c ./contract with ${driver}: ${run.error || ''}\n${run.stdout}${run.stderr}`);
  return {dir, binary};
}

function review(script) {
  built ||= build();
  const report = path.join(built.dir, 'report.json');
  fs.rmSync(report, {force: true});
  const run = spawnSync(built.binary, ['-test.run', `^${driver}$`], {
    cwd: path.join(root, 'contract'), env: goEnv({RCV_SCRIPT: JSON.stringify(script), RCV_REPORT: report}), encoding: 'utf8', timeout: 30000,
  });
  assert.ok(run.status === 0 && fs.existsSync(report), `${driver} in ./contract must run and write its report: exit ${run.status} ${run.error || ''}\n${run.stdout}${run.stderr}`);
  return JSON.parse(fs.readFileSync(report, 'utf8'));
}

// message is the nth message to the reviewer; the first is the opening of the review.
function message(res, n) {
  const told = res.told[n - 2];
  assert.ok(told, `message ${n} to the reviewer is missing: got ${res.told.length + 1} messages, verdict ${JSON.stringify(res.verdict)}, stop ${JSON.stringify(res.stop)}`);
  return told;
}

function assertApproved(res, rounds, verifications) {
  const got = {verdict: res.verdict, rounds: res.rounds, verifications: res.verifications};
  assert.deepStrictEqual(got, {verdict: 'approve', rounds, verifications}, `the review must end with approve after ${rounds} rounds and ${verifications} verifications: got ${JSON.stringify(got)}, stop ${JSON.stringify(res.stop)}, messages ${JSON.stringify(res.told)}`);
  assert.strictEqual(res.approved_tree, res.trees.at(-1), 'the approved tree must be the last verified tree');
  assert.notStrictEqual(res.approved_tree, res.trees[0], 'the approved tree must be the changed tree');
}

function assertNoneBegins(res, text) {
  for (const told of res.told) {
    assert.ok(!told.text.startsWith(text), `no message to the reviewer may begin with ${text}: got ${told.text}`);
  }
}

function assertCarriesFailure(res, n) {
  const {text} = message(res, n);
  for (const want of ['Final verification of your repairs failed', 'fixture feedback of pass 2']) {
    assert.ok(text.includes(want), `message ${n} must carry the failed verification: want ${want}, got ${text}`);
  }
}

function assertOmits(res, n, unwanted) {
  const {text} = message(res, n);
  assert.ok(!text.includes(unwanted), `message ${n} must not contain ${unwanted}: got ${text}`);
}

function assertRefused(res, n, reason, verifications) {
  const told = message(res, n);
  assert.match(told.text, /^(Not a valid verdict: |invalid verdict:\n)/, `message ${n} must refuse the approval: got ${told.text}`);
  assert.ok(told.text.includes(reason), `message ${n} must give the reason: want ${reason}, got ${told.text}`);
  assert.strictEqual(told.verifications, verifications, `verifications before message ${n}: got ${told.verifications}, want ${verifications}`);
}

// control judges recorded results without a review: good holds what each check must accept and
// what it must reject, and bad must fail because the first approval was refused.
function control(mode) {
  const failed = {text: 'Final verification of your repairs failed. fixture feedback of pass 2; call submit_review', verifications: 1};
  const refusal = {text: 'Not a valid verdict: requirement "R1" cites acceptance "S", whose result is of tree a', verifications: 0};
  const res = {verdict: 'approve', approved_tree: 'b', stop: '', rounds: 2, verifications: 1, trees: ['a', 'b'], told: [failed]};
  if (mode === 'bad') {
    assertNoneBegins({...res, told: [refusal]}, 'Not a valid verdict');
    return;
  }
  assertApproved(res, 2, 1);
  assertNoneBegins(res, 'Not a valid verdict');
  assertCarriesFailure(res, 2);
  assertOmits(res, 2, 'whose result is of tree');
  assertRefused({...res, told: [refusal]}, 2, 'whose result is of tree', 0);
  assert.throws(() => assertApproved({...res, rounds: 3}, 2, 1), /after 2 rounds/);
  assert.throws(() => assertApproved({...res, approved_tree: 'a'}, 2, 1), /last verified tree/);
  assert.throws(() => assertCarriesFailure({...res, told: [refusal]}, 2), /failed verification/);
  assert.throws(() => assertOmits({...res, told: [refusal]}, 2, 'whose result is of tree'), /must not contain/);
  assert.throws(() => assertRefused(res, 2, 'failed', 1), /must refuse/);
  assert.throws(() => assertRefused({...res, told: [refusal]}, 2, 'whose result is of tree', 1), /verifications before/);
  assert.throws(() => assertRefused(res, 3, 'failed', 1), /is missing/);
  console.log('repaired-candidate observer accepted the verified repair');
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

  Given(prefix + 'a(n) {string} reviewer of a candidate whose pass has the scenario {string} passed', function (reviewer, name) {
    assert.strictEqual(name, 'S');
    this.script = {reviewer, rounds: [], verifications: []};
  });

  Given(prefix + 'the reviewer changes {string} and approves citing {string}', function (file, cite) {
    assert.strictEqual(file, 'app.txt');
    this.script.rounds.push({edit: `candidate, repair of round ${this.script.rounds.length + 1}\n`, cite});
  });

  Given(prefix + 'the reviewer then approves citing {string}', function (cite) {
    this.script.rounds.push({cite});
  });

  Given(prefix + 'the verification of that change has {string} {string}', function (name, status) {
    assert.strictEqual(name, 'S');
    this.script.verifications.push(status);
  });

  When(prefix + 'the review runs', {timeout: 115000}, function () {
    this.result = review(this.script);
  });

  Then(prefix + 'the review ends with approve of the last verified tree after {int} rounds and {int} verification(s)', function (rounds, verifications) {
    assertApproved(this.result, rounds, verifications);
  });

  Then(prefix + 'no message to the reviewer begins with {string}', function (text) {
    assertNoneBegins(this.result, text);
  });

  Then(prefix + 'message {int} to the reviewer carries the results of the failed verification', function (n) {
    assertCarriesFailure(this.result, n);
  });

  Then(prefix + 'message {int} to the reviewer does not contain {string}', function (n, unwanted) {
    assertOmits(this.result, n, unwanted);
  });

  Then(prefix + 'message {int} to the reviewer refuses the approval with {string} after {int} verification(s)', function (n, reason, verifications) {
    assertRefused(this.result, n, reason, verifications);
  });
}
