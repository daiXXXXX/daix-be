-- 所有账号默认是普通用户，初始管理员需核对账号后按 ID 单独授权。
ALTER TABLE `user`
    ADD COLUMN `role` ENUM('user', 'admin') NOT NULL DEFAULT 'user' COMMENT '用户角色：普通用户或管理员' AFTER username;
