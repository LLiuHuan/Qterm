# Quick start

## 1. Install and prepare

Choose the correct operating system and architecture in [Download](../download). Fully install or extract the package. Release “Source code” archives are not installers. Prepare an authorized test host, its address, port and authentication method.

## 2. Initialize or unlock

Follow the local encryption/vault onboarding. Existing data uses the configured key mode. Read [Vault and recovery](./data) and keep a recovery package and data backup separately: the recovery package is not a database backup.

## 3. Create an asset

1. Create a group such as “Test environment”.
2. Create a host named `demo-server`, using SSH.
3. Enter your real test server address, port and username. `192.0.2.10` is documentation-only and will not connect.
4. Ask for a password on connection or select a saved [credential](./credentials).
5. Save and open the host from the library. Create any required jump host first; see [Routing](./jump-host).

## 4. Check server identity

Compare the first-connection algorithm and fingerprint with information supplied by the administrator through a trusted channel. Trust only a match; cancel if you cannot verify it. A successful route test proves connectivity, not identity. Investigate changed keys before replacing a trusted fingerprint.

<DocScreenshot id="first-connection" title="Create and connect to a host" description="Use two panels: SSH host basics with password hidden, and the connected terminal. Use demo-server, demo and 192.0.2.10 as sample values." />
## 5. Perform a minimal check

Confirm the tab name and focused pane before typing. On a Linux test server, these read-only commands are useful:

```sh
pwd
whoami
```

Open SFTP to check directory access, then return to the terminal. Desktop terminal commands run on the remote host; website simulations do not. Leave synchronized input and batch writes disabled during initial setup.

## 6. Set preferences

Adjust [Appearance](./settings-appearance) and [Terminal](./settings-terminal). UI scaling and terminal font size are separate. Enable multiline-paste and close confirmations if useful. Configure AI only after checking the provider and context scope.

## Finish work

Wait for transfers, inspect forwards and background tasks, then disconnect or quit. Closing to the tray does not quit the application. Use [tmux](./tmux) for remote tasks that need to survive disconnection.

## Next

[Host fields](./hosts) · [Splits](./workspace) · [Troubleshooting](./troubleshooting)
