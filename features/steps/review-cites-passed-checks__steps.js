'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');

const slug = 'review-cites-passed-checks';
const prefix = `${slug}: `;
const root = path.resolve(__dirname, '../..');
const source = path.join(__dirname, `${slug}__driver`, 'driver_test.go.txt');
const driver = 'TestReviewCitesPassedChecksDriver';

const WANT_REQUIREMENTS_RULE = 'Requirements: before any verdict, work through the approved Intent\'s concrete, observable requirements one by one and name, for each, the evidence that the candidate meets it: an existing test or acceptance step that exercises it, a configured project check that passed in Check results of the final pass when the requirement asks for that project gate itself (such as unit tests staying green or a named check passing), or a probe you ran with shell against the candidate in this review. A test, step or check is evidence only for what it exercises: a configured check supports only that project-gate requirement, never a specific behavior, test change, or empty, zero or limit input that still needs its own test, acceptance scenario or focused probe. Do not manually rerun a full configured project check (such as go test ./..., make check, make ci or mix test) to cite it as a probe: cite the passed check by its configured check name with evidence "check"; Kogen reruns every configured check on any tree you edit. Probe each requirement without evidence before the verdict, in your probe round, with a small focused run of the inputs it states or implies, including that empty, zero or limit input. A probe that shows the behavior missing or wrong is a substantive defect: repair it with regression coverage or, when that is not possible within the approved scope, submit changes with a blocking finding whose message quotes the requirement. Sentences that are not observable, such as a statement of purpose, and wording that only restates the acceptance scenarios need no probe of their own. Record the mapping in submit_review\'s requirements, one entry per requirement: requirement (quoted from the Intent), evidence (test, acceptance, check, probe, or none while nothing exercises it), ref (for test, the test; for acceptance, the scenario\'s name exactly as written after Scenario: in acceptance.feature, or the text of a step that occurs in that one scenario only, never a driver test or test method name; for check, the configured check\'s name as shown in Check results of the final pass; for probe, the exact shell command; empty for none) and met (whether that evidence shows the candidate meets the requirement). Kogen rejects an approval with an entry whose evidence is none or whose met is false, one whose check did not pass on the current tree, and, when it sees your tool calls, one whose probe command did not run in this review; a changes verdict quotes each unmet requirement in a blocking finding.';

const WANT_LISTED_BLOCK = 'Requirements already listed in this review (your next approval must list each of them, with this text and with evidence on the current tree; cite a passed configured check by name with evidence "check" rather than re-running the full suite):';

let built;

function goEnv(extra) {
  const env = {...process.env, ...extra};
  for (const key of Object.keys(env)) if (key.startsWith('GIT_')) delete env[key];
  return Object.assign(env, {GIT_CONFIG_GLOBAL: '/dev/null', GIT_CONFIG_NOSYSTEM: '1'});
}

function build() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rcpc-'));
  process.on('exit', () => fs.rmSync(dir, {recursive: true, force: true}));
  const overlay = path.join(dir, 'overlay.json');
  fs.writeFileSync(overlay, JSON.stringify({Replace: {[path.join(root, 'contract', 'zz_review_cites_passed_checks_driver_test.go')]: source}}));
  const binary = path.join(dir, 'contract.test');
  const run = spawnSync('go', ['test', '-c', '-buildvcs=false', '-overlay', overlay, '-o', binary, './contract'], {cwd: root, env: goEnv(), encoding: 'utf8'});
  assert.strictEqual(run.status, 0, `go test -c ./contract with ${driver}: ${run.error || ''}\n${run.stdout}${run.stderr}`);
  return {dir, binary};
}

function runDriver(script) {
  built ||= build();
  const report = path.join(built.dir, 'report.json');
  fs.rmSync(report, {force: true});
  const run = spawnSync(built.binary, ['-test.run', `^${driver}$`], {
    cwd: path.join(root, 'contract'),
    env: goEnv({RCPC_SCRIPT: JSON.stringify(script), RCPC_REPORT: report}),
    encoding: 'utf8',
  });
  assert.ok(run.status === 0 && fs.existsSync(report), `${driver} in ./contract must run and write its report: exit ${run.status} ${run.error || ''}\n${run.stdout}${run.stderr}`);
  return JSON.parse(fs.readFileSync(report, 'utf8'));
}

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

