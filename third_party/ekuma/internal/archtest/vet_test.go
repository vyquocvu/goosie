// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package archtest_test

import (
	"os/exec"
	"testing"
)

// TestCrossTargetVet runs go vet on all repository packages, including test files, for every
// representative non-host OS and architecture target.
func TestCrossTargetVet(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping cross-target go vet in short mode")
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("Go toolchain unavailable")
	}
	active := activeTarget()
	for _, bt := range representativeTargets {
		if bt == active {
			continue
		}
		t.Run(bt.String(), func(t *testing.T) {
			args := []string{"vet"}
			if validateExec {
				args = append(args, "-tags=ekumavalidate")
			}
			args = append(args, "../../...")
			cmd := exec.Command(goTool, args...)
			cmd.Env = targetEnv(bt)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("go vet failed for %s: %v\n%s", bt, err, out)
			}
		})
	}
}
