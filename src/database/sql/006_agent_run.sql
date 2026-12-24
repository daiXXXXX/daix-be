-- 系统扣款和退款没有操作管理员，原有管理员发放的唯一键保持不变。
ALTER TABLE credit_ledger
    MODIFY COLUMN operator_id BIGINT UNSIGNED NULL COMMENT '操作管理员 ID，系统记账为空',
    ADD COLUMN entry_type ENUM('grant','consume','refund') NOT NULL DEFAULT 'grant' COMMENT '积分变动类型',
    ADD COLUMN related_ledger_id BIGINT UNSIGNED NULL COMMENT '退款对应的原始扣款流水',
    ADD UNIQUE KEY uk_credit_refund (related_ledger_id),
    ADD CONSTRAINT fk_credit_refund_debit FOREIGN KEY (related_ledger_id) REFERENCES credit_ledger (id);

-- 工作流 ID 在提交前生成，Temporal 接受任务后才有运行 ID。
CREATE TABLE agent_run (
    workflow_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL COMMENT '工作流 ID',
    run_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NULL COMMENT 'Temporal 运行 ID',
    user_id BIGINT UNSIGNED NOT NULL COMMENT '发起用户 ID',
    status ENUM('starting','running','completed','failed','rejected','canceled','terminated','timed_out') NOT NULL COMMENT '执行状态',
    debit_id BIGINT UNSIGNED NOT NULL COMMENT '原始扣款流水 ID',
    refund_id BIGINT UNSIGNED NULL COMMENT '退款流水 ID',
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '最近一次状态变更时间',
    PRIMARY KEY (workflow_id),
    UNIQUE KEY uk_agent_run_id (run_id),
    UNIQUE KEY uk_agent_run_debit (debit_id),
    UNIQUE KEY uk_agent_run_refund (refund_id),
    KEY idx_agent_run_status (status, refund_id),
    CONSTRAINT fk_agent_run_user FOREIGN KEY (user_id) REFERENCES credit_account (user_id),
    CONSTRAINT fk_agent_run_debit FOREIGN KEY (debit_id) REFERENCES credit_ledger (id),
    CONSTRAINT fk_agent_run_refund FOREIGN KEY (refund_id) REFERENCES credit_ledger (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
