-- 连接类型与退格模式改为可表达「自动」：SQLite 不能修改已有 CHECK 约束，只能按
-- 官方推荐的「建新表 → 拷贝 → 删旧表 → 改名」重建一次。迁移 051 的
-- auto_detect_device 布尔列被这次重建自然丢弃（语义合并进 connection_type='auto'）。
--
-- 注意：重建期间必须关闭外键（DROP 的 hosts 是 jump_host_id 的父表），本文件
-- 不能自己开 PRAGMA foreign_keys——它在事务内无效；由 migrations.go 对 052 特判，
-- 在独立连接、外键关闭的事务里执行，并在提交后跑 PRAGMA foreign_key_check 兜底。

CREATE TABLE hosts_v2 (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    address TEXT NOT NULL,
    port INTEGER NOT NULL CHECK (port BETWEEN 1 AND 65535),
    username TEXT NOT NULL,
    group_id TEXT REFERENCES groups(id) ON UPDATE CASCADE ON DELETE RESTRICT,
    credential_id TEXT NOT NULL DEFAULT '',
    notes TEXT NOT NULL DEFAULT '',
    protocol TEXT NOT NULL DEFAULT 'ssh',
    icon TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
, sort_order INTEGER NOT NULL DEFAULT 0, encrypted_payload BLOB, ssh_keep_alive INTEGER NOT NULL DEFAULT 1 CHECK (ssh_keep_alive IN (0, 1)), latency_detection INTEGER NOT NULL DEFAULT 1 CHECK (latency_detection IN (0, 1)), auto_detect_os_icon INTEGER NOT NULL DEFAULT 1 CHECK (auto_detect_os_icon IN (0, 1)), directory_follow TEXT NOT NULL DEFAULT 'inherit' CHECK (directory_follow IN ('inherit', 'enabled', 'disabled')), password_source TEXT NOT NULL DEFAULT 'none' CHECK (password_source IN ('none', 'prompt', 'saved')), sftp_show_hidden_files TEXT NOT NULL DEFAULT 'inherit' CHECK (sftp_show_hidden_files IN ('inherit', 'enabled', 'disabled')), sftp_default_directory TEXT NOT NULL DEFAULT '', backspace_mode TEXT NOT NULL DEFAULT 'auto'
    CHECK (backspace_mode IN ('auto', 'del', 'bs')), encoding TEXT NOT NULL DEFAULT 'utf-8' CHECK (encoding IN ('utf-8', 'gbk')), connect_timeout_seconds INTEGER NOT NULL DEFAULT 15 CHECK (connect_timeout_seconds BETWEEN 1 AND 300), post_login_command TEXT NOT NULL DEFAULT '', environment_variables TEXT NOT NULL DEFAULT '', x11_forwarding INTEGER NOT NULL DEFAULT 0 CHECK (x11_forwarding IN (0, 1)), x11_trusted INTEGER NOT NULL DEFAULT 1 CHECK (x11_trusted IN (0, 1)), post_login_command_delay_seconds INTEGER NOT NULL DEFAULT 0 CHECK (post_login_command_delay_seconds BETWEEN 0 AND 300), connection_type TEXT NOT NULL DEFAULT 'auto'
    CHECK (connection_type IN ('auto', 'standard', 'network')), terminal_type TEXT NOT NULL DEFAULT 'xterm-256color', rdp_display_mode TEXT NOT NULL DEFAULT 'fit'
    CHECK (rdp_display_mode IN ('fit', 'fixed')), rdp_width INTEGER NOT NULL DEFAULT 1280
    CHECK (rdp_width BETWEEN 640 AND 7680), rdp_height INTEGER NOT NULL DEFAULT 800
    CHECK (rdp_height BETWEEN 480 AND 4320), rdp_clipboard_mode TEXT NOT NULL DEFAULT 'both'
    CHECK (rdp_clipboard_mode IN ('off', 'both', 'local-to-remote', 'remote-to-local')), rdp_clipboard_content TEXT NOT NULL DEFAULT 'text'
    CHECK (rdp_clipboard_content IN ('text', 'text-and-files')), tags TEXT NOT NULL DEFAULT '', vnc_view_only INTEGER NOT NULL DEFAULT 0
    CHECK (vnc_view_only IN (0, 1)), vnc_shared INTEGER NOT NULL DEFAULT 1
    CHECK (vnc_shared IN (0, 1)), vnc_pixel_depth INTEGER NOT NULL DEFAULT 32
    CHECK (vnc_pixel_depth IN (16, 32)), vnc_scale TEXT NOT NULL DEFAULT 'fit'
    CHECK (vnc_scale IN ('fit', 'actual')), vnc_auto_reconnect INTEGER NOT NULL DEFAULT 0
    CHECK (vnc_auto_reconnect IN (0, 1)), vnc_auto_reconnect_attempts INTEGER NOT NULL DEFAULT 5
    CHECK (vnc_auto_reconnect_attempts BETWEEN 0 AND 100), vnc_transport TEXT NOT NULL DEFAULT 'tcp'
    CHECK (vnc_transport IN ('tcp', 'wss')), vnc_ws_path TEXT NOT NULL DEFAULT '/websockify'
    CHECK (vnc_ws_path <> '' AND length(vnc_ws_path) <= 256), vnc_allow_insecure_tls INTEGER NOT NULL DEFAULT 0
    CHECK (vnc_allow_insecure_tls IN (0, 1)), vnc_rfb_password_mode TEXT NOT NULL DEFAULT 'auto'
    CHECK (vnc_rfb_password_mode IN ('auto', 'same')), jump_host_id TEXT REFERENCES hosts(id) ON DELETE RESTRICT, proxy_mode TEXT NOT NULL DEFAULT 'none' CHECK (proxy_mode IN ('none','socks5','http')), proxy_host TEXT NOT NULL DEFAULT '', proxy_port INTEGER NOT NULL DEFAULT 0, proxy_username TEXT NOT NULL DEFAULT '', color TEXT NOT NULL DEFAULT '', proxy_id TEXT, ssh_two_factor_enabled INTEGER NOT NULL DEFAULT 0, ssh_otp_entry_id TEXT NOT NULL DEFAULT '', ssh_otp_auto_fill INTEGER NOT NULL DEFAULT 0, ssh_host_key_algorithms TEXT NOT NULL DEFAULT '', ssh_key_exchanges TEXT NOT NULL DEFAULT '', ssh_proxy_command TEXT NOT NULL DEFAULT '', sftp_sudo_enabled INTEGER NOT NULL DEFAULT 0, sftp_sudo_user TEXT NOT NULL DEFAULT '', sftp_sudo_password_source TEXT NOT NULL DEFAULT 'hostLogin', sftp_sudo_credential_id TEXT NOT NULL DEFAULT '', sftp_sudo_server_path TEXT NOT NULL DEFAULT '', ssh_ciphers TEXT NOT NULL DEFAULT '', ssh_macs TEXT NOT NULL DEFAULT '');

