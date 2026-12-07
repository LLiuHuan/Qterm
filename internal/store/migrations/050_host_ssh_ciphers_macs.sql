-- 主机级对称加密与消息认证算法白名单（两列 TEXT NOT NULL DEFAULT ''，JSON 数组文本）。
--
-- 为什么在 048 之后才补这两类：
--   048 只开放了主机密钥与密钥交换，理由是 CBC/3DES 与 hmac-sha1-96 已被 x/crypto
--   列为不安全、放开会让主动攻击者恢复明文。但现场存在"对端加固手册只允许
--   3des-cbc + hmac-sha1"的老设备，界面上没有入口时用户无法连接，只能用别的客户端。
--   因此 050 把四类补齐，规则与 048 完全一致：空串 = 沿用默认（安全）列表，
--   非空 = 整体替换；弱算法必须由用户显式勾选，界面上用警告色标注。
--
-- 为什么仍然逐主机存：
--   与 048 同因——算法能力是逐台设备的事实，全局放宽等于给所有主机降级。
ALTER TABLE hosts ADD COLUMN ssh_ciphers TEXT NOT NULL DEFAULT '';
ALTER TABLE hosts ADD COLUMN ssh_macs TEXT NOT NULL DEFAULT '';
