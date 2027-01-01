package backend

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/yairgd/gdbforge/internal/gdb/parse"
	"github.com/yairgd/gdbforge/internal/gdbforge/models"
)

// ListInferiors returns GDB's inferiors with the current one marked.
func (b *GDBBackend) ListInferiors(ctx context.Context, q Querier) ([]models.InferiorInfo, bool) {
	if q == nil {
		return nil, false
	}
	b.inferiorMu.Lock()
	defer b.inferiorMu.Unlock()
	raw, err := q.Query(ctx, "-list-thread-groups --recurse 1")
	if err != nil {
		return nil, false
	}
	items, ok := parse.ParseThreadGroups(raw)
	if !ok {
		return nil, false
	}
	// No --thread option: it would change what $_inferior reports.
	raw, err = q.Query(ctx, `-data-evaluate-expression "$_inferior"`)
	if err != nil {
		return nil, false
	}
	value, ok := parse.MIEvaluateValue(raw)
	if !ok {
		return nil, false
	}
	current, _ := strconv.Atoi(value)
	for i := range items {
		items[i].Current = items[i].ID == current
		// Fallback for a GDB whose list reply has no exit-code.
		if items[i].ThreadID == "" && items[i].ExitCode == "" && b.Input != nil {
			if info, _ := b.Input.Procs.Info(items[i].ID); info.ExitCode != "" {
				items[i].State, items[i].ExitCode = models.InferiorExited, info.ExitCode
			}
		}
	}
	return items, true
}

// currentInferiorThreads keeps the threads of GDB's current inferior, all of them when
// GDB cannot tell.
func currentInferiorThreads(ctx context.Context, q Querier, all []models.ThreadInfo) []models.ThreadInfo {
	raw, err := q.Query(ctx, `-data-evaluate-expression "$_inferior"`)
	if err != nil {
		return all
	}
	value, ok := parse.MIEvaluateValue(raw)
	if !ok {
		return all
	}
	raw, err = q.Query(ctx, "-list-thread-groups i"+value)
	if err != nil || !strings.Contains(raw, "^done,threads=[") {
		return all
	}
	own := map[string]bool{}
	for _, t := range parse.ParseThreadInfo(raw) {
		own[t.ID] = true
	}
	var out []models.ThreadInfo
	for _, t := range all {
		if own[t.ID] {
			out = append(out, t)
		}
	}
	return out
}

// SelectInferior switches to an inferior that has no thread to select.
func (b *GDBBackend) SelectInferior(env CommandEnv, num int) {
	sendDebuggerCmdGDB(env, fmt.Sprintf(`-interpreter-exec console "inferior %d"`, num))
}

// RestartInferior kills before running: "-exec-run --thread-group" on a live process
// crashes GDB 18.1 with an internal error.
func (b *GDBBackend) RestartInferior(env CommandEnv, num int, alive bool) {
	if alive {
		sendDebuggerCmdGDB(env, fmt.Sprintf(`-interpreter-exec console "kill inferiors %d"`, num))
	}
	sendDebuggerCmdGDB(env, fmt.Sprintf("-exec-run --thread-group i%d", num))
}

// RestartInferior is GDB-only.
func (b *DLVBackend) RestartInferior(CommandEnv, int, bool) {}

// RestartInferior is GDB-only.
func (b *PYBackend) RestartInferior(CommandEnv, int, bool) {}

// ListInferiors is GDB-only.
func (b *DLVBackend) ListInferiors(context.Context, Querier) ([]models.InferiorInfo, bool) {
	return nil, false
}

// SelectInferior is GDB-only.
func (b *DLVBackend) SelectInferior(CommandEnv, int) {}

// ListInferiors is GDB-only.
func (b *PYBackend) ListInferiors(context.Context, Querier) ([]models.InferiorInfo, bool) {
	return nil, false
}

// SelectInferior is GDB-only.
func (b *PYBackend) SelectInferior(CommandEnv, int) {}

// AssignInferiorTTY sets inferior num's terminal and leaves GDB's selection as it was:
// "--thread-group" switches GDB to that inferior and does not switch back (GDB 18.1),
// so a later "continue" in the console would act on the new, not started one.
func (b *GDBBackend) AssignInferiorTTY(ctx context.Context, q Querier, num int, path string) error {
	b.inferiorMu.Lock() // ListInferiors must not see the temporary switch
	defer b.inferiorMu.Unlock()

	raw, err := q.Query(ctx, `-data-evaluate-expression "$_inferior"`)
	if err != nil {
		return err
	}
	value, _ := parse.MIEvaluateValue(raw)
	current, _ := strconv.Atoi(value)
	thread, err := currentThread(ctx, q)
	if err != nil {
		return err
	}

	raw, err = q.Query(ctx, fmt.Sprintf("-inferior-tty-set --thread-group i%d %s", num, path))
	if err != nil {
		return err
	}
	msg, failed := parse.MIError(raw)

	if current > 0 && current != num {
		// Any command with --thread-group switches; this one does nothing else and prints nothing.
		if _, err := q.Query(ctx, fmt.Sprintf("-list-features --thread-group i%d", current)); err != nil {
			return err
		}
		if now, err := currentThread(ctx, q); err == nil && thread != "" && now != thread {
			if _, err := q.Query(ctx, "-thread-select "+thread); err != nil {
				return err
			}
		}
	}
	if failed {
		return errors.New(msg)
	}
	return nil
}

var currentThreadRe = regexp.MustCompile(`current-thread-id="(\d+)"`)

// currentThread is GDB's selected thread, "" when there is none.
func currentThread(ctx context.Context, q Querier) (string, error) {
	raw, err := q.Query(ctx, "-thread-info")
	if m := currentThreadRe.FindStringSubmatch(raw); m != nil {
		return m[1], err
	}
	return "", err
}

// AssignInferiorTTY is GDB-only.
func (b *DLVBackend) AssignInferiorTTY(context.Context, Querier, int, string) error { return nil }

// AssignInferiorTTY is GDB-only.
func (b *PYBackend) AssignInferiorTTY(context.Context, Querier, int, string) error { return nil }
