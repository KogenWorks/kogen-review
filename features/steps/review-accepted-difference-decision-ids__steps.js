'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {spawnSync} = require('node:child_process');

const prefix = 'review-accepted-difference-decision-ids: ';
const driver = './features/steps/review-accepted-difference-decision-ids__driver';
const root = path.resolve(__dirname, '../..');

let binary;

function build(env) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'review-diff-decisions-'));
  process.on('exit', () => fs.rmSync(dir, {recursive: true, force: true}));
  const file = path.join(dir, 'driver');
  const built = spawnSync('go', ['build', '-o', file, driver], {cwd: root, env, encoding: 'utf8'});
  assert.strictEqual(built.status, 0, `go build ${driver}: ${built.error || ''}\n${built.stdout}${built.stderr}`);
  return file;
}

function runDriver(req) {
  const env = {...process.env, GIT_CONFIG_GLOBAL: '/dev/null', GIT_CONFIG_NOSYSTEM: '1'};
  for (const key of Object.keys(env)) {
    if (key.startsWith('GIT_') && !key.startsWith('GIT_CONFIG_')) delete env[key];
  }
  binary ||= build(env);
  const run = spawnSync(binary, [], {env, input: JSON.stringify(req), encoding: 'utf8'});
  assert.strictEqual(run.status, 0, `${driver}: ${run.error || ''}\n${run.stdout}${run.stderr}`);
  return JSON.parse(run.stdout);
}

function assertApproved(res, label) {
  assert.strictEqual(res.error || '', '', `${label}: unexpected error: ${res.error}`);
  assert.strictEqual(res.verdict, 'approve', `${label}: want approve, got ${JSON.stringify(res.verdict)} (problems: ${JSON.stringify(res.problems)})`);
}

function assertUnverifiedDecisionRefused(res, label, file, diff, decisionID) {
  assert.strictEqual(res.error || '', '', `${label}: unexpected error: ${res.error}`);
  assert.notStrictEqual(res.verdict, 'approve', `${label}: approval must be refused for unverified decision ${decisionID}`);
  const joined = (res.problems || []).join('\n');
  for (const want of [
    'comparison row lists a difference that is not accepted: ',
    file,
    diff,
    decisionID,
    'omissions section of .kogen/local/knowledge/review.md',
    'record an accepted Studio decision',
    'decision ID',
  ]) {
    assert.ok(joined.includes(want), `${label}: refusal must include ${JSON.stringify(want)}, got ${JSON.stringify(joined)}`);
  }
}

function assertMalformedRefused(res, label, file, diff) {
  assert.strictEqual(res.error || '', '', `${label}: unexpected error: ${res.error}`);
  assert.notStrictEqual(res.verdict, 'approve', `${label}: approval must be refused for malformed/legacy entry`);
  const joined = (res.problems || []).join('\n');
  for (const want of [
    'comparison row lists a difference that is not accepted: ',
    file,
    diff,
    'repair',
    'blocking finding',
    'decision ID',
    'record an accepted Studio decision',
    'omissions section of .kogen/local/knowledge/review.md',
  ]) {
    assert.ok(joined.includes(want), `${label}: malformed refusal must include ${JSON.stringify(want)}, got ${JSON.stringify(joined)}`);
  }
}

function assertGuidance(authority) {
  for (const want of [
    'accepted_differences',
    'omissions section of .kogen/local/knowledge/review.md',
    'authorizes that visual difference on that picture',
  ]) {
    assert.ok((authority || '').includes(want), `review material must include ${JSON.stringify(want)}`);
  }
}

