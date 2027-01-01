```text
 ██████╗ ██████╗ ██████╗ ███████╗ ██████╗ ██████╗  ██████╗ ███████╗
██╔════╝ ██╔══██╗██╔══██╗██╔════╝██╔═══██╗██╔══██╗██╔════╝ ██╔════╝
██║  ███╗██║  ██║██████╔╝█████╗  ██║   ██║██████╔╝██║  ███╗█████╗
██║   ██║██║  ██║██╔══██╗██╔══╝  ██║   ██║██╔══██╗██║   ██║██╔══╝
╚██████╔╝██████╔╝██████╔╝██║     ╚██████╔╝██║  ██║╚██████╔╝███████╗
 ╚═════╝ ╚═════╝ ╚═════╝ ╚═╝      ╚═════╝ ╚═╝  ╚═╝ ╚═════╝ ╚══════╝
    >> gdbforge: Extreme Tooling Suite <<
```

# gdbforge

**gdbforge** is a Vim-inspired **GDB TUI frontend**: a terminal-based debugger for Linux and macOS, with optional Delve and Python backends. It keeps the debugger's power in the TTY and adds a workspace for source, console, IO, threads, call stack, and breakpoints — with modes, a `:` command line, mouse/clipboard, and Lua automation for embedded debugging.

