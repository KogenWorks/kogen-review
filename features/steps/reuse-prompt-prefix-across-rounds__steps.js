const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const path = require('node:path');
const { Given, When, Then } = require('@cucumber/cucumber');

const driverPackage = './features/steps/reuse-prompt-prefix-across-rounds__driver';

Given('reuse-prompt-prefix: a repository with review knowledge and two rounds of different changes', function () {
  this.reusePromptPrefix = {};
});

When('reuse-prompt-prefix: each round is reviewed', { timeout: 180000 }, function () {
  const stdout = execFileSync('go', ['run', driverPackage], {
    cwd: path.resolve(__dirname, '../..'),
    encoding: 'utf8',
    maxBuffer: 10 * 1024 * 1024,
  });
  this.reusePromptPrefix.rounds = JSON.parse(stdout);
});

function sharedAndRest(rounds) {
  const [first, second] = rounds.map((round) => round.messages);
  let shared = 0;
  while (shared < first.length && shared < second.length && first[shared] === second[shared]) {
    shared += 1;
  }
  return { shared: first.slice(0, shared).join('\n'), rest: [first.slice(shared), second.slice(shared)] };
}

Then('reuse-prompt-prefix: both rounds send byte-identical instructions and tools', function () {
  const [first, second] = this.reusePromptPrefix.rounds;
  assert.ok(first.instructions.length > 0);
  assert.equal(second.instructions, first.instructions);
  assert.equal(second.tools, first.tools);
});

Then('reuse-prompt-prefix: the messages shared by both rounds include the Intent and the review knowledge', function () {
  const { shared } = sharedAndRest(this.reusePromptPrefix.rounds);
  assert.ok(shared.includes('INTENT_SENTINEL'), `Intent is not in the shared prefix: ${shared}`);
  assert.ok(shared.includes('KNOWLEDGE_SENTINEL'), `knowledge is not in the shared prefix: ${shared}`);
});

Then("reuse-prompt-prefix: each round's diff and check findings come after the shared messages", function () {
  const { shared, rest } = sharedAndRest(this.reusePromptPrefix.rounds);
  rest.forEach((messages, index) => {
    const round = index + 1;
    for (const perRound of [`ROUND_${round}_CHANGE`, `ROUND_${round}_FINDING`]) {
      assert.ok(messages.join('\n').includes(perRound), `${perRound} is missing after the shared prefix`);
      assert.ok(!shared.includes(perRound), `${perRound} is in the shared prefix`);
    }
  });
});

Then('reuse-prompt-prefix: the first round reports approve with no findings', function () {
  const [first] = this.reusePromptPrefix.rounds;
  assert.equal(first.error, '');
  assert.equal(first.verdict, 'approve');
  assert.deepEqual(first.findings, []);
});

Then('reuse-prompt-prefix: the second round stops as blocked with its blocking finding as submitted', function () {
  const [, second] = this.reusePromptPrefix.rounds;
  assert.equal(second.error, 'candidate/review_blocked');
  assert.equal(second.verdict, 'changes');
  assert.deepEqual(second.findings, [
    { path: 'app.txt', line: 1, severity: 'blocking', message: 'the concrete defect' },
  ]);
});
