package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/sraphaz/arah-harness/internal/adapters/sqlitestore"
	"github.com/sraphaz/arah-harness/internal/core"
	"github.com/sraphaz/arah-harness/internal/envelope"
	"github.com/sraphaz/arah-harness/internal/guard"
	"github.com/sraphaz/arah-harness/internal/install"
)

func sessionGuard(root, session string) guard.Guard {
	return guard.Guard{Root: root, Session: session, Record: func(kind string, payload map[string]any) {
		store, err := sqlitestore.New(root)
		if err != nil {
			return
		}
		defer store.Close()
		_ = store.Append(core.Event{Kind: kind, SessionID: session, AgentID: "arah-guard", Payload: payload})
	}}
}

// guardStop answers the Stop hook of Claude Code. Problems of the guard itself never
// hold the agent, but the person is told: silence would look like approval.
func guardStop(roots []string, session string, continuing bool) {
	out := map[string]any{}
	var back, notices []string
	deadline := time.Now().Add(install.StopHookTimeout - 2*time.Minute)
	for _, root := range roots {
		g := sessionGuard(root, session)
		g.Main, g.Deadline = roots[0], deadline
		v, err := g.Stop(continuing)
		switch {
		case err != nil:
			notices = append(notices, "ARAH guard did not run: "+err.Error())
		case v == nil:
		case v.SendBack != "":
			back = append(back, v.SendBack)
		case v.Notice != "":
			notices = append(notices, v.Notice)
		}
	}
	if len(back) > 0 {
		out["decision"], out["reason"] = "block", strings.Join(back, "\n\n")
	}
	if len(notices) > 0 {
		out["systemMessage"] = strings.Join(notices, "\n")
	}
	if len(out) > 0 {
		_ = json.NewEncoder(os.Stdout).Encode(out)
	}
}

const guardUsage = "usage: arah guard ci -base REF [--approved] | arah guard report [-days 14]"

func runGuard(root string, args []string, jsonOut bool) int {
	sub := stripGlobalFlags(args)
	if len(sub) == 0 {
		return failEnv(jsonOut, envelope.Fail(envelope.CodeUsage, guardUsage, nil))
	}
	switch sub[0] {
	case "ci":
		base := flagValue(sub[1:], "-base", "--base", "")
		if base == "" {
			return failEnv(jsonOut, envelope.Fail(envelope.CodeUsage, guardUsage, nil))
		}
		res, err := guard.CI(root, base, boolFlag(sub, "--approved", "-approved"))
		if err != nil {
			return failEnv(jsonOut, envelope.Fail("GUARD.FAILED", err.Error(), nil))
		}
		if jsonOut {
			env := envelope.OK(res)
			if !res.Pass {
				env = envelope.Fail("GUARD.BLOCKED", strings.Join(res.Problems, "; "), map[string]any{"result": res})
			}
			_ = envelope.WriteJSON(os.Stdout, env)
		} else {
			fmt.Printf("risk: %s (%d files)\n", res.Assessment.Risk, len(res.Assessment.Files))
			for _, r := range res.Receipts {
				fmt.Printf("  check %s: exit %d  %q  %dms\n", r.ID, r.ExitCode, r.Command, r.DurationMS)
			}
			for _, n := range res.Notes {
				fmt.Printf("  note: %s\n", n)
			}
			for _, p := range res.Problems {
				fmt.Printf("  problem: %s\n", p)
			}
			if res.OutputTail != "" {
				fmt.Printf("\n%s\n", res.OutputTail)
			}
		}
		if !res.Pass {
			return 1
		}
		return 0
	case "report":
		days, err := strconv.Atoi(flagValue(sub[1:], "-days", "--days", "14"))
		if err != nil || days < 1 {
			return failEnv(jsonOut, envelope.Fail(envelope.CodeUsage, guardUsage, nil))
		}
		store, err := sqlitestore.New(root)
		if err != nil {
			return failEnv(jsonOut, envelope.Fail(envelope.CodeStore, err.Error(), nil))
		}
		defer store.Close()
		evs, err := store.ListRecent(100000)
		if err != nil {
			return failEnv(jsonOut, envelope.Fail(envelope.CodeStore, err.Error(), nil))
		}
		s := guard.Summarize(evs, time.Now().AddDate(0, 0, -days))
		if jsonOut {
			return envelope.WriteJSON(os.Stdout, envelope.OK(s))
		}
		fmt.Printf("guard since %s: %d sessions with changes, %d evaluated turns\n", s.Since, s.Sessions, s.Turns)
		fmt.Printf("  risk:     low %d · code %d · sensitive %d · protected %d\n", s.Risk["low"], s.Risk["code"], s.Risk["sensitive"], s.Risk["protected"])
		fmt.Printf("  outcome:  recorded %d · passed %d · sent back %d · needs human %d\n",
			s.Outcome[guard.OutcomeRecorded], s.Outcome[guard.OutcomePassed], s.Outcome[guard.OutcomeSentBack], s.Outcome[guard.OutcomeNeedsHuman])
		fmt.Printf("  failing checks the agent fixed after the warning: %d\n", s.Recovered)
		return 0
	}
	return failEnv(jsonOut, envelope.Fail(envelope.CodeUsage, guardUsage, nil))
}