function control(mode) {
  const goodApprove = {verdict: 'approve', problems: [], error: ''};
  const goodUnverified = {
    verdict: '',
    error: '',
    problems: [
      'comparison row lists a difference that is not accepted: design reference "a.png": "Header padding is narrower." cites decision "dec-bad", which is not an accepted decision in the omissions section of .kogen/local/knowledge/review.md; repair it, or submit changes with a blocking finding that names it, or record an accepted Studio decision that authorizes it and name its decision ID in the request',
    ],
  };
  const goodMalformed = {
    verdict: '',
    error: '',
    problems: [
      'comparison row lists a difference that is not accepted: design reference "a.png": "Header padding is narrower."; repair it, or submit changes with a blocking finding that names it; accepted_differences is malformed or missing a valid decision ID — record an accepted Studio decision that authorizes it in the omissions section of .kogen/local/knowledge/review.md and name its decision ID in the request',
    ],
  };
  const goodAuthority = 'An accepted_differences entry authorizes a difference only when backed by a verified accepted decision ID from the omissions section of .kogen/local/knowledge/review.md whose recorded text authorizes that visual difference on that picture.';
  if (mode === 'bad') {
    assertUnverifiedDecisionRefused(goodApprove, 'bad-control', 'a.png', 'Header padding is narrower.', 'dec-bad');
    return;
  }
  assertApproved(goodApprove, 'good-approve');
  assertUnverifiedDecisionRefused(goodUnverified, 'good-unverified', 'a.png', 'Header padding is narrower.', 'dec-bad');
  assertMalformedRefused(goodMalformed, 'good-malformed', 'a.png', 'Header padding is narrower.');
  assertGuidance(goodAuthority);
  assert.throws(() => assertUnverifiedDecisionRefused(goodApprove, 't', 'a.png', 'Header padding is narrower.', 'dec-bad'), /must be refused/);
  assert.throws(() => assertMalformedRefused(goodApprove, 't', 'a.png', 'Header padding is narrower.'), /must be refused/);
  assert.throws(() => assertGuidance('When accepted_differences names a difference.'), /must include/);
  console.log('review-accepted-difference-decision-ids observer accepted valid results and rejected invalid results');
}

