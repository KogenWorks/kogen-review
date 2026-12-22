'use strict';
// Steps of Intent review-names-protected-changes-by-their-diff: they describe a candidate, let the
// Go driver make it in a temporary Git repository and judge what review.MaterialOf returns.
//
// "$KOGEN_NODE" <this file> --control good|bad runs the judgments on a recorded result with the
// named form (good) and with the full text (bad); Cucumber loads this file as step definitions.

const assert = require('node:assert/strict');
const {execFileSync} = require('node:child_process');
const path = require('node:path');

const prefix = 'review-names-protected-changes-by-their-diff: ';
const base64 = text => Buffer.from(text, 'utf8').toString('base64');
const count = (text, needle) => text.split(needle).length - 1;
const heading = file => `--- ${file} (added; mode 100644)`;

// Each judgment takes the driver's output. The source and the source of a review in parts must
// both satisfy it.
const sources = out => [out.source, out.parts_source];

const judge = {
  named(out, file, sentence) {
    for (const source of sources(out)) {
      const lines = source.split('\n').filter(line => line.startsWith(`--- ${file}`));
      assert.equal(lines.length, 1, `headings of ${file}: got ${lines.length}, want 1`);
      assert.ok(lines[0].startsWith(heading(file)), `heading: got ${lines[0]}, want it to start with ${heading(file)}`);
      assert.ok(lines[0].includes(sentence), `heading line: got ${lines[0]}, want it to hold: ${sentence}`);
    }
  },
  noBase64(out, values) {
    for (const source of sources(out)) {
      for (const [name, value] of Object.entries(values)) {
        assert.ok(!source.includes(value), `the source holds the base64 of the ${name} file`);
      }
    }
  },
  diff(out, file, removed, added) {
    for (const source of sources(out)) {
      const at = source.indexOf(`diff --git a/${file} b/${file}\n`);
      assert.ok(at >= 0, `the source has no diff of ${file}`);
      const lines = source.slice(at, source.indexOf('\n# Full text of every added file', at)).split('\n');
      for (const want of [removed, added]) {
        assert.ok(lines.includes(want), `the diff of ${file} has no line ${want}`);
      }
    }
  },
  under(out, bytes) {
    for (const source of sources(out)) {
      const got = Buffer.byteLength(source, 'utf8');
      assert.ok(got < bytes, `source: got ${got} bytes, want under ${bytes}`);
    }
  },
  fullText(out, file, text) {
    for (const source of sources(out)) {
      assert.equal(count(source, `${heading(file)}\n${text}`), 1, `the source must hold the full text of ${file} once`);
    }
  },
  listed(out, file, bytes, sha256) {
    const got = out.files.filter(f => f.path === file).map(f => ({status: f.status, bytes: f.bytes, sha256: f.sha256}));
    assert.deepEqual(got, [{status: 'added', bytes, sha256}], `the changed files' entries of ${file}`);
  },
  noText(out, file) {
    assert.ok(!out.texts.some(t => t.Path === file), `the returned texts hold ${file}`);
  },
};

function control(mode) {
  const file = '.kogen/intents/a/protected-changes.json';
  const values = {old: base64('one\n'), new: base64('two\n')};
  const text = JSON.stringify(values) + '\n';
  const entry = mode === 'good' ? `${heading(file)}: the diff is the change` : `${heading(file)}: the diff is the change\n${text}`;
  const source = `diff --git a/x b/x\n@@ -1 +1 @@\n-one\n+two\n\n# Full text of every added file\n\n${entry}\n${heading('y')}\nplain\n`;
  const out = {source, parts_source: source, files: [{path: file, status: 'added', bytes: 1, sha256: 'h'}], texts: [{Path: 'y'}]};
  judge.named(out, file, 'the diff is the change');
  judge.diff(out, 'x', '-one', '+two');
  judge.under(out, 1000);
  judge.fullText(out, 'y', 'plain\n');
  judge.listed(out, file, 1, 'h');
  judge.noText(out, file);
  judge.noBase64(out, values);
  console.log('the named form is accepted');
}

if (require.main === module) {
  try {
    control(process.argv[3]);
  } catch (err) {
    console.log(err.message);
    process.exitCode = 1;
  }
} else {
  const {Given, When, Then} = require('@cucumber/cucumber');
  const root = path.join(__dirname, '..', '..');
  const options = {timeout: 110000};

  // replace sets the replaced file's old and new text and the replacement file that carries them.
  function replace(world, before, after) {
    world.before = before;
    world.after = after;
    if (world.own) {
      const rows = [{path: world.replaced, before: base64(before), after: base64(after)}];
      world.added[world.own] = JSON.stringify(rows, null, 2) + '\n';
    }
  }

  function material(world, protectedPaths) {
    const input = {
      slug: world.slug,
      start: {[`.kogen/intents/${world.slug}/acceptance.feature`]: 'Feature: Sort names\n', [world.replaced]: world.before},
      changes: {...world.added, [world.replaced]: world.after},
      protected: protectedPaths,
    };
    world.out = JSON.parse(execFileSync('go', ['run', './features/steps/review-names-protected-changes-by-their-diff__driver'], {
      cwd: root, input: JSON.stringify(input), encoding: 'utf8', timeout: 100000, maxBuffer: 1 << 26,
    }));
  }

  Given(prefix + 'a candidate of the Intent {string} changes the protected file {string} from {string} to {string}', function (slug, file, before, after) {
    Object.assign(this, {slug, replaced: file, added: {}});
    replace(this, before + '\n', after + '\n');
  });

  Given(prefix + 'the candidate adds {string} with that replacement in base64', function (file) {
    this.own = file;
    replace(this, this.before, this.after);
  });

  Given(prefix + 'the replaced file holds {int} bytes of short lines and only that one changes', function (bytes) {
    const rows = Math.floor((bytes - this.before.length) / 2 / 'same\n'.length);
    const same = 'same\n'.repeat(rows);
    const last = '.'.repeat(bytes - 2 * same.length - this.before.length - 1) + '\n';
    replace(this, same + this.before + same + last, same + this.after + same + last);
    assert.equal(this.before.length, bytes);
  });

  Given(prefix + 'the candidate also adds the protected file {string}:', function (file, text) {
    this.added[file] = text + '\n';
  });

  When(prefix + 'the review material is made', options, function () {
    material(this, [this.replaced, ...Object.keys(this.added)]);
  });

  When(prefix + 'the review material is made with {string} missing from the protected baseline', options, function (file) {
    material(this, [this.replaced, ...Object.keys(this.added)].filter(p => p !== file));
  });

  Then(prefix + 'the source holds the heading of {string} once, followed on the same line by {string}', function (file, sentence) {
    judge.named(this.out, file, sentence);
  });

  Then(prefix + 'the source holds neither base64 value of the replacement', function () {
    judge.noBase64(this.out, {old: base64(this.before), new: base64(this.after)});
  });

  Then(prefix + 'the source holds the diff of {string} with the lines {string} and {string}', function (file, removed, added) {
    judge.diff(this.out, file, removed, added);
  });

  Then(prefix + 'the source is under {int} bytes', function (bytes) {
    judge.under(this.out, bytes);
  });

  Then(prefix + 'the source holds the full text of {string}', function (file) {
    judge.fullText(this.out, file, this.added[file]);
  });

  Then(prefix + 'the changed files list {string} as added with {int} bytes and SHA-256 {string}', function (file, bytes, sha256) {
    judge.listed(this.out, file, bytes, sha256);
  });

  Then(prefix + 'the returned texts do not hold {string}', function (file) {
    judge.noText(this.out, file);
  });
}
