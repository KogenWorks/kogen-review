'use strict';
// Acceptance steps for Intent review-judges-permitted-silencing: what a native and an external
// reviewer are told, observed by the Go driver review-judges-permitted-silencing__driver.
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { Given, When, Then } = require('@cucumber/cucumber');

const prefix = 'review-judges-permitted-silencing: ';
const checkout = path.join(__dirname, '..', '..');
const driverPackage = './features/steps/review-judges-permitted-silencing__driver';

function isolated(extra) {
  const env = {};
  for (const [k, v] of Object.entries(process.env)) {
    if (!k.startsWith('GIT_') && !k.startsWith('KOGEN_ACCEPTANCE_')) env[k] = v;
  }
  return { ...env, GIT_CONFIG_GLOBAL: '/dev/null', GIT_CONFIG_NOSYSTEM: '1', GIT_TERMINAL_PROMPT: '0', ...extra };
}

function run(command, args, options) {
  const r = spawnSync(command, args, { encoding: 'utf8', maxBuffer: 1 << 26, timeout: 100000, ...options });
  assert.equal(r.status, 0, `${command} ${args.join(' ')} exited ${r.status}:\n${r.stdout}${r.stderr}${r.error || ''}`);
  return r.stdout;
}

let driver = null;
function driverBinary() {
  if (!driver) {
    const bin = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'silencing-bin-')), 'driver');
    run('go', ['build', '-mod=readonly', '-buildvcs=false', '-o', bin, driverPackage], { cwd: checkout, env: isolated({}) });
    driver = bin;
  }
  return driver;
}

function write(root, files) {
  for (const [file, body] of Object.entries(files)) {
    fs.mkdirSync(path.dirname(path.join(root, file)), { recursive: true });
    fs.writeFileSync(path.join(root, file), body);
  }
}

// observe reviews a saved candidate, which adds the files of added, and returns the driver's report.
function observe(mode, added = {}) {
  const bin = driverBinary();
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'silencing-candidate-'));
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'silencing-home-'));
  const git = (...args) => run('git', ['-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid', '-c', 'commit.gpgsign=false', ...args], { cwd: root, env: isolated({}) }).trim();
  const commit = (message) => { git('add', '-A'); git('commit', '-q', '-m', message); };
  try {
    git('init', '-q', '-b', 'main');
    write(root, {
      '.kogen/project.yaml': 'version: 1\ncommands:\n  setup: []\n  fix: []\n  checks: []\n',
      '.kogen/intents/fixture/intent.md': '# Add the thing\n\nSlug: fixture\nModel: not applicable — text files\nAcceptance:\n- .kogen/intents/fixture/acceptance.feature\n\nThe candidate implements the thing.\n',
      '.kogen/intents/fixture/acceptance.feature': 'Feature: Thing\n\n  Scenario: Thing\n    Then the thing exists\n',
      'thing.txt': 'before\n',
    });
    commit('start');
    const start = git('rev-parse', 'HEAD');
    write(root, { 'thing.txt': 'after\n', ...added });
    commit('candidate');
    const env = isolated({ HOME: home, SILENCING_MODE: mode, SILENCING_ROOT: root, SILENCING_START: start });
    return JSON.parse(run(bin, [], { cwd: home, env }));
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
    fs.rmSync(home, { recursive: true, force: true });
  }
}

const count = (text, part) => text.split(part).length - 1;

Given(prefix + 'the first sentence of the rule is:', function (sentence) {
  this.first = sentence;
});

Given(prefix + 'the second sentence of the rule is:', function (sentence) {
  this.second = sentence;
});

When(prefix + 'a native reviewer reviews a saved candidate', { timeout: 115000 }, function () {
  this.report = observe('native');
});

When(prefix + 'the native instructions are asked for in the on_demand reading mode', { timeout: 115000 }, function () {
  this.report = observe('on_demand');
});

When(prefix + 'an external reviewer reviews a saved candidate that fits one session', { timeout: 115000 }, function () {
  this.report = observe('external');
  assert.equal(this.report.texts.length, 1, `the external review used ${this.report.texts.length} sessions, want 1 (${this.report.ending})`);
});

When(prefix + 'an external reviewer reviews a saved candidate that needs several parts', { timeout: 115000 }, function () {
  this.report = observe('external', { 'big.txt': 'one line of a file too large for one session\n'.repeat(25000) });
  assert.ok(this.report.texts.length > 1, `the external review used ${this.report.texts.length} sessions, want several (${this.report.ending})`);
});

Then(prefix + 'every text given to the reviewer contains each sentence exactly once', function () {
  assert.equal(this.report.ending, 'approve', `the review ended with ${this.report.ending}, want approve`);
  assert.ok(this.report.texts.length > 0, 'no reviewer was given a text');
  this.report.texts.forEach((text, i) => {
    for (const sentence of [this.first, this.second]) {
      assert.equal(count(text, sentence), 1, `text ${i + 1} contains ${count(text, sentence)} times, want once: ${sentence}`);
    }
  });
});

Then(prefix + 'in every text the two sentences are one line directly before the line starting {string}', function (next) {
  this.report.texts.forEach((text, i) => {
    assert.ok(text.includes(`\n${this.first} ${this.second}\n${next}`), `text ${i + 1} does not have the two sentences as one line directly before ${JSON.stringify(next)}`);
  });
});

Then(prefix + 'with that line taken out every text has the SHA-256 it had before this change, {string}', function (want) {
  this.report.texts.forEach((text, i) => {
    const rest = text.replace(`${this.first} ${this.second}\n`, () => '');
    const got = crypto.createHash('sha256').update(rest).digest('hex');
    assert.equal(got, want, `text ${i + 1} without the rule has SHA-256 ${got}, want ${want}`);
  });
});
