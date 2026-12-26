package backend

import (
	"context"
	"fmt"
	"strconv"

	"github.com/yairgd/gdbforge/internal/gdb/parse"
	"github.com/yairgd/gdbforge/internal/gdbforge/models"
)

// ListInferiors returns GDB's inferiors with the current one marked.
func (b *GDBBackend) ListInferiors(ctx context.Context, q Querier) ([]models.InferiorInfo, bool) {
	if q == nil {
		return nil, false
	}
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
			if code := b.Input.ExitCode(items[i].ID); code != "" {
				items[i].State, items[i].ExitCode = models.InferiorExited, code
			}
		}
	}
	return items, true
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
