# Docker and Compose

## Enablement

Open Docker in a connected SSH session. It executes remote docker commands and is disabled until explicitly enabled; Docker access generally grants powerful remote privileges. The remote CLI, daemon and account access must work. Resolve the panel's missing-command, permission or unavailable-daemon reason before retrying.

<DocScreenshot id="docker-resources" title="Docker containers and resources" description="Use disposable test containers; show containers/images/volumes/networks, details and logs. Hide environment values and production names." />
## Resource pages

| Page       | Information                                                                             | Operation                                                                                   |
| ---------- | --------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------- |
| Containers | Name/state, image/time, entrypoint/command, ports, mounts, environment and labels       | Refresh, inspect details/logs/metrics/terminal; start/stop/restart as needed                |
| Compose    | Project groups, containers, logs, metrics and configuration                             | Use project start/stop/restart or edit YAML; missing Compose files prevent relevant actions |
| Images     | Tags, ID, size, digests, architecture, OS, author, layers, ports and environment        | Inspect references/use before deleting or pruning                                           |
| Volumes    | Driver, mountpoint, scope, options, labels and use                                      | Check consumers and persistent data first                                                   |
| Networks   | Driver/ID/scope, internal/attachable/Ingress/IPv6, subnets, members, options and labels | Inspect members; built-in networks cannot be removed                                        |

## Logs, metrics and terminal

Logs show output, metrics show resource use, and a terminal executes interactively inside a container. Verify host and container. Inspect copied environment/details for secrets or internal addresses.

## Removal and pruning

Removing a running container can force-stop it. Removing a Compose project runs compose down, removing its containers/networks but retaining its Compose file. Removing a volume removes its data. Unused does not mean unimportant.

Distinguish dangling-image and unused-image pruning. Volume/network pruning also targets unused resources. Review every item/count in the confirmation. Back up valuable data before removal; cleanup is not a first diagnostic step.

## Source reference

[en-US.ts](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/locales/shell/en-US.ts) · [commands.go](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/internal/docker/commands.go)
