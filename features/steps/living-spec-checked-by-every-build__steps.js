'use strict';

const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const {Given, When, Then} = require('@cucumber/cucumber');

const prefix = 'living-spec-checked-by-every-build: ';
const root = fs.realpathSync(path.resolve(__dirname, '../..'));
const long = {timeout: 115000};

function read(dir, file) {
  return fs.readFileSync(path.join(dir, file), 'utf8');
}

function scratch() {
  const base = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'lsc-')));
  process.on('exit', () => fs.rmSync(base, {recursive: true, force: true}));
  return base;
}

function copyCheckout() {
  const base = scratch();
  const dir = path.join(base, 'co');
  const skipped = new Set([path.join(root, '.git'), path.join(root, '.kogen', 'local')]);
  fs.cpSync(root, dir, {recursive: true, verbatimSymlinks: true, filter: (from) => !skipped.has(from)});
  const tmp = path.join(base, 't');
  fs.mkdirSync(tmp);
  return {base, dir, tmp};
}

function cleanEnv(extra) {
  const env = {...process.env};
  for (const key of Object.keys(env)) if (key.startsWith('GIT_')) delete env[key];
  return Object.assign(env, {GIT_CONFIG_GLOBAL: '/dev/null', GIT_CONFIG_NOSYSTEM: '1'}, extra);
}

function realGo() {
  for (const entry of process.env.PATH.split(path.delimiter)) {
    const candidate = path.join(entry, 'go');
    if (entry && fs.existsSync(candidate)) return candidate;
  }
  throw new Error('go is not on PATH');
}

function runCheck(copy, extra = {}) {
  const env = cleanEnv({
    TMPDIR: copy.tmp,
    GOPROXY: 'off',
    GOSUMDB: 'off',
    HTTP_PROXY: 'http://127.0.0.1:9',
    HTTPS_PROXY: 'http://127.0.0.1:9',
    ...extra,
  });
  const run = spawnSync('sh', ['spec/check.sh'], {cwd: copy.dir, env, encoding: 'utf8', timeout: 100000, maxBuffer: 1 << 26});
  return {status: run.status, output: `${run.stdout || ''}${run.stderr || ''}${run.error ? run.error.message : ''}`.slice(-6000)};
}

function passes(copy, what) {
  const run = runCheck(copy);
  assert.equal(run.status, 0, `sh spec/check.sh on ${what}: got exit ${run.status}, want 0\n${run.output}`);
}

function fails(copy, what) {
  const run = runCheck(copy);
  assert.ok(Number.isInteger(run.status) && run.status !== 0, `sh spec/check.sh with ${what}: got exit ${run.status}, want a nonzero exit\n${run.output}`);
}

function features(dir) {
  const folder = path.join(dir, 'spec', 'features');
  return fs.readdirSync(folder).filter((name) => name.endsWith('.feature')).sort().map((name) => {
    const file = path.join(folder, name);
    const lines = fs.readFileSync(file, 'utf8').split('\n');
    const scenarios = [];
    let tags = [];
    let current;
    lines.forEach((line, index) => {
      const text = line.trim();
      if (text.startsWith('@')) {
        tags.push(...text.split(/\s+/));
      } else if (text.startsWith('Scenario:')) {
        current = {indented: line.startsWith('  Scenario:'), tags, steps: []};
        scenarios.push(current);
        tags = [];
      } else {
        const step = /^(Given|When|Then|And|But) (.*)$/.exec(text);
        if (step && current) current.steps.push({index, keyword: step[1], text: step[2]});
      }
    });
    assert.ok(scenarios.length > 0, `${name}: got no scenario`);
    return {name, file, lines, scenarios};
  });
}

function rewrite(file, lines) {
  fs.writeFileSync(file, lines.join('\n'));
}

function lastStep(feature) {
  return feature.scenarios.at(-1).steps.at(-1);
}

function repeatFirstScenario(lines) {
  const heads = lines.flatMap((line, index) => (line.trim().startsWith('Scenario:') ? [index] : []));
  const end = (head) => {
    let at = head + 1;
    while (at < lines.length && !/^\s*(@|Scenario:)/.test(lines[at])) at += 1;
    return at;
  };
  const body = lines.slice(heads[0] + 1, end(heads[0]));
  return heads.reduceRight((out, head) => [...out.slice(0, head + 1), ...body, '', ...out.slice(end(head))], lines);
}

