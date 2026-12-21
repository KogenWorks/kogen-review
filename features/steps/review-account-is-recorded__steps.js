'use strict';
// Steps of Intent review-account-is-recorded. A Go driver
// (review-account-is-recorded__driver/main.go) runs one or more scripted Independent.Review
// calls against a temporary Git checkout with a capturing Env and prints one JSON observation
// on stdout; the Then steps judge it with the `judge` functions below. Run directly, this file
// is the observer control: "$KOGEN_NODE" <this file> --control good|bad.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');

const prefix = 'review-account-is-recorded: ';

const lines = (label, n) => Array.from({ length: n }, (_, i) => `${label}${i + 1}\n`).join('');

function reviewAt(o, n) {
  assert.ok(Array.isArray(o.reviews) && o.reviews.length >= n, `expected at least ${n} reviews, got ${o.reviews ? o.reviews.length : 0}`);
  return o.reviews[n - 1];
}

function accountEventAt(o, n) {
  assert.ok(Array.isArray(o.account_events) && o.account_events.length >= n, `expected at least ${n} review_account events, got ${o.account_events ? o.account_events.length : 0}`);
  return o.account_events[n - 1];
}

const judge = {
  ended(o, idx, verdict, stop) {
    const r = reviewAt(o, idx);
    assert.equal(r.verdict, verdict, `review ${idx} verdict = ${JSON.stringify(r.verdict)}, want ${JSON.stringify(verdict)}`);
    assert.equal(r.stop, stop, `review ${idx} stop = ${JSON.stringify(r.stop)}, want ${JSON.stringify(stop)}`);
    assert.ok(r.account, `review ${idx} has no Result.Account`);
  },
  eventCount(o, eventName, want) {
    const list = eventName === 'review_account' ? o.account_events : o.review_events;
    assert.ok(Array.isArray(list), `observation has no list for event ${eventName}`);
    assert.equal(list.length, want, `emitted ${list.length} ${eventName} event(s), want ${want}`);
  },
  effectFields(o, idx, reviewNum, repairRounds, filesChanged, linesAdded, linesDeleted) {
    const ev = accountEventAt(o, idx);
    assert.equal(ev.event, 'review_account', `event name = ${JSON.stringify(ev.event)}, want "review_account"`);
    assert.equal(ev.review, reviewNum, `event ${idx} review = ${ev.review}, want ${reviewNum}`);
    assert.equal(ev.repair_rounds, repairRounds, `event ${idx} repair_rounds = ${ev.repair_rounds}, want ${repairRounds}`);
    assert.ok(ev.effect && typeof ev.effect === 'object', `event ${idx} has no effect object`);
    assert.equal(ev.effect.files_changed, filesChanged, `event ${idx} effect.files_changed = ${ev.effect.files_changed}, want ${filesChanged}`);
    assert.equal(ev.effect.lines_added, linesAdded, `event ${idx} effect.lines_added = ${ev.effect.lines_added}, want ${linesAdded}`);
    assert.equal(ev.effect.lines_deleted, linesDeleted, `event ${idx} effect.lines_deleted = ${ev.effect.lines_deleted}, want ${linesDeleted}`);
  },
  blockerFields(o, idx, reviewNum, requests, blockers, firstTreeGreen) {
    const ev = accountEventAt(o, idx);
    assert.equal(ev.event, 'review_account', `event name = ${JSON.stringify(ev.event)}, want "review_account"`);
    assert.equal(ev.review, reviewNum, `event ${idx} review = ${ev.review}, want ${reviewNum}`);
    assert.ok(ev.spend && typeof ev.spend === 'object', `event ${idx} has no spend object`);
    assert.equal(ev.spend.requests, requests, `event ${idx} spend.requests = ${ev.spend.requests}, want ${requests}`);
    assert.ok(ev.effect && typeof ev.effect === 'object', `event ${idx} has no effect object`);
    assert.equal(ev.effect.blockers, blockers, `event ${idx} effect.blockers = ${ev.effect.blockers}, want ${blockers}`);
    assert.equal(ev.effect.first_tree_green, firstTreeGreen, `event ${idx} effect.first_tree_green = ${ev.effect.first_tree_green}, want ${firstTreeGreen}`);
  },
  spendFields(o, idx, reviewNum, requests, input, cached, output, reviewIdx) {
    const ev = accountEventAt(o, idx);
    const r = reviewAt(o, reviewIdx);
    assert.equal(ev.event, 'review_account', `event name = ${JSON.stringify(ev.event)}, want "review_account"`);
    assert.equal(ev.review, reviewNum, `event ${idx} review = ${ev.review}, want ${reviewNum}`);
    assert.ok(ev.spend && typeof ev.spend === 'object', `event ${idx} has no spend object`);
    assert.equal(ev.spend.requests, requests, `event ${idx} spend.requests = ${ev.spend.requests}, want ${requests}`);
    assert.equal(ev.spend.input, input, `event ${idx} spend.input = ${ev.spend.input}, want ${input}`);
    assert.equal(ev.spend.cached, cached, `event ${idx} spend.cached = ${ev.spend.cached}, want ${cached}`);
    assert.equal(ev.spend.output, output, `event ${idx} spend.output = ${ev.spend.output}, want ${output}`);
    assert.equal(ev.spend.wall_ms, r.account.review.wall_ms, `event ${idx} spend.wall_ms = ${ev.spend.wall_ms}, want Result.Account.Review.WallMS ${r.account.review.wall_ms}`);
  },
  matchesAccount(o, evIdx, reviewIdx) {
    const ev = accountEventAt(o, evIdx);
    const r = reviewAt(o, reviewIdx);
    assert.equal(ev.event, 'review_account', `event name = ${JSON.stringify(ev.event)}, want "review_account"`);
    assert.equal(ev.review, r.number, `event ${evIdx} review = ${ev.review}, want ${r.number}`);
    assert.deepEqual(ev.spend, r.account.review, `event ${evIdx} spend differs from Result.Account.Review`);
    assert.deepEqual(ev.attempt, r.account.attempt, `event ${evIdx} attempt differs from Result.Account.Attempt`);
    assert.deepEqual(ev.share, r.account.share, `event ${evIdx} share differs from Result.Account.Share`);
    assert.equal(ev.repair_rounds, r.account.repair_rounds, `event ${evIdx} repair_rounds differs from Result.Account.RepairRounds`);
    assert.deepEqual(ev.effect, r.account.effect, `event ${evIdx} effect differs from Result.Account.Effect`);
  },
  reviewFileUnchanged(o, reviewIdx) {
    const r = reviewAt(o, reviewIdx);
    assert.ok(r.review_file && typeof r.review_file === 'object', `review-${r.number}.json was not written`);
    for (const k of ['model', 'effort', 'usage', 'verdict', 'findings', 'tree', 'attempts']) {
      assert.ok(Object.prototype.hasOwnProperty.call(r.review_file, k), `review-${r.number}.json missing ${k}`);
    }
    for (const k of ['spend', 'attempt', 'share', 'repair_rounds', 'effect', 'account']) {
      assert.ok(!Object.prototype.hasOwnProperty.call(r.review_file, k), `review-${r.number}.json must not contain ${k}`);
    }
  },
  noReviewFile(o, reviewIdx) {
    const r = reviewAt(o, reviewIdx);
    assert.equal(r.review_file, null, `expected no review-${r.number}.json, but one was written`);
  },
};

