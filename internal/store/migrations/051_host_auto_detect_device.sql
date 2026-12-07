-- 051: 自动识别设备类型（普通服务器 / 网络设备）。
--
-- 为什么不把 connection_type 扩成三值（standard/network/auto）：该列在迁移 030 上
-- 带 CHECK (connection_type IN ('standard','network'))，SQLite 不能修改 CHECK，
-- 只能重建整张 hosts 表；而这一项语义独立（要不要探测），单列更小、回滚也更安全。
--
-- 默认 1（开启）：用户明确要求静默自动识别，降低使用负担。老库升级后所有主机
-- 都会带上该默认值；探测失败按网络设备处理，主机原有 connection_type 等配置不会被改写。
ALTER TABLE hosts ADD COLUMN auto_detect_device INTEGER NOT NULL DEFAULT 1;
