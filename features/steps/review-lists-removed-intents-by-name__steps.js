const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { AfterAll, BeforeAll, Given, Then, When } = require('@cucumber/cucumber');

const name = 'review-lists-removed-intents-by-name';
let driverDir;
let driverBin;

BeforeAll({ timeout: 60000 }, function () {
  driverDir = fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-review-removed-driver-'));
  driverBin = path.join(driverDir, 'driver');
  execFileSync('go', ['build', '-o', driverBin, `./features/steps/${name}__driver`], { stdio: 'pipe' });
});

AfterAll(function () {
  if (driverDir) {
    fs.rmSync(driverDir, { recursive: true, force: true });
  }
});

function scenarioOf(world) {
  world.removedIntents ??= { start: [], changes: [] };
  return world.removedIntents;
}

Given('removed-intents: the start commit holds {string} with the line {string}', function (file, line) {
  scenarioOf(this).start.push({ path: file, content: `${line}\n` });
});

Given('removed-intents: the change deletes {string}', function (file) {
  scenarioOf(this).changes.push({ path: file, content: null });
});

Given('removed-intents: the change writes {string} with the line {string}', function (file, line) {
  scenarioOf(this).changes.push({ path: file, content: `${line}\n` });
});

When('removed-intents: the change is reviewed', function () {
  const scenario = scenarioOf(this);
  const stdout = execFileSync(driverBin, [], { encoding: 'utf8', input: JSON.stringify(scenario) });
  scenario.result = JSON.parse(stdout);
});

Then('removed-intents: the material names {string} as deleted', function (file) {
  const { source } = scenarioOf(this).result;
  assert.ok(source.split('\n').includes(`--- ${file} (deleted)`), `got ${source}, want ${file} listed as deleted`);
});

Then('removed-intents: the material holds no {string}', function (text) {
  const { authority, source } = scenarioOf(this).result;
  assert.ok(!(authority + source).includes(text), `got ${source}, want no ${text}`);
});

Then('removed-intents: the material holds the diff line {string}', function (line) {
  const { source } = scenarioOf(this).result;
  assert.ok(source.split('\n').includes(line), `got ${source}, want line ${line}`);
});

Then('removed-intents: the only finding blocks {string} without a model request', function (file) {
  const { result } = scenarioOf(this);
  assert.equal(result.verdict, 'changes', `got ${JSON.stringify(result)}, want verdict changes`);
  assert.equal(result.requests, 0, `got ${result.requests} requests, want 0`);
  assert.deepEqual(result.findings, [{
    path: file,
    line: 1,
    severity: 'blocking',
    message: `committed intent path ${file} must not be added or modified under .kogen/intents/`,
  }]);
});

Then('removed-intents: the approval is accepted', function () {
  const { result } = scenarioOf(this);
  assert.equal(result.error, '', `got error ${result.error}, want none`);
  assert.equal(result.verdict, 'approve', `got ${result.verdict}, want approve`);
  assert.equal(result.requests, 1, `got ${result.requests} requests, want 1`);
});
