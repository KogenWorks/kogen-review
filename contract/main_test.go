package contract

import (
	"cmp"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/durable"
	"github.com/KogenAI/kogen-verification/verify"
)

// quintNode and quintTool keep the Node binary and Quint tool (KOGEN_NODE and KOGEN_QUINT, else
// the installed Kogen's) for the Quint replay driver, resolved before TestMain strips every KOGEN_*.
var quintNode, quintTool string

// TestMain isolates the process from the caller: no inherited GIT_* or KOGEN_* variable, no
// global or system Git configuration, and a HOME of its own. The reviewers read the Build's
// environment only through the fake host, and the run record's writes skip durable syncing as
// in kogen-build's own test main.
func TestMain(m *testing.M) {
	installed := installedKogenTools()
	quintNode = cmp.Or(os.Getenv("KOGEN_NODE"), installed.Node)
	quintTool = cmp.Or(os.Getenv("KOGEN_QUINT"), installed.Quint)
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "GIT_") || strings.HasPrefix(k, "KOGEN_") || k == "EMAIL" {
			os.Unsetenv(k)
		}
	}
	home, err := os.MkdirTemp("", "kogen-review-contract-home-")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	os.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	os.Setenv("GIT_TERMINAL_PROMPT", "0")
	durable.SkipSyncInTests()
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}

func installedKogenTools() verify.Tools {
	onPath, err := exec.LookPath("kogen")
	if err != nil {
		return verify.Tools{}
	}
	program, err := filepath.EvalSymlinks(onPath)
	if err != nil {
		return verify.Tools{}
	}
	return verify.ToolsFromInstall(filepath.Dir(filepath.Dir(program)))
}
