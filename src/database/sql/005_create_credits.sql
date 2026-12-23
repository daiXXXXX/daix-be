CREATE TABLE IF NOT EXISTS credit_account (
    user_id BIGINT UNSIGNED NOT NULL COMMENT '用户 ID',
    balance BIGINT UNSIGNED NOT NULL DEFAULT 0 COMMENT '当前可用积分',
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3) COMMENT '余额更新时间',
    PRIMARY KEY (user_id),
    CONSTRAINT fk_credit_account_user FOREIGN KEY (user_id) REFERENCES `user` (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS credit_ledger (
    id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT COMMENT '积分流水 ID',
    user_id BIGINT UNSIGNED NOT NULL COMMENT '积分账户所属用户 ID',
    operator_id BIGINT UNSIGNED NOT NULL COMMENT '操作管理员 ID',
    request_id VARCHAR(128) COLLATE utf8mb4_bin NOT NULL COMMENT '同一操作人下唯一的请求编号',
    amount BIGINT NOT NULL COMMENT '积分变动值，发放为正，扣减为负',
    balance_after BIGINT UNSIGNED NOT NULL COMMENT '本次变动后的余额',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '记账时间',
    PRIMARY KEY (id),
    UNIQUE KEY uk_credit_ledger_operator_request (operator_id, request_id),
    KEY idx_credit_ledger_user_id (user_id, id),
    CONSTRAINT chk_credit_ledger_amount CHECK (amount <> 0),
    CONSTRAINT fk_credit_ledger_account FOREIGN KEY (user_id) REFERENCES credit_account (user_id),
    CONSTRAINT fk_credit_ledger_operator FOREIGN KEY (operator_id) REFERENCES `user` (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 只补建缺失的账户，保留已有余额，开户不产生流水。
INSERT INTO credit_account (user_id)
SELECT u.id FROM `user` AS u
LEFT JOIN credit_account AS a ON a.user_id = u.id
WHERE a.user_id IS NULL;
