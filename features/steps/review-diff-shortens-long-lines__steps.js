'use strict';
// Steps of Intent review-diff-shortens-long-lines: they describe a candidate, let the Go driver make
// it in a temporary Git repository and judge what its review reads. In a list of lines, " ⏎ " stands
// for a line end.
//
// "$KOGEN_NODE" <this file> --control good|bad runs the judgments on a small recorded result shown
// by its pieces (good) and on the same change as a line diff (bad); Cucumber loads this file as step
// definitions.

const assert = require('node:assert/strict');
const {execFileSync} = require('node:child_process');
const path = require('node:path');

const prefix = 'review-diff-shortens-long-lines: ';
const added = '\n# Full text of every added file';
const linesOf = text => text.split(' ⏎ ');
const entries = (key, n) => Array.from({length: n}, (_, i) => `"${key}${i}":${i}`).join(',');

// longLine is a line of exactly bytes bytes with the entries "<key>0":0 to "<key>199":199.
function longLine(bytes, key = 'v') {
  const open = `const table = {${entries(key, 200)},"pad":"`;
  return open + 'x'.repeat(bytes - open.length - 3) + '"};';
}

// blocksOf is the diff blocks of text by path; the sentence of a shortened block is the line before
// its "diff --git" line.
function blocksOf(text) {
  const end = text.indexOf(added);
  const lines = text.slice(0, end < 0 ? text.length : end).split('\n');
  const heads = lines.flatMap((line, i) => (line.startsWith('diff --git ') ? [i] : []));
  const starts = heads.map(i => (/shortened/.test(lines[i - 1]) ? i - 1 : i));
  return Object.fromEntries(heads.map((i, n) => [
    lines[i].slice(lines[i].lastIndexOf(' b/') + 3), lines.slice(starts[n], starts[n + 1]).join('\n'),
  ]));
}

function blockOf(text, file) {
  const block = blocksOf(text)[file];
  assert.ok(block !== undefined, `no diff block of ${file}`);
  return block;
}

const judge = {
  line(text, want) {
    assert.ok(text.split('\n').includes(want), `no line ${want}`);
  },
  linesInOrder(text, want) {
    assert.ok(`\n${text}\n`.includes(`\n${want.join('\n')}\n`), `no consecutive lines ${JSON.stringify(want)}`);
  },
  lacks(text, line, file) {
    assert.ok(!text.includes(line), `the whole long line of ${file} is there`);
  },
  opens(text, file) {
    const first = blockOf(text, file).split('\n')[0];
    for (const want of [/long unchanged text/i, /shortened/i, /the checkout holds the full text/i]) {
      assert.match(first, want, `the first line of the block of ${file}`);
    }
  },
  under(text, bytes) {
    const got = Buffer.byteLength(text, 'utf8');
    assert.ok(got < bytes, `size: got ${got} bytes, want under ${bytes}`);
  },
  // gap judges what stands between the new piece of the changed entry from and the entry to.
  gap(text, from, to, unchanged, kept, left) {
    const lines = text.split('\n');
    const after = lines.findIndex((line, i) => i > lines.indexOf(`-${from}`) && line.startsWith('+')) + 1;
    const between = lines.slice(after, lines.indexOf(`-${to}`)).join('\n').slice(1);
    const head = unchanged.slice(0, kept), tail = unchanged.slice(-kept);
    assert.ok(between.startsWith(head) && between.endsWith(tail), `text between the changes: got ${between.slice(0, 1000)}`);
    const middle = between.slice(kept, between.length - kept);
    assert.deepEqual(middle.match(/\d+/g), [String(left)], `what stands for the left-out text: got ${middle.slice(0, 200)}`);
  },
  noNewline(text, side) {
    const got = text.split('\n').filter(line => /no newline at (its |the )?end/i.test(line));
    assert.equal(got.length, 1, `statements about a missing final newline: got ${JSON.stringify(got)}, want 1`);
    const other = side === 'removed' ? 'added' : 'removed';
    assert.ok(got[0].includes(side) && !got[0].includes(other), `statement: got ${got[0]}, want the ${side} side`);
  },
  wholeInOnePart(slices, block, file) {
    const n = slices.filter(slice => slice.includes(block)).length;
    assert.equal(n, 1, `parts with the whole block of ${file}: got ${n}, want 1`);
  },
};