if (require.main === module) {
  try {
    control(process.argv[3]);
  } catch (e) {
    console.log(e.message);
    process.exitCode = 1;
  }
} else {
  const {Given, When, Then} = require('@cucumber/cucumber');
  const timing = {timeout: 115000};

  const diffText = 'Header padding is narrower.';
  const sampleKnowledge = [
    '# Review knowledge',
    '',
    '## Intentional omissions',
    '',
    '### Narrower header padding (dec-accepted, accepted decision)',
    'Authorizes narrower header padding on a.png.',
    '',
    '### Compact footer spacing (dec-confirmed, confirmed decision)',
    'Authorizes compact footer spacing on a.png.',
    '',
    '### Revised header padding (dec-rev@2, accepted decision)',
    'Authorizes revised header padding on a.png.',
    '',
    '### Revision clause header (dec-rev-clause, rev 3, confirmed decision)',
    'Authorizes revision clause header on a.png.',
    '',
    '### Proposed omission (dec-proposed, proposed decision)',
    'Not yet accepted.',
    '',
    '```markdown',
    '### Fenced omission (dec-fenced, accepted decision)',
    '```',
    '',
    '## Retired omissions',
    '',
    '### Old omission (dec-retired, accepted decision)',
    '',
    '## Superseded omissions',
    '',
    '### Superseded omission (dec-superseded, accepted decision)',
    '',
    '## Rejected omissions',
    '',
    '### Rejected omission (dec-rejected, accepted decision)',
    '',
    '## Decisions',
    '',
    '### General repo decision (dec-general, accepted decision)',
    '',
    '## Brand',
    '',
    '### Brand note (dec-brand, accepted decision)',
    '',
    '## Principles',
    '',
    '### Principle note (dec-principle, accepted decision)',
    '',
    '## Omissions',
    '',
    '### Active omission before level 1 (dec-before-h1, accepted decision)',
    '',
    '# Next top-level section',
    '',
    '### Heading after level 1 (dec-after-h1, accepted decision)',
    '',
  ].join('\n');

  Given(prefix + 'a candidate with review knowledge containing omission, non-omission, retired, proposed, fenced, and post-level-1 headings', function () {
    this.knowledge = sampleKnowledge;
  });

  When(prefix + 'approvals cite valid omission-section decision IDs and invalid or missing-file IDs', timing, function () {
    this.validResults = [
      {label: 'accepted', res: runDriver({action: 'validate', knowledge_mode: 'text', knowledge_text: this.knowledge, accepted_differences: [{difference: diffText, decision: 'dec-accepted'}], differences: [diffText.replace(' ', '\n')]})},
      {label: 'confirmed', res: runDriver({action: 'validate', knowledge_mode: 'text', knowledge_text: this.knowledge, accepted_differences: [{difference: diffText, decision: 'dec-confirmed'}], differences: [diffText]})},
      {label: 'at-revision', res: runDriver({action: 'validate', knowledge_mode: 'text', knowledge_text: this.knowledge, accepted_differences: [{difference: diffText, decision: 'dec-rev@2'}], differences: [diffText]})},
      {label: 'rev-clause', res: runDriver({action: 'validate', knowledge_mode: 'text', knowledge_text: this.knowledge, accepted_differences: [{difference: diffText, decision: 'dec-rev-clause'}], differences: [diffText]})},
      {label: 'before-h1', res: runDriver({action: 'validate', knowledge_mode: 'text', knowledge_text: this.knowledge, accepted_differences: [{difference: diffText, decision: 'dec-before-h1'}], differences: [diffText]})},
    ];
    this.invalidResults = [
      {label: 'general-decisions', id: 'dec-general', mode: 'text'},
      {label: 'brand', id: 'dec-brand', mode: 'text'},
      {label: 'principles', id: 'dec-principle', mode: 'text'},
      {label: 'retired', id: 'dec-retired', mode: 'text'},
      {label: 'superseded', id: 'dec-superseded', mode: 'text'},
      {label: 'rejected', id: 'dec-rejected', mode: 'text'},
      {label: 'proposed', id: 'dec-proposed', mode: 'text'},
      {label: 'fenced', id: 'dec-fenced', mode: 'text'},
      {label: 'after-h1', id: 'dec-after-h1', mode: 'text'},
      {label: 'prose-word', id: 'Narrower', mode: 'text'},
      {label: 'unknown', id: 'dec-unknown', mode: 'text'},
      {label: 'missing-file', id: 'dec-accepted', mode: 'absent'},
    ].map(c => ({
      ...c,
      res: runDriver({
        action: 'validate',
        knowledge_mode: c.mode,
        knowledge_text: c.mode === 'text' ? this.knowledge : '',
        accepted_differences: [{difference: diffText, decision: c.id}],
        differences: [diffText],
      }),
    }));
  });

  Then(prefix + 'approvals citing active omission-section accepted, confirmed, and revision decision IDs are accepted', function () {
    for (const item of this.validResults) {
      assertApproved(item.res, item.label);
    }
  });

  Then(prefix + 'approvals citing non-omission, retired, proposed, fenced, post-level-1, prose-word, unknown, or missing-file IDs are refused with what to record', function () {
    for (const item of this.invalidResults) {
      assertUnverifiedDecisionRefused(item.res, item.label, 'a.png', diffText, item.id);
    }
  });

  Given(prefix + 'a candidate whose review knowledge path is an unreadable directory and whose design reference has malformed or legacy accepted_differences', function () {
    this.malformedCases = [
      {label: 'legacy-request', accepted_differences: [{difference: diffText, request: 'please accept'}]},
      {label: 'missing-decision', accepted_differences: [{difference: diffText}]},
      {label: 'blank-decision', accepted_differences: [{difference: diffText, decision: '   '}]},
      {label: 'extra-key', accepted_differences: [{difference: diffText, decision: 'dec-accepted', why: 'extra'}]},
      {label: 'plain-string', accepted_differences: diffText},
      {label: 'non-object-element', accepted_differences: [diffText]},
    ];
  });

  When(prefix + 'approvals with listed differences run for each malformed or legacy entry and an approval with no visual differences runs', timing, function () {
    this.malformedResults = this.malformedCases.map(c => ({
      label: c.label,
      res: runDriver({
        action: 'validate',
        knowledge_mode: 'absent',
        accepted_differences: c.accepted_differences,
        differences: [diffText],
      }),
    }));
    this.noDiffResult = runDriver({
      action: 'validate',
      knowledge_mode: 'directory',
      differences: [],
    });
  });

  Then(prefix + 'every malformed or legacy entry is refused without crashing and names the file, difference, repair or blocking-finding guidance, missing valid decision ID, what to record, and omissions section', function () {
    for (const item of this.malformedResults) {
      assertMalformedRefused(item.res, item.label, 'a.png', diffText);
    }
  });

  Then(prefix + 'an approval with no visual differences is accepted without reading the review knowledge file', function () {
    assertApproved(this.noDiffResult, 'no-differences-lazy-read');
  });

  Given(prefix + 'an approved Intent that declares a kogen-design-reference block', function () {
    this.materialAction = 'material';
  });

  When(prefix + 'the review material is assembled', timing, function () {
    this.materialResult = runDriver({action: this.materialAction});
  });

  Then(prefix + 'the review material requires a verified accepted decision ID from the omissions section of the review knowledge file whose recorded text authorizes that visual difference on that picture', function () {
    assert.strictEqual(this.materialResult.error || '', '', `material error: ${this.materialResult.error}`);
    assertGuidance(this.materialResult.authority);
  });
}
