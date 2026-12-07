# 凭据、指纹与动态口令

## 登录凭据：用途与入口

「设置 → 凭据」集中管理可复用身份，支持按类型筛选、搜索名称、查看关联主机、新建、编辑及删除。保险库未解锁时先去应用设置解决。正在被使用的条目可能不能直接删除，先调整主机关联。

| 类型      | 填什么                      | 怎么用                                                                       |
| --------- | --------------------------- | ---------------------------------------------------------------------------- |
| 密码      | 名称、可选用户名、密码      | 主机认证选择该凭据；共享密码变更时更新条目                                   |
| 私钥      | 名称、私钥、可选口令        | 选择本地文件、粘贴或生成，再把对应公钥部署至远端；上传私钥不会自动授权服务器 |
| SSH Agent | 名称与公钥                  | 用来匹配系统 Agent 中的密钥，不保存私钥；先加载 Agent                        |
| 用户证书  | CA 签发的用户证书及匹配私钥 | 使用 `*-cert.pub` 内容，不是普通公钥                                         |

私钥支持界面提供的 PEM/KEY/TXT/PPK 文件，单文件最大 16 MiB；格式实际兼容以导入解析结果为准。生成支持 Ed25519、ECDSA（P-256/384/521）与 RSA（2048/4096）。生成后检查公钥、名称和口令，再保存；复制安装命令后先阅读，再按服务器权限执行。

## 主机指纹

连接时查看主机、算法和指纹，通过可信渠道核对后信任。「设置 → 指纹」用于查看、搜索和删除已信任条目。删除不会修复服务器；下一次连接需要重新确认。密钥变化先核对管理员的换钥记录，不要为了消除提示直接删除信任。

<DocScreenshot id="credentials-otp" title="凭据、主机指纹与 OTP" description="展示凭据类型列表、主机指纹确认和 OTP 编辑字段；私钥、密码、OTP 密钥、二维码和有效验证码必须完全遮挡。" />
## OTP 每个字段

在「设置 → 凭据 → 双因素验证」中新建或编辑；右侧 OTP 工具用于查看、取码和复制，点击「管理凭据」进入同一管理页。可粘贴 BASE32 密钥、`otpauth://` 链接，或选择/粘贴二维码图片识别，检查解析结果后保存。

| 字段            | 作用与操作                                                |
| --------------- | --------------------------------------------------------- |
| 发行商 / 用户名 | 识别网站、VPN 或 SSH 账号；名称不改变算法                 |
| 密钥或链接      | 生成验证码的秘密；链接参数优先，不能当作普通公开 URL 分享 |
| 类型            | TOTP 随时间变化；HOTP 随计数变化，需与服务端一致          |
| 算法 / 位数     | 按服务端要求选择，不可为美观自行改动                      |
| 周期            | TOTP 的刷新秒数；本机时钟错误会影响验证码                 |
| 计数器          | HOTP 的当前计数；「下一个」会推进，需留意与服务端同步     |
| 绑定主机        | 关联用途，便于认证时选择；不绑定可用于其他账号            |

列表可搜索、复制验证码、显示二维码或编辑/删除。二维码和密钥都能用于克隆验证器，截图时必须遮挡。SSH 主机的双因素字段可关联可用 TOTP；自动填入只作用于明确的验证码问题，仍需确认提交。

## 凭据提示规则

「设置 → 凭据提示」配置用户名/密码提示类型与 JavaScript 正则，不加 `/.../`。仅匹配当前以冒号结束的提示行，可用 sudo 示例起步。规则可新增、编辑、启停、搜索和删除。匹配只是推荐凭据，使用前核对真实请求和目标，不把任何包含 password 的输出都当作可信密码输入。

[保险库与备份](./data) · [SSH](./ssh)

## 核对依据

[CredentialsSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/CredentialsSettingsPanel.vue) · [KnownHostsSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/KnownHostsSettingsPanel.vue) · [CredentialPromptSettingsPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/settings/CredentialPromptSettingsPanel.vue) · [OtpPanel.vue](https://github.com/LLiuHuan/Qterm/blob/v0.0.16/frontend/src/features/otp/OtpPanel.vue)