function control(mode) {
  const text = longLine(4097), next = text.replace('"v100":100', '"v100":101');
  const at = text.indexOf('"v100":100'), size = '"v100":100'.length;
  const head = 'diff --git a/a.js b/a.js\n--- a/a.js\n+++ b/a.js\n@@ -1 +1 @@\n';
  const good = 'Long unchanged text is shortened; the checkout holds the full text.\n' + head +
    ` ...[${at - 200} bytes left out]...${text.slice(at - 200, at)}\n-"v100":100\n+"v100":101\n` +
    ` ${text.slice(at + size, at + size + 200)}...[9 bytes left out]...\n~\n\\ No newline at end of file (removed side)\n`;
  const bad = `${head}-${text}\n\\ No newline at end of file\n+${next}\n`;
  const shown = (mode === 'good' ? good : bad) + added;
  judge.line(shown, '@@ -1 +1 @@');
  judge.lacks(shown, text, 'a.js');
  judge.linesInOrder(shown, ['-"v100":100', '+"v100":101']);
  judge.opens(shown, 'a.js');
  judge.under(shown, 5000);
  judge.noNewline(shown, 'removed');
  judge.wholeInOnePart([shown, 'other'], blockOf(shown, 'a.js'), 'a.js');
  judge.gap(`-a\n+c\n ${text.slice(0, 200)}[3697]${text.slice(-200)}\n-b`, 'a', 'b', text, 200, 3697);
  console.log('the pieces are accepted');
}

