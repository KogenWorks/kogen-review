// Steps of Intent review-reads-a-package-without-a-feature. The driver beside this file is added to the review
// package's tests with a Go build overlay, so the checkout is not written. It builds the review
// material of one removal candidate with the Intent's feature absent, unreadable (a directory in
// its place, which fails for any user) and readable.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { Given, When, Then } = require('@cucumber/cucumber');

let results;

Given('review-reads-a-package-without-a-feature: a candidate of a pure removal', function () {
  results = undefined;
});

When('review-reads-a-package-without-a-feature: the review material is built with the feature absent, unreadable and readable', { timeout: 115000 }, function () {
  const root = fs.realpathSync(process.cwd());
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'featureless-'));
  const driver = path.join(dir, 'probe_test.go');
  fs.copyFileSync(path.join(__dirname, 'review-reads-a-package-without-a-feature__driver', 'probe_test.go.txt'), driver);
  const overlay = path.join(dir, 'overlay.json');
  fs.writeFileSync(overlay, JSON.stringify({ Replace: { [path.join(root, 'review', 'zz_featureless_probe_test.go')]: driver } }));
  const out = path.join(dir, 'results.json');
  const r = spawnSync('go', ['test', '-overlay', overlay, './review', '-run', '^TestZZFeaturelessProbe$', '-count=1'], {
    cwd: root, encoding: 'utf8', env: { ...process.env, PWD: root, FEATURELESS_OUT: out },
  });
  assert.equal(r.status, 0, 'the TestZZFeaturelessProbe driver (go test ./review): got exit ' + r.status + ', want 0: ' + r.stdout + r.stderr);
  assert.ok(fs.existsSync(out), 'the TestZZFeaturelessProbe driver (go test ./review) did not run: ' + r.stdout + r.stderr);
  results = JSON.parse(fs.readFileSync(out, 'utf8'));
  fs.rmSync(dir, { recursive: true, force: true });
});

Then('review-reads-a-package-without-a-feature: with the feature absent the material is built and its acceptance section is {string}', function (want) {
  const { authority, error } = results.absent;
  assert.equal(error, '', 'the material with the feature absent: got error ' + JSON.stringify(error) + ', want none');
  const head = '# acceptance.feature\n\n';
  const start = authority.indexOf(head);
  const end = authority.indexOf('# Project instructions (README.md)', start);
  assert.ok(start >= 0 && end > start, 'the authority: got no acceptance section before the project instructions, want one: ' + JSON.stringify(authority.slice(0, 600)));
  const got = authority.slice(start + head.length, end).replace(/\n+$/, '');
  assert.equal(got, want, 'the acceptance section: got ' + JSON.stringify(got) + ', want ' + JSON.stringify(want));
});

Then('review-reads-a-package-without-a-feature: with the feature unreadable the material fails', function () {
  assert.notEqual(results.unreadable.error, '', 'the material with an unreadable feature: got no error, want one');
});

Then('review-reads-a-package-without-a-feature: with the feature readable the authority contains {string}', function (s) {
  const want = s.replace(/\\n/g, '\n');
  const { authority, error } = results.readable;
  assert.equal(error, '', 'the material with a readable feature: got error ' + JSON.stringify(error) + ', want none');
  assert.ok(authority.includes(want), 'the authority: got ' + JSON.stringify(authority.slice(0, 600)) + ', want it to contain ' + JSON.stringify(want));
});
