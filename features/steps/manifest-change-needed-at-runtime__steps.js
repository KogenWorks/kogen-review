'use strict';
// Acceptance steps for Intent manifest-change-needed-at-runtime.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { Given, When, Then } = require('@cucumber/cucumber');

const prefix = 'manifest-change-needed-at-runtime: ';
const checkout = path.join(__dirname, '..', '..');

const count = (text, needle) => text.split(needle).length - 1;

function isolated(extra) {
  const env = {};
  for (const [k, v] of Object.entries(process.env)) {
    if (!k.startsWith('GIT_') && !k.startsWith('KOGEN_ACCEPTANCE_')) env[k] = v;
  }
  return { ...env, GIT_CONFIG_GLOBAL: '/dev/null', GIT_CONFIG_NOSYSTEM: '1', GIT_TERMINAL_PROMPT: '0', ...extra };
}

function git(dir, ...args) {
  const r = spawnSync('git', ['-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid', '-c', 'commit.gpgsign=false', ...args], {
    cwd: dir,
    encoding: 'utf8',
    env: isolated({ GIT_AUTHOR_DATE: '2026-01-01T00:00:00Z', GIT_COMMITTER_DATE: '2026-01-01T00:00:00Z' }),
    maxBuffer: 1 << 26,
  });
  assert.equal(r.status, 0, `git ${args.join(' ')} exited ${r.status}:\n${r.stdout}${r.stderr}${r.error || ''}`);
  return r.stdout.trim();
}

function writeFiles(root, files) {
  for (const [file, body] of Object.entries(files)) {
    fs.mkdirSync(path.dirname(path.join(root, file)), { recursive: true });
    fs.writeFileSync(path.join(root, file), body);
  }
}

let builtDriver = null;

function driverBin() {
  if (!builtDriver) {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'mcn-driver-bin-'));
    const bin = path.join(dir, 'mcn-driver');
    const r = spawnSync('go', ['build', '-mod=readonly', '-buildvcs=false', '-o', bin, './features/steps/manifest-change-needed-at-runtime__driver'], {
      cwd: checkout,
      encoding: 'utf8',
      env: isolated({}),
      timeout: 110000,
    });
    builtDriver = { bin, status: r.status, output: `${r.stdout || ''}${r.stderr || ''}${r.error || ''}` };
  }
  assert.equal(builtDriver.status, 0, `go build ./features/steps/manifest-change-needed-at-runtime__driver exited ${builtDriver.status}:\n${builtDriver.output}`);
  return builtDriver.bin;
}

function runReview(multiPart) {
  const bin = driverBin();
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'mcn-candidate-'));
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'mcn-home-'));
  try {
    git(root, 'init', '-q', '-b', 'main');
    writeFiles(root, {
      '.kogen/project.yaml': 'version: 1\ncommands:\n  setup: []\n  fix: []\n  checks: []\n',
      '.kogen/intents/fixture/intent.md': '# Add the thing\n\nSlug: fixture\nModel: not applicable — text files\nAcceptance:\n- .kogen/intents/fixture/acceptance.feature\n\nThe candidate implements the thing.\n',
      '.kogen/intents/fixture/acceptance.feature': 'Feature: Thing\n\n  Scenario: Thing\n    Then the thing exists\n',
      'app/models/thing.rb': 'class Thing\nend\n',
    });
    git(root, 'add', '-A');
    git(root, 'commit', '-q', '-m', 'start');
    const start = git(root, 'rev-parse', 'HEAD');
    const candidate = { 'app/models/thing.rb': 'class Thing\n  def x; end\nend\n' };
    if (multiPart) {
      candidate['big.txt'] = Array.from({ length: 25000 }, (_, i) => `line ${String(i + 1).padStart(6, '0')} of the large file\n`).join('');
    }
    writeFiles(root, candidate);
    git(root, 'add', '-A');
    git(root, 'commit', '-q', '-m', 'candidate');
    const r = spawnSync(bin, [], {
      cwd: home,
      encoding: 'utf8',
      timeout: 110000,
      maxBuffer: 1 << 26,
      env: isolated({ HOME: home, MCN_ROOT: root, MCN_START: start }),
    });
    assert.equal(r.status, 0, `driver exited ${r.status}:\n${r.stdout}${r.stderr}${r.error || ''}`);
    return JSON.parse(r.stdout);
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
    fs.rmSync(home, { recursive: true, force: true });
  }
}

function parseManifestNames(materialPath) {
  const src = fs.readFileSync(materialPath, 'utf8');
  const m = src.match(/manifestNames\s*=\s*map\[string\]bool\{([^}]+)\}/);
  assert.ok(m, `manifestNames map not found in ${materialPath}`);
  const names = [];
  for (const hit of m[1].matchAll(/"([^"]+)"\s*:\s*true/g)) {
    names.push(hit[1]);
  }
  assert.ok(names.length > 0, `no manifest names parsed from ${materialPath}`);
  return names;
}

Given(prefix + 'a one-session saved candidate', function () {
  this.multiPart = false;
});

Given(prefix + 'a multi-part saved candidate', function () {
  this.multiPart = true;
});

When(prefix + 'the external review runs', { timeout: 115000 }, function () {
  this.observed = runReview(Boolean(this.multiPart));
});

Then(prefix + 'the native reviewer instructions carry the shared test support rule once with the runtime manifest clause after the existing sentences:', function (expected) {
  assert.ok(this.observed, 'no review ran');
  const n = count(this.observed.instructions, expected);
  assert.equal(n, 1, `native reviewer instructions carry the expected rule ${n} times, want 1`);
});