It is not [GDB's built-in TUI](docs/FAQ.md#how-is-gdbforge-different-from-gdbs-built-in-tui): gdbforge is a separate program that runs GDB and drives it over GDB/MI.

**Documentation:** <https://yairgd.github.io/gdbforge/>

## Typical use cases

- Debugging **Linux applications** — internal `:b io` or external terminal ([embedded guide](docs/EMBEDDED_LINUX_DEBUG.md))
- **Embedded Linux** boards — `:lua remotegdb` (scp + gdbserver) ([embedded guide](docs/EMBEDDED_LINUX_DEBUG.md))
- **Zynq MPSoC** Cortex-A53/R5 — J-Link / OpenOCD ([MPSoC guide](docs/MPSOC_DEBUG.md))
- **STM32** bare-metal — **Nucleo F429ZI**, **STM32F405** (ST-Link OpenOCD / J-Link; [STM32 guide](docs/STM32_DEBUG.md))
- **Linux kernel** kgdb — UART, Ethernet, modules ([kernel guide](docs/KERNEL_KGDB.md))
- **Go** programs via Delve (`-g dlv`), including TUI targets in an external terminal
- **Python** scripts, modules and pytest via debugpy (`-g py`; needs `pip install debugpy`; [Python guide](docs/PYTHON_DEBUG.md))
- Teams who want a **Vim-like** flow: normal / insert / command modes, panes, buffers

## Demo

Screencasts ([YouTube](https://www.youtube.com/watch?v=jbS5SE7Xu3g)). Order: embedded MCU → everyday Linux → dogfooding → **Linux kernel (`kgdb_uart`)**.

**Cortex-R5 / J-Link** — multi-pane UI stepping a deep call stack, with [`:lua r5_baremetal_jlink`](lua/mpsoc/cortex_r5/) bring-up (`gdbforge.spawn` → JLinkGDBServer → attach). Samples: [`examples/stack_demo.c`](examples/stack_demo.c) bare metal, [`examples/zephyr_cortex_r5/`](examples/zephyr_cortex_r5/) for Zephyr with thread awareness. Guide: [docs/MPSOC_DEBUG.md](docs/MPSOC_DEBUG.md). [Watch on YouTube](https://www.youtube.com/watch?v=jbS5SE7Xu3g).

[![Cortex-R5 / J-Link demo](https://img.youtube.com/vi/jbS5SE7Xu3g/hqdefault.jpg)](https://www.youtube.com/watch?v=jbS5SE7Xu3g)

**Linux app** — external terminal print vs the internal IO pane (`:b io`). [Watch on YouTube](https://www.youtube.com/watch?v=Eya_zs4M1Cg).

[![Linux app demo](https://img.youtube.com/vi/Eya_zs4M1Cg/hqdefault.jpg)](https://www.youtube.com/watch?v=Eya_zs4M1Cg)

**Debug itself** — gdbforge attached to a live gdbforge session (Go / Delve), stepping its own code. [Watch on YouTube](https://www.youtube.com/watch?v=tDNT1MQSQoE).

[![Debug itself demo](https://img.youtube.com/vi/tDNT1MQSQoE/hqdefault.jpg)](https://www.youtube.com/watch?v=tDNT1MQSQoE)

**Linux kernel (`:lua kgdb_uart`)** — one shared UART + **kdmx**: `:lua kgdb_uart` configures kgdboc, starts kdmx, opens minicom on the console PTY, and breaks into kgdb in about **two seconds** (`target remote` on the gdb PTY). Then `lx-symbols`, a breakpoint on a driver's **read** path, `continue`, and `cat /dev/…` from minicom to hit it — step in `:b gdb`, `continue` back to the shell. [Watch on YouTube](https://www.youtube.com/watch?v=6eEIxdKQTWY).

[![Linux kernel kgdb demo](https://img.youtube.com/vi/6eEIxdKQTWY/hqdefault.jpg)](https://www.youtube.com/watch?v=6eEIxdKQTWY)

**STM32 Nucleo F429ZI (`:lua nucleo_f429zi`)** — bare-metal Zephyr app debug, then Zephyr-aware debug with `info threads` and on-board displays. Guide: [docs/STM32_DEBUG.md](docs/STM32_DEBUG.md). [Watch on YouTube](https://www.youtube.com/watch?v=_RAPSW77HcQ).

[![STM32 Nucleo F429ZI demo](https://img.youtube.com/vi/_RAPSW77HcQ/hqdefault.jpg)](https://www.youtube.com/watch?v=_RAPSW77HcQ)

<details>
<summary><strong>Kernel demo — setup stages (`kgdb_uart`)</strong></summary>

**Stage 1 — env + one-shot script (host)**

```bash
export GDBFORGE_KGDB_UART=/dev/ttyUSB0
export GDBFORGE_KGDB_VMLINUX=/path/to/vmlinux
export GDBFORGE_KGDB_MODULES=/path/to/kernel-source   # for lx-symbols
./bin/gdbforge -g gdb
# then:
:lua kgdb_uart
```

The script claims the UART, sets `kgdboc`, starts **kdmx** (console PTY + gdb PTY), spawns minicom, loads `vmlinux`, sysrq-breaks in, and runs `target remote` — stopped in kgdb in ~2 s.

**Stage 2 — module symbols + breakpoint**

In **`:b gdb`** (after the script returns):

```text
(gdb) lx-symbols /path/to/kernel-source
(gdb) break my_driver_read
(gdb) continue
```

**Stage 3 — trigger from minicom (what the screencast shows)**

In the minicom window on the console PTY:

```text
cat /dev/my_device
```

GDB stops on the driver's read path; debug with `n` / `s` / `c` in gdbforge, then `(gdb) continue` returns to the shell.

Also available: `:lua kgdb_net` (Ethernet), `:lua kgdb_serial` (in-process mux, one UART). Two independent UARTs need no mux — see [docs/KERNEL_KGDB.md](docs/KERNEL_KGDB.md). Catalog: [`lua/README.md`](lua/README.md).

</details>

<details>
<summary><strong>One UART vs two — <code>:serial-switch</code> semi mux</strong></summary>

When only **one** USB serial cable is available, gdbforge can hold `/dev/ttyUSB0` and expose **two PTYs** (console + gdb) via an in-process mux (`:lua kgdb_serial`, `:serial-switch gdb|console`, `:lua kgdb_trigger`). That workflow is **semi-automatic**: you must switch who owns the wire before kgdb stop packets arrive, and **breakpoints triggered from the console while the mux is on the console leg will not reach GDB** (see known limitation in the doc below).

| | Two UARTs (manual) | One UART + kdmx (`kgdb_uart`, **this demo**) | One UART (`kgdb_serial` mux) |
|--|-------------------|---------------------------------------------|------------------------------|
| Console while running | Always on PS0 | minicom on console PTY (kdmx) | minicom on console PTY when mux owner = console |
| GDB while stopped | Always on PS1 | `target remote` on gdb PTY (kdmx) | `target remote` on gdb PTY when owner = gdb |
| `cat` / driver trigger → BP | Works | **Works** (kdmx demux) | Fails unless gdb leg owns UART before trigger |
| Automation | Manual setup | **`:lua kgdb_uart`** (~2 s break-in) | Sysrq-oriented; manual order matters |

Full write-up: **[docs/KERNEL_KGDB.md](docs/KERNEL_KGDB.md)** (Path 1 kdmx, Path 1b in-process mux, Ethernet, recovery, env vars).

</details>

```bash
mkdir -p .gdbforge/lua
cp -r lua/mpsoc/cortex_r5 .gdbforge/lua/
# then inside gdbforge:  :lua r5_baremetal_jlink
```

More installable workflows: [`lua/README.md`](lua/README.md) — **platform sections** (`mpsoc/`, `stm32/`, `kernel/`, `embedded/`), env vars, and `:lua` recipes.

## Built on termforge

The terminal UI — modes, `:` command line, split-tree panes, tabs, layouts, and the
terminal emulator pane — is a separate project:
**[termforge](https://github.com/yairgd/termforge)**. gdbforge is the first and largest
application built on it, and everything in this repository is debugger-specific.

If you want to build a different keyboard-driven terminal app (a trading dashboard, an
ops console, a log explorer), start from termforge rather than from this repo:

```bash
go get github.com/yairgd/termforge
go run github.com/yairgd/termforge/cmd/demo@latest   # runnable example
```

| Layer | Where |
|-------|-------|
| **Framework** | `github.com/yairgd/termforge` — widgets, window manager, commands, PTY plumbing |
| **Example app** | [`cmd/demo`](https://github.com/yairgd/termforge/tree/main/cmd/demo) in that repo |
| **Debugger app** | this repo: `internal/app` + `internal/gdb` / `dlv` / `mcp` / `gdbforge/*` |

Import rules for this repo: [`docs/DEPENDENCIES.md`](docs/DEPENDENCIES.md)
(`task check-imports`).

## Problems it solves

- Switching constantly between a raw GDB TTY and a separate editor/viewer
- Weak or fixed pane layouts for source, console, and process state
- Limited mouse and clipboard in classic terminal debugger UIs
- Hard-to-discover keys and no in-app manual
- Accidental resume of a running inferior when changing frames/threads

## What you get

- Named layouts (`:layout wide`, `panels`, `default`, `classic`, `inferiors`) and splits (`:vs` / `:split`)
- [GDB multi-inferior debugging](docs/MULTI_PROCESS.md), several processes in one session: forks or separate programs, listed in an Inferiors pane
- Code (or startup logo), GDB/dlv console, IO, Threads, Call Stack, Breakpoints
- In-app manual: `:help` or `:b help` (full text: [docs/USER_GUIDE.md](docs/USER_GUIDE.md))
- Space to toggle breakpoints; YAML persist under `./.gdbforge/breakpoints.yaml`
- Themability, clipboard/mouse selection, Vim-style modes and focus chords
- Safer while-running BP insert (no surprise continue on frame/thread switches)
- External terminal for TUI inferiors (`:set inferior-tty` / `:lua dlv_ext_port`)
- Lua automation (`gdbforge.*`) — API: [docs/LUA_API.md](docs/LUA_API.md)
- Optional Delve backend: `gdbforge -g dlv ./hello-go` then `:lua dlv_ext_port 1234`

## Install and run (PC)

**Requirements:** a Linux or macOS terminal with `gdb` on `PATH` (plus `gcc` for the hello
world below). [Go](https://go.dev/dl/) is needed only for the last two options.

**Prebuilt binary** — no toolchain needed. Asset names embed the version, so set it
explicitly; see [Releases](https://github.com/yairgd/gdbforge/releases/latest) for the
newest tag:

```bash
VERSION=v1.3.0
OS=linux          # or: darwin
ARCH=amd64        # or: arm64

curl -fL -o gdbforge \
  "https://github.com/yairgd/gdbforge/releases/download/${VERSION}/gdbforge-${VERSION}-${OS}-${ARCH}"
chmod +x gdbforge
sudo mv gdbforge /usr/local/bin/
gdbforge -version
```

Every asset has a matching `.sha256` file if you want to verify the download.

**With Go** — `go install github.com/yairgd/gdbforge/cmd/gdbforge@latest` puts the binary in
`$(go env GOPATH)/bin`. It reports its version as `dev`, because the real version is stamped
in only by the release build.

The Lua workflow catalog under [`lua/`](lua/) and the helper shell scripts
(`gdbforge --list-scripts`) are embedded in the binary, so every install option above can
run `:lua r5_baremetal_jlink` and friends without a checkout.

**From source** — for development, or to edit the bundled scripts:

```bash
git clone https://github.com/yairgd/gdbforge.git
cd gdbforge
go build -o bin/gdbforge ./cmd/gdbforge
```

Hello world:

```bash
cat > hello.c <<'HEOF'
#include <stdio.h>
int main(void) { printf("hello, gdbforge\n"); return 0; }
HEOF
gcc -O0 -g -o hello hello.c
./bin/gdbforge ./hello
```

Inside the app: open `:help`, step with `n` / `s` / `c`, quit with Ctrl-D or `:quit`.

```bash
# Delve (Go)
./bin/gdbforge -g dlv ./hello-go

# Python (needs: pip install debugpy)
./bin/gdbforge -g py script.py

# Pass GDB options after --
./bin/gdbforge -- -nx -x ./board.gdb ./zephyr.elf
```

More demos: `gcc -O0 -g -o stack_demo examples/stack_demo.c && ./bin/gdbforge ./stack_demo`.

## Driving gdbforge from an AI agent (REST)

`gdbforge help -mcp` prints these steps and the prompt to give the agent. `gdbforge -serve 127.0.0.1:7777 -serve-token T ./prog` serves the debugger over REST (`POST /api/<tool>`, JSON in and out) and MCP (`/mcp`), on loopback only. Clients send `Authorization: Bearer T`; `GET /api` lists every tool with its arguments. The tools work with any GDB target (gdbserver, OpenOCD, J-Link, ST-Link, kgdb, native).

```bash
H="Authorization: Bearer T"; API=http://127.0.0.1:7777/api
```

**Every REST reply carries the run state**, tracked from GDB's own `*running` / `*stopped` records: `state` is `running`, `stopped` or `disconnected`; when stopped it also has `stop_reason`, `pc`, `func`, `file`, `line` and, for a breakpoint or watchpoint stop, `bkpt_number`. An error has a code, for example `{"error":"target_running","hint":"call interrupt first","state":"running"}` (HTTP 409).

```bash
# Halt the target and wait for the stop (default 3000 ms, retried once)
curl -s -H "$H" $API/interrupt -d '{}'
# {"result":{"state":"stopped",...},"state":"stopped","stop_reason":"signal-received","pc":"0x00000100","func":"loop","file":"/src/a.c","line":42}

# Resume and wait up to 5 s for a stop; "state":"running" means it did not stop in time
curl -s -H "$H" $API/continue -d '{"wait_ms":5000}'
# {"result":{...},"state":"stopped","stop_reason":"breakpoint-hit","bkpt_number":2,"func":"spi_isr",...}

# Wait for a running target to stop, without resuming it
curl -s -H "$H" $API/wait_for_stop -d '{"timeout_ms":10000}'

# Step, and get the new location back
curl -s -H "$H" $API/next   -d '{}'     # also: step, stepi, finish  (optional "timeout_ms")

# Temporary breakpoint + continue + wait, in one call
curl -s -H "$H" $API/run_to -d '{"location":"main.c:123","timeout_ms":5000}'
# result: {"reached":true,"temp_breakpoint":"3",...}

# Several reads on one halted snapshot, in one call; resumes only if this call halted the target
curl -s -H "$H" $API/batch -d '{"halt":true,"resume":true,"ops":[
  {"tool":"read_memory","args":{"address":"0xE000ED00","length":16}},
  {"tool":"registers","args":{"names":["pc","sp","lr"]}}]}'

# gdb_command returns the console text only (format "console", the default); "mi" is the raw
# MI records and "both" returns both
curl -s -H "$H" $API/gdb_command -d '{"command":"info registers pc"}'
# {"result":"pc             0x401136            0x401136 <main+4>","state":"stopped",...}

# read_memory adds "words32" (0x%08x, in the target's byte order) and "endian" when length % 4 == 0
curl -s -H "$H" $API/read_memory -d '{"address":"&counter","length":8}'

# Breakpoints and watchpoints: number, type, location, enabled, hits, temporary, condition
curl -s -H "$H" $API/list_breakpoints -d '{}'
```

The state is GDB's view. `monitor halt`, `monitor go` or `monitor reset` change the target without telling GDB, so the state can be wrong after them. A command that GDB refuses because the target runs ("Selected thread is running") comes back as `target_running`; call `interrupt` first.

## Developers

Full documentation (architecture, debugger integration, input/completion): **[gdbforge docs](https://yairgd.github.io/gdbforge/)** — local preview: `./docs/serve.sh` → <http://127.0.0.1:8765/gdbforge/>.

**Code flows** — searchable call trees (Tab completion, Ctrl-C, stop pipeline, `:gdb continue`, …) with GitHub file:line links: **[Flow browser](https://yairgd.github.io/gdbforge/flows/browser/)**. Analysis uses the official [`x/tools/cmd/callgraph`](https://pkg.go.dev/golang.org/x/tools/cmd/callgraph) (`go tool callgraph -algo vta`); curated triggers live in [`docs/flows/flows.spec.yaml`](docs/flows/flows.spec.yaml) and CI regenerates the catalog with `go run ./cmd/flowdoc --generate`. See also [DEBUGGER_INTEGRATION.md](docs/DEBUGGER_INTEGRATION.md) and [DEVELOPER_GUIDE.md](docs/DEVELOPER_GUIDE.md).

## Documentation

| Doc | Contents |
|-----|----------|
| **[docs/USER_GUIDE.md](docs/USER_GUIDE.md)** | Full user manual (same material as `:help`) |
| **[docs/LUA_API.md](docs/LUA_API.md)** | `gdbforge.*` Lua reference for script authors |
| **[lua/README.md](lua/README.md)** | Installable Lua workflow catalog (mpsoc / stm32 / kernel / embedded) |

### Platform debug guides (GDB workflows)

Published on [gdbforge docs](https://yairgd.github.io/gdbforge/) with search-friendly meta tags:

| Guide | `:lua` examples | Topic |
|-------|-----------------|-------|
| **[EMBEDDED_LINUX_DEBUG.md](docs/EMBEDDED_LINUX_DEBUG.md)** | `remotegdb`, `terminal_debug`, `external_tty`, `gdbserver_tui` | Board apps, `:b io` vs external terminal |
| **[MPSOC_DEBUG.md](docs/MPSOC_DEBUG.md)** | `r5_baremetal_jlink`, `a53_baremetal_jlink`, OpenOCD variants | Zynq UltraScale+ MPSoC A53/R5 |
| **[STM32_DEBUG.md](docs/STM32_DEBUG.md)** | `nucleo_f429zi`, `stm32f405_stlink`, `stm32f405_jlink` | STM32 board catalog **#1–#2** (extensible); ST-Link / J-Link / Zephyr |
| **[KERNEL_KGDB.md](docs/KERNEL_KGDB.md)** | `kgdb_kdmx`, `kgdb_net`, `kgdb_serial` | Linux kernel & module debug |

| Doc | Contents |
|-----|----------|
| **[docs/PTY_ARCHITECTURE.md](docs/PTY_ARCHITECTURE.md)** | Dual PTY master/slave, GDB vs Delve vs Python, `:b io`, external terminal |
| **[docs/DEPENDENCIES.md](docs/DEPENDENCIES.md)** | The termforge boundary; internal import rules |
| **[docs/](docs/)** | Architecture, debugger integration, developer guides |

View docs locally: `./docs/serve.sh` → <http://127.0.0.1:8765/>. Deployed site: <https://yairgd.github.io/gdbforge/>.

## License

MIT License
