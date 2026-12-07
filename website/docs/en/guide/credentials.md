# Credentials, fingerprints and OTP

## Reusable credentials

Settings → Credentials supports type filters, name search, associated hosts, create/edit/delete. Unlock the vault first. Referenced credentials may require removing host associations before deletion.

| Type             | Fields                                      | Use                                                                       |
| ---------------- | ------------------------------------------- | ------------------------------------------------------------------------- |
| Password         | Name, optional username, password           | Reference it in hosts; update the shared item when it changes             |
| Private key      | Name, private key, optional passphrase      | Pick a file, paste or generate; deploy its public key remotely separately |
| SSH Agent        | Name and public key                         | Match a key loaded in the system Agent without saving its private key     |
| User certificate | CA-signed user certificate and matching key | Supply `*-cert.pub`, not an ordinary public key                           |

The UI accepts PEM/KEY/TXT/PPK files up to 16 MiB, subject to actual parsing compatibility. Generation offers Ed25519, ECDSA P-256/384/521 and RSA 2048/4096. Review identity/passphrase before saving; inspect any copied installation command before running it with appropriate permissions.

## Trusted host keys

Compare host, algorithm and fingerprint through a trusted channel before accepting. Settings → Fingerprints lets you inspect, search and remove trusted entries. Removing trust does not repair a server; the next connection asks again. Investigate changed keys first.

<DocScreenshot id="credentials-otp" title="Credentials, host keys and OTP" description="Show credential types, fingerprint confirmation and OTP fields; fully cover private keys, passwords, OTP secrets, QR codes and valid codes." />
## OTP fields

Open Settings → Credentials → Two-factor authentication to create or edit entries. The right-side OTP tool displays and copies codes; Manage credentials opens the same settings page. Paste BASE32 or an `otpauth://` link, or select/paste a QR image. Review parsed values before saving.

| Field             | Purpose and operation                                                                   |
| ----------------- | --------------------------------------------------------------------------------------- |
| Issuer / username | Identify the service/account without changing the algorithm                             |
| Secret/link       | Code-generating secret; link parameters take precedence and must not be shared publicly |
| Type              | Time-based TOTP or counter-based HOTP, matching the server                              |
| Algorithm/digits  | Match the service requirements                                                          |
| Period            | TOTP refresh seconds; system clock accuracy matters                                     |
| Counter           | HOTP state; Next advances it and must stay synchronized                                 |
| Bound host        | Associate its purpose; unbound entries can serve other accounts                         |

Search, copy codes, show QR, edit or delete entries. QR and secret clone the authenticator and must be redacted. SSH two-factor settings can associate available TOTP entries; automatic fill still requires confirmation.

## Credential prompt rules

Settings → Credential prompts defines username/password types and JavaScript regex without `/.../`. Rules match the current prompt line ending in a colon. Start from the sudo example; create/edit/enable/disable/search/remove rules as needed. A match suggests a credential; verify the actual request and destination first.

[Vault and backup](./data) · [SSH](./ssh)

## Source reference

[CredentialsSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/CredentialsSettingsPanel.vue) · [KnownHostsSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/KnownHostsSettingsPanel.vue) · [CredentialPromptSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/CredentialPromptSettingsPanel.vue) · [OtpPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/otp/OtpPanel.vue)
