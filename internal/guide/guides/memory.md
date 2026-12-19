# Cap memory for coding agents and Docker

You're helping the user keep this machine responsive when coding agents fill its memory. Agents (Claude Code, Codex,
OpenCode, Pi, and the sessions T3 Code runs) start test runners, browsers and dev servers; together with Docker
containers they can use all the RAM, and then the servers and the whole machine freeze. The goal: every agent,
however it was started, shares one group that slows down and then hits a cap well before the machine runs out;
Docker gets its own cap; T3 Code's server keeps the memory it needs. This works on Linux; on macOS only Docker can
be capped (see the macOS section). agentctl doesn't do this itself; you set it up once with the user. Show the plan
with the actual numbers and ask before writing anything.

## Look first

- `uname -s` and the RAM and swap: `free -g` on Linux, `sysctl hw.memsize` and `sysctl vm.swapusage` on macOS.
- `agentctl t3 status` and `agentctl opencode status`: which servers run here. If T3 Code runs, the size of its
  database (`du -ch ~/.t3/userdata/*.sqlite*`, or under `T3CODE_HOME`): the server reads it all the time, so its
  memory guarantee has to fit it (step 2).
- Which agents are installed and where they come from: `command -v claude codex opencode pi` (and every match with
  `which -a`), so wrappers can find the real ones.
- Docker: `docker info` (rootless shows `rootless` under Security Options; Docker Desktop, OrbStack, Colima and
  Podman run containers in a VM), `docker ps -q | wc -l`, and how much the containers use now
  (`docker stats --no-stream`), so a cap doesn't starve them. If the VM is stopped, `docker info` fails; read its
  configured size instead (e.g. `colima list`) and don't start it without asking.
- Linux: whether systemd-oomd runs (`systemctl is-active systemd-oomd`, `oomctl`). Ubuntu and Fedora enable it, with
  `ManagedOOMMemoryPressure=kill` on user sessions: it kills a whole cgroup (an agent's session, or T3 Code's
  server) when memory pressure stays high, and throttling at `MemoryHigh` raises that pressure.
- `<records>/memory.md`: if it exists, this was set up before; read it and change that setup instead of adding a
  second one.

## Linux (systemd, cgroup v2)

Check `stat -fc %T /sys/fs/cgroup` prints `cgroup2fs`; without cgroup v2 these limits don't apply, so say so and
stop.

Work with drop-ins only: never edit unit files T3 Code or Docker write, because their updates rewrite them. Name
drop-ins `99-<what>.conf` so they sort after T3 Code's own and win.