// ---- Observer control: known-good observation and mutations that must be rejected.

function sampleAccount(overrides = {}) {
  return {
    review: { requests: 2, input: 3000, cached: 1000, output: 300, wall_ms: 42 },
    attempt: { requests: 6, input: 7000, cached: 2000, output: 800, wall_ms: 2042 },
    share: { requests: 2 / 6, input: 3000 / 7000, cached: 0.5, output: 300 / 800, wall_ms: 42 / 2042 },
    repair_rounds: 1,
    effect: {
      first_tree: 'aaa', final_tree: 'bbb', tree_changed: true,
      files_changed: 2, lines_added: 30, lines_deleted: 5,
      blockers: 0, defects: [], first_tree_green: false,
    },
    ...overrides,
  };
}

function eventFrom(num, acct) {
  return {
    event: 'review_account',
    review: num,
    spend: structuredClone(acct.review),
    attempt: structuredClone(acct.attempt),
    share: structuredClone(acct.share),
    repair_rounds: acct.repair_rounds,
    effect: structuredClone(acct.effect),
  };
}

function goodObs() {
  const a = sampleAccount();
  return {
    reviews: [{
      number: 1, verdict: 'approve', stop: '', requests: 2, account: a,
      review_file: { model: 'scripted', effort: 'medium', usage: {}, verdict: 'approve', findings: [], tree: 'bbb', attempts: [] },
    }],
    account_events: [eventFrom(1, a)],
    review_events: [{ event: 'review', review: 1, verdict: 'approve' }, { event: 'review', review: 1, verdict: 'approve' }],
  };
}

