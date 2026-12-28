# Two executables in one GDB session. In this directory: ./build.sh, then gdbforge,
# then type in the GDB console: source demo.gdb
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

# Start each process and leave it stopped at main.
inferior 1
start
inferior-last
start

# Only now: from here continue resumes every process.
set schedule-multiple on
continue
