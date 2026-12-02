-- 主机级 SFTP sudo 策略。这里仅保存非秘密设置与凭据引用，密码仍由
-- 主机密文或凭据保险库在建立 SFTP 子系统时短时提供。
ALTER TABLE hosts ADD COLUMN sftp_sudo_enabled INTEGER NOT NULL DEFAULT 0;
ALTER TABLE hosts ADD COLUMN sftp_sudo_user TEXT NOT NULL DEFAULT '';
ALTER TABLE hosts ADD COLUMN sftp_sudo_password_source TEXT NOT NULL DEFAULT 'hostLogin';
ALTER TABLE hosts ADD COLUMN sftp_sudo_credential_id TEXT NOT NULL DEFAULT '';
ALTER TABLE hosts ADD COLUMN sftp_sudo_server_path TEXT NOT NULL DEFAULT '';