function assertGreenFeedback(res, n) {
  const {text} = message(res, n);
  assert.ok(text.includes('# Check results of the final pass'), `message ${n} must include "# Check results of the final pass": got ${text}`);
  assert.ok(res.pass_results && res.pass_results[0], 'verification pass Results() must be recorded');
  assert.ok(text.includes(res.pass_results[0]), `message ${n} must include the pass Results() output ${JSON.stringify(res.pass_results[0])}: got ${text}`);
  assert.ok(text.includes(WANT_LISTED_BLOCK), `message ${n} must include the verbatim listedBlock: got ${text}`);
}

function assertCarriesFailure(res, n) {
  const {text} = message(res, n);
  assert.ok(text.includes('Final verification of your repairs failed'), `message ${n} must carry the failed verification: got ${text}`);
}

function assertRefused(res, n, verifications, mustInclude = []) {
  const told = message(res, n);
  assert.match(told.text, /^(Not a valid verdict: |invalid verdict:\n)/, `message ${n} must refuse the approval: got ${told.text}`);
  assert.strictEqual(told.verifications, verifications, `verifications before message ${n}: got ${told.verifications}, want ${verifications}`);
  for (const needle of mustInclude) {
    assert.ok(told.text.includes(needle), `message ${n} must include ${JSON.stringify(needle)}: got ${told.text}`);
  }
}

