package ops

import (
	"context"
	"fmt"
	"time"

	"github.com/DSestu/NixConfig/integrator/internal/state"
)

// Note is a message the agent has to deliver to another thread.
type Note struct {
	Agent   string `json:"agent"`
	Busy    bool   `json:"busy"` // steer a busy agent; for an idle one, decide whether it still has work
	Message string `json:"message"`
}

// Sync asks the members of a topic to take in its integration branch. They do it themselves,
// so nobody edits a worktree under a running agent.
func (e *Env) Sync(ctx context.Context, id string) ([]Note, error) {
	_, r, err := e.ready(ctx, id)
	if err != nil {
		return nil, err
	}
	_, done := e.doing("sync", id, "")
	defer done()
	notes := []Note{}
	t, _ := e.topic(id)
	for _, m := range t.Members {
		a, err := e.agent(m)
		if err != nil {
			return notes, err
		}
		if done, err := ancestor(ctx, a.Worktree.Path, r.Branch, "HEAD"); err != nil {
			return notes, err
		} else if done {
			continue
		}
		notes = append(notes, Note{m, a.Busy(), fmt.Sprintf(`Message from the integrator, which merges the parallel work in this repo for the user.

Your work now shares a branch with related work: %[1]s. Please take it in, so later merges stay easy:

1. At your next good stopping point, commit your work on your own branch. A work-in-progress commit is fine: it is squashed at the end.
2. Run: git merge %[1]s
3. If there are conflicts, keep what both sides intended. If they want different behaviour, stop and ask the user.
4. Run your quick checks, then continue your task.

Stay in your own worktree, on your own branch, and do not push.`, r.Branch)})
	}
	return notes, state.EditRun(e.Dir, id, func(r *state.Run) {
		for _, n := range notes {
			r.Sync[n.Agent] = time.Now()
		}
	})
}

// Policy is what every worker is told while an integrator is active. It names no path: in a
// rehearsal, an agent that was given the main checkout's path went to work there.
func Policy(s state.Settings) string {
	quick := s.Quick
	if quick == "" {
		quick = "lint, type checks and the tests for the files you changed"
	}
	return fmt.Sprintf(`Message from the integrator, which merges the parallel work in this repo for the user.

The user's Git rules allow what follows while "integrator status" says active:
- Run only quick checks yourself: %s. The integrator runs the full test suite once on the combined work.
- Still write tests for new behaviour.
- Stay in your own worktree, and commit there on your own branch when a part is done. Do not push and do not open a PR: the integrator does that.
- Before you ever run the full suite, push or open a PR, run in your worktree: integrator status
  If it says inactive, the integrator is gone and your usual rules apply again.

Continue your task. No reply is needed.`, quick)
}
