---
title: GDB Multi-Inferior Debugging — Several Processes in One Session
description: GDB multi-inferior debugging in the terminal — debug forked processes or several programs in one session with the gdbforge Inferiors pane.
---

# Debugging several processes (GDB inferiors)

GDB calls each process it debugs an **inferior**. One GDB session can hold several of them: the
children of a `fork()`, or separate programs you add yourself. gdbforge shows them in the
**Inferiors** pane.

This works with the GDB backend only. Under Delve and Python the pane shows "no inferiors".

## The Inferiors pane

gdbforge starts in the usual `wide` layout. Ask for the pane:

```
:layout inferiors      wide, plus Inferiors on top of the right-hand column
:b inferiors           show the list in the focused pane
:layout wide           go back
```

```
  ID  PID    Executable   State     Location
  1   14446  controller   stopped   node.c:8
> 2   14449  worker       stopped   node.c:8
  3   -      worker       not run   -
  4   -      worker       exited 3  -
```

- `>` marks GDB's current inferior. After a breakpoint it is the process that hit it.
- `j` / `k`, arrows and the wheel only move the selection.
- **Enter** or a click switches to that process: Code, Threads, Call Stack and the
  [IO tab](#program-input-and-output) follow. Nothing resumes. Clicking an IO tab does the same
  and selects the row here.
- **`r`** or a double-click restarts that process: it is killed if alive, then run again with its
  own `args`. It runs until a breakpoint, so set one first if you want it to stop. With
  `schedule-multiple on`, the other processes resume too.
- A process that has not started, or has exited, has nothing to show, so those panes are cleared.
- While the program runs, switching and restarting are refused. Press Ctrl-C first.

With the pane hidden, the list is queried only when inferiors are added, started, exited, removed
or switched, so stepping costs nothing extra without it.

## The GDB commands

| Command | What it does |
|---------|--------------|
| `info inferiors` | List inferiors; `*` marks the current one |
| `inferior N` | Switch to inferior N |
| `add-inferior -exec ./prog` | Add another program (not started) |
| `add-inferior -copies 2 -exec ./prog` | Add two more copies of one program |
| `remove-inferiors N` | Remove an inferior that is not running |
| `kill inferiors N` | Kill that process |
| `detach inferiors N` | Let that process run on without GDB |
| `file ./prog`, `set args …` | Apply to the **current** inferior |
| `set detach-on-fork off` | Keep debugging both parent and child after `fork()` |
| `set follow-fork-mode child` | Make GDB follow the child (default `parent`) |
| `set follow-exec-mode new` | Give an `exec()` its own inferior |
| `catch fork` | Stop when the program forks |
| `set schedule-multiple on` | `continue` resumes all processes, not just the current one |
| `set scheduler-locking step` | `step` / `next` run only the current thread |

gdbforge never changes these settings for you.

## Example 1: one program that forks

[`examples/multi_inferior/main.c`](https://github.com/yairgd/gdbforge/blob/main/examples/multi_inferior/main.c)
forks twice, and each child calls `exec` on its own binary, `worker_a` or `worker_b` (both built
from `node.c`). A plain `fork()` copies the program, so without the `exec` all three rows would
read `main`. By default GDB stays with `main` and the children run free. To keep them:

```bash
cd examples/multi_inferior
./build.sh
gdbforge ./main
```

```
:layout inferiors
```

Then in the GDB console:

```
set detach-on-fork off
set schedule-multiple on
break step_once
run
continue
```

Each `fork()` adds a row, and its Executable column changes from `main` to `worker_a` or
`worker_b` at the `exec`. All three programs have a `step_once`, so the one breakpoint stops
whichever process reaches it first, and all the others stop with it.

### The same with a script

[`fork.gdb`](https://github.com/yairgd/gdbforge/blob/main/examples/multi_inferior/fork.gdb) does
those steps and adds the commands you need afterwards. Build, then start gdbforge **from the
example directory**, where the script looks for `./main` and `clean.gdb`:

```bash
cd examples/multi_inferior
./build.sh
gdbforge
```

Inside gdbforge, open the pane, then go to the GDB console and load the script:

```
:layout inferiors
source fork.gdb        (in the GDB console)
```

It runs to the first `step_once`. From there, type these in the GDB console:

| Command | What it does |
|---------|--------------|
| `cont-live` | Continue. If the current process has exited, switch to a live one first |
| `rerun` | Kill every process, clean the list and start again |
| `clean-inferiors` | Kill every process and clean the list, without starting |

In the Inferiors pane, `j` / `k` move the selection and **Enter** switches Code, Threads and Call
Stack to that process. To stop while everything is running, press Ctrl-C.

Use `rerun` here rather than `r`: `r` leaves the old processes in the list.

## Example 2: a main process and one forked child

[`examples/multi_inferior/forkpty.c`](https://github.com/yairgd/gdbforge/blob/main/examples/multi_inferior/forkpty.c)
calls `forkpty()`, which creates a pseudo-terminal and forks. The child runs `ls` with that
terminal as its input and output; the main process reads the other end and prints it.

Compile it (`./build.sh` does this too) and start gdbforge. `-lutil` provides `forkpty` on
glibc older than 2.34:

```bash
cd examples/multi_inferior
gcc -g -O0 forkpty.c -o forkpty -lutil
gdbforge ./forkpty
```

```
:layout inferiors
```

In the GDB console:

```
set detach-on-fork off        keep the child under GDB
set schedule-multiple on      let both processes run
catch exec                    stop when the child becomes ls
break forkpty.c:22            the main process, after its first read
run
```

1. The first stop is the `catch exec`, in the child. The pane has two rows, and row 2's
   executable is now `ls`.
2. `continue`. The main process reaches line 22 and `ls` runs to its end, in either order.
3. If the stop is `ls` exiting, row 2 is still selected: switch to row 1 (Enter in the pane, or
   `inferior 1`) and `continue` to reach line 22.
4. The listing appears in the **IO pane** as the main process writes it. `continue` again for
   the next chunk, or `delete` the breakpoints first to run to the end.

Without `schedule-multiple on`, `run` seems to hang: the main process waits in `read()` for
output from a child that GDB is holding stopped. Press Ctrl-C.

To debug only the child, leave the two settings above alone and follow it instead:

```
set follow-fork-mode child
catch exec
run
```

GDB detaches from the main process, which keeps running and prints what `ls` sends.

## Example 3: several programs in one session

This script adds a second program. It is
[`demo.gdb`](https://github.com/yairgd/gdbforge/blob/main/examples/multi_inferior/demo.gdb):

```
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
```

[`demo-run.gdb`](https://github.com/yairgd/gdbforge/blob/main/examples/multi_inferior/demo-run.gdb)
then starts both, and only then lets them run together:

```
set schedule-multiple off

# Start each process and leave it stopped at main.
inferior 1
start
inferior-last
start

# Only now: from here continue resumes every process.
set schedule-multiple on
continue
```

Run them from the example directory:

```bash
gdbforge
```

```
:layout inferiors
source demo.gdb        (in the GDB console)
source demo-run.gdb
```

Why this order:

- The setup and the start are two scripts so that each new inferior gets its
  [IO tab](#program-input-and-output) before it runs.
- `file` and `set args` belong to the current inferior, so set them before and after switching.
- `start` leaves each process stopped at `main`.
- Turn `schedule-multiple` on **after** the processes have started. With it on earlier, starting
  one process also resumes the ones already stopped.
- If one program waits a limited time for another, start the other one first.

For three copies of one program, each with its own input:

```
add-inferior -copies 2 -exec ./prog
inferior 1
set args < input1.txt
inferior 2
set args < input2.txt
```

## Starting over

`run` (`r`) in the GDB console restarts only the **current** inferior. The other processes stay
alive, the list keeps its rows, and the next `fork()` adds another one.

[`examples/multi_inferior/clean.gdb`](https://github.com/yairgd/gdbforge/blob/main/examples/multi_inferior/clean.gdb)
adds a command that kills every process and leaves only inferior 1:

```
source clean.gdb
clean-inferiors
run
```

It removes programs added with `add-inferior` too. For such a session, source the script that
set it up again instead of typing `run`; `demo.gdb` calls `clean-inferiors` itself.

GDB never reuses an inferior number: after a cleanup the next one is 3, not 2. In a script that
may run twice, use `inferior-last` (also in `clean.gdb`) instead of `inferior 2`.

## When a process stops or exits

- gdbforge uses GDB's **all-stop** mode: a stop in one process stops them all. Non-stop mode is
  not supported.
- When one of several processes exits, the session goes on and breakpoints stay.
- GDB keeps the exited inferior selected, and `continue` then answers "The program is not being
  run". Select a live process (Enter in the pane, or `inferior N`), then continue.

## Stepping

| Settings | `step` / `next` | Note |
|----------|-----------------|------|
| `schedule-multiple off` (GDB default) | Only the current process runs, with all its threads | A `next` that waits for another process hangs until Ctrl-C |
| `schedule-multiple on` | Every process runs while you step | A breakpoint elsewhere interrupts the `next` |
| `schedule-multiple on` + `scheduler-locking step` | Only the current thread runs | `continue`, `finish` and `until` still run everything; a `next` that waits for another thread or process hangs until Ctrl-C |

## Program input and output

The **IO pane** has a tab per inferior, and a `log` tab:

```
 1 log   2 i1:main   3 i2:worker
```

- `iN` is the stdin and stdout of inferior `N`, on its own pseudo-terminal. Click a tab to see it
  and switch GDB to that inferior, as Enter does in the Inferiors pane, then type to send input.
  While a program runs, the click only changes the tab: press Ctrl-C first to switch GDB.
- `log` holds Lua `print` and gdbforge messages. `:b io` and `:b output` open the pane on it.
- The pane follows GDB's current inferior when that changes, and otherwise keeps the tab you
  picked. With the Inferiors pane hidden, it notices a change only when the inferior list is
  refreshed (add, start, exit, remove, switch), not at every breakpoint stop.
- An exited inferior keeps its tab and output. `remove-inferiors` removes the tab.
- An external terminal (`:set inferior-tty`) and the serial console apply to the `i1` tab.

A forked child keeps its parent's terminal, so its output shows in the parent's tab. See the
[limitations](#multi-inferior-io-design-decisions-and-known-limitations) for the other cases.

## Scripts and line editing

Do not put `interpreter-exec mi "…"` in a script you `source` from the console: GDB then leaves
line editing off, and Up/Down print `^[[A`. Call MI from Python instead:

```
python gdb.execute_mi("-enable-frame-filters")
```

`set editing on` repairs a session where this already happened.

## Limits

- The Breakpoints pane shows one location for a breakpoint that has several (one per process).
  `info breakpoints` lists them all.
- Up/Down in the GDB console do nothing while the program runs: GDB is not reading a command then.

## Multi-Inferior IO — Design Decisions and Known Limitations

gdbforge uses standard GDB/MI only: when it sees a new inferior, it opens a pseudo-terminal and
sends `-inferior-tty-set --thread-group iN <pts>`. A program takes its terminal when it
**starts**, so the command has to arrive first.

**Tested (GDB 18.1)** marks behavior that was observed. **Assumption** marks behavior that follows
from how GDB and Unix work but was not tried.

| Case | Behavior | Reason | Workaround | Status |
|------|----------|--------|------------|--------|
| Create, then run at once | The program may start before its terminal is set | gdbforge learns of the inferior after GDB reports it | Add the inferior, wait for its tab, then run | Assumption |
| `add-inferior` then `start` in one script or `source` | Output goes to the GDB console | GDB handles no MI command until the script ends | Two scripts: set up, then run | Tested (GDB 18.1) |
| Scripts given with `-x` or `source`; `-ex add-inferior` | As above for a script that adds and runs. Inferiors added by `-ex` get a tab at startup | Same | Start programs after the UI is up | Assumption |
| GDB Python (`gdb.execute`) | Same as a script | Same | Same | Assumption |
| `add-inferior` | Starts with no terminal set, until gdbforge sets one | GDB gives a new inferior an empty tty | None needed | Tested (GDB 18.1) |
| `clone-inferior` | Copies the source's terminal, then gdbforge replaces it | GDB copies the tty | None needed | Tested (GDB 18.1) |
| `fork()` with the child kept | Child output shows in the parent's tab; the child's tab has one line saying so | The child inherits the parent's open files | Read the parent's tab | Tested (GDB 18.1) |
| Attach | No output in the tab | A running process keeps its own terminal | Use that terminal | Assumption |
| Remote target (`gdbserver`) | No output in the tab | The program runs under the server, not under this GDB | Use the server's console | Assumption |
| Explicit redirection (`set args > out.log`) | Redirected streams do not reach the tab | The shell redirects after the terminal is set | Remove the redirection | Assumption |

Also tested with GDB 18.1: `-inferior-tty-set --thread-group` is per inferior, and works while
another inferior runs. It also **switches GDB to that inferior and stays there**, so gdbforge
switches back afterwards (`-list-features --thread-group`, then `-thread-select` if needed).
Without that, a `continue` after `add-inferior` answers "The program is not being run".

## Future Extensions / Technical Backlog

Left out to keep the first version small. Each entry says why, and where to resume.

- **PTY pool and exhaustion.** One PTY is opened per inferior, on demand. If that fails, the tab
  shows the error. A pool only matters with very many inferiors.
- **`hookpost-*` hooks.** They close the script gap, because they run inside the script. This
  works (tested, GDB 18.1), with a PTY opened in advance:

  ```
  define hookpost-add-inferior
    python gdb.execute_mi("-inferior-tty-set", "--thread-group", "i%d" % gdb.inferiors()[-1].num, "/dev/pts/N")
  end
  ```

  `hookpost-clone-inferior` is the same. Deferred because gdbforge would have to manage spare PTYs
  and keep a hook the user already defined (call it from the new one).
- **GDB Python extensions.** Optional only: GDB may be built without Python.
- **The `new_inferior` crash.** The same `execute_mi` call made from the
  `gdb.events.new_inferior` event aborts GDB 18.1: `progspace.c:247 … pspace != NULL`. Do not use
  that event for this.
- **`/proc` ownership checks.** Reading a process's open files would tell which terminal it really
  uses (attach, fork). It works on local Linux only.
- **Portability and remote.** Remote programs need their output carried by the server side.
- **Unread markers** on tabs with new output. Not needed to separate output.
- **Tab keys.** Tabs are picked with the mouse; there are no keys for them yet.
- **Tab bar overflow.** The bar is one row; tabs past the right edge are cut off.