function control(mode) {
  if (mode === 'bad') {
    const today = goodObs();
    today.account_events = [];
    try {
      judge.eventCount(today, 'review_account', 1);
    } catch (e) {
      console.log('rejected the review without a review_account event');
      process.exitCode = 1;
      return;
    }
    throw new Error('the review without a review_account event was accepted');
  }
  const base = goodObs();
  const runAll = (o) => {
    judge.ended(o, 1, 'approve', '');
    judge.eventCount(o, 'review_account', 1);
    judge.effectFields(o, 1, 1, 1, 2, 30, 5);
    judge.spendFields(o, 1, 1, 2, 3000, 1000, 300, 1);
    judge.matchesAccount(o, 1, 1);
    judge.reviewFileUnchanged(o, 1);
  };
  runAll(base);
  const mutations = [
    (o) => { o.account_events = []; },
    (o) => { o.account_events.push(structuredClone(o.account_events[0])); },
    (o) => { o.account_events[0].review = 2; },
    (o) => { o.account_events[0].repair_rounds = 0; },
    (o) => { o.account_events[0].spend.requests = 1; },
    (o) => { o.account_events[0].spend.wall_ms += 1; },
    (o) => { o.account_events[0].effect.files_changed = 1; },
    (o) => { o.account_events[0].effect.lines_added = 29; },
    (o) => { o.account_events[0].effect.lines_deleted = 4; },
    (o) => { o.account_events[0].attempt.requests = 99; },
    (o) => { o.account_events[0].share.requests = 0.99; },
    (o) => { o.reviews[0].review_file.account = {}; },
  ];
  mutations.forEach((m, i) => {
    const o = goodObs();
    m(o);
    assert.throws(() => runAll(o), assert.AssertionError, `mutation ${i + 1} was accepted`);
  });
  console.log('observer controls passed');
}

if (require.main === module) {
  assert.ok(process.argv[2] === '--control' && ['good', 'bad'].includes(process.argv[3]), 'usage: <this file> --control good|bad');
  control(process.argv[3]);
} else {
  steps();
}

