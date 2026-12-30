'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { When, Then } = require('@cucumber/cucumber');

const prefix = 'kogen-review-only-three-providers: ';
const ROOT = path.resolve(__dirname, '..', '..');

function walkFiles(dir, relBase, out) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const rel = relBase ? `${relBase}/${entry.name}` : entry.name;
    if (rel === '.git' || rel === '.kogen/intents' || rel.startsWith('.kogen/intents/')) {
      continue;
    }
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      walkFiles(full, rel, out);
    } else if (entry.isFile()) {
      out.push({ rel, full });
    }
  }
}

When(prefix + 'kogen-review is built and run with {string}', { timeout: 120000 }, function (argLine) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kr-otp-bin-'));
  try {
    const bin = path.join(dir, 'kogen-review');
    const build = spawnSync('go', ['build', '-buildvcs=false', '-o', bin, './cmd/kogen-review'], {
      cwd: ROOT,
      encoding: 'utf8',
    });
    assert.equal(build.status, 0, `go build ./cmd/kogen-review exited ${build.status}:\n${build.stdout}${build.stderr}${build.error || ''}`);
    const args = argLine.split(/\s+/).filter(Boolean);
    const run = spawnSync(bin, args, { cwd: dir, encoding: 'utf8' });
    this.krOtpRun = {
      status: run.status,
      stdout: run.stdout || '',
      stderr: run.stderr || '',
      error: run.error,
    };
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

Then(prefix + 'the exit code is {int}, stdout is empty, and stderr reports {string} as an undefined flag without listing it in usage', function (code, flag) {
  const r = this.krOtpRun;
  assert.ok(r, 'kogen-review was not run');
  assert.equal(r.error, undefined, `kogen-review failed to run: ${r.error}`);
  assert.equal(r.status, code, `exit code ${r.status}, want ${code}\nstdout:\n${r.stdout}\nstderr:\n${r.stderr}`);
  assert.equal(r.stdout, '', `stdout was not empty:\n${r.stdout}`);
  assert.ok(
    r.stderr.includes(`flag provided but not defined: ${flag}`),
    `stderr did not report ${flag} as undefined:\n${r.stderr}`,
  );
  const usageLine = r.stderr.split('\n').find((l) => l.startsWith('usage: ')) || '';
  assert.ok(usageLine.length > 0, `stderr did not include a usage line:\n${r.stderr}`);
  assert.ok(!usageLine.includes(flag), `usage line still lists ${flag}:\n${usageLine}`);
});

When(prefix + 'a compiled probe calls review.ProviderRole with Provider {string}, Model {string}, Effort {string}, and BaseURL {string}', { timeout: 120000 }, function (prov, model, effort, base) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kr-otp-role-'));
  try {
    const src = path.join(dir, 'main.go');
    const bin = path.join(dir, 'probe');
    fs.writeFileSync(src, `package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-review/review"
)

func main() {
	got := review.ProviderRole(project.Role{
		Provider: ${JSON.stringify(prov)},
		Model:    ${JSON.stringify(model)},
		Effort:   ${JSON.stringify(effort)},
		BaseURL:  ${JSON.stringify(base)},
	})
	b, err := json.Marshal(got)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(string(b))
}
`);
    const build = spawnSync('go', ['build', '-buildvcs=false', '-o', bin, src], {
      cwd: ROOT,
      encoding: 'utf8',
    });
    assert.equal(build.status, 0, `go build probe exited ${build.status}:\n${build.stdout}${build.stderr}${build.error || ''}`);
    const run = spawnSync(bin, [], { cwd: dir, encoding: 'utf8' });
    assert.equal(run.status, 0, `probe exited ${run.status}:\n${run.stdout}${run.stderr}${run.error || ''}`);
    this.krOtpRole = JSON.parse(run.stdout);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

Then(prefix + 'the returned role keeps Provider {string}, Model {string}, Effort {string} and has an empty BaseURL', function (prov, model, effort) {
  const got = this.krOtpRole;
  assert.ok(got, 'probe did not produce a role');
  assert.equal(got.Provider, prov, `Provider got ${JSON.stringify(got.Provider)}, want ${JSON.stringify(prov)}`);
  assert.equal(got.Model, model, `Model got ${JSON.stringify(got.Model)}, want ${JSON.stringify(model)}`);
  assert.equal(got.Effort, effort, `Effort got ${JSON.stringify(got.Effort)}, want ${JSON.stringify(effort)}`);
  assert.equal(got.BaseURL || '', '', `BaseURL got ${JSON.stringify(got.BaseURL)}, want empty`);
});

When(prefix + 'the checkout outside {string} is scanned for:', function (_excluded, table) {
  const terms = table.raw().map((row) => row[0]);
  const needles = terms.map((term) => ({ term, lower: term.toLowerCase() }));
  const files = [];
  walkFiles(ROOT, '', files);
  const hits = [];
  for (const { rel, full } of files) {
    let text;
    try {
      text = fs.readFileSync(full, 'utf8');
    } catch {
      continue;
    }
    const lower = text.toLowerCase();
    for (const { term, lower: n } of needles) {
      if (lower.includes(n)) {
        hits.push(`${rel}: ${term}`);
      }
    }
  }
  this.krOtpHits = hits;
});

Then(prefix + 'no file matches any of those terms', function () {
  assert.deepStrictEqual(
    this.krOtpHits,
    [],
    `found removed provider or flag references outside .kogen/intents:\n${this.krOtpHits.join('\n')}`,
  );
});

Then(prefix + '{string} does not appear in {string}, {string}, or {string}', function (needle, a, b, c) {
  const targets = [a, b, c];
  const hits = [];
  for (const target of targets) {
    const full = path.join(ROOT, target);
    const stat = fs.statSync(full, { throwIfNoEntry: false });
    if (!stat) continue;
    const files = [];
    if (stat.isDirectory()) {
      walkFiles(full, target, files);
    } else if (stat.isFile()) {
      files.push({ rel: target, full });
    }
    for (const { rel, full: f } of files) {
      let text;
      try {
        text = fs.readFileSync(f, 'utf8');
      } catch {
        continue;
      }
      if (text.includes(needle)) {
        hits.push(`${rel}: ${needle}`);
      }
    }
  }
  assert.deepStrictEqual(
    hits,
    [],
    `found ${needle} in restricted paths:\n${hits.join('\n')}`,
  );
});
