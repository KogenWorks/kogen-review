'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');
const {Given, When, Then} = require('@cucumber/cucumber');

const prefix = 'screen-review-runs-no-simulator: ';
const driver = './features/steps/screen-review-runs-no-simulator__driver';
const root = path.resolve(__dirname, '../..');
const buildTimeoutMs = 85000;
const runTimeoutMs = 25000;
const heading = '# Screen review';

function tasksOf(route) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'screen-task-driver-'));
  try {
    const binary = path.join(dir, 'screentask');
    const env = {...process.env};
    for (const key of Object.keys(env)) {
      if (key.startsWith('GIT_')) delete env[key];
    }
    env.GIT_CONFIG_GLOBAL = '/dev/null';
    env.GIT_CONFIG_NOSYSTEM = '1';
    const build = spawnSync('go', ['build', '-mod=readonly', '-o', binary, driver], {
      cwd: root, env, encoding: 'utf8', timeout: buildTimeoutMs,
    });
    assert.equal(build.status, 0, `building ${driver}: ${build.error || ''}\n${build.stdout}\n${build.stderr}`);
    const run = spawnSync(binary, [route], {env, encoding: 'utf8', timeout: runTimeoutMs, maxBuffer: 32 * 1024 * 1024});
    assert.equal(run.status, 0, `running ${driver} ${route}: ${run.error || ''}\n${run.stderr}`);
    return JSON.parse(run.stdout);
  } finally {
    fs.rmSync(dir, {recursive: true, force: true});
  }
}

// onlyAdds reports whether longer is shorter with block, and white space around it, put in at
// one place.
function onlyAdds(shorter, longer, block) {
  const at = longer.indexOf(block);
  const added = longer.length - shorter.length;
  if (at < 0 || added < block.length) return false;
  for (let from = Math.max(0, at - (added - block.length)); from <= at; from++) {
    const before = longer.slice(from, at);
    const after = longer.slice(at + block.length, from + added);
    if (before.trim() === '' && after.trim() === '' && longer.slice(0, from) + longer.slice(from + added) === shorter) return true;
  }
  return false;
}

Given(prefix + 'made-up projects with and without a design reference and an executable screen script', function () {
  this.tasks = null;
});

const timing = {timeout: buildTimeoutMs + runTimeoutMs + 5000};

When(prefix + 'a stand-in built-in reviewer is given the review of each project', timing, function () {
  this.tasks = tasksOf('native');
});

When(prefix + 'a stand-in external reviewer is given the review of each project, in one prompt and in parts', timing, function () {
  this.tasks = tasksOf('external');
  for (const [name, task] of Object.entries(this.tasks['one-prompt'])) {
    assert.equal(task.in_parts, false, `${name} must be reviewed in one prompt`);
  }
  for (const [name, task] of Object.entries(this.tasks.parts)) {
    assert.equal(task.in_parts, true, `${name} must be reviewed in parts`);
  }
});

Then(prefix + 'the task of the screen review holds this block:', function (block) {
  for (const [group, tasks] of Object.entries(this.tasks)) {
    assert.ok(tasks.screen.task.includes(block), `${group}: the task of the screen review must hold the block:\n${block}`);
    assert.ok(onlyAdds(tasks['no-script'].task, tasks.screen.task, block),
      `${group}: the task of the screen review must be the task without scripts/screen with only the block added once`);
    if (group === 'one-prompt') {
      assert.equal(tasks.screen.source_hash, tasks['no-script'].source_hash, `${group}: the source beside the task must not change`);
    }
  }
});

Then(prefix + 'every other review gets its task without the block, byte for byte the same', function () {
  for (const [group, tasks] of Object.entries(this.tasks)) {
    for (const [name, other] of [
      ['no-script', 'no-script'],
      ['script-not-executable', 'no-script'],
      ['no-reference-no-script', 'no-reference-no-script'],
      ['no-reference', 'no-reference-no-script'],
    ]) {
      assert.ok(!tasks[name].task.includes(heading), `${group}: the review of project ${name} must not get the screen block`);
      assert.equal(tasks[name].task, tasks[other].task, `${group}: the task of project ${name} must equal that of ${other}`);
      assert.equal(tasks[name].source_hash, tasks[other].source_hash, `${group}: the source of project ${name} must equal that of ${other}`);
    }
  }
});
