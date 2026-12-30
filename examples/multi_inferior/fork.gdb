# Debug main.c with all three processes under GDB. In this directory: ./build.sh,
# then gdbforge, then type in the GDB console: source fork.gdb
#
#   rerun             kill every process, clean the list and start again
#   cont-live         continue, even when the current process has exited
#   clean-inferiors   kill every process and clean the list (from clean.gdb)
#
# A forked child keeps its parent's terminal: its output shows in the parent's IO
# tab, and the child's own tab stays almost empty.
set confirm off
source clean.gdb
clean-inferiors

file ./main

# Keep the children under GDB, and let all processes run together.
set detach-on-fork off
set schedule-multiple on

break step_once

define rerun
  clean-inferiors
  run
end

# GDB leaves an exited process selected, where continue answers "not being run".
define cont-live
  python
if not gdb.selected_inferior().pid:
    live = [i for i in gdb.inferiors() if i.pid]
    if live:
        gdb.execute("inferior %d" % live[0].num)
  end
  continue
end

run
