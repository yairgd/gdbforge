package layout

import "github.com/yairgd/termforge"

// Inferiors is the :layout name of the multi-process workspace.
const Inferiors = "inferiors"

// Inferiors takes the top third of the side column; wide's (Threads|Callstack)
// and Breakpoints share the rest evenly.
const (
	inferiorsPaneRatio   = 1.0 / 3.0
	inferiorsThreadRatio = 1.0 / 2.0
)

// BuildInferiors builds wide with an Inferiors pane on top of the side column.
func BuildInferiors(panes Panes) *termforge.TileLayout {
	tree := termforge.NewTileLayout(panes.Code)
	tree.SetEqualAlways(true)
	tree.Split(termforge.Horizontal, panes.GDB)
	tree.FocusWidget(panes.Code)
	tree.Split(termforge.Vertical, panes.Output)
	tree.FocusWidget(panes.GDB)
	tree.Split(termforge.Vertical, panes.Inferiors)
	tree.FocusWidget(panes.Inferiors)
	tree.Split(termforge.Horizontal, panes.Threads)
	tree.FocusWidget(panes.Threads)
	tree.Split(termforge.Horizontal, panes.Breakpoints)
	tree.FocusWidget(panes.Threads)
	tree.Split(termforge.Vertical, panes.Callstack)
	tree.FocusWidget(panes.GDB)
	applyInferiorsRatios(tree.Root())
	tree.SetEqualAlways(false)
	return tree
}

// The shape is fixed by BuildInferiors above, so the nodes are addressed directly.
func applyInferiorsRatios(root *termforge.Node) {
	root.Ratio = wideTopRatio
	root.First.Ratio = wideCodeRatio
	bottom := root.Second // GDB | side
	bottom.Ratio = wideGdbRatio
	side := bottom.Second // Inferiors over rest
	side.Ratio = inferiorsPaneRatio
	rest := side.Second // (Threads|Callstack) over Breakpoints
	rest.Ratio = inferiorsThreadRatio
	rest.First.Ratio = wideThreadsRatio
}
