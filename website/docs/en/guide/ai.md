# AI assistant and all AI settings

## Configure

1. Add a provider in Settings → AI.
2. Enter name, preset, protocol, API base, model and key; test.
3. Save. Enable the card to allow requests and select it as active.
4. Open AI in the right panel, select model/context and start with a read-only analysis task.
5. Review approval and execution channel before Agent use and inspect tool results.

Qterm does not include a free model service. Selected terminal output, notes, snippets and other context are sent to your configured provider. Check its availability, pricing and data policy separately.

## Provider fields

| Field/action       | Purpose and operation                                                                          |
| ------------------ | ---------------------------------------------------------------------------------------------- |
| Name/preset        | Identify providers; presets suggest values that still need verification                        |
| Protocol           | OpenAI Chat Completions, OpenAI Responses or Anthropic Messages, matching the endpoint         |
| API base           | Use the appropriate base; Anthropic uses the service root                                      |
| API Key            | Stored in system keychain; blank preserves an existing key, explicit clear removes it          |
| Models             | Refresh or manually add/remove model names and choose active model                             |
| Test               | Verify a draft response, not full tool-call compatibility                                      |
| Save/enable/delete | Save commits configuration/key; disabled retains the card; deletion handles the associated key |

Tests/model refresh use draft values and do not replace Save. Native tool calling supports Chat Completions/Anthropic; Responses uses compatibility fallback. Third-party endpoints vary.

<DocScreenshot id="ai-settings" title="AI providers, context and approval" description="Show provider editor, context selection, approval, Agent and web settings; hide API keys, real chats and terminal context." />
## Approval, Agent and web settings

| Setting                     | Purpose / effect                                                                                                                                                                              | Operation                                                            |
| --------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------- |
| How should AI run commands? | Strict confirms each command; balanced permits clear reads; review uses another AI request; automatic skips individual confirmation.                                                          | Edit the field/control and use its Save/Apply action where provided. |
| Conversation detail         | Concise shows state/final answer; standard adds step summaries; detailed adds tool details, not permissions.                                                                                  | Edit the field/control and use its Save/Apply action where provided. |
| Agent max steps             | Max steps is the number of model rounds, including the final answer.                                                                                                                          | Enter a number or use step controls within its limits.               |
| Model timeout               | Model-response timeout in seconds, 5–600; increase for slow services.                                                                                                                         | Enter a number or use step controls within its limits.               |
| Command timeout             | Per-command timeout in seconds, 5–600; timeout does not undo remote effects.                                                                                                                  | Enter a number or use step controls within its limits.               |
| Inline output lines         | Limit output lines shown inline; inspect expanded output for the rest.                                                                                                                        | Enter a number or use step controls within its limits.               |
| Execution channel           | Choose background or terminal execution based on the required channel and visible interaction.                                                                                                | Open the selector and choose the intended value.                     |
| Network method              | Web tools can follow system, connect directly or use a custom proxy; not model API networking.                                                                                                | Edit the field/control and use its Save/Apply action where provided. |
| Proxy URL                   | Supports http, https and socks5, for example http://127.0.0.1:7890.                                                                                                                           | Edit the field/control and use its Save/Apply action where provided. |
| Allow intranet addresses    | Off by default. When enabled the agent may read loopback/private addresses (for example an internal wiki). With a proxy the target is resolved by the proxy, so local checks no longer apply. | Toggle on/off; check prerequisites if disabled.                      |

Agent max steps is 1–50 model turns including the final answer, not a count of commands. Inline output is 1–200 lines; timeouts are 5–600 seconds. Web proxy affects web reads, not all model requests. Private-address access permits local/private web resources; proxy resolution changes the checking boundary.

## Context settings

Custom instructions append to the built-in system prompt. Enter environment, habits or constraints and Save; do not include secrets. These switches add context:

| Setting                | Purpose / effect                                                                                                                      | Operation                                       |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------- |
| Include host note      | When enabled, using the AI in a host terminal sends the current host note to the configured AI service as reference.                  | Toggle on/off; check prerequisites if disabled. |
| Include saved commands | Sends your saved snippets (name and command) as reference so the AI reuses them. Commands limited to specific hosts only apply there. | Toggle on/off; check prerequisites if disabled. |

## Command protection rules

Add a regex, action and note, then save. Actions are Require confirmation or Deny. Matching is unanchored; use `^`/`$` for whole-line matching. Backreferences/lookaround are unsupported. Edit/remove/import/export rules as needed. Rules outrank approval modes and “do not ask this run”.

Strict asks for every command; balanced automatically allows clear reads; review requests another AI check; automatic skips per-command approval but still obeys rules. CLI rejects confirm-rule matches because no dialog is available.

## Conversations and results

Inspect history and Markdown/code/math output, stop active generation/tool workflows and review host/command/scope in approvals. Stop cannot undo executed effects. Detailed display does not guarantee full model reasoning or grant extra permissions. Diagnose endpoint/key/model and tool compatibility before relaxing approval.

## Source reference

[AiSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/AiSettingsPanel.vue) · [AiProviderDialog.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/components/dialogs/AiProviderDialog.vue) · [AiContextSettings.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/AiContextSettings.vue) · [AiCommandRules.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/AiCommandRules.vue)