Then(prefix + 'the native reviewer instructions carry the opening {string} once', function (opening) {
  assert.ok(this.observed, 'no review ran');
  const n = count(this.observed.instructions, opening);
  assert.equal(n, 1, `native reviewer instructions carry ${JSON.stringify(opening)} ${n} times, want 1`);
});

Then(prefix + 'the external review approves in one session', function () {
  assert.ok(this.observed, 'no review ran');
  assert.equal(this.observed.stop, '', `review stopped: ${this.observed.stop}`);
  assert.equal(this.observed.verdict, 'approve', `verdict = ${this.observed.verdict}, want approve`);
  assert.equal(this.observed.sessions, 1, `sessions = ${this.observed.sessions}, want 1`);
});

Then(prefix + 'the one-session external review task carries this runtime manifest clause once:', function (clause) {
  assert.ok(this.observed, 'no review ran');
  assert.equal(this.observed.sessions, 1, `sessions = ${this.observed.sessions}, want 1`);
  const n = count(this.observed.stable[0], clause);
  assert.equal(n, 1, `one-session external review task carries the runtime manifest clause ${n} times, want 1`);
});

Then(prefix + 'the external review approves in multiple parts', function () {
  assert.ok(this.observed, 'no review ran');
  assert.equal(this.observed.stop, '', `review stopped: ${this.observed.stop}`);
  assert.equal(this.observed.verdict, 'approve', `verdict = ${this.observed.verdict}, want approve`);
  assert.ok(this.observed.sessions >= 2, `sessions = ${this.observed.sessions}, want at least 2`);
});

Then(prefix + 'every part task carries this runtime manifest clause once:', function (clause) {
  assert.ok(this.observed, 'no review ran');
  assert.ok(this.observed.sessions >= 2, `sessions = ${this.observed.sessions}, want at least 2`);
  this.observed.stable.forEach((stable, i) => {
    const n = count(stable, clause);
    assert.equal(n, 1, `part ${i + 1} task carries the runtime manifest clause ${n} times, want 1`);
  });
});

Given(prefix + 'a temporary copy of this checkout with an extra manifest added to the changed-support manifest set', function () {
  const copy = fs.mkdtempSync(path.join(os.tmpdir(), 'mcn-manifest-copy-'));
  const walk = (rel) => {
    for (const entry of fs.readdirSync(path.join(checkout, rel), { withFileTypes: true })) {
      const file = path.join(rel, entry.name);
      if (['.git', 'node_modules', path.join('.kogen', 'local')].includes(file)) continue;
      if (entry.isDirectory()) walk(file);
      else if (entry.isFile()) {
        fs.mkdirSync(path.join(copy, rel), { recursive: true });
        fs.copyFileSync(path.join(checkout, file), path.join(copy, file));
      }
    }
  };
  walk('');
  const matPath = path.join(copy, 'review', 'material.go');
  const src = fs.readFileSync(matPath, 'utf8');
  const mutated = src.replace(/(manifestNames\s*=\s*map\[string\]bool\{[^}]+)\}/, '$1, "Cargo.toml": true}');
  assert.notEqual(mutated, src, 'failed to add extra manifest to manifestNames in temporary copy');
  fs.writeFileSync(matPath, mutated);
  this.mutatedCopy = copy;
});

When(prefix + 'the review package tests run in the temporary copy', { timeout: 115000 }, function () {
  assert.ok(this.mutatedCopy, 'temporary copy not prepared');
  try {
    const r = spawnSync('go', ['test', '-count=1', './review'], {
      cwd: this.mutatedCopy,
      encoding: 'utf8',
      env: isolated({}),
      timeout: 110000,
      maxBuffer: 1 << 26,
    });
    this.mutatedTest = { status: r.status, output: `${r.stdout || ''}${r.stderr || ''}${r.error || ''}` };
    this.observed = runReview(false);
  } finally {
    fs.rmSync(this.mutatedCopy, { recursive: true, force: true });
  }
});

Then(prefix + 'the runtime manifest clause names every manifest in the changed-support manifest set', function () {
  assert.ok(this.observed, 'no review ran');
  const manifests = parseManifestNames(path.join(checkout, 'review', 'material.go'));
  const marker = 'Manifest needed at run time: a listed project manifest (';
  const start = this.observed.rule.indexOf(marker);
  assert.ok(start >= 0, `SharedTestSupportRule lacks ${JSON.stringify(marker)}`);
  const rest = this.observed.rule.slice(start + marker.length);
  const end = rest.indexOf(')');
  assert.ok(end >= 0, 'SharedTestSupportRule manifest list is unterminated');
  const named = new Set(rest.slice(0, end).split(',').map((s) => s.trim()));
  const missing = manifests.filter((m) => !named.has(m));
  assert.deepEqual(missing, [], `runtime manifest clause is missing manifests from manifestNames: ${missing.join(', ')}`);
});

Then(prefix + 'the review package tests fail in the temporary copy', function () {
  assert.ok(this.mutatedTest, 'mutated review package tests did not run');
  assert.notEqual(this.mutatedTest.status, 0, `expected go test ./review to fail when an unlisted manifest is added to manifestNames, but it exited 0:\n${this.mutatedTest.output}`);
  assert.ok(!this.mutatedTest.output.includes('[build failed]'), `go test ./review failed to build instead of failing a test:\n${this.mutatedTest.output}`);
  assert.ok(this.mutatedTest.output.includes('--- FAIL:'), `go test ./review did not report a test failure:\n${this.mutatedTest.output}`);
});
