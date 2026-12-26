'use strict';

const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { AfterAll, Given, When, Then } = require('@cucumber/cucumber');

let builtBin = null;
let buildDir = null;
let buildErr = null;

function ensureBuilt() {
  if (builtBin || buildErr) {
    return;
  }
  buildDir = fs.mkdtempSync(path.join(os.tmpdir(), 'kogen-review-req-driver-'));
  const binPath = path.join(buildDir, 'driver');
  try {
    execFileSync(
      'go',
      [
        'build',
        '-tags',
        'acceptance_driver',
        '-o',
        binPath,
        './features/steps/review-a-request-without-readme-or-testing-rules__driver',
      ],
      { cwd: process.cwd(), encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }
    );
    builtBin = binPath;
  } catch (err) {
    buildErr = (err.stderr || err.stdout || err.message || String(err)).trim();
  }
}

AfterAll(function () {
  if (buildDir) {
    fs.rmSync(buildDir, { recursive: true, force: true });
    buildDir = null;
    builtBin = null;
  }
});

function requireDriverData(world) {
  assert.equal(world.buildErr, null, `driver build failed:\n${world.buildErr}`);
  assert.equal(
    world.runErr,
    null,
    `driver run failed:\n${world.runErr}`
  );
  return world.data;
}

Given(
  'review-a-request-without-readme-or-testing-rules: the review driver is ready',
  function () {
    this.buildErr = null;
    this.runErr = null;
    this.data = null;
  }
);

When(
  'review-a-request-without-readme-or-testing-rules: the review driver runs case {string}',
  function (caseName) {
    ensureBuilt();
    this.buildErr = buildErr;
    if (buildErr) {
      return;
    }
    try {
      const stdout = execFileSync(builtBin, [caseName], {
        cwd: process.cwd(),
        encoding: 'utf8',
        stdio: ['ignore', 'pipe', 'pipe'],
      });
      this.data = JSON.parse(stdout);
    } catch (err) {
      this.runErr = (err.stderr || err.stdout || err.message || String(err)).trim();
    }
  }
);

Then(
  'review-a-request-without-readme-or-testing-rules: IsRequestIntent returns true only when the Model line precedes the first second-level heading and a Request section is present',
  function () {
    const data = requireDriverData(this);
    assert.equal(data.valid, true, 'valid request Intent must return true');
    assert.equal(data.valid_crlf, true, 'CRLF request Intent must return true');
    assert.equal(data.model_after_h2, false, 'Model line after first ## heading must return false');
    assert.equal(data.missing_request_section, false, 'missing ## Request section must return false');
    assert.equal(data.different_model_line, false, 'non-request Model line must return false');
    assert.equal(data.quint_model, false, 'Quint model Intent must return false');
  }
);

Then(
  'review-a-request-without-readme-or-testing-rules: the request Intent authority omits project instructions, testing rules, and an absent acceptance section',
  function () {
    const data = requireDriverData(this);
    const noFeat = data.request_no_feature;
    assert.equal(noFeat.has_intent_heading, true, 'request Intent must keep # Intent');
    assert.equal(noFeat.has_protected_heading, true, 'request Intent must keep # Protected paths and configured commands');
    assert.equal(noFeat.has_readme_heading, false, 'request Intent must omit # Project instructions (README.md)');
    assert.equal(noFeat.has_readme_body, false, 'request Intent must omit README contents');
    assert.equal(noFeat.has_testing_rules, false, 'request Intent must omit # Testing rules (docs/testing-rules.md)');
    assert.equal(noFeat.has_acceptance_heading, false, 'request Intent without feature file must omit # acceptance.feature');
    assert.equal(noFeat.has_pure_removal_notice, false, 'request Intent without feature file must omit the pure-removal notice');

    const withFeat = data.request_with_feature;
    assert.equal(withFeat.has_acceptance_heading, true, 'request Intent with feature file must include # acceptance.feature');
    assert.equal(withFeat.has_feature_body, true, 'request Intent with feature file must include feature contents');
    assert.equal(withFeat.has_readme_heading, false, 'request Intent with feature file must still omit README');
    assert.equal(withFeat.has_testing_rules, false, 'request Intent with feature file must still omit testing rules');
  }
);

Then(
  'review-a-request-without-readme-or-testing-rules: the non-request Intent authority retains project instructions, testing rules, and the pure-removal notice',
  function () {
    const data = requireDriverData(this);
    const other = data.other_no_feature;
    assert.equal(other.has_readme_heading, true, 'non-request Intent must keep # Project instructions (README.md)');
    assert.equal(other.has_readme_body, true, 'non-request Intent must keep README contents');
    assert.equal(other.has_testing_rules, true, 'non-request Intent must keep # Testing rules (docs/testing-rules.md)');
    assert.equal(other.has_acceptance_heading, true, 'non-request Intent without feature file must keep # acceptance.feature');
    assert.equal(other.has_pure_removal_notice, true, 'non-request Intent without feature file must keep the pure-removal notice');
  }
);

Then(
  'review-a-request-without-readme-or-testing-rules: the request Intent ignores both fences while the non-request Intent enforces them',
  function () {
    const data = requireDriverData(this);
    const req = data.request;
    assert.equal(req.has_design_guidance, false, 'request Intent must ignore quoted kogen-design-reference guidance');
    assert.equal(req.has_screen_review, false, 'request Intent must not trigger screen review guidance');
    assert.equal(req.has_locked_guidance, false, 'request Intent must ignore quoted kogen-locked-copy guidance');
    assert.equal(req.problems_count, 0, 'request Intent approval must not fail on quoted fences');

    const other = data.other;
    assert.equal(other.has_design_guidance, true, 'non-request Intent must include design-reference guidance');
    assert.equal(other.has_screen_review, true, 'non-request Intent must include screen review guidance');
    assert.equal(other.has_locked_guidance, true, 'non-request Intent must include locked-copy guidance');
    assert.ok(other.problems_count > 0, 'non-request Intent approval without required rows must be rejected');
  }
);

Then(
  'review-a-request-without-readme-or-testing-rules: go.mod and go.sum pin kogen-executor commit c8650ee652c8 and Brief.Lean is true only for the request Intent',
  function () {
    const goMod = fs.readFileSync(path.join(process.cwd(), 'go.mod'), 'utf8');
    const goSum = fs.readFileSync(path.join(process.cwd(), 'go.sum'), 'utf8');
    assert.match(
      goMod,
      /github\.com\/KogenAI\/kogen-executor v0\.0\.0-\d{14}-c8650ee652c8/,
      'go.mod must pin github.com/KogenAI/kogen-executor to commit c8650ee652c8'
    );
    assert.match(
      goSum,
      /github\.com\/KogenAI\/kogen-executor v0\.0\.0-\d{14}-c8650ee652c8 /,
      'go.sum must record the hash for kogen-executor commit c8650ee652c8'
    );

    const data = requireDriverData(this);
    assert.equal(data.request.verdict, 'approve', 'request Intent external review must approve');
    assert.equal(data.request.measured_lean, true, 'request Intent measured brief must be lean');
    assert.equal(data.request.started_lean, true, 'request Intent started brief must be lean');
    assert.equal(data.other.verdict, 'approve', 'non-request Intent external review must approve');
    assert.equal(data.other.measured_lean, false, 'non-request Intent measured brief must not be lean');
    assert.equal(data.other.started_lean, false, 'non-request Intent started brief must not be lean');
  }
);
