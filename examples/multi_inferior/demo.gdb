# Two executables in one GDB session. In this directory: ./build.sh, then gdbforge,
# then type in the GDB console:
#
#   source demo.gdb        set up the inferiors
#   source demo-run.gdb    start them
#
# Two scripts, because GDB reads nothing from gdbforge while a script runs: an
# inferior started by the script that added it has no IO tab yet, and its output
# goes to the GDB console.
set confirm off

# Sourcing this again restarts from a clean list.
source clean.gdb
clean-inferiors

file ./worker
set args w1

add-inferior -exec ./controller
inferior-last
set args ctl

# Both programs have step_once, so this breakpoint gets a location in each.
break step_once