function control(mode) {
  const green = {
    text: 'The new tree passed checks.\n\n# Check results of the final pass\n\ncheck vet: passed\ncheck go-test: passed\n\n' + WANT_LISTED_BLOCK + '\n- R1',
    verifications: 1,
  };
  const refusal = {text: 'Not a valid verdict: unknown check (vet, go-test)', verifications: 0};
  const res = {
    verdict: 'approve',
    approved_tree: 'b',
    stop: '',
    rounds: 2,
    verifications: 1,
    trees: ['a', 'b'],
    pass_results: ['check vet: passed\ncheck go-test: passed'],
    told: [green],
  };
  if (mode === 'bad') {
    assertGreenFeedback({...res, told: [{text: 'The new tree passed checks.', verifications: 1}]}, 2);
    return;
  }
  assertApproved(res, 2, 1);
  assertNoneBegins(res, 'Not a valid verdict');
  assertGreenFeedback(res, 2);
  assertRefused({...res, told: [refusal]}, 2, 0, ['vet', 'go-test']);
  assert.throws(() => assertGreenFeedback({...res, told: [{text: 'The new tree passed checks.', verifications: 1}]}, 2), /# Check results of the final pass/);
  assert.throws(() => assertRefused({...res, told: [refusal]}, 2, 1, ['vet']), /verifications before/);
  assert.throws(() => assertRefused({...res, told: [refusal]}, 2, 0, ['missing']), /must include/);
  console.log('review-cites-passed-checks observer accepted the verified check citation');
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

  Given(prefix + 'the reviewer policy and an external review of a candidate', function () {
    this.script = {mode: 'policy'};
  });

  When(prefix + 'the policy and external review brief are inspected', {timeout: 120000}, function () {
    this.policy = runDriver(this.script);
  });

  Then(prefix + 'ReviewerInstructions includes the verbatim RequirementsRule', function () {
    assert.ok(this.policy.instructions.includes(WANT_REQUIREMENTS_RULE), `ReviewerInstructions does not include the verbatim RequirementsRule`);
  });

  Then(prefix + "submit_review's requirements evidence enum is {string}", function (want) {
    const got = (this.policy.evidence_enum || []).join(', ');
    assert.strictEqual(got, want, `submit_review evidence enum: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);
  });

  Then(prefix + 'the external review brief includes the verbatim RequirementsRule and {string}', function (tail) {
    assert.ok(this.policy.external_brief.includes(WANT_REQUIREMENTS_RULE), 'external review brief does not include the verbatim RequirementsRule');
    assert.ok(this.policy.external_brief.includes(tail), `external review brief does not include ${JSON.stringify(tail)}`);
  });

  Given(prefix + 'a candidate whose pass has configured checks {string} and {string}', function (c1, c2) {
    this.script = {mode: 'validate', checks: [c1, c2]};
  });

  When(prefix + 'Validate checks a passed check, empty checks, a stale native tree, a blank ref, an unknown ref, a nonzero Status, a Failing check, and an unknown evidence kind', {timeout: 120000}, function () {
    this.validated = runDriver(this.script);
  });

  Then(prefix + 'Validate accepts the passed check on the current tree', function () {
    const c = this.validated.cases.passed;
    assert.ok(c && c.accepted && (!c.problems || c.problems.length === 0), `expected passed check to be accepted, got ${JSON.stringify(c)}`);
  });

  Then(prefix + 'Validate refuses empty checks, stale native tree, blank ref, nonzero Status, and Failing', function () {
    for (const key of ['empty_checks', 'stale_native', 'blank_ref', 'nonzero_status', 'failing']) {
      const c = this.validated.cases[key];
      assert.ok(c && !c.accepted && c.problems && c.problems.length > 0, `expected ${key} to be refused, got ${JSON.stringify(c)}`);
    }
  });

  Then(prefix + 'Validate refuses the unknown check ref while listing {string} and {string}', function (c1, c2) {
    const c = this.validated.cases.unknown_ref;
    assert.ok(c && !c.accepted && c.problems && c.problems.length > 0, `expected unknown_ref to be refused, got ${JSON.stringify(c)}`);
    const joined = c.problems.join('; ');
    assert.ok(joined.includes(c1) && joined.includes(c2), `unknown_ref refusal must list ${c1} and ${c2}: got ${joined}`);
  });

  Then(prefix + 'Validate refuses the unknown evidence kind with {string}', function (want) {
    const c = this.validated.cases.unknown_evidence;
    assert.ok(c && !c.accepted && c.problems && c.problems.length > 0, `expected unknown_evidence to be refused, got ${JSON.stringify(c)}`);
    const joined = c.problems.join('; ');
    assert.ok(joined.includes(want), `unknown_evidence refusal must include ${JSON.stringify(want)}: got ${joined}`);
  });

  Given(prefix + 'a(n) {string} reviewer of a candidate whose pass has configured checks {string} and {string} passed', function (reviewer, c1, c2) {
    this.script = {mode: 'review', reviewer, checks: [c1, c2], rounds: [], verifications: []};
  });

  Given(prefix + 'the reviewer changes {string} and approves citing check {string}', function (file, ref) {
    assert.strictEqual(file, 'app.txt');
    this.script.rounds.push({edit: `candidate, repair of round ${this.script.rounds.length + 1}\n`, evidence: 'check', ref});
  });

  Given(prefix + 'the candidate changes externally and the reviewer approves citing test {string}', function (ref) {
    this.script.external_edit = true;
    this.script.rounds.push({evidence: 'test', ref});
  });

  Given(prefix + 'the reviewer then approves citing check {string}', function (ref) {
    this.script.rounds.push({evidence: 'check', ref});
  });

  Given(prefix + 'the verification of that change has check {string} with status {int}', function (name, status) {
    this.script.verifications.push({name, status});
  });

  When(prefix + 'the review runs', {timeout: 120000}, function () {
    this.result = runDriver(this.script);
  });

  Then(prefix + 'the review ends with approve of the last verified tree after {int} rounds and {int} verification(s)', function (rounds, verifications) {
    assertApproved(this.result, rounds, verifications);
  });

  Then(prefix + 'no message to the reviewer begins with {string}', function (text) {
    assertNoneBegins(this.result, text);
  });

  Then(prefix + 'message {int} to the reviewer includes "# Check results of the final pass", the pass Results output, and the verbatim listedBlock', function (n) {
    assertGreenFeedback(this.result, n);
  });

  Then(prefix + 'message {int} to the reviewer carries the failed verification', function (n) {
    assertCarriesFailure(this.result, n);
  });

  Then(prefix + 'message {int} to the reviewer refuses the approval after {int} verification(s)', function (n, verifications) {
    assertRefused(this.result, n, verifications);
  });

  Then(prefix + 'message {int} to the reviewer refuses the approval after {int} verification(s) and lists {string} and {string}', function (n, verifications, c1, c2) {
    assertRefused(this.result, n, verifications, [c1, c2]);
  });
}
