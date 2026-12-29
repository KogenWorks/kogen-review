package main

import (
	"context"
	"fmt"
	"os"
	"slices"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

type unreliableCheck struct {
	Name      string               `json:"name"`
	Command   string               `json:"command"`
	Initial   verify.CommandResult `json:"initial"`
	Candidate verify.CommandResult `json:"candidate"`
	Base      verify.CommandResult `json:"base"`
	Reason    string               `json:"reason"`
}

type rerunOutcome struct {
	state      string
	pass       verify.Pass
	unreliable []unreliableCheck
	reruns     []unreliableCheck
}

func checkToolEnv(tools verify.Tools) map[string]string {
	env := map[string]string{}
	if tools.Node != "" {
		env["KOGEN_NODE"] = tools.Node
	}
	if tools.Quint != "" {
		env["KOGEN_QUINT"] = tools.Quint
	}
	if tools.Cucumber != "" {
		env["KOGEN_CUCUMBER"] = tools.Cucumber
	}
	if len(env) == 0 {
		return nil
	}
	return env
}

func hasNonCheckFailure(pass verify.Pass, cfg *project.Config, expected []project.Scenario, model *project.ModelSpec) bool {
	if !pass.Clean || len(pass.Moved) != 0 {
		return true
	}
	if len(pass.Setup) != len(cfg.Setup) {
		return true
	}
	for _, s := range pass.Setup {
		if s.Status != 0 {
			return true
		}
	}
	if pass.Acceptance == nil || pass.Acceptance.Status != 0 || len(pass.Acceptance.Problems) != 0 || len(pass.Acceptance.Scenarios) != len(expected) || pass.Acceptance.Passed != len(expected) {
		return true
	}
	for i, e := range expected {
		got := pass.Acceptance.Scenarios[i]
		if got.Line != e.Line || got.Name != e.Name || got.Status != "passed" {
			return true
		}
	}
	wantModel := "ok"
	if model == nil || model.None {
		wantModel = "none"
	}
	if pass.Model.State != wantModel || (wantModel == "ok" && len(pass.Model.Problems) != 0) {
		return true
	}
	checkNames := make(map[string]bool, len(cfg.Checks))
	for _, c := range cfg.Checks {
		checkNames[c.Name] = true
	}
	for _, f := range pass.Failing {
		if !checkNames[f] {
			return true
		}
	}
	return false
}

func hasFailingConfiguredCheck(pass verify.Pass, cfg *project.Config) bool {
	checkNames := make(map[string]bool, len(cfg.Checks))
	for _, c := range cfg.Checks {
		checkNames[c.Name] = true
	}
	for _, c := range pass.Checks {
		if checkNames[c.Name] && c.Status != 0 && c.Status != 127 {
			return true
		}
	}
	return false
}

func runShellCommand(ctx context.Context, s *sys.Session, name, command, dir string, env map[string]string) (verify.CommandResult, error) {
	res, err := s.RunContext(ctx, command, dir, sys.Options{
		Env:             env,
		KillGroupOnExit: true,
	})
	if err != nil {
		return verify.CommandResult{}, err
	}
	return verify.CommandResult{
		Name:    name,
		Command: command,
		Status:  res.Status,
		Output:  res.Output,
	}, nil
}

func prepareWorkTree(ctx context.Context, s *sys.Session, repo *git.Repo, rev, label string, setup []string, env map[string]string) (string, int, error) {
	dir, err := os.MkdirTemp("", "kogen-review-"+label+"-")
	if err != nil {
		return "", 0, err
	}
	if _, err := repo.Materialize(rev, dir); err != nil {
		_ = os.RemoveAll(dir)
		return "", 0, err
	}
	for i, cmd := range setup {
		name := fmt.Sprintf("setup-%d", i+1)
		res, err := runShellCommand(ctx, s, name, cmd, dir, env)
		if err != nil {
			_ = os.RemoveAll(dir)
			return "", 0, err
		}
		if res.Status != 0 {
			_ = os.RemoveAll(dir)
			return "", res.Status, fmt.Errorf("%s setup %s exited %d: %s", label, name, res.Status, res.Output)
		}
	}
	return dir, 0, nil
}

func rerunFailedChecks(ctx context.Context, s *sys.Session, repo *git.Repo, cfg *project.Config, expected []project.Scenario, model *project.ModelSpec, baseCommit, candidateTree string, tools verify.Tools, pass verify.Pass) (rerunOutcome, error) {
	out := rerunOutcome{state: "failed", pass: pass}
	if len(cfg.Checks) == 0 || hasNonCheckFailure(pass, cfg, expected, model) || !hasFailingConfiguredCheck(pass, cfg) {
		return out, nil
	}
	env := checkToolEnv(tools)

	candidateDir, candSetupStatus, err := prepareWorkTree(ctx, s, repo, candidateTree, "candidate", cfg.Setup, env)
	if err != nil {
		if candSetupStatus == 127 {
			out.state = "unavailable"
			return out, nil
		}
		return out, err
	}
	defer os.RemoveAll(candidateDir)

	baseDir := ""
	ensureBase := func() (string, int, error) {
		if baseDir != "" {
			return baseDir, 0, nil
		}
		baseTree, err := repo.Resolve(baseCommit + "^{tree}")
		if err != nil {
			return "", 0, err
		}
		d, status, err := prepareWorkTree(ctx, s, repo, baseTree, "base", cfg.Setup, env)
		if err != nil {
			return "", status, err
		}
		baseDir = d
		return baseDir, 0, nil
	}
	defer func() {
		if baseDir != "" {
			_ = os.RemoveAll(baseDir)
		}
	}()

	existing := make(map[string]verify.CommandResult, len(pass.Checks))
	for _, c := range pass.Checks {
		existing[c.Name] = c
	}

	allChecks := make([]verify.CommandResult, 0, len(cfg.Checks))
	var realFailures []string
	hasUnavailable := false
	ranNames := make(map[string]bool, len(cfg.Checks))

	for _, check := range cfg.Checks {
		ranNames[check.Name] = true
		initial, ok := existing[check.Name]
		if !ok {
			var runErr error
			initial, runErr = runShellCommand(ctx, s, check.Name, check.Run, candidateDir, env)
			if runErr != nil {
				return out, runErr
			}
		}
		allChecks = append(allChecks, initial)

		if initial.Status == 0 {
			continue
		}
		if initial.Status == 127 {
			hasUnavailable = true
			realFailures = append(realFailures, check.Name)
			continue
		}

		candResult, runErr := runShellCommand(ctx, s, check.Name, check.Run, candidateDir, env)
		if runErr != nil {
			return out, runErr
		}
		bDir, baseSetupStatus, baseErr := ensureBase()
		if baseErr != nil {
			if baseSetupStatus == 127 {
				hasUnavailable = true
				realFailures = append(realFailures, check.Name)
				continue
			}
			return out, baseErr
		}
		baseResult, runErr := runShellCommand(ctx, s, check.Name, check.Run, bDir, env)
		if runErr != nil {
			return out, runErr
		}

		entry := unreliableCheck{
			Name:      check.Name,
			Command:   check.Run,
			Initial:   initial,
			Candidate: candResult,
			Base:      baseResult,
		}
		switch {
		case candResult.Status == 127 || baseResult.Status == 127:
			entry.Reason = "unavailable"
			hasUnavailable = true
			realFailures = append(realFailures, check.Name)
		case candResult.Status == 0:
			entry.Reason = "passed_on_candidate_rerun"
			out.unreliable = append(out.unreliable, entry)
		case baseResult.Status != 0:
			entry.Reason = "failed_on_base"
			out.unreliable = append(out.unreliable, entry)
		default:
			entry.Reason = "failed_on_candidate_passed_on_base"
			realFailures = append(realFailures, check.Name)
		}
		out.reruns = append(out.reruns, entry)
	}

	out.pass.Checks = allChecks
	out.pass.NotRun = slices.DeleteFunc(slices.Clone(pass.NotRun), func(name string) bool {
		return ranNames[name]
	})
	out.pass.Speculative = slices.DeleteFunc(slices.Clone(pass.Speculative), func(c verify.CommandResult) bool {
		return ranNames[c.Name]
	})
	out.pass.Cancelled = slices.DeleteFunc(slices.Clone(pass.Cancelled), func(c verify.CommandResult) bool {
		return ranNames[c.Name]
	})
	out.pass.Failing = realFailures

	switch {
	case hasUnavailable:
		out.state = "unavailable"
		out.pass.Green = false
	case len(realFailures) > 0:
		out.state = "failed"
		out.pass.Green = false
	default:
		out.state = "passed"
		out.pass.Green = true
	}
	return out, nil
}