Given(`${prefix}the checkout of this repository`, function () {
  assert.ok(fs.existsSync(path.join(root, 'go.mod')), `got no go.mod in ${root}`);
});

Then(`${prefix}{string} names:`, function (file, table) {
  const text = read(root, file);
  const missing = table.raw().map((row) => row[0]).filter((name) => !text.includes(name));
  assert.deepEqual(missing, [], `${file} does not name ${missing.join(', ')}`);
});

Then(`${prefix}the feature files hold {int} scenarios, one file per prose file:`, function (total, table) {
  const all = features(root);
  const rows = table.hashes();
  assert.equal(all.length, rows.length, `feature files: got ${all.length}, want ${rows.length}`);
  const indented = all.flatMap((feature) => feature.scenarios).filter((scenario) => scenario.indented);
  assert.equal(indented.length, total, `lines starting "  Scenario:": got ${indented.length}, want ${total}`);
  for (const row of rows) {
    const want = Array.from({length: Number(row.last)}, (_, i) => `@${row.series}-${i + 1}`);
    const feature = all.find((candidate) => candidate.scenarios.some((scenario) => scenario.tags.includes(want[0])));
    assert.ok(feature, `no feature file has ${want[0]}`);
    const got = feature.scenarios.map((scenario) => scenario.tags.filter((tag) => /^@(MAT|VAL|LIF)-/.test(tag)).join(' '));
    assert.deepEqual([...got].sort(), [...want].sort(), `${feature.name}: scenario IDs: got ${got.join(', ')}, want ${want.join(', ')}`);
    const ids = read(root, row['prose file']).match(/@[A-Z]+-\d+/g) || [];
    assert.ok(ids.length > 0, `${row['prose file']}: got no @ ID`);
    const unknown = ids.filter((id) => !want.includes(id));
    assert.deepEqual(unknown, [], `${row['prose file']}: IDs with no scenario in ${feature.name}: ${unknown.join(', ')}`);
  }
});

Then(`${prefix}every Go file under {string} is tagged {string} and has no other comment`, long, function (dir, line) {
  assert.equal(line, '//go:build spec');
  const run = spawnSync('go', ['run', './features/steps/living-spec-checked-by-every-build__driver', dir], {cwd: root, env: cleanEnv(), encoding: 'utf8', timeout: 110000});
  assert.equal(run.status, 0, `comments under ${dir}:\n${run.stdout}${run.stderr}`);
});

Then(`${prefix}{string} is executable`, function (file) {
  const mode = fs.statSync(path.join(root, file)).mode;
  assert.ok((mode & 0o100) !== 0, `${file}: got mode ${(mode & 0o777).toString(8)}, want 755`);
});

Then(`${prefix}{string} has SHA-256 {string}`, function (file, want) {
  const got = crypto.createHash('sha256').update(fs.readFileSync(path.join(root, file))).digest('hex');
  assert.equal(got, want, `${file}: got SHA-256 ${got}, want ${want}`);
});

When(`${prefix}{string} runs offline in a copy of the checkout with a fresh TMPDIR`, long, function (command) {
  assert.equal(command, 'sh spec/check.sh');
  const copy = copyCheckout();
  const bin = path.join(copy.base, 'bin');
  const log = path.join(copy.base, 'go.log');
  fs.mkdirSync(bin);
  fs.writeFileSync(path.join(bin, 'go'), '#!/bin/sh\n{ pwd; for a in "$@"; do printf \'%s\\n\' "$a"; done; printf \'\\036\\n\'; } >> "$SPEC_GO_LOG"\nexec "$SPEC_REAL_GO" "$@"\n', {mode: 0o755});
  const run = runCheck(copy, {PATH: `${bin}${path.delimiter}${process.env.PATH}`, SPEC_GO_LOG: log, SPEC_REAL_GO: realGo()});
  const calls = !fs.existsSync(log) ? [] : fs.readFileSync(log, 'utf8').split('\x1e\n').filter(Boolean).map((record) => {
    const [cwd, ...args] = record.replace(/\n$/, '').split('\n');
    return {cwd, args};
  });
  this.spec = {copy, run, calls};
});

Then(`${prefix}it exits {int}`, function (code) {
  const {run} = this.spec;
  assert.equal(run.status, code, `sh spec/check.sh: got exit ${run.status}, want ${code}\n${run.output}`);
});

function names(world, call, pkg) {
  const full = path.join(world.spec.copy.dir, pkg);
  return call.args.some((arg) => !arg.startsWith('-') && (path.resolve(call.cwd, arg) === full || arg.endsWith(`/kogen-review/${pkg}`)));
}

