# Start the inferiors set up by demo.gdb, each in its own IO tab.
set schedule-multiple off

# Start each process and leave it stopped at main.
inferior 1
start
inferior-last
start

# Only now: from here continue resumes every process.
set schedule-multiple on
continue