if (require.main === module) {
  try {
    control(process.argv[3]);
  } catch (err) {
    console.log(err.message);
    process.exitCode = 1;
  }
} else {
  const {Before, Given, When, Then} = require('@cucumber/cucumber');
  const root = path.join(__dirname, '..', '..');
  const options = {timeout: 110000};

  // start and candidate are the files (path to text, null: deleted); long the long line of a file.
  Before(function () {
    Object.assign(this, {start: {}, candidate: {}, long: {}});
  });

  function file(world, name, text, long) {
    world.start[name] = text;
    world.long[name] = long;
  }

  const catalog = n => `{${entries('k', n)}}`;

  function edit(world, name, change) {
    const before = world.candidate[name] ?? world.start[name];
    const after = change(before);
    assert.notEqual(after, before, `the change of ${name} changes nothing`);
    world.candidate[name] = after;
  }

  const swap = (from, to) => text => {
    assert.equal(text.split(from).length, 2, `${from} must occur once`);
    return text.replace(from, to);
  };

  function observe(world, more) {
    const input = {start: world.start, candidate: world.candidate, ...more};
    world.out = JSON.parse(execFileSync('go', ['run', './features/steps/review-diff-shortens-long-lines__driver'], {
      cwd: root, input: JSON.stringify(input), encoding: 'utf8', timeout: 100000, maxBuffer: 1 << 28,
    }));
  }

  // each judges the source of one prompt and the source of a review in parts.
  function each(world, check) {
    for (const source of [world.out.source, world.out.parts_source]) check(source);
  }

  Given(prefix + '{string} is one line with {int} entries', function (name, n) {
    file(this, name, catalog(n), catalog(n));
  });

  Given(prefix + '{string} is one line with {int} entries and a final newline', function (name, n) {
    file(this, name, catalog(n) + '\n', catalog(n));
  });

  Given(prefix + '{int} files are each one line with {int} entries', function (files, n) {
    for (let i = 10; i < 10 + files; i++) file(this, `data/part-${i}.json`, catalog(n) + '\n', catalog(n));
  });

  Given(prefix + '{string} is a line of {int} bytes', function (name, bytes) {
    file(this, name, longLine(bytes) + '\n', longLine(bytes));
  });

  Given(prefix + '{string} is a line of {int} bytes, {word} short lines and the lines {string}', function (name, bytes, short, last) {
    const between = {ten: 10, no: 0}[short];
    this.last = linesOf(last).join('\n') + '\n';
    const lines = Array.from({length: between}, (_, i) => `step(${i});\n`).join('');
    file(this, name, `${longLine(bytes)}\n${lines}${this.last}`, longLine(bytes));
  });

  Given(prefix + '{string} is a line of {int} bytes, ten short lines and a line of {int} bytes', function (name, bytes, last) {
    const lines = Array.from({length: 10}, (_, i) => `step(${i});\n`).join('');
    file(this, name, `${longLine(bytes)}\n${lines}${longLine(last, 'w')}\n`, longLine(bytes));
  });

  Given(prefix + '{string} is a line of {int} bytes without a bracket, comma or semicolon', function (name, bytes) {
    file(this, name, 'word ' + 'x'.repeat(bytes - 5) + '\n');
  });

  Given(prefix + '{string} is the line {string}', function (name, line) {
    file(this, name, line + '\n', line);
  });

  Given(prefix + 'the candidate changes {string} to {string} in {string}', function (from, to, name) {
    edit(this, name, swap(from, to));
  });

  Given(prefix + 'the candidate changes {string} to {string} in each of them', function (from, to) {
    for (const name of Object.keys(this.start)) edit(this, name, swap(from, to));
  });

  Given(prefix + 'the candidate makes the last lines of {string} {string}', function (name, last) {
    edit(this, name, text => text.slice(0, -this.last.length) + linesOf(last).join('\n') + '\n');
  });

  Given(prefix + 'the candidate adds a final newline to {string}', function (name) {
    edit(this, name, text => text + '\n');
  });

  Given(prefix + 'the candidate removes the final newline of {string}', function (name) {
    edit(this, name, text => text.replace(/\n$/, ''));
  });

  Given(prefix + 'the candidate renames {string} to {string}', function (from, to) {
    this.candidate[to] = this.candidate[from];
    this.candidate[from] = null;
  });

  Given(prefix + 'the candidate deletes {string}', function (name) {
    this.candidate[name] = null;
  });

  When(prefix + 'the review source is made', options, function () {
    observe(this, {});
  });

  When(prefix + 'an external review with room for {int} bytes in a prompt is made', options, function (limit) {
    observe(this, {limit});
    this.slices = this.out.parts.map(text => {
      const heading = text.match(/^# Source part \d+ of \d+\n\n/m);
      assert.ok(heading, 'a part has no source heading');
      return text.slice(heading.index + heading[0].length);
    });
  });

  When(prefix + 'after delivery to the native reviewer {string} becomes {string} in {string} and {string} becomes {string} in {string}', options, function (from, to, name, from2, to2, name2) {
    const now = file => this.candidate[file] ?? this.start[file];
    observe(this, {later: {[name]: swap(from, to)(now(name)), [name2]: swap(from2, to2)(now(name2))}});
  });

  Then(prefix + 'the source holds the line {string}', function (want) {
    each(this, source => judge.line(source, want));
  });

  Then(prefix + 'the source holds the lines {string} in this order', function (want) {
    each(this, source => judge.linesInOrder(source, linesOf(want)));
  });

  Then(prefix + 'the source does not hold the long line of {string}', function (name) {
    each(this, source => judge.lacks(source, this.long[name], name));
  });

  Then(prefix + 'the block of {string} opens with one sentence saying that long unchanged text is shortened and that the checkout holds the full text', function (name) {
    each(this, source => judge.opens(source, name));
  });

  Then(prefix + 'the source is under {int} bytes', function (bytes) {
    each(this, source => judge.under(source, bytes));
  });

  Then(prefix + 'between the changed entries {string} and {string} the source keeps the first {int} and the last {int} bytes of the unchanged text and says that {int} bytes are left out', function (from, to, kept, last, left) {
    assert.equal(kept, last);
    const text = this.start['catalog.json'];
    const unchanged = text.slice(text.indexOf(from) + from.length, text.indexOf(to));
    each(this, source => judge.gap(source, from, to, unchanged, kept, left));
  });

  Then(prefix + 'the source states that only the {string} side had no newline at its end', function (side) {
    each(this, source => judge.noNewline(blockOf(source, 'catalog.json'), side));
  });

  Then(prefix + 'the source holds the last hunk of the line diff of {string} byte for byte', function (name) {
    const diff = this.out.line_diffs[name];
    const hunk = diff.slice(diff.lastIndexOf('\n@@ '));
    each(this, source => assert.ok(source.includes(hunk), `the source lacks the hunk ${hunk}`));
  });

  Then(prefix + 'the source holds the line diff of {string} byte for byte', function (name) {
    each(this, source => assert.ok(source.includes(this.out.line_diffs[name]), `the source lacks the line diff of ${name}`));
  });

  Then(prefix + 'the block of {string} is the line diff byte for byte', function (name) {
    each(this, source => assert.equal(blockOf(source, name).trimEnd(), this.out.line_diffs[name].trimEnd()));
  });

  Then(prefix + 'the review has more than one part', function () {
    assert.ok(this.slices.length > 1, `parts: got ${this.slices.length}, want more than 1`);
  });

  Then(prefix + 'the block of each file holds {string} and {string} and not the whole line', function (removed, plus) {
    for (const name of Object.keys(this.start)) {
      const block = blockOf(this.out.parts_source, name);
      judge.linesInOrder(block, [removed, plus]);
      judge.lacks(block, this.long[name], name);
    }
  });

  Then(prefix + 'the block of each file is whole in exactly one part', function () {
    for (const name of Object.keys(this.start)) {
      judge.wholeInOnePart(this.slices, blockOf(this.out.parts_source, name), name);
    }
  });

  Then(prefix + 'the parts put together equal the source', function () {
    assert.ok(this.slices.join('') === this.out.parts_source, 'the parts put together differ from the source');
  });

  Then(prefix + 'the returned section lists the changed paths {string}', function (paths) {
    assert.ok(this.out.delivery.split('\n')[0].endsWith(`: ${paths}.`), `first line: got ${this.out.delivery.split('\n')[0]}`);
  });

  Then(prefix + 'the returned section holds the lines {string} and {string}', function (removed, plus) {
    judge.linesInOrder(this.out.delivery, [removed, plus]);
  });

  Then(prefix + 'the block of {string} in the returned section opens with one sentence saying that long unchanged text is shortened and that the checkout holds the full text', function (name) {
    judge.opens(this.out.delivery, name);
  });

  Then(prefix + 'the returned section is under {int} bytes', function (bytes) {
    judge.under(this.out.delivery, bytes);
  });
}
