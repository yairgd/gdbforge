package parse

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/yairgd/gdbforge/internal/gdbforge/models"
)

var (
	groupStartRe  = regexp.MustCompile(`\{id="i(\d+)",type="process"`)
	groupThreadRe = regexp.MustCompile(`\{id="(\d+)",target-id=`)
)

// ParseThreadGroups parses "-list-thread-groups --recurse 1". The reply does not say which
// inferior is current. ok is false when raw holds no group list.
func ParseThreadGroups(raw string) ([]models.InferiorInfo, bool) {
	start := strings.LastIndex(raw, "^done,groups=[")
	if start < 0 {
		return nil, false
	}
	raw, _, _ = strings.Cut(raw[start:], "\n")
	locs := groupStartRe.FindAllStringSubmatchIndex(raw, -1)
	out := make([]models.InferiorInfo, 0, len(locs))
	for i, loc := range locs {
		end := len(raw)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		num, _ := strconv.Atoi(raw[loc[2]:loc[3]])
		group := raw[loc[0]:end]
		// Group fields precede threads=[…]; thread fields follow it.
		head, threads, _ := strings.Cut(group, "threads=[")
		inf := models.InferiorInfo{
			ID:         num,
			PID:        extractQuotedField(head, "pid"),
			Executable: unescapeMI(extractQuotedField(head, "executable")),
			ExitCode:   extractQuotedField(head, "exit-code"),
			State:      models.InferiorNotRun,
		}
		if idx := groupThreadRe.FindAllStringSubmatchIndex(threads, -1); len(idx) > 0 {
			first := threads
			if len(idx) > 1 {
				first = threads[:idx[1][0]]
			}
			inf.ThreadID = threads[idx[0][2]:idx[0][3]]

			inf.State = models.InferiorStopped
			if strings.Contains(first, `state="running"`) {
				inf.State = models.InferiorRunning
			}
			file := extractQuotedField(first, "fullname")
			if file == "" {
				file = extractQuotedField(first, "file")
			}
			inf.File = unescapeMI(file)
			inf.Func = extractQuotedField(first, "func")
			if m := lineFieldRe.FindStringSubmatch(first); len(m) >= 2 {
				inf.Line, _ = strconv.Atoi(m[1])
			}
		} else if inf.PID == "" && inf.ExitCode != "" {
			inf.State = models.InferiorExited
		}
		out = append(out, inf)
	}
	return out, true
}
