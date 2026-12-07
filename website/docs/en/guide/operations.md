# Resources, processes and system services

## Requirements

Panels read the active connected SSH host. OS, command availability and permissions determine metrics. GPU/NPU tabs may be empty. Check the active host after changing sessions.

## Resources

Inspect CPU, memory, disk, network and history curves. Enable terminal summary/mini charts in Terminal settings. Look at time range and trends before selecting a process. This is not an independent monitoring server; disconnected data should not be treated as live collection.

## Processes

Search process, user or PID. Details include PID/parent, state, start/elapsed time, TTY, priority/Nice, CPU usage/time, resident/virtual memory, children and full command. Copy PID/command for investigation.

Terminate and force-kill change remote state. Verify PID, start time and workload ownership. Actions can be disabled when identity cannot be verified. Force-kill prevents normal cleanup and is not a refresh action.

<DocScreenshot id="operations" title="Metrics, process and service detail" description="Show demo metrics, process details and service logs with refresh/actions visible; redact tokens in arguments, internal paths and log contents." />
## Services

1. Filter all/running/stopped and search name/description.
2. Inspect load/active state, startup, main PID, tasks, restarts, exit state, timestamps, memory and Unit file.
3. Read logs; set line count, auto-refresh or follow, and stop following when finished.
4. Start/stop/restart or enable/disable startup only after checking impact. Current state and boot startup are separate.

Support depends on the remote service manager and permissions. Template units require an instance such as `name@instance.service`. Long logs may be truncated. Stopping follow stops reading, not the service.

## GPU / NPU

Select the relevant hardware tab for detected devices/processes. An empty list is not proof of healthy drivers or zero utilization; verify hardware, remote utilities and permissions.

[Docker](./docker) · [Terminal metrics](./settings-terminal)

## Source reference

[en-US.ts](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/locales/shell/en-US.ts) · [README.md](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/README.md)
