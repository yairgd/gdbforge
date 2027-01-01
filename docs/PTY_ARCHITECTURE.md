---
description: How gdbforge connects GDB, Delve, inferior processes, internal IO panes, external terminals, and headless targets through PTYs.
---

# PTY architecture — how the pieces talk

High-level view of **who holds which PTY end** (master vs slave), how the **GDB console** and the **under-debug program** get separate terminals, how **Delve** differs (PTY vs TCP), and how **`:b io`** / **external terminals** plug in.

For MI protocol, MCP, and backend details see [DEBUGGER_INTEGRATION.md](DEBUGGER_INTEGRATION.md). For user recipes see [USER_GUIDE.md](USER_GUIDE.md) and [lua/README.md](https://github.com/yairgd/gdbforge/blob/main/lua/README.md).

---

## Why two channels?

A debugger session needs **two independent byte streams**:

| Channel | What travels | UI surface |
|---------|--------------|------------|
| **Debugger console** | GDB MI / Delve CLI, prompts, replies | `:b gdb` (`GDBWidget`) |
| **Inferior stdio** | The program’s stdin / stdout / stderr | `:b io` **or** an external terminal |

Mixing them on one PTY (classic “everything in the GDB TTY”) fights TUIs and makes Ctrl-C ambiguous. gdbforge therefore uses **separate PTYs** for local sessions — **3 for GDB** (CLI + MI + inferior), **2 for Delve** — and TCP for preferred Go/Delve TUI bring-up.

---

## PTY vocabulary (master / slave)

A Linux PTY is a **pair**:

```text
                    ┌─────────────────┐
  Application  ←──► │  MASTER (/dev/ptmx side)  │  ← held by gdbforge or a terminal emulator
                    └────────┬────────┘
                             │ kernel couples bytes both ways
                    ┌────────▼────────┐
  Child process ←──► │  SLAVE  (/dev/pts/N)      │  ← GDB, Delve, or the inferior “sees” a tty
                    └─────────────────┘
```

| Role | Typical holder in gdbforge | Meaning |
|------|----------------------------|---------|
| **Master** | `*ptyx.TTY` (or the external emulator) | Read “what the slave wrote”; write “what the slave should read as keyboard” |
| **Slave** | Debugger process or inferior | Looks like a real terminal (`isatty`, line discipline, window size) |

**Rule of thumb:** whoever should see the other side’s keystrokes/output holds the **master**. The process that believes it has a terminal opens (or is given) the **slave**.

---

## Big picture — components

```mermaid
flowchart TB
  subgraph UI["UI panes"]
    GDBW[":b gdb · GDBWidget"]
    IOW[":b io · OutputWidget"]
  end

  subgraph App["DebuggerApp bridges"]
    BridgeG["gdb_console.go"]
    BridgeI["io_console.go"]
    InfCtl["inferior_tty.go"]
  end

  subgraph Ptyx["termforge/ptyx · *TTY"]
    CLI["CLI · GDB/dlv console"]
    MI["MI · GDB backend only"]
    T["TTY · inferior MASTER"]
  end

  subgraph Backends["Backends"]
    GC["gdb.GDBClient · 3 PTY"]
    DC["dlv.Client · 2 PTY"]
  end

  subgraph Ext["Outside gdbforge"]
    Term["GDBFORGE_TERMINAL"]
    Hold["hold pts · gdbforge --hold-inferior-tty"]
    Headless["dlv --headless --listen"]
    Serial["serialmux · UART"]
  end

  GDBW --> BridgeG
  BridgeG --> WireG["WireCLI"]
  WireG --> CLI
  IOW --> BridgeI
  BridgeI --> WireI["WireInferior"]
  WireI --> T
  GC --> CLI
  GC --> MI
  GC --> T
  DC --> CLI
  DC --> T
  Serial --> WireI
  InfCtl --> Term
  Term --> Hold
  InfCtl --> Headless
  InfCtl -->|"-inferior-tty-set / --tty / dlv connect"| GC
  InfCtl --> DC
```

| Piece | Package / file | Holds |
|-------|----------------|-------|
| GDB CLI PTY | `*ptyx.TTY` (`Start`) | Master #1 — user console in `:b gdb` |
| GDB MI PTY | `*ptyx.TTY` (`Open`) | Master #2 — `ptyx.Session`, MI parser |
| Delve CLI PTY | `*ptyx.TTY` (`Start`) | Master — dlv console + parser |
| Inferior PTY (internal) | `*ptyx.TTY` (`Open`) | Master for program stdio |
| GDB attach | `-inferior-tty-set` via MI PTY | Tells GDB which **slave** the program should use |
| Delve attach | `dlv exec --tty /dev/pts/N` | Same idea, only at **spawn** |
| `:b gdb` bridge | `WireCLI` → `CompositeTerminal` | CLI PTY bytes + keys |
| `:b io` bridge | `WireInferior` → `CompositeTerminal` | Inferior PTY bytes + keys |
| Serial console | `serialmux.TermTTY()` → IO pane | UART console leg as `*ptyx.TTY` |
| External / headless | `internal/app/inferior_tty.go` | Opens real terminals; rewires or restarts |

---

## Mode A — GDB with internal IO (default)

**Three** PTY pairs for GDB. gdbforge holds **all masters**.

```text
  User types in :b gdb                    User types in :b io
         │                                       │
         ▼                                       ▼
  ┌──────────────────┐                  ┌──────────────────┐
  │ *ptyx.TTY        │                  │ *ptyx.TTY        │
  │ MASTER #1 CLI    │                  │ MASTER #3 inf    │
  └────────┬─────────┘                  └────────┬─────────┘
           │                                     │
           ▼                                     ▼
  ┌──────────────────┐   new-ui mi2    ┌──────────────────┐
  │ SLAVE #1 gdb     │ ──────────────► │ MASTER #2 MI     │
  │ console          │                 │ (backend Session)│
  └────────┬─────────┘                 └────────┬─────────┘
           │                                     │
           │              -inferior-tty-set      ▼
           │                 via MI      ┌──────────────────┐
           └──────────────────────────► │ SLAVE #3 /pts/N  │
                                         └────────┬─────────┘
                                                  ▼
                                           under-debug app
```

```mermaid
flowchart LR
  subgraph PTY1["PTY #1 · CLI"]
    M1["MASTER · WireCLI"]
    S1["SLAVE · gdb console"]
    M1 <--> S1
  end

  subgraph PTY2["PTY #2 · MI"]
    M2["MASTER · Session/Subscribe"]
    S2["SLAVE · gdb MI"]
    M2 <--> S2
  end

  subgraph PTY3["PTY #3 · inferior"]
    M3["MASTER · WireInferior"]
    S3["SLAVE · /dev/pts/N"]
    M3 <--> S3
  end

  UI1[":b gdb"] <--> M1
  UI2[":b io"] <--> M3
  S1 --- GDB["gdb process"]
  S2 --- GDB
  GDB -.->|"-inferior-tty-set"| S3
  Prog["inferior"] --- S3
  S1 -.->|"new-ui mi2"| S2
```

### Who talks to whom

| From → To | Path |
|-----------|------|
| You → GDB console | `:b gdb` → `WireTTYInput` → **CLI master #1** → gdb readline |
| GDB console → you | gdb → CLI slave → **WireTTY** → xterm → GDB pane |
| App/MCP → GDB MI | `Send` on **MI master #2** |
| MI → app state | **MI master #2** → Subscribe → `GdbInputState` |
| You → program | `:b io` → **inferior master #3** → program stdin |
| Program → you | stdout → **inferior master #3** → `WireTTY` → IO pane |
| GDB → program tty | `-inferior-tty-set` on MI PTY (one-time attach) |

There is **no** MI command that feeds program stdin. Stdin is always via the inferior PTY master (`:b io`) or an external terminal’s master.

`ptyx.TTY` keeps the slave FD open so `/dev/pts/N` remains valid while gdbforge holds the master.

### Three channels working together (and why `new-ui` needs extra setup)

After `new-ui mi2`, GDB runs **two UIs inside one process**:

| UI | PTY | GDB role | Typical prompt |
|----|-----|----------|----------------|
| **CLI UI** | PTY #1 | User-facing console (readline, `make`, typed `continue`) | `(gdb)` — idle while the target runs |
| **MI UI** | PTY #2 | Machine interface — `Send` / `Subscribe`, breakpoint toggles, MCP | `(gdb)` — owns execution while the target runs |
| **Inferior** | PTY #3 | Program stdin/stdout/stderr | *(no GDB prompt)* |

**Bootstrap order** (`internal/gdb/gdb_client.go`):

1. Start GDB on **CLI PTY #1** (console mode — no `--interpreter=mi2`).
2. `new-ui mi2 <MI slave path>` on the CLI — GDB attaches the MI UI to **PTY #2**.
3. **`-gdb-set mi-async on`** on the **MI PTY** (`const miAsyncOn = "-gdb-set mi-async on"`).
4. `-inferior-tty-set <inferior slave>` on the **MI PTY** — routes program I/O to **PTY #3**.

#### Why `mi-async on` is required

With **`mi-async off`** (GDB default), while the target runs GDB **stops reading PTY #2**. Commands written to the MI master — `-exec-interrupt`, `break`, `clear` — sit unread until the target stops on its own. Before `new-ui`, a `\x03` on the controlling MI pty reached GDB as SIGINT; after the split, the MI pty has no foreground process group and that path is gone.

#### How interrupts move

| Action | Channel | Mechanism |
|--------|---------|-----------|
| **Space / toggle BP while running** | MI #2 | `-exec-interrupt` (`gdb.MIExecInterrupt`), then `break`/`clear`, then optional `continue` via `gdb.SendCmd` |
| **Frame / thread select while running** | MI #2 | `-exec-interrupt`, then MI command — no auto-`continue` |
| **UI Ctrl-C while target runs** | MI #2 | `GDBClient.Interrupt()` → `-exec-interrupt` |
| **UI Ctrl-C at idle `(gdb)`** | CLI #1 | `GDBClient.InterruptIdle()` → terminal `^C` (`Quit`) |
| **Delve** | CLI pty | inline `\x03` (`SendOpts{}`) |

GDB backend wiring: `sendDebuggerCmdGDB` in `internal/gdbforge/backend/command.go` passes `InterruptCmd: gdb.MIExecInterrupt` to `SendCmd`. Delve uses `SendDebuggerCmd` with empty opts.

Why not `\x03` on MI or SIGINT on CLI? `\x03` on the MI pty is swallowed; SIGINT on the CLI pty hits the idle CLI UI and prints `Quit` while the target keeps running.

See also [DEBUGGER_INTEGRATION.md — Breakpoints while running](DEBUGGER_INTEGRATION.md#breakpoints-while-the-inferior-is-running).

---

## Mode B — GDB with an external terminal

Same **debugger** PTY #1. Inferior stdio moves to a **real terminal emulator**. gdbforge does **not** hold that PTY’s master.

```text
  :b gdb  ←→  MASTER #1  ←→  gdb (unchanged)

  External terminal emulator
    └── MASTER (emulator owns keyboard/display)
          └── SLAVE /dev/pts/N  ←── window held open by: gdbforge --hold-inferior-tty
                                    (releases the pts with TIOCNOTTY so the
                                     inferior can make it its controlling tty)
                                    ▲
                                    │  GDB: -inferior-tty-set /dev/pts/N  (live, no restart)
                                    │
                               under-debug app
```

```mermaid
flowchart TB
  GDBW[":b gdb"] <--> M1["*ptyx.TTY CLI MASTER"]
  M1 <--> GDB["gdb SLAVE"]

  Term["mate-terminal / kitty / …"]
  Term --- Mext["MASTER · held by emulator"]
  Mext <--> Sext["SLAVE /dev/pts/N"]
  Hold["gdbforge --hold-inferior-tty · ctty released"] --- Sext
  GDB -.->|"-inferior-tty-set"| Sext
  Prog["inferior"] --- Sext

  IOW[":b io"] -.->|"note only · unwired"| X[ ]
```

### How the external pts is created

1. `OpenExternalTTY` / `:set inferior-tty` / Lua `open_external_tty`
2. Spawn `GDBFORGE_TERMINAL` (e.g. `mate-terminal`) running `sh -c 'exec gdbforge --hold-inferior-tty <path-file> <pid-file>'`
3. The hold helper (`internal/ttyhold/hold.go`) **releases the pts from its own session** (`TIOCNOTTY`), then writes `/dev/pts/N` and its pid to the temp files and sleeps until gdbforge signals it
4. Read `/dev/pts/N` from the temp file
5. GDB: live `-inferior-tty-set` pointing at that path; close internal `ptyx.TTY`
6. Unwire `:b io` (shows a note — type in the other window)

**Why the release matters.** GDB’s inferior calls `TIOCSCTTY` on the `-inferior-tty-set` path (`new_tty()` in GDB’s `fork-inferior.c`). That ioctl fails with `EPERM` while the pts is still the controlling terminal of the process the emulator started, so the program ends up with **no controlling terminal at all**:

```text
warning: GDB: Failed to set controlling terminal: Operation not permitted
… and in the program:  open /dev/tty: no such device or address   (ENXIO)
```

That breaks everything that wants a real tty rather than just tty-ish fds — Go TUIs (tcell, bubbletea), curses, `getpass`. The helper must be the emulator’s **direct child** (hence `exec` in the shell command): the kernel only detaches the terminal from the session when `TIOCNOTTY` comes from the session leader. When it cannot (helper not the session leader, ioctl refused), it prints a one-line note in the window and the old no-ctty behaviour applies.

**Do not** keep an internal master subscribed **and** point `-inferior-tty-set` at an external slave. Closing the external window does not auto-rewire — use `:set inferior-tty internal`.

---

## Mode C — Delve with internal / external `--tty`

Delve’s CLI rides **one `*ptyx.TTY`** (`Start`). The inferior is attached with a **spawn flag**, not a live MI switch:

```bash
dlv exec --tty /dev/pts/N -- ./prog [args…]
```

| | GDB | Delve |
|--|-----|-------|
| Attach inferior tty | `-inferior-tty-set` **anytime** | `--tty` **only when starting** `dlv exec` |
| Change mid-session | live MI | **restart** Delve with a new `--tty` (app layer) |
| Console | `*ptyx.TTY` → `WireCLI` → `(gdb)` readline | `*ptyx.TTY` → `WireCLI` → `(dlv)` CLI |

```mermaid
flowchart LR
  GDBW[":b gdb"] <--> M1["*ptyx.TTY · dlv CLI"]
  M1 <--> DLV["dlv exec"]
  DLV -->|"--tty at spawn"| S2["SLAVE /dev/pts/N"]
  IOW[":b io or external"] <--> M2["master of that pts"]
  M2 <--> S2
  Prog["Go program"] --- S2
```

Internal default: gdbforge’s `ptyx.TTY` master + Delve `--tty` slave path.  
External: hold-open pts like Mode B, then **restart** `dlv exec --tty …`.

---

## Mode D — Delve headless + TCP (preferred Go TUI)

For Go TUIs, mid-session `--tty` restart is awkward. Preferred flow (`:lua dlv_ext_port` / `dlv_port`):

1. Open a **real terminal** running **headless** Delve:  
   `dlv exec --headless --listen=127.0.0.1:PORT -- ./prog …`  
   The program inherits **that terminal’s** stdio (emulator master ↔ pts slave).
2. Tear down the local `dlv exec` session.
3. Start a new local client: `dlv connect 127.0.0.1:PORT` on a fresh **`*ptyx.TTY`** (debugger console only).
4. Mark IO external — `:b io` is a note; type in the headless window.

```mermaid
sequenceDiagram
  participant UI as gdbforge UI
  participant Conn as *ptyx.TTY · dlv connect
  participant TCP as TCP :PORT
  participant HDLV as headless dlv in external terminal
  participant Prog as Go program

  UI->>HDLV: spawn_terminal / spawn_dlv_headless
  Note over HDLV,Prog: Program stdio = that terminal PTY
  UI->>Conn: dlv connect addr
  Conn->>TCP: CLI / API
  TCP->>HDLV: headless server
  HDLV->>Prog: debug control
  Note over UI,Prog: No local inferior PTY master in gdbforge
```

```text
  External terminal
    MASTER (emulator) ←→ SLAVE
         │
         ├── headless dlv  (listens on TCP)
         └── Go program stdio (same tty)

  gdbforge
    :b gdb  ←→  *ptyx.TTY MASTER  ←→  `dlv connect` SLAVE
                      │
                      └── TCP ──► headless dlv
```

So: **control plane = TCP** (plus a local PTY only for the connect CLI); **stdio plane = the external terminal’s PTY**.

---

## Mode E — Python (debugpy)

Two PTYs, like Delve, but the console is gdbforge's own REPL and machine control is DAP over TCP:

| Channel | Role | UI |
|---------|------|-----|
| Console `*ptyx.TTY` | `(py)` REPL goroutine on the slave side (line editing, history) | `:b gdb` via `WireCLI` |
| Inferior `*ptyx.TTY` | `python -m debugpy …` stdin/stdout/stderr, fixed at spawn | `:b io` via `WireInferior` |
| DAP (TCP, loopback) | Breakpoints, stepping, stack, threads, evaluate | no widget |

`restart` respawns python on the same two PTYs. See [DEBUGGER_INTEGRATION.md](DEBUGGER_INTEGRATION.md#python-backend-peer-of-gdb-and-delve).

---

## How `:b io` connects

The IO pane is `InferiorTabsWidget`: a `log` tab and one `OutputWidget` per inferior. Inferior 1
uses the PTY opened with the GDB session; `inferiorIOCtl` opens one more for each further GDB
inferior and sends `-inferior-tty-set --thread-group iN`. Every inferior PTY belongs to the
debugger client's `models.Session`, next to what the debugger reported about that process;
`inferiorIOCtl` keeps only the widgets and detaches one before its PTY closes. Behavior and limits:
[MULTI_PROCESS.md](MULTI_PROCESS.md#multi-inferior-io-design-decisions-and-known-limitations).

Each terminal is wired the same way:

| Fact | Detail |
|------|--------|
| Widget | `OutputWidget` — does **not** own `*ptyx.TTY` |
| Wiring | `internal/app/io_console.go` — `wireInferiorIO` / `unwireInferiorIO` |
| Read path | Inferior master → `WireTTY` → `CompositeTerminal` (xterm paint) |
| Write path | Enter → `TTY.Send`; Ctrl-C → `^C` on **inferior** master (not the debugger PTY) |
| External / headless | Unwired; note text only |

It is a **line console** (ANSI, newlines) — not a full VT. Curses / alternate-screen apps need Mode B or D.

---

## How `:b gdb` connects

| Fact | Detail |
|------|--------|
| Widget | `GDBWidget` / console pane |
| Wiring | `internal/app/gdb_console.go` |
| Backend | `gdb.GDBClient` (MI `*ptyx.TTY`) or `dlv.Client` over CLI `*ptyx.TTY` |
| Read path | Debugger master → parser (`GdbInputState` / `dlv.InputState`) → paint |
| Write path | Enter → `Send(cmd)`; Tab completion / queries also use this PTY (with write lock) |

Ctrl-C while the inferior is **running** typically interrupts via the **debugger** path (GDB/Delve signal / `^C` on the debugger PTY), which is separate from typing `^C` into `:b io`.

---

## Side-by-side summary

| Scenario | Debugger master | Inferior stdio master | How inferior attaches |
|----------|-----------------|----------------------|------------------------|
| GDB + `:b io` | CLI + MI + inferior `*ptyx.TTY` | `-inferior-tty-set` via MI |
| GDB + external tty | CLI + MI `*ptyx.TTY` | Terminal emulator | `-inferior-tty-set` (live) |
| Delve + `:b io` | CLI `*ptyx.TTY` | internal inferior `*ptyx.TTY` | `dlv exec --tty` at spawn |
| Delve + external tty | CLI `*ptyx.TTY` | Terminal emulator | restart with `--tty` |
| Delve + `dlv_ext_port` | CLI `*ptyx.TTY` (`dlv connect`) | Terminal emulator (headless window) | inherit tty; control via **TCP** |
| Serial kgdb | `serialmux.TermTTY()` | IO pane `WireInferior` | UART ↔ console leg |

---

## Serial UART vs Unix PTY (why both?)

kgdb on a **shared UART** uses two different device types:

| Layer | Opens | Example | Role |
|-------|--------|---------|------|
| **Serial library** | `devport.Open` → `go.bug.st/serial` | `/dev/ttyUSB0` | Physical wire to the board |
| **Unix PTY** | `ptyx.Open` → `pty.Open` | `/dev/pts/N` | In-process virtual tty (not on the wire) |

The serial library talks to **hardware**. PTY pairs are **software pipes** that look like ttys to GDB and to `WireTTY`.

```text
Board UART  ←—— serial library ——→  serialmux  ←—— PTY master ——→  IO pane (WireTTY)
                                              ←—— PTY master ——→  GDB (opens PTY slave)
```

**Why PTY is still needed:**

1. **GDB** expects a device path (`target remote /dev/pts/N`) — not a Go serial handle.
2. **IO pane** reuses the same `CompositeTerminal` + `WireTTY` path as local inferior I/O.
3. **One UART, two logical channels** — console vs gdb RSP — routed by `serialmux` owner (`terminal` vs `debugger`).

UART settings (baud, 8N1) are set in `devport.Open`. `configurePTYRaw` in `serialmux` only puts the **PTY master** in raw mode for byte-accurate bridging.

See [KERNEL_KGDB.md](KERNEL_KGDB.md) for bring-up scripts and `:serial-switch`.

---

## `:b io` flood vs `:set inferior-tty`

Internal IO (`*ptyx.TTY` → `WireTTY` → `CompositeTerminal`) shares the **same event loop** that paints panes and handles keys. gdbforge applies backpressure via xterm scrollback and coalesced `WireTTY` refresh; a `printf` storm may lag behind mate-terminal/kitty but should not hard-freeze the app. Ctrl-C on the IO pane goes to the inferior PTY master.

**Prefer `:set inferior-tty` when you need:**

- Smooth scrolling under high-rate stdout
- A real VT (curses / alternate screen / full-screen TUI)
- Program I/O isolated from debugger chrome redraw

Bare `:set inferior-tty` opens `GDBFORGE_TERMINAL` and points GDB at that pts (`-inferior-tty-set`, live). `:set inferior-tty internal` restores `:b io`. Details: [USER_GUIDE.md](USER_GUIDE.md#why-set-inferior-tty-external-stdio), [DEBUGGER_INTEGRATION.md](DEBUGGER_INTEGRATION.md#external-terminal-stdio-tui-targets).

---

## Key source map

| Concern | Path |
|---------|------|
| Unified PTY transport | `termforge/ptyx/tty.go` |
| Terminal bridge | `termforge/composite_terminal.go`, `wire_tty.go` |
| GDB 3-PTY bootstrap | `internal/gdb/gdb_client.go` |
| Delve `--tty` / connect | `internal/dlv/client.go` |
| IO / GDB / exec widgets | `internal/gdbforge/widgets/{output,gdb,exec}_widget.go` |
| Serial mux | `internal/serialmux/mux.go` |
| External tty / headless / restart | `internal/app/inferior_tty.go` |
| IO bridge | `internal/app/io_console.go` |
| GDB/Delve console bridge | `internal/app/gdb_console.go` |
| Lua: open tty / spawn / dlv | `internal/luahost/user_scripts.go`, `lua/dlv_ext_port`, `lua/remotegdb` |

---

## Related docs

- [DEBUGGER_INTEGRATION.md](DEBUGGER_INTEGRATION.md) — MI, dual PTY startup details, MCP, Delve parsing
- [ARCHITECTURE.md](ARCHITECTURE.md) — app-wide MVC / subsystems
- [EXEC_SHELL.md](EXEC_SHELL.md) — `:!` also uses `*ptyx.TTY` + `CompositeTerminal`
- [LUA_API.md](LUA_API.md) — `open_external_tty`, `spawn_terminal`, `spawn_dlv_headless`, `dlv_connect`
- [lua/README.md](https://github.com/yairgd/gdbforge/blob/main/lua/README.md) — `dlv_ext_port`, `terminal_debug`, `remotegdb` recipes
