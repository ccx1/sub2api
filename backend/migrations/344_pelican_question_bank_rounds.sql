-- 每个原定执行时间仅保留一个不可变分配；NULL 固定内置题库。
-- 延迟执行和进程重启仍需使用它，因此不随结果历史清理。
CREATE TABLE IF NOT EXISTS pelican_question_bank_rounds (
    due_at TIMESTAMPTZ PRIMARY KEY,
    revision BIGINT REFERENCES pelican_question_banks(revision)
);
