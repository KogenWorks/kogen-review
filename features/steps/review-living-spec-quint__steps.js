const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { Given, When, Then, After } = require('@cucumber/cucumber');

const PREFIX = 'review-living-spec-quint: ';

function run(command, args, cwd) {
  const env = {
    ...process.env,
    GIT_AUTHOR_NAME: 'Test',
    GIT_AUTHOR_EMAIL: 'test@example.test',
    GIT_COMMITTER_NAME: 'Test',
    GIT_COMMITTER_EMAIL: 'test@example.test',
  };
  const r = spawnSync(command, args, { cwd, env, encoding: 'utf8' });
  assert.equal(r.status, 0, command + ' ' + args.join(' ') + ' failed: ' + r.stdout + r.stderr);
  return r.stdout;
}

function write(root, file, content) {
  fs.mkdirSync(path.dirname(path.join(root, file)), { recursive: true });
  fs.writeFileSync(path.join(root, file), content);
}

Given(PREFIX + 'a committed project with these files', function (table) {
  this.root = fs.mkdtempSync(path.join(os.tmpdir(), 'living-spec-'));
  for (const { path: file, content } of table.hashes()) write(this.root, file, content + '\n');
  run('git', ['init', '-q'], this.root);
  run('git', ['add', '-A'], this.root);
  run('git', ['commit', '-qm', 'start'], this.root);
  this.start = run('git', ['rev-parse', 'HEAD'], this.root).trim();
});

Given(PREFIX + 'a candidate that changes only {string}', function (file) {
  write(this.root, file, 'changed by the candidate\n');
  run('git', ['commit', '-qam', 'candidate'], this.root);
});

When(PREFIX + 'the review material is built for an Intent of kind {string}', { timeout: 110000 }, function (kind) {
  const tree = run('git', ['rev-parse', 'HEAD^{tree}'], this.root).trim();
  this.materials = run('go', ['run', './features/steps/review-living-spec-quint__driver',
    '-root', this.root, '-start', this.start, '-tree', tree, '-kind', kind], process.cwd());
});

Then(PREFIX + 'the review materials contain {string}', function (text) {
  assert.ok(this.materials.includes(text), 'the review materials lack ' + JSON.stringify(text));
});

Then(PREFIX + 'the review materials do not contain {string}', function (text) {
  assert.ok(!this.materials.includes(text), 'the review materials hold ' + JSON.stringify(text));
});

After(function () {
  if (this.root && fs.existsSync(path.join(this.root, '.git'))) fs.rmSync(this.root, { recursive: true, force: true });
});