function underTmp(world, call) {
  const at = call.args.indexOf('-o');
  const out = at >= 0 ? call.args[at + 1] : (call.args.find((arg) => arg.startsWith('-o=')) || '').slice(3);
  return Boolean(out) && path.resolve(call.cwd, out).startsWith(`${world.spec.copy.tmp}${path.sep}`);
}

function recorded(world) {
  return world.spec.calls.map((call) => `go ${call.args.join(' ')}`).join('\n');
}

Then(`${prefix}it vetted the package {string}`, function (pkg) {
  const found = this.spec.calls.some((call) => call.args[0] === 'vet' && names(this, call, pkg));
  assert.ok(found, `got no go vet of ./${pkg}; go ran:\n${recorded(this)}`);
});

Then(`${prefix}it built the command {string} under TMPDIR`, function (pkg) {
  const found = this.spec.calls.some((call) => call.args[0] === 'build' && names(this, call, pkg) && underTmp(this, call));
  assert.ok(found, `got no go build of ./${pkg} with output under TMPDIR; go ran:\n${recorded(this)}`);
});

Then(`${prefix}it built the test binary of {string} under TMPDIR`, function (pkg) {
  const found = this.spec.calls.some((call) => call.args[0] === 'test' && call.args.includes('-c') && names(this, call, pkg) && underTmp(this, call));
  assert.ok(found, `got no go test -c of ./${pkg} with output under TMPDIR; go ran:\n${recorded(this)}`);
});

Then(`${prefix}{string} passes {string}`, function (file, flag) {
  assert.ok(read(root, file).includes(flag), `${file} does not pass ${flag}`);
});

Then(`${prefix}an unchanged copy passes the spec check`, long, function () {
  passes(copyCheckout(), 'an unchanged copy');
});

Then(`${prefix}the spec check fails on a parse error`, long, function () {
  const copy = copyCheckout();
  const [first] = features(copy.dir);
  fs.appendFileSync(first.file, '\n      """\n');
  fails(copy, `an unterminated docstring in ${first.name}`);
});

Then(`${prefix}the spec check fails on a scenario without Then`, long, function () {
  const copy = copyCheckout();
  const single = (scenario) => scenario.steps.filter((step) => step.keyword === 'Then').length === 1;
  const feature = features(copy.dir).find((candidate) => candidate.scenarios.some(single));
  assert.ok(feature, 'got no scenario with a single Then line to change');
  const then = feature.scenarios.find(single).steps.find((step) => step.keyword === 'Then');
  feature.lines[then.index] = feature.lines[then.index].replace('Then ', 'When ');
  rewrite(feature.file, feature.lines);
  fails(copy, `the only Then of a scenario in ${feature.name} turned into When`);
});

Then(`${prefix}the spec check fails on an unbound step in any feature file`, long, function () {
  const copy = copyCheckout();
  for (const feature of features(copy.dir)) {
    const original = fs.readFileSync(feature.file);
    feature.lines.splice(lastStep(feature).index + 1, 0, '    And living spec acceptance step that nothing binds');
    rewrite(feature.file, feature.lines);
    fails(copy, `an unbound step in ${feature.name}`);
    fs.writeFileSync(feature.file, original);
  }
});

Then(`${prefix}the spec check fails on an unused binding`, long, function () {
  const copy = copyCheckout();
  for (const feature of features(copy.dir)) rewrite(feature.file, repeatFirstScenario(feature.lines));
  fails(copy, 'every scenario repeating the steps of the first one in its file, which leaves bindings unused');
});

Then(`${prefix}the spec check fails when {string} in the package {string} becomes {string}`, long, function (before, pkg, after) {
  const copy = copyCheckout();
  const folder = path.join(copy.dir, pkg);
  let changed = 0;
  for (const name of fs.readdirSync(folder)) {
    if (!name.endsWith('.go') || name.endsWith('_test.go')) continue;
    const file = path.join(folder, name);
    const text = fs.readFileSync(file, 'utf8');
    if (!text.includes(`"${before}"`)) continue;
    fs.writeFileSync(file, text.replaceAll(`"${before}"`, `"${after}"`));
    changed += 1;
  }
  assert.ok(changed > 0, `got no file in ${pkg} with the string "${before}"`);
  fails(copy, `${pkg} saying "${after}" for "${before}"`);
});