1. Find the units. `systemctl --user list-units --type=slice,service | grep -i t3` shows T3 Code's server (e.g.
   `t3code.service`) and its agents' slice (e.g. `app-t3code-agents.slice`). `systemctl --user cat <unit>` shows
   the limits T3 Code sets itself, and `systemctl --user show -p ControlGroup <unit>` where it lives under
   `/sys/fs/cgroup`. For Docker, see where a container's processes land:
   `cat /proc/$(docker inspect -f '{{.State.Pid}}' <container>)/cgroup`.

   The agents' slice is the one group every agent will share: T3 Code's agents' slice when T3 Code runs here (its
   name is T3 Code's, and a slice can't be moved under another), else a new `app-agents.slice`. Slices need no
   unit file; starting something in one creates it, and a drop-in sets its limits.

   With T3 Code, put the memory limits on the agents' slice's parent, `app-t3code.slice`, not on the agents' slice
   itself: every time T3 Code's server starts it sets `MemoryHigh` and `MemoryMax` on its agents' slice with
   `systemctl --user set-property --runtime` (close to all of RAM), which replaces whatever a drop-in set there
   until the next `daemon-reload`. On the parent it sets only CPU, IO and task limits, and a parent's memory limit
   holds for every slice under it (the agents' slice and per-server ones like `app-t3code-agents-<hash>.slice`).
   T3 Code's server runs outside it, under `app.slice`, so the cap doesn't reach the server.
2. Pick sizes with the user, as shares of RAM, and keep the two caps together under about 85% so T3 Code's server,
   the desktop and the system always have room:
   - agents' slice, shared by every agent: `MemoryHigh` 55% (they slow down there), `MemoryMax` 65% (hard cap),
     `MemorySwapMax` 8G or less if swap is smaller (zram swap lives in RAM too);
   - Docker containers: `MemoryHigh` 15%, `MemoryMax` 20%, or more if they already use more (step "Look first");
   - T3 Code's server, if it runs here: `MemoryMin` of its database's size plus about 2G for the server itself,
     rounded up with room to grow. Anything less and, whenever agents fill memory, Linux drops the cached database
     pages; the server reads them back from disk, stalls on IO and throttles its sockets, so T3 Code lags and drops
     connections while CPU and memory pressure look fine. Count it against the 85% too.
   Round to whole gigabytes; the numbers below are an example, not for copying. Tell the user what happens: near
   `MemoryHigh` work slows down and can look hung; at a cap Linux kills the largest process in that group, usually
   a test runner or browser rather than the agent; their own containers share the Docker cap. With systemd-oomd on,
   explain that it may kill a whole session first, and offer `ManagedOOMMemoryPressure=auto` in the agents'
   budget drop-in if they'd rather rely on the caps.
3. Write the drop-ins, e.g. `~/.config/systemd/user/app-t3code.slice.d/99-memory-budget.conf`:
   ```ini
   [Slice]
   MemoryHigh=36G
   MemoryMax=44G
   MemorySwapMax=8G
   ```
   (or `app-agents.slice.d/` without T3 Code; never `app-t3code-agents.slice.d/`, see step 1) and `~/.config/systemd/user/t3code.service.d/99-memory-guarantee.conf`
   with `[Service]` `MemoryMin=6G` (sized as in step 2).
4. Put agents started outside T3 Code in the same slice. A process stays in the cgroup it was started in, so
   `claude`, `codex`, `opencode` and `pi` run from a terminal land in that terminal's group, uncapped. Wrap each
   installed one in a small script in its own directory, e.g. `~/.local/share/agentctl/agents-bin/claude`, that
   finds the real command further down `PATH` and runs it in the slice, unless it already runs there (T3 Code's
   sessions do) or the user's systemd isn't reachable:
   ```sh
   #!/bin/sh
   # agentctl guide memory: run in the shared agents' slice
   slice=app-t3code-agents.slice
   dir=$(dirname "$0") name=$(basename "$0")
   real=$(PATH=$(printf %s "$PATH" | tr : '\n' | grep -vxF "$dir" | paste -sd: -) command -v "$name") || { echo "$name: not on PATH (only agentctl's wrapper is)" >&2; exit 127; }
   [ "$(readlink -f "$real")" != "$(readlink -f "$0")" ] || { echo "$name: not on PATH (only agentctl's wrapper is)" >&2; exit 127; }
   case $(cat /proc/self/cgroup) in */"$slice"/*) exec "$real" "$@" ;; esac
   [ -S "${XDG_RUNTIME_DIR:-/run/user/$(id -u)}/bus" ] || exec "$real" "$@"
   exec systemd-run --user --scope --quiet --collect --slice="$slice" -- "$real" "$@"
   ```
   Keep the `# agentctl guide memory` line: agentctl looks for it so that a wrapper with no real command behind it
   (a project's version manager pinning a Node without the agent's global package, say) counts as not installed.
   Put that directory first on `PATH` for login and interactive shells (the user's shell config: `~/.profile`,
   `~/.bashrc`, `~/.zshrc`, `~/.config/fish/conf.d/`), and in `~/.config/environment.d/` so services the user's
   systemd starts see it too (`systemctl --user set-environment PATH=...` for the running manager). Version managers
   like mise put their paths first when the shell config activates them, often on every prompt: add the line after
   that activation, and in fish also on the `fish_prompt` event. Check with a new shell's `command -v claude`. Other
   shims already first on `PATH` (an older proxy setup, say) must come after the wrappers, or they bypass them; ask
   the user before moving or retiring them. `systemd-run --scope` keeps the terminal attached, so interactive agents work as
   before; check one with `claude --version` and `cat /proc/<pid>/cgroup` while it runs.

   OpenCode's web server isn't a systemd unit: every `opencode` command starts it if it isn't running, and it stays
   in the group of whatever started it. With the wrapper on `PATH` (agentctl calls `opencode` from `PATH` too), the
   next start puts it in the slice; offer `agentctl opencode restart` now, which stops running agent turns.
5. Docker depends on where containers land:
   - Rootless Docker under the user's systemd puts containers in the user manager's `user.slice`; a drop-in at
     `~/.config/systemd/user/user.slice.d/99-docker-memory-budget.conf` (`[Slice]` with the two limits) caps them.
     First check with `systemd-cgls --user-unit user.slice` that nothing else the user cares about runs there, and
     that the memory controller is delegated to the user manager (`memory` in `cgroup.controllers` under its
     `ControlGroup`); without it, user-level limits do nothing.
   - Rootful Docker puts containers in the system's `system.slice`, which holds everything else too; don't cap
     that. Instead offer a dedicated slice: `/etc/systemd/system/containers.slice` with the limits (a name without
     dashes, which systemd reads as nesting), and `"cgroup-parent": "containers.slice"` merged into
     `/etc/docker/daemon.json` after backing it up. That needs sudo and restarting Docker: containers without a
     restart policy stop and stay stopped unless `live-restore` is on, so ask first. Existing containers keep their
     old place until they're recreated, which loses anything not in a volume; leave that to the user.
6. `systemctl --user daemon-reload` (and `sudo systemctl daemon-reload` for system changes), then read the cgroup
   files (see Check). If a running unit still shows its old values, apply them now with
   `systemctl --user set-property --runtime <unit> <Property>=<value>` rather than restarting T3 Code, which stops
   running agent turns.
7. `MemoryMin` only protects as far as every parent cgroup is protected too: the kernel limits a group's protection
   to its ancestors'. Read `memory.min` along the path from `/sys/fs/cgroup` down to T3 Code's server. If a parent is
   0, the guarantee does nothing until each of them gets at least as much: `app.slice` (and any `app-*.slice` in
   between) with user drop-ins, and `user.slice`, `user-<uid>.slice` and `user@<uid>.service` with sudo drop-ins
   (`/etc/systemd/system/user.slice.d`, `user-.slice.d`, `user@.service.d`). Name each `99-memory-guarantee.conf`.
   Explain this and ask; without it, say the server has no real guarantee.

## macOS

macOS has no equivalent: launchd can't cap the memory of a group of processes, and its resource limits aren't
enforced for resident memory, so there is no way to cap agents' sessions together. Don't touch T3 Code's launchd
plist. macOS compresses and swaps memory rather than freezing outright, so this matters less there. What can be
capped is Docker, because containers run in a VM with a fixed size:

- Docker Desktop: Settings → Resources → Memory.
- OrbStack: `orb config get memory_mib`, then `orb config set memory_mib <MiB>`.
- Colima: `colima list` shows it; `colima stop && colima start --memory <GiB>`.
- Podman: `podman machine stop && podman machine set --memory <MiB> && podman machine start`.

Suggest 15-20% of RAM like on Linux, or what the containers need if that's more, and note the previous value
first. Resizing restarts the VM and every container in it; ask, and don't start a VM that was stopped.

## Check

- `systemctl --user show <unit> -p MemoryHigh -p MemoryMax -p MemorySwapMax -p MemoryMin` shows the new values, and
  the `memory.high`, `memory.max` and `memory.min` files under each unit's `ControlGroup` match.
- A container's cgroup path (step 1) is inside the capped slice, and so is an agent started from a new terminal and
  OpenCode's server (`cat /proc/<pid>/cgroup`).
- With systemd-oomd on, `oomctl` shows the agents' slice with the setting you chose.
- On macOS, the VM reports the new size: `docker info --format '{{.MemTotal}}'`.

## Record what you did

Write `<records>/memory.md` (create the directory) so the change can be undone later, also by
`agentctl guide memory-undo`: the date, the machine, every file you created or changed with its full path, the
values, previous values you replaced (including Docker VM sizes and the `daemon.json` backup), the wrappers and
every shell or environment file you added the `PATH` line to, and anything you restarted. Then tell the user the limits are live and how to undo them.

## If it fails

- A value doesn't show up: a later drop-in or the unit itself overrides it; `systemctl --user cat <unit>` lists
  every file in order.
- A value was right and later wasn't: something set it at runtime (`systemctl --user set-property --runtime`, files
  under `$XDG_RUNTIME_DIR/systemd/user.control/`); T3 Code does that to its agents' slice on every start (step 1).
  Move the limit to a parent nothing else sets.
