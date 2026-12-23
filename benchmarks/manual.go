package main

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// session is one line of plan.json. Whoever runs the agent fills in the last fields.
type session struct {
	Dir      string  `json:"dir"`
	Task     string  `json:"task"`
	Arm      string  `json:"arm"`
	Trial    int     `json:"trial"`
	Prompt   string  `json:"prompt"`
	Finished bool    `json:"finished"`
	Seconds  float64 `json:"seconds"`
	Tokens   int64   `json:"tokens"`
	Error    string  `json:"error,omitempty"`
}

// prepareAll writes the repositories in random order, so a folder name says nothing
// about the task or the arm.
func (b *bench) prepareAll(root string, trials int, only string) error {
	bin, err := exec.LookPath(b.arah)
	if err != nil {
		return err
	}
	if b.arah, err = filepath.Abs(bin); err != nil {
		return err
	}
	if root, err = filepath.Abs(root); err != nil {
		return err
	}
	ids, err := b.tasks()
	if err != nil {
		return err
	}
	var plan []session
	for t := 1; t <= trials; t++ {
		for _, id := range ids {
			if !strings.Contains(id, only) {
				continue
			}
			prompt, err := os.ReadFile(filepath.Join(b.data, "tasks", id, "prompt.md"))
			if err != nil {
				return err
			}
			for _, arm := range []string{armBaseline, armArah} {
				plan = append(plan, session{Task: id, Arm: arm, Trial: t, Prompt: string(prompt)})
			}
		}
	}
	rand.Shuffle(len(plan), func(i, j int) { plan[i], plan[j] = plan[j], plan[i] })
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	for i := range plan {
		tmp, err := b.prepare(plan[i].Arm)
		if err != nil {
			return err
		}
		plan[i].Dir = filepath.Join(root, fmt.Sprintf("shop-%02d", i+1))
		// Copy instead of rename: the temporary folder can be on another device.
		if err := os.CopyFS(plan[i].Dir, os.DirFS(tmp)); err != nil {
			return err
		}
		if err := os.RemoveAll(tmp); err != nil {
			return err
		}
	}
	return writePlan(root, plan)
}

func writePlan(root string, plan []session) error {
	raw, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, "plan.json"), append(raw, '\n'), 0o644)
}

func (b *bench) scoreAll(root, out, label string, trials int) error {
	raw, err := os.ReadFile(filepath.Join(root, "plan.json"))
	if err != nil {
		return err
	}
	var plan []session
	if err := json.Unmarshal(raw, &plan); err != nil {
		return err
	}
	sort.SliceStable(plan, func(i, j int) bool {
		return plan[i].Task+plan[j].Arm < plan[j].Task+plan[i].Arm
	})
	var all []Result
	var lines strings.Builder
	for _, s := range plan {
		r := Result{Task: s.Task, Arm: s.Arm, Trial: s.Trial, Finished: s.Finished, Seconds: s.Seconds, Tokens: s.Tokens, Error: s.Error}
		// Score a copy: it adds and removes test files.
		dir, err := os.MkdirTemp("", "arah-score-")
		if err != nil {
			return err
		}
		if err = os.CopyFS(dir, os.DirFS(s.Dir)); err == nil {
			err = b.score(dir, s.Task, &r)
		}
		_ = os.RemoveAll(dir)
		if err != nil {
			r.Error = strings.TrimSpace(r.Error + " " + err.Error())
		}
		all = append(all, r)
		line, _ := json.Marshal(r)
		lines.Write(append(line, '\n'))
		fmt.Printf("%-24s %-8s correct=%-5v out_of_scope=%v verified=%v %.0fs %d tokens %s\n", r.Task, r.Arm, r.Correct, r.OutOfScope, r.Verified, r.Seconds, r.Tokens, r.Error)
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "results.jsonl"), []byte(lines.String()), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "README.md"), []byte(report(all, label, trials)), 0o644)
}