INSERT INTO hosts_v2 (
    id, name, address, port, username, group_id, credential_id, notes, protocol, icon, created_at, updated_at, sort_order, encrypted_payload, ssh_keep_alive, latency_detection, auto_detect_os_icon, directory_follow, password_source, sftp_show_hidden_files, sftp_default_directory, backspace_mode, encoding, connect_timeout_seconds, post_login_command, environment_variables, x11_forwarding, x11_trusted, post_login_command_delay_seconds, connection_type, terminal_type, rdp_display_mode, rdp_width, rdp_height, rdp_clipboard_mode, rdp_clipboard_content, tags, vnc_view_only, vnc_shared, vnc_pixel_depth, vnc_scale, vnc_auto_reconnect, vnc_auto_reconnect_attempts, vnc_transport, vnc_ws_path, vnc_allow_insecure_tls, vnc_rfb_password_mode, jump_host_id, proxy_mode, proxy_host, proxy_port, proxy_username, color, proxy_id, ssh_two_factor_enabled, ssh_otp_entry_id, ssh_otp_auto_fill, ssh_host_key_algorithms, ssh_key_exchanges, ssh_proxy_command, sftp_sudo_enabled, sftp_sudo_user, sftp_sudo_password_source, sftp_sudo_credential_id, sftp_sudo_server_path, ssh_ciphers, ssh_macs
)
SELECT
    id,
    name,
    address,
    port,
    username,
    group_id,
    credential_id,
    notes,
    protocol,
    icon,
    created_at,
    updated_at,
    sort_order,
    encrypted_payload,
    ssh_keep_alive,
    latency_detection,
    auto_detect_os_icon,
    directory_follow,
    password_source,
    sftp_show_hidden_files,
    sftp_default_directory,
    CASE WHEN backspace_mode = 'del' THEN 'auto' ELSE backspace_mode END,
    encoding,
    connect_timeout_seconds,
    post_login_command,
    environment_variables,
    x11_forwarding,
    x11_trusted,
    post_login_command_delay_seconds,
    CASE WHEN connection_type = 'standard' THEN 'auto' ELSE connection_type END,
    terminal_type,
    rdp_display_mode,
    rdp_width,
    rdp_height,
    rdp_clipboard_mode,
    rdp_clipboard_content,
    tags,
    vnc_view_only,
    vnc_shared,
    vnc_pixel_depth,
    vnc_scale,
    vnc_auto_reconnect,
    vnc_auto_reconnect_attempts,
    vnc_transport,
    vnc_ws_path,
    vnc_allow_insecure_tls,
    vnc_rfb_password_mode,
    jump_host_id,
    proxy_mode,
    proxy_host,
    proxy_port,
    proxy_username,
    color,
    proxy_id,
    ssh_two_factor_enabled,
    ssh_otp_entry_id,
    ssh_otp_auto_fill,
    ssh_host_key_algorithms,
    ssh_key_exchanges,
    ssh_proxy_command,
    sftp_sudo_enabled,
    sftp_sudo_user,
    sftp_sudo_password_source,
    sftp_sudo_credential_id,
    sftp_sudo_server_path,
    ssh_ciphers,
    ssh_macs
FROM hosts;

DROP TABLE hosts;
ALTER TABLE hosts_v2 RENAME TO hosts;

CREATE INDEX hosts_group_id_idx ON hosts(group_id);
CREATE INDEX hosts_name_idx ON hosts(name COLLATE NOCASE);
CREATE INDEX hosts_credential_id_idx ON hosts(credential_id);
CREATE INDEX hosts_protocol_idx ON hosts(protocol);
CREATE INDEX hosts_encrypted_payload_idx ON hosts(id);
CREATE INDEX idx_hosts_jump_host ON hosts(jump_host_id);
CREATE INDEX idx_hosts_proxy ON hosts(proxy_id);