- `MemorySwapMax` has no effect: swap accounting is off in the kernel (`swapaccount=0`), or there's no swap.
- The cap is reached all the time: the share is too small for this user's work; raise it with them rather than
  removing it.
- T3 Code still lags under load with high `io.pressure` in its server's cgroup: compare `workingset_refault_file`
  in its `memory.stat` with `rios` in its `io.stat`. If they're close, it's re-reading what reclaim took; its
  database outgrew `MemoryMin` (or a parent's), so raise them all. `IOWeight` won't help on its own: it applies only
  under the `bfq` scheduler or with `io.cost` on (`/sys/block/<disk>/queue/scheduler`, `/sys/fs/cgroup/io.cost.qos`),
  and most NVMe setups have neither; enabling either is a system change that needs sudo and the user's OK.
- T3 Code freezes for seconds and drops clients while it has its memory (`delayMaxMs` in
  `userdata/logs/event-loop-stalls.ndjson`, few `majorPageFaults`; slow `COMMIT`s in its traces): its server runs
  SQLite synchronously, so a slow commit stalls everything. On btrfs (`stat -fc %T`), copy-on-write splits a
  database rewritten all day into tiny pieces, and commits slow down with it. The same happens to OpenCode's
  (`opencode.db*` in `$XDG_DATA_HOME/opencode`) and Codex's (`*.sqlite*` in `$CODEX_HOME`, else `~/.codex`); T3
  Code's is `userdata/*.sqlite*`. Claude Code and Pi keep append-only JSONL, which stays in few pieces and
  compresses well; leave those. Judge with `filefrag`: size divided by the piece count well under 128 KiB (the
  largest piece btrfs makes of compressed data) means fragmented; T3 Code's 3.6 GB database had 531,355 pieces.
  Offer to turn copy-on-write off for the fragmented ones' directories. Tell the user the cost first: btrfs no
  longer checksums or compresses those files, and nothing may have them open meanwhile, so T3 Code's server,
  OpenCode's server (`agentctl opencode stop`) and every Codex process (T3 Code runs some for its sessions) stop,
  interrupting their turns. Snapshots of the subvolume (snapper, btrbk, Timeshift) make the next write after each
  one copy again, so with regular snapshots the gain wears off. With their OK, per directory:
  1. Stop what uses it (`systemctl --user stop <unit>` for T3 Code) and check with `fuser` that nothing has the
     files open; check again right before replacing each one, since agents start on their own.
  2. Back up the database files beside the directory with `cp -a --reflink=always` (no extra space until the
     files diverge).
  3. `chattr +C` the directory. Files created there from then on inherit it; existing ones don't, so copy each
     database file to a new name in the directory with `cp --reflink=never`, `cmp` it with the original, and move
     it over the original.
  4. `pragma quick_check` on each database, start what you stopped, confirm it answers (`agentctl t3 status`,
     `agentctl opencode status`), and `filefrag` shows far fewer pieces (a disk with scattered free space won't
     get it to a handful).
  Add it to `<records>/memory.md` with each directory and backup path, and tell the user to delete the backups once
  everything has run fine for a few days.
