const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const { Given, When, Then } = require('@cucumber/cucumber');

const prefix = 'review-accepts-template-scenario-title: ';
const checkout = process.cwd();

function isolated(extra) {
  const env = {};
  for (const [k, v] of Object.entries(process.env)) {
    if (!k.startsWith('GIT_') && !k.startsWith('KOGEN_ACCEPTANCE_')) env[k] = v;
  }
  return { ...env, GIT_CONFIG_GLOBAL: '/dev/null', GIT_CONFIG_NOSYSTEM: '1', GIT_TERMINAL_PROMPT: '0', ...extra };
}

let driver = null;
function buildDriver() {
  if (!driver) {
    const copy = fs.mkdtempSync(path.join(os.tmpdir(), 'template-title-src-'));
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
    fs.mkdirSync(path.join(copy, 'internal', 'templatedriver'), { recursive: true });
    fs.writeFileSync(path.join(copy, 'internal', 'templatedriver', 'main.go'), require('./review-accepts-template-scenario-title__driver.js'));
    const bin = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'template-title-bin-')), 'templatedriver');
    const r = spawnSync('go', ['build', '-mod=readonly', '-buildvcs=false', '-o', bin, './internal/templatedriver'], { cwd: copy, encoding: 'utf8', env: isolated({}) });
    driver = { bin, status: r.status, output: `${r.stdout || ''}${r.stderr || ''}${r.error || ''}` };
    fs.rmSync(copy, { recursive: true, force: true });
  }
  assert.equal(driver.status, 0, `go build got exit ${driver.status}, want 0:\n${driver.output}`);
  return driver.bin;
}

Given(prefix + 'the acceptance file of the reviewed run is:', function (feature) {
  this.templateTitle = { spec: { feature, failed: [] } };
});

Given(prefix + 'the run failed the scenario {string}', function (name) {
  this.templateTitle.spec.failed.push(name);
});

When(prefix + 'the reviewer approves citing {string}', { timeout: 300000 }, function (ref) {
  const answers = [
    [{ name: 'submit_review', args: { verdict: 'approve', findings: [], requirements: [{ requirement: 'R1', evidence: 'acceptance', ref, met: true }] } }],
    [{ name: 'submit_review', args: { verdict: 'approve', findings: [] } }],
  ];
  const bin = buildDriver();
  const work = fs.mkdtempSync(path.join(os.tmpdir(), 'template-title-'));
  const files = { answers: path.join(work, 'answers.json'), acceptance: path.join(work, 'acceptance.json'), out: path.join(work, 'observation.json') };
  fs.writeFileSync(files.answers, JSON.stringify(answers));
  fs.writeFileSync(files.acceptance, JSON.stringify(this.templateTitle.spec));
  const r = spawnSync(bin, [], {
    cwd: work, encoding: 'utf8', timeout: 240000,
    env: isolated({ HOME: work, CITE_ANSWERS: files.answers, CITE_ACCEPTANCE: files.acceptance, CITE_OUT: files.out }),
  });
  assert.equal(r.status, 0, `the review driver got exit ${r.status}, want 0:\n${r.stdout}${r.stderr}${r.error || ''}`);
  this.templateTitle.observed = JSON.parse(fs.readFileSync(files.out, 'utf8'));
});

Then(prefix + 'the verdict is accepted', function () {
  const { requests, refusal, verdict } = this.templateTitle.observed;
  assert.deepStrictEqual({ requests, refusal, verdict }, { requests: 1, refusal: '', verdict: 'approve' }, `got ${JSON.stringify(this.templateTitle.observed)}, want the first approval accepted`);
});

Then(prefix + 'the verdict is refused with the problem:', function (want) {
  const got = this.templateTitle.observed.refusal;
  assert.equal(got, `invalid verdict:\n${want}`, `got ${got}, want ${want}`);
});