function steps() {
  const { Given, When, Then, After } = require('@cucumber/cucumber');
  const checkout = process.cwd();
  let driver = null;
  const temps = [];

  const isolated = (extra) => {
    const env = {};
    for (const [k, v] of Object.entries(process.env)) {
      if (!k.startsWith('GIT_') && !k.startsWith('KOGEN_ACCEPTANCE_')) env[k] = v;
    }
    return { ...env, GIT_CONFIG_GLOBAL: '/dev/null', GIT_CONFIG_NOSYSTEM: '1', GIT_TERMINAL_PROMPT: '0', ...extra };
  };

  Given(prefix + 'the native review driver is built', { timeout: 120000 }, function () {
    if (!driver) {
      const bin = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'review-account-bin-')), 'driver');
      temps.push(path.dirname(bin));
      const r = spawnSync('go', ['build', '-buildvcs=false', '-o', bin, './features/steps/review-account-is-recorded__driver'], { cwd: checkout, encoding: 'utf8', timeout: 110000, env: isolated({}) });
      driver = { bin, status: r.status, output: `${r.stdout || ''}${r.stderr || ''}${r.error || ''}` };
    }
    assert.equal(driver.status, 0, `go build of the review driver exited ${driver.status}:\n${driver.output}`);
    this.bin = driver.bin;
    this.plan = {
      start: { 'app.txt': lines('a', 10), 'lib.txt': lines('l', 10) },
      files: {},
      reviews: [],
    };
  });

  Given(prefix + 'a scripted native review with attempt spend {int} requests, {int} input, {int} cached, {int} output tokens and {int} ms wall time', function (req, inp, cached, out, wall) {
    this.attempt = { requests: req, input: inp, cached, output: out, wall_ms: wall };
  });

  Given(prefix + 'the reviewer edits two files adding {int} lines and deleting {int} lines, fails the first verification, and approves on the second verification', function (added, deleted) {
    assert.equal(added, 30);
    assert.equal(deleted, 5);
    const newApp = lines('a', 7) + lines('new-a', 18); // +18, -3
    const newLib = lines('l', 8) + lines('new-l', 12); // +12, -2
    this.plan.reviews.push({
      number: 1,
      usage: { input: 1500, cached: 500, output: 150 },
      attempt: this.attempt,
      answers: [
        [
          { name: 'write_file', args: { path: 'app.txt', content: newApp } },
          { name: 'submit_review', args: { verdict: 'approve', findings: [] } },
        ],
        [
          { name: 'write_file', args: { path: 'lib.txt', content: newLib } },
          { name: 'submit_review', args: { verdict: 'approve', findings: [] } },
        ],
      ],
      verify: ['red', 'green'],
    });
  });

  Given(prefix + 'a scripted native review that returns a blocking changes verdict on {string} line {int}', function (file, line) {
    this.plan.reviews.push({
      number: 1,
      usage: { input: 1500, cached: 500, output: 150 },
      answers: [
        [
          {
            name: 'submit_review',
            args: {
              verdict: 'changes',
              cannot_repair: `${file} is protected`,
              findings: [{ path: file, line, severity: 'blocking', message: `${file} is protected` }],
            },
          },
        ],
      ],
    });
  });

  Given(prefix + 'a scripted native review that ends with an invalid verdict after {int} prose-only responses', function (count) {
    assert.equal(count, 2);
    this.plan.reviews.push({
      number: 1,
      usage: { input: 1500, cached: 500, output: 150 },
      answers: [{ prose: 'looks fine' }, { prose: 'still fine' }],
    });
  });

  Given(prefix + 'a scripted native review that edits {string} adding {int} lines and deleting {int} line and then fails on request {int}', function (file, added, deleted, failReq) {
    assert.equal(file, 'app.txt');
    assert.equal(added, 2);
    assert.equal(deleted, 1);
    assert.equal(failReq, 2);
    const edited = lines('a', 9) + 'new-a1\nnew-a2\n'; // replaces a10 with 2 lines: +2, -1
    this.plan.reviews.push({
      number: 1,
      usage: { input: 1500, cached: 500, output: 150 },
      answers: [
        [{ name: 'write_file', args: { path: 'app.txt', content: edited } }],
        { error: 'upstream provider error' },
      ],
    });
  });

  Given(prefix + 'a scripted native review run with two approving reviews numbered {int} and {int}', function (first, second) {
    const approve = [[{ name: 'submit_review', args: { verdict: 'approve', findings: [] } }]];
    this.plan.reviews.push(
      { number: first, usage: { input: 1500, cached: 500, output: 150 }, answers: approve },
      { number: second, usage: { input: 1200, cached: 400, output: 120 }, answers: approve },
    );
  });

  When(prefix + 'the scripted native review run executes', { timeout: 100000 }, function () {
    assert.ok(this.bin && this.plan && this.plan.reviews.length > 0, 'build the driver and configure at least one review first');
    const home = fs.mkdtempSync(path.join(os.tmpdir(), 'review-account-home-'));
    temps.push(home);
    const r = spawnSync(this.bin, [], { cwd: home, input: JSON.stringify(this.plan), encoding: 'utf8', timeout: 90000, env: isolated({ HOME: home }) });
    assert.equal(r.status, 0, `the review driver exited ${r.status}${r.signal ? ` (signal ${r.signal})` : ''}:\n${r.stdout}${r.stderr}${r.error || ''}`);
    this.observed = JSON.parse(r.stdout);
  });

  const observed = (world) => {
    assert.ok(world.observed, 'no review ran');
    return world.observed;
  };

  Then(prefix + 'review {int} ended with verdict {string} and no stop', function (idx, verdict) {
    judge.ended(observed(this), idx, verdict, '');
  });
  Then(prefix + 'review {int} ended with verdict {string} and stop {string}', function (idx, verdict, stop) {
    judge.ended(observed(this), idx, verdict, stop);
  });
  Then(prefix + 'the run emitted {int} {string} event(s)', function (count, name) {
    judge.eventCount(observed(this), name, count);
  });
  Then(prefix + 'review_account event {int} has review {int}, repair_rounds {int}, files_changed {int}, lines_added {int} and lines_deleted {int}', function (idx, num, repairs, files, added, deleted) {
    judge.effectFields(observed(this), idx, num, repairs, files, added, deleted);
  });
  Then(prefix + 'review_account event {int} has review {int}, spend requests {int}, blockers {int} and first_tree_green false', function (idx, num, req, blockers) {
    judge.blockerFields(observed(this), idx, num, req, blockers, false);
  });
  Then(prefix + 'review_account event {int} has review {int}, spend requests {int}, input {int}, cached {int}, output {int} and wall_ms equal to review {int} Result.Account', function (idx, num, req, inp, cached, out, rIdx) {
    judge.spendFields(observed(this), idx, num, req, inp, cached, out, rIdx);
  });
  Then(prefix + 'review_account event {int} matches review {int} Result.Account across spend, attempt, share, repair_rounds and effect', function (evIdx, rIdx) {
    judge.matchesAccount(observed(this), evIdx, rIdx);
  });
  Then(prefix + 'the run emitted {int} {string} event(s) and wrote review-1.json without account fields', function (count, name) {
    judge.eventCount(observed(this), name, count);
    judge.reviewFileUnchanged(observed(this), 1);
  });
  Then(prefix + 'review-1.json was not written', function () {
    judge.noReviewFile(observed(this), 1);
  });

  After(function () {
    for (const t of temps.splice(0)) if (t !== (driver && path.dirname(driver.bin))) fs.rmSync(t, { recursive: true, force: true });
  });
}
