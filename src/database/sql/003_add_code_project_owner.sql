-- 已有项目的库需要先为旧记录确定归属，再启用非空约束。
ALTER TABLE code_project
    ADD COLUMN owner_id BIGINT UNSIGNED NOT NULL COMMENT '项目所属用户 ID' AFTER id,
    ADD INDEX idx_code_project_owner_id (owner_id),
    ADD CONSTRAINT fk_code_project_owner FOREIGN KEY (owner_id) REFERENCES `user` (id);
