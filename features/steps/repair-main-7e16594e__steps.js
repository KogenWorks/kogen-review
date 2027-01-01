const { Given, When, Then, After } = require("@cucumber/cucumber");
const assert = require("node:assert");
const { spawnSync } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

const quintSuffix = "/node_modules/@informalsystems/quint/dist/src/cli.js";
const replay = ["test", "-count=1", "-v", "-run", "^TestQuintReplay$", "./contract"];

function pathDirs() {
  return process.env.PATH.split(path.delimiter).filter(Boolean);
}

function goProgram() {
  const dir = pathDirs().find((d) => fs.existsSync(path.join(d, "go")));
  assert.ok(dir, "go is not on PATH");
  return path.join(dir, "go");
}

function run(go, args, dirs) {
  const env = { ...process.env, GOFLAGS: "-trimpath", PATH: dirs.join(path.delimiter) };
  delete env.KOGEN_NODE;
  delete env.KOGEN_QUINT;
  const result = spawnSync(go, args, { env, encoding: "utf8", timeout: 100000 });
  return { status: result.status, output: `${result.stdout}${result.stderr}${result.error || ""}` };
}

function quote(value) {
  return `'${value.replaceAll("'", "'\\''")}'`;
}

Given("repair-main-7e16594e: an installed Kogen on PATH whose recorded Node logs every run", { timeout: 115000 }, function () {
  const node = process.env.KOGEN_NODE;
  const quint = process.env.KOGEN_QUINT;
  assert.ok(node && quint && quint.endsWith(quintSuffix), `acceptance needs KOGEN_NODE and KOGEN_QUINT, got ${node} and ${quint}`);
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "repair-main-7e16594e-"));
  this.root = root;
  const install = path.join(root, "lib", "kogen");
  this.bin = path.join(root, "bin");
  this.log = path.join(root, "node.log");
  fs.mkdirSync(path.join(install, "bin"), { recursive: true });
  fs.mkdirSync(path.join(install, "lib"));
  fs.mkdirSync(this.bin);
  fs.writeFileSync(path.join(install, "bin", "kogen"), "#!/bin/sh\nexit 0\n", { mode: 0o755 });
  fs.symlinkSync(path.join(install, "bin", "kogen"), path.join(this.bin, "kogen"));
  fs.symlinkSync(quint.slice(0, -quintSuffix.length), path.join(install, "lib", "quint"));
  const wrapper = path.join(root, "node");
  fs.writeFileSync(wrapper, `#!/bin/sh\nprintf '%s\\n' "$*" >> ${quote(this.log)}\nexec ${quote(node)} "$@"\n`, { mode: 0o755 });
  fs.writeFileSync(path.join(install, "node-path"), `${wrapper}\n`);
  this.go = goProgram();
  const built = run(this.go, ["test", "-c", "-o", path.join(root, "contract.test"), "./contract"], pathDirs());
  assert.strictEqual(built.status, 0, `compiling ./contract for TestQuintReplay: got ${built.status}, want 0\n${built.output}`);
});

When("repair-main-7e16594e: TestQuintReplay runs without KOGEN_NODE and KOGEN_QUINT", { timeout: 115000 }, function () {
  this.result = run(this.go, replay, [this.bin, ...pathDirs()]);
});

Then("repair-main-7e16594e: TestQuintReplay passes", function () {
  const { status, output } = this.result;
  assert.ok(status === 0 && output.includes("--- PASS: TestQuintReplay"), `go ${replay.join(" ")}: got exit ${status}, want 0 with TestQuintReplay passed, not skipped or absent\n${output}`);
});

Then("repair-main-7e16594e: the installed Kogen's Node ran its Quint tool", function () {
  const log = fs.existsSync(this.log) ? fs.readFileSync(this.log, "utf8") : "";
  const tool = path.join(this.root, "lib", "kogen", "lib", "quint") + quintSuffix;
  assert.ok(log.includes(`${tool} run `), `TestQuintReplay: installed Node log: got ${JSON.stringify(log)}, want a run of ${tool}`);
});

Then("repair-main-7e16594e: TestQuintReplay fails when no kogen is on PATH either", { timeout: 115000 }, function () {
  const dirs = pathDirs().filter((d) => !fs.existsSync(path.join(d, "kogen")));
  const { status, output } = run(this.go, replay, dirs);
  assert.ok(status !== 0 && output.includes("--- FAIL: TestQuintReplay") && output.includes("KOGEN_NODE") && output.includes("KOGEN_QUINT"), `go ${replay.join(" ")} without kogen: got exit ${status}, want TestQuintReplay failed naming KOGEN_NODE and KOGEN_QUINT\n${output}`);
});

After(function () {
  if (this.root && this.root.includes("repair-main-7e16594e-")) fs.rmSync(this.root, { recursive: true, force: true });
});
